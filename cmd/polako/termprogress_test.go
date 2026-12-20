package main

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// The bytes each state sends, pinned: what Windows Terminal's docs spell.
func TestProgressSequences(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		n    shiftNow
		want string
	}{
		{"a run", shiftNow{act: activity{kind: liveRun}}, "\x1b]9;4;3\a"},
		{"a merge wait", shiftNow{act: activity{kind: liveMerge}}, "\x1b]9;4;4;100\a"},
		{"a reply wait", shiftNow{act: activity{kind: liveAnswer}}, "\x1b]9;4;4;100\a"},
		{"after a park", shiftNow{parked: true}, "\x1b]9;4;2;100\a"},
		{"a pause after a park", shiftNow{parked: true, act: activity{kind: livePause}}, "\x1b]9;4;2;100\a"},
		{"a wait after a park", shiftNow{parked: true, act: activity{kind: liveMerge}}, "\x1b]9;4;4;100\a"},
		{"a run after a park", shiftNow{parked: true, act: activity{kind: liveRun}}, "\x1b]9;4;2;100\a"},
		{"idle", shiftNow{}, "\x1b]9;4;0\a"},
	}
	for _, c := range cases {
		if got := oscProgress(progressState(c.n)); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A shift's states through the real footer on Windows Terminal: working,
// cleared, the park's error, a wait's warning over it, back to the error,
// working again, and cleared on close.
func TestProgressThroughAShift(t *testing.T) {
	t.Parallel()
	u, term, file := liveTestUIOn(t, map[string]string{"WT_SESSION": "x"})
	u.liveIssue(14, "you/your-repo", spendSoFar{}, spendSoFar{})
	done := u.liveRunStart(false)
	done()
	u.liveParked()
	back := u.livePush(activity{kind: liveMerge, since: time.Now()})
	back()
	done = u.liveRunStart(false)
	done()
	u.closeLive()

	v := newVTScreen(t, 100, 12)
	v.feed(term.String())
	// The run after the park keeps the error: it holds until the shift ends.
	want := []string{"3", "0", "2;100", "4;100", "2;100", "0"}
	if !slices.Equal(v.progress, want) {
		t.Errorf("progress sent %q, want %q", v.progress, want)
	}
	if strings.Contains(file.String(), "\x1b]9") {
		t.Errorf("tab progress reached the shift log:\n%q", file.String())
	}
}

// Closing clears whatever is up, on every way out closeLive covers.
func TestProgressClearedOnClose(t *testing.T) {
	t.Parallel()
	u, term, _ := liveTestUIOn(t, map[string]string{"WT_SESSION": "x"})
	u.liveRunStart(false)
	u.closeLive()
	s := term.String()
	if run, clear := strings.LastIndex(s, "\x1b]9;4;3\a"), strings.LastIndex(s, "\x1b]9;4;0\a"); run < 0 || clear < run {
		t.Errorf("a run's progress wasn't cleared on close:\n%q", s)
	}
}

// A state the terminal shows goes out again before Ghostty's 15 seconds run
// out; a cleared one is never repeated.
func TestProgressRefresh(t *testing.T) {
	t.Parallel()
	now := time.Now()
	f := &liveFooter{progress: true}
	if f.progressDue("0", now) {
		t.Error("a clear before anything was sent is noise")
	}
	var b strings.Builder
	f.writeProgress(&b, "3", now)
	for _, c := range []struct {
		state string
		after time.Duration
		want  bool
	}{
		{"3", time.Second, false},
		{"3", progressRefresh, true},
		{"4;100", time.Second, true},
	} {
		if got := f.progressDue(c.state, now.Add(c.after)); got != c.want {
			t.Errorf("%q %v after sending 3: due %v, want %v", c.state, c.after, got, c.want)
		}
	}
	f.writeProgress(&b, "0", now)
	if f.progressDue("0", now.Add(time.Hour)) {
		t.Error("a cleared state was due again")
	}
	if progressRefresh >= 15*time.Second || liveTick >= 15*time.Second-progressRefresh {
		t.Errorf("refresh %v with a %v tick can miss Ghostty's 15s timeout", progressRefresh, liveTick)
	}
}

// No progress on a terminal that hasn't said it shows it, behind tmux, or
// without the footer at all (TestLiveCallsAreNoOpsWithoutAFooter).
func TestProgressAbsentElsewhere(t *testing.T) {
	t.Parallel()
	for _, env := range []map[string]string{
		{},
		{"TERM_PROGRAM": "Apple_Terminal"},
		{"TERM_PROGRAM": "vscode"},
		{"WT_SESSION": "x", "TMUX": "/tmp/tmux-1/default,1,0"},
		{"WT_SESSION": "x", "TERM": "screen-256color"},
	} {
		u, term, _ := liveTestUIOn(t, env)
		u.liveRunStart(false)
		u.liveParked()
		u.closeLive()
		if strings.Contains(term.String(), "\x1b]9;") {
			t.Errorf("env %v: progress sent:\n%q", env, term.String())
		}
	}
}

// History lines link their numbers on a terminal that renders links, to the
// repo the listing named; another repo's ref and a URL's # stay plain, and
// the shift log never sees a link.
func TestHistoryLinks(t *testing.T) {
	t.Parallel()
	u, term, file := liveTestUIOn(t, map[string]string{"TERM_PROGRAM": "iTerm.app"})
	u.logf("Before the listing: #3")
	u.liveBase("https://ghe.example.com/you/your-repo/issues/3")
	u.liveBase("https://github.com/someone/else/issues/9")
	u.narrate(sevWarning, "Parked #14 for a human: PR #61 failed; see them/other#5 and https://x/a#7")
	u.closeLive()

	v := newVTScreen(t, 160, 12)
	v.feed(term.String())
	want := []string{"https://ghe.example.com/you/your-repo/issues/14", "https://ghe.example.com/you/your-repo/issues/61"}
	if !slices.Equal(v.links, want) {
		t.Errorf("links %q, want %q", v.links, want)
	}
	if got := v.lines(); !strings.Contains(strings.Join(got, "\n"), "Parked #14 for a human: PR #61 failed; see them/other#5") {
		t.Errorf("the linked line reads wrong:\n%s", strings.Join(got, "\n"))
	}
	if strings.Contains(file.String(), "\x1b]8") {
		t.Errorf("a link reached the shift log:\n%q", file.String())
	}

	u, term, _ = liveTestUIOn(t, map[string]string{"TERM_PROGRAM": "Apple_Terminal"})
	u.liveBase("https://github.com/you/your-repo/issues/3")
	u.logf("Parked #14")
	u.closeLive()
	if strings.Contains(term.String(), "\x1b]8") {
		t.Errorf("a terminal not known to render links got one:\n%q", term.String())
	}
}

// A ref styled by the styler still links: the colour's bytes aren't a word.
func TestLinkRefsAfterColour(t *testing.T) {
	t.Parallel()
	got := linkRefs("https://github.com/o/r", "\x1b[1m#7\x1b[0m x#8 (#9)")
	want := "\x1b[1m" + oscLink("https://github.com/o/r/issues/7", "#7") + "\x1b[0m x#8 (" +
		oscLink("https://github.com/o/r/issues/9", "#9") + ")"
	if got != want {
		t.Errorf("linkRefs:\n%q\nwant\n%q", got, want)
	}
	for url, want := range map[string]string{
		"https://github.com/o/r/issues/12": "https://github.com/o/r",
		"":                                 "",
		"http://x/o/r/issues/1":            "",
		"https://x/o/r/pull/1":             "",
	} {
		if got := repoBase(url); got != want {
			t.Errorf("repoBase(%q) = %q, want %q", url, got, want)
		}
	}
}

func TestTermProgress(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		env  map[string]string
		want bool
	}{
		{map[string]string{"WT_SESSION": "abc"}, true},
		{map[string]string{}, false},
		{map[string]string{"TERM_PROGRAM": "iTerm.app"}, false},
		{map[string]string{"WT_SESSION": "abc", "TMUX": "x"}, false},
		{map[string]string{"WT_SESSION": "abc", "TERM": "tmux-256color"}, false},
	} {
		if got := termProgress(func(k string) string { return c.env[k] }); got != c.want {
			t.Errorf("termProgress(%v) = %v, want %v", c.env, got, c.want)
		}
	}
}
