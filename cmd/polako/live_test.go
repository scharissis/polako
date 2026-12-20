package main

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// liveTestUI is a ui with the footer on, its terminal a buffer the test
// replays through vtScreen once the footer is closed (closeLive joins the
// ticker, so nothing writes after it). Stamps off, so the history lines are
// exactly the words narrated.
func liveTestUI(t *testing.T) (*ui, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	return liveTestUIOn(t, map[string]string{})
}

// liveTestUIOn is liveTestUI on the terminal env describes.
func liveTestUIOn(t *testing.T, env map[string]string) (*ui, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var term, file bytes.Buffer
	u := &ui{terminal: &term, file: &file, stamp: stampOff, style: styler{on: true}}
	u.enableLive(5*time.Minute, 15*time.Minute, func(k string) string { return env[k] })
	t.Cleanup(u.closeLive)
	return u, &term, &file
}

// The protocol end to end: history scrolls above the footer exactly once,
// the footer redraws in place below it, and closing leaves nothing behind
// but the history — cursor shown, autowrap back on, the title handed back.
func TestLiveFooterReplaysCleanly(t *testing.T) {
	t.Parallel()
	u, term, file := liveTestUI(t)
	u.logf("Line one")
	u.liveIssue(14, "you/your-repo", spendSoFar{}, spendSoFar{})
	restore := u.liveRunStart(false)
	for range 3 {
		u.liveEvent(2, 0, stageStudy)
	}
	u.logf("Line two")
	restore()
	u.livePR(61, "https://github.com/you/your-repo/pull/61")
	u.livePush(activity{kind: liveMerge, since: time.Now(), checks: "checks pending"})
	u.logf("Line three")

	u.mu.Lock()
	mid := term.String()
	u.mu.Unlock()
	v := newVTScreen(t, 100, 12)
	v.feed(mid)
	want := []string{"  Line one", "  Line two", "  Line three", "",
		"→ Your turn: review and merge PR #61 · checks pending · waiting 0s"}
	if got := v.lines(); len(got) < len(want) || !slices.Equal(got[:len(want)], want) {
		t.Fatalf("mid-shift screen:\n%s\nwant it to start:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !v.hidden || v.title != "polako · Your turn: merge PR #61" {
		t.Errorf("mid-shift: cursor hidden %v, title %q", v.hidden, v.title)
	}

	u.closeLive()
	v = newVTScreen(t, 100, 12)
	v.title = "my shell"
	v.feed(term.String())
	if got := v.lines(); !slices.Equal(got, want[:3]) {
		t.Errorf("after close the screen should hold the history alone:\n%s", strings.Join(got, "\n"))
	}
	if v.hidden || !v.wrap || v.sync != 0 || v.title != "my shell" {
		t.Errorf("after close: cursor hidden %v, autowrap %v, sync depth %d, title %q; "+
			"want the terminal as the shift found it", v.hidden, v.wrap, v.sync, v.title)
	}
	if strings.Contains(file.String(), "Your turn: review and merge") || strings.Contains(file.String(), "⠋") {
		t.Errorf("the footer reached the shift log:\n%s", file.String())
	}
}

// Autowrap off is what keeps the row count exact: a footer row wider than
// the terminal is clipped, not wrapped, so erasing it never leaves a stale
// row in the history.
func TestLiveFooterNarrowTerminalLeavesNoRemnant(t *testing.T) {
	t.Parallel()
	u, term, _ := liveTestUI(t)
	u.liveIssue(14, "you/your-repo", spendSoFar{cost: 12.5}, spendSoFar{})
	restore := u.liveRunStart(false)
	u.liveEvent(40, 0, stageImplement)
	u.logf("One")
	u.logf("Two")

	u.mu.Lock()
	mid := term.String()
	u.mu.Unlock()
	v := newVTScreen(t, 30, 8)
	v.feed(mid)
	got := v.lines()
	if n := len(got); n != 5 || len([]rune(got[3])) != 30 || len([]rune(got[4])) != 30 {
		t.Fatalf("want two history lines, the blank row and two footer rows clipped to 30 columns, got:\n%s",
			strings.Join(got, "\n"))
	}

	restore()
	u.logf("Three")
	u.closeLive()
	v = newVTScreen(t, 30, 8)
	v.feed(term.String())
	if got := v.lines(); !slices.Equal(got, []string{"  One", "  Two", "  Three"}) {
		t.Errorf("history after a clipped footer:\n%s", strings.Join(got, "\n"))
	}
}

// Every writer at once — narration from several goroutines, stream events,
// state changes, the ticker — under -race: no history line lost or
// doubled, none torn, and no footer row left behind.
func TestLiveFooterConcurrentWriters(t *testing.T) {
	t.Parallel()
	u, term, _ := liveTestUI(t)
	u.liveIssue(14, "you/your-repo", spendSoFar{}, spendSoFar{})
	restore := u.liveRunStart(false)
	const writers, each = 4, 60
	var wg sync.WaitGroup
	for w := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range each {
				u.logf("Writer %d line %d", w, i)
			}
		}()
	}
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := range 400 {
			u.liveEvent(i, 0, stage(1+i%int(stagePR)))
		}
	}()
	go func() {
		defer wg.Done()
		for range 40 {
			back := u.livePush(activity{kind: liveMerge, since: time.Now()})
			u.liveSpent(0.01, 0)
			back()
		}
	}()
	wg.Wait()
	restore()
	u.closeLive()

	v := newVTScreen(t, 120, 20)
	v.feed(term.String())
	got := v.lines()
	if len(got) != writers*each {
		t.Fatalf("want %d history lines and nothing else, got %d:\n%s", writers*each, len(got), strings.Join(got, "\n"))
	}
	next := make([]int, writers)
	for _, line := range got {
		var w, i int
		if _, err := fmt.Sscanf(line, "  Writer %d line %d", &w, &i); err != nil || w >= writers || i != next[w] {
			t.Fatalf("line %q is torn, doubled or out of its writer's order", line)
		}
		next[w]++
	}
}

