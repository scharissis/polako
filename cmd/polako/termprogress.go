package main

// Tab progress (OSC 9;4, ConEmu's sequence) and history links under a work
// shift: a background tab says whether the shift is working, waiting on you
// or has parked something, and a PR or issue number in the history opens on
// a click. Both ride on the live footer — enableLive is the only place they
// turn on — so a pipe, the shift log and -live=false never see either.

import (
	"regexp"
	"strings"
	"time"
)

// progressRefresh is how often a progress state is sent again while it
// stays the same. Ghostty drops a progress report it hasn't heard again in
// 15 seconds; the footer's once-a-second ticker drives the resend.
const progressRefresh = 10 * time.Second

// termProgress reports whether the terminal getenv describes shows OSC 9;4.
// Only terminals whose own docs say so: several older terminals read any
// OSC 9 as a desktop notification and would pop one reading "4;3;". Windows
// Terminal documents it from 1.6
// (learn.microsoft.com/windows/terminal/tutorials/progress-bar-sequences);
// with the footer off on native Windows (ui_windows.go), that means its WSL
// shells, which it hands WT_SESSION through WSLENV.
// Ghostty, WezTerm and iTerm2 are candidates, left out until their docs are
// checked: older versions of at least some of them notify on OSC 9. tmux and
// screen hold it back unless set up to pass it on, the same rule termLinks
// follows.
func termProgress(getenv func(string) string) bool {
	term := getenv("TERM")
	if getenv("TMUX") != "" || strings.HasPrefix(term, "screen") || strings.HasPrefix(term, "tmux") {
		return false
	}
	return getenv("WT_SESSION") != ""
}

// progressState is the OSC 9;4 state and value for the model: warning while
// a person's merge or reply holds the shift, error once anything parked,
// indeterminate while a run works, and nothing otherwise. The park outranks
// a run on purpose: the drain starts the next issue seconds after a park, so
// an error that gave way to the run would be gone before anyone looked at a
// background tab. It holds until the shift ends. Warning and error take a
// value; 100 fills the bar so the colour shows.
func progressState(n shiftNow) string {
	switch {
	case n.act.kind == liveMerge || n.act.kind == liveAnswer:
		return "4;100"
	case n.parked:
		return "2;100"
	case n.act.kind == liveRun:
		return "3"
	}
	return "0"
}

// oscProgress is the sequence for a progressState. Fixed digits only.
func oscProgress(state string) string { return "\x1b]9;4;" + state + "\a" }

// progressDue reports whether f should send state now: it changed, or it is
// a state the terminal shows and the last send is getting old.
func (f *liveFooter) progressDue(state string, now time.Time) bool {
	if !f.progress {
		return false
	}
	if state != f.sentProgress {
		return f.sentProgress != "" || state != "0"
	}
	return state != "0" && now.Sub(f.progressAt) >= progressRefresh
}

// writeProgress sends state if it's due.
func (f *liveFooter) writeProgress(b *strings.Builder, state string, now time.Time) {
	if !f.progressDue(state, now) {
		return
	}
	b.WriteString(oscProgress(state))
	f.sentProgress, f.progressAt = state, now
}

// repoBase is the repository's web address, from a URL GitHub listed for one
// of its issues ("https://host/owner/repo/issues/7"), so the host is right
// on an Enterprise server too. "" when url isn't shaped like that.
func repoBase(url string) string {
	i := strings.LastIndex(url, "/issues/")
	if i <= 0 || !strings.HasPrefix(url, "https://") {
		return ""
	}
	return url[:i]
}

// linkRefs makes each #N in a terminal line a link to base/issues/N, which
// GitHub serves for a PR's number too. A # glued to a word or a slash is
// some other repo's ref or part of a URL, and stays as it is.
func linkRefs(base, s string) string {
	if base == "" || !strings.Contains(s, "#") {
		return s
	}
	var b strings.Builder
	last := 0
	for _, m := range issueRefPattern.FindAllStringIndex(s, -1) {
		if m[0] > 0 && glued(s[m[0]-1]) && !sgrBefore.MatchString(s[:m[0]]) {
			continue
		}
		b.WriteString(s[last:m[0]])
		ref := s[m[0]:m[1]]
		b.WriteString(oscLink(base+"/issues/"+ref[1:], ref))
		last = m[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

// sgrBefore matches a colour sequence right before a ref: the styler's own
// bytes, not a word the # is glued to.
var sgrBefore = regexp.MustCompile(`\x1b\[[0-9;]*m$`)

func glued(c byte) bool {
	return c == '/' || c == '_' || c == '-' || c == '.' ||
		('0' <= c && c <= '9') || ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z')
}
