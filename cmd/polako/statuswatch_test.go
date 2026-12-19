package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeWatchClock hands out a minute per wait and cancels the watch once
// stopAfter waits have passed — the Ctrl+C a test can't press.
type fakeWatchClock struct {
	at        time.Time
	waits     int
	stopAfter int
	cancel    context.CancelFunc
}

func (c *fakeWatchClock) clock() statusClock {
	return statusClock{
		now: func() time.Time { return c.at },
		wait: func(ctx context.Context, d time.Duration) error {
			c.waits++
			c.at = c.at.Add(d)
			if c.waits >= c.stopAfter {
				c.cancel()
				return ctx.Err()
			}
			return nil
		},
	}
}

// Two refreshes through the fake gh, a failure between them, then a stop:
// the failure keeps the last good report under its warning, the second
// good refresh clears it, and the screen is entered and left exactly once,
// with the last report printed after it on the normal screen.
func TestStatusWatchRedrawsAndRestores(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{"3": {Open: true}},
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clk := &fakeWatchClock{at: statusNow, stopAfter: 3, cancel: cancel}
	refreshes := 0
	refresh := func(ctx context.Context, now time.Time) (string, error) {
		refreshes++
		if refreshes == 2 {
			return "", errors.New("could not connect to api.github.com\n\x1b[31mred")
		}
		snap, err := statusFrame(ctx, cfg, nil, "", "", now)
		if err != nil {
			return "", err
		}
		var b strings.Builder
		renderStatus(&b, report{}, cfg, snap)
		return b.String() + "refresh " + string(rune('0'+refreshes)) + "\n", nil
	}

	var out strings.Builder
	if err := watchStatus(ctx, &out, report{}, time.Minute, clk.clock(), refresh); err != nil {
		t.Fatalf("watch: %v", err)
	}
	got := out.String()
	if refreshes != 3 {
		t.Fatalf("refreshes = %d, want 3", refreshes)
	}
	for _, seq := range []string{csiAltOn, csiAltOff, csiCursorHide, csiCursorShow} {
		if n := strings.Count(got, seq); n != 1 {
			t.Errorf("%q appears %d times, want once", seq, n)
		}
	}
	if !strings.HasPrefix(got, csiAltOn) {
		t.Errorf("output doesn't start on the alternate screen: %q", got[:min(len(got), 40)])
	}
	alt, after, _ := strings.Cut(got, csiAltOff)
	if strings.Contains(after, csiHome) || !strings.Contains(after, "refresh 3") || !strings.Contains(after, "#3") {
		t.Errorf("after the alternate screen, want the last report once; got %q", after)
	}
	frames := strings.Split(alt, csiHome+csiClear)[1:]
	if len(frames) != 3 {
		t.Fatalf("frames = %d, want 3:\n%q", len(frames), alt)
	}
	if want := "Every 1m · updated " + statusNow.Format("15:04") + " · Ctrl+C to stop"; !strings.HasPrefix(frames[0], want) {
		t.Errorf("frame 1 header = %q, want %q", strings.SplitN(frames[0], "\n", 2)[0], want)
	}
	if !strings.Contains(frames[1], "! Couldn't refresh: could not connect to api.github.com red, trying again in 1m") {
		t.Errorf("frame 2 lacks the cleaned failure line:\n%s", frames[1])
	}
	if !strings.Contains(frames[1], "refresh 1") || !strings.Contains(frames[1], "updated "+statusNow.Format("15:04")) {
		t.Errorf("frame 2 should keep the last good report and its time:\n%s", frames[1])
	}
	if strings.Contains(frames[2], "Couldn't refresh") || !strings.Contains(frames[2], "refresh 3") {
		t.Errorf("frame 3 should be the new report with no warning:\n%s", frames[2])
	}
	if want := "updated " + statusNow.Add(2*time.Minute).Format("15:04"); !strings.Contains(frames[2], want) {
		t.Errorf("frame 3 should say %q:\n%s", want, frames[2])
	}
}

// A refresh through the fake gh whose listing fails: the error comes back
// from statusFrame, not a half-empty report.
func TestStatusFrameFailsWhenTheListingDoes(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues:    map[string]*fakeIssue{"3": {Open: true}},
		FailReads: map[string]int{"issue list": ghReads},
	})
	if _, err := statusFrame(context.Background(), cfg, nil, "", "", statusNow); err == nil {
		t.Fatal("statusFrame: want the listing's error")
	}
	if _, err := statusFrame(context.Background(), cfg, nil, "", "", statusNow); err != nil {
		t.Fatalf("second statusFrame, gh answering again: %v", err)
	}
}