func TestLiveWanted(t *testing.T) {
	t.Parallel()
	cases := []struct {
		flag, tty bool
		term      string
		want      bool
	}{
		{true, true, "xterm-256color", ansiCapable},
		{true, true, "", ansiCapable},
		{false, true, "xterm-256color", false},
		{true, false, "xterm-256color", false},
		{true, true, "dumb", false},
	}
	for _, c := range cases {
		if got := liveWanted(c.flag, c.tty, c.term); got != c.want {
			t.Errorf("liveWanted(-live=%v, tty=%v, TERM=%q) = %v, want %v", c.flag, c.tty, c.term, got, c.want)
		}
	}
}

// A run's tokens count up on the footer while it streams, and when it ends
// its recorded figure takes the streamed one's place rather than joining
// it: the run row is still up for a moment after liveSpent.
func TestLiveTokensCountUpThenSettle(t *testing.T) {
	t.Parallel()
	u, _, _ := liveTestUI(t)
	words := func() string {
		u.mu.Lock()
		defer u.mu.Unlock()
		return spentWords(u.live.now, styler{})
	}
	u.liveIssue(14, "you/your-repo", spendSoFar{1.5, 2_000_000}, spendSoFar{})
	restore := u.liveRunStart(false)
	if got, want := words(), "shift $1.50 · 2M tokens"; got != want {
		t.Errorf("before the run streams: %q, want %q", got, want)
	}
	u.liveEvent(3, 400_000, stageStudy)
	if got, want := words(), "#14 400k tokens    shift $1.50 · 2.4M tokens"; got != want {
		t.Errorf("while the run streams: %q, want %q", got, want)
	}
	u.liveSpent(0.5, 500_000) // the result adds output tokens the stream only had placeholders for
	if got, want := words(), "#14 $0.50 · 500k tokens    shift $2.00 · 2.5M tokens"; got != want {
		t.Errorf("once the run reports: %q, want %q, the run counted once", got, want)
	}
	restore()
	if got, want := words(), "#14 $0.50 · 500k tokens    shift $2.00 · 2.5M tokens"; got != want {
		t.Errorf("after the run row goes: %q, want %q", got, want)
	}
}

// Without a footer every live call is a no-op: no bytes, no panics, and a
// restore that restores nothing.
func TestLiveCallsAreNoOpsWithoutAFooter(t *testing.T) {
	t.Parallel()
	var term bytes.Buffer
	u := &ui{terminal: &term, style: styler{on: true}}
	u.liveIssue(1, "o/r", spendSoFar{cost: 1}, spendSoFar{})
	u.livePush(activity{kind: liveMerge})()
	u.liveRunStart(false)()
	u.liveEvent(1, 0, stageStudy)
	u.livePR(2, "u")
	u.liveSpent(1, 0)
	u.liveParked()
	u.liveBase("https://github.com/o/r/issues/1")
	u.logf("Parked #1")
	u.closeLive()
	u.closeLive()
	if got := term.String(); !strings.HasSuffix(got, "Parked #1\n") || strings.Contains(got, "\x1b]") {
		t.Errorf("no footer, yet %q reached the terminal; want the history line alone, unlinked", got)
	}
}

// A wait's repeated line: under the footer, the shift log alone; without
// it, the terminal hears it when it changes or every half hour, and the log
// always. An early wake that changed nothing says nothing anywhere.
func TestStillOpenSaysAChangeAndEveryHalfHour(t *testing.T) {
	t.Parallel()
	var term, file bytes.Buffer
	u := &ui{terminal: &term, file: &file, stamp: stampOff}
	cfg := config{ui: u}

	shown := stillOpen(cfg, "PR #9 still open: checks pending", "", time.Time{}, false)
	shown = stillOpen(cfg, "PR #9 still open: checks pending", "PR #9 still open: checks pending", shown, false)
	stillOpen(cfg, "PR #9 still open: checks pending", "PR #9 still open: checks pending", shown, true)
	shown = stillOpen(cfg, "PR #9 still open: checks passing", "PR #9 still open: checks pending", shown, false)
	stillOpen(cfg, "PR #9 still open: checks passing", "PR #9 still open: checks passing",
		shown.Add(-stillOpenEvery), false)

	if got := strings.Count(term.String(), "still open"); got != 3 {
		t.Errorf("terminal got %d still-open lines, want 3 (first, changed, half an hour on):\n%s", got, term.String())
	}
	if got := strings.Count(file.String(), "still open"); got != 4 {
		t.Errorf("shift log got %d still-open lines, want 4 (all but the early wake):\n%s", got, file.String())
	}

	term.Reset()
	u.liveOn.Store(true)
	stillOpen(cfg, "PR #9 still open: checks failing", "PR #9 still open: checks passing", shown, false)
	if term.Len() != 0 {
		t.Errorf("under the footer the wait's line belongs to the log alone, got %q", term.String())
	}
}

// Stage lines are the stepper's under the footer: in the shift log, off the
// terminal. Without it they stay milestones.
func TestStageLinesMoveIntoTheFooter(t *testing.T) {
	t.Parallel()
	ev, ok := parseEvent([]byte(`{"type":"assistant","message":{"content":[` +
		`{"type":"tool_use","name":"Read","input":{"file_path":"a.go"}}]}}`))
	if !ok {
		t.Fatal("the fixture event doesn't parse")
	}
	for _, live := range []bool{false, true} {
		var term, file bytes.Buffer
		u := &ui{terminal: &term, file: &file, stamp: stampOff}
		u.liveOn.Store(live)
		var n stageNarrator
		n.observe(u, ev)
		if onTerm := strings.Contains(term.String(), "Reading the code"); onTerm == live {
			t.Errorf("footer %v: stage line on the terminal = %v\n%q", live, onTerm, term.String())
		}
		if !strings.Contains(file.String(), "Reading the code") {
			t.Errorf("footer %v: the shift log lost the stage line", live)
		}
	}
}

// A whole shift with the footer up, through the real drain: the history
// holds the milestones and nothing the footer already shows — no stage
// lines, no repeated "still open" — while the shift log keeps all of it,
// and the footer is gone when the shift ends.
func TestLiveFooterUnderARealDrain(t *testing.T) {
	t.Parallel()
	u, term, file := liveTestUI(t)
	captureUI(t, u)
	cfg, _ := drainConfig(t, "implementmerged", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}, "2": {Open: true}},
		PRs: map[string]*fakePR{"issue-1": {Number: 9, State: "OPEN", Mergeable: "MERGEABLE",
			Head: "abc123", Checks: []string{"SUCCESS"}, MergeOnRead: 3}},
	})
	_, cfg.dir = upstream(t)
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	u.closeLive()

	v := newVTScreen(t, 160, 30)
	v.feed(term.String())
	got := v.lines()
	history := strings.Join(got, "\n")
	for _, absent := range []string{"still open", "Reading the", "Implementing", "Opening the PR", "⠋"} {
		if strings.Contains(history, absent) {
			t.Errorf("the history carries %q, which the footer shows instead:\n%s", absent, history)
		}
	}
	for _, kept := range []string{"still open", "PR #9 merged"} {
		if !strings.Contains(file.String(), kept) {
			t.Errorf("the shift log lost %q:\n%s", kept, file.String())
		}
	}
	// One issue from its heading to the next: a handful of lines, not a log.
	var start, end int
	for i, line := range got {
		switch {
		case strings.Contains(line, "Issue #1 ==="):
			start = i
		case strings.Contains(line, "Issue #2 ==="):
			end = i
		}
	}
	if end <= start || end-start > 6 {
		t.Errorf("issue #1 took %d history lines, want at most 6:\n%s", end-start, history)
	}
	if v.hidden || !v.wrap {
		t.Errorf("after the shift: cursor hidden %v, autowrap %v", v.hidden, v.wrap)
	}
}