// Three failures in a row end the watch with the error, and the screen is
// still put back.
func TestStatusWatchStopsAfterThreeFailures(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clk := &fakeWatchClock{at: statusNow, stopAfter: 100, cancel: cancel}
	calls := 0
	refresh := func(context.Context, time.Time) (string, error) {
		calls++
		if calls == 1 {
			return "good report\n", nil
		}
		return "", errors.New("gh: bad credentials")
	}
	var out strings.Builder
	err := watchStatus(ctx, &out, report{}, time.Minute, clk.clock(), refresh)
	if err == nil || !strings.Contains(err.Error(), "couldn't refresh 3 times in a row") || !strings.Contains(err.Error(), "bad credentials") {
		t.Fatalf("err = %v, want the three-in-a-row error", err)
	}
	if calls != 4 {
		t.Errorf("refreshes = %d, want 4 (one good, three failed)", calls)
	}
	if _, after, ok := strings.Cut(out.String(), csiAltOff); !ok || after != "good report\n" {
		t.Errorf("after the alternate screen = %q, want the last good report", after)
	}
}

// A panic mid-refresh still leaves the alternate screen and shows the
// cursor, so the trace prints on the normal screen.
func TestStatusWatchRestoresOnPanic(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	func() {
		defer func() { _ = recover() }()
		_ = watchStatus(context.Background(), &out, report{}, time.Minute, realStatusClock(),
			func(context.Context, time.Time) (string, error) { panic("boom") })
	}()
	if got := out.String(); !strings.HasSuffix(got, csiCursorShow+csiAltOff) {
		t.Errorf("after a panic the screen wasn't restored: %q", got)
	}
}

// POLAKO_WATCH and POLAKO_POLL don't reach status: a plain report from a
// profile that exports them gets past the watch check. -metrics naming a
// file is the next refusal, before any GitHub read, so it marks the spot.
func TestStatusWatchIgnoresTheEnvironment(t *testing.T) {
	t.Setenv(envVarName("watch"), "true")
	t.Setenv(envVarName("poll"), "1s")
	file := filepath.Join(writePricingFixture(t, map[string]string{"example--repo.jsonl": lastShiftFixture}), "example--repo.jsonl")
	err := runStatus(context.Background(), []string{"-metrics", file}, &strings.Builder{}, statusNow, report{})
	if err == nil || !strings.Contains(err.Error(), "is a file, not a directory") {
		t.Errorf("err = %v, want the -metrics refusal, not a watch one", err)
	}
}

// -watch refuses, with the fix, wherever it can't redraw: a pipe, -json,
// -design. -poll under the floor is refused too, but only with -watch.
func TestStatusWatchRefusals(t *testing.T) {
	t.Parallel()
	tty := report{tty: true}
	for name, tc := range map[string]struct {
		args []string
		rpt  report
		want string
	}{
		"pipe":        {[]string{"-watch"}, report{}, errWatchNeedsTerminal.Error()},
		"json":        {[]string{"-watch", "-json"}, tty, errWatchNeedsTerminal.Error()},
		"design":      {[]string{"-watch", "-design", "docs/VISION.md"}, tty, errWatchNeedsTerminal.Error()},
		"under floor": {[]string{"-watch", "-poll", "5s"}, tty, "-poll 5s is under the 15s floor"},
	} {
		err := runStatus(context.Background(), tc.args, &strings.Builder{}, statusNow, tc.rpt)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
	if err := checkWatch(statusOptions{poll: time.Second}, false, "xterm"); err != nil {
		t.Errorf("-poll without -watch: %v, want it ignored", err)
	}
	if err := checkWatch(statusOptions{watch: true, poll: watchFloor}, true, "dumb"); !errors.Is(err, errWatchNeedsTerminal) {
		t.Errorf("TERM=dumb: %v, want the terminal refusal", err)
	}
	if !ansiCapable {
		return // conhost: every -watch is refused, rightly
	}
	if err := checkWatch(statusOptions{watch: true, poll: watchFloor}, true, "xterm"); err != nil {
		t.Errorf("-poll at the floor: %v", err)
	}
}
