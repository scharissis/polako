package main

// The live footer: on a terminal that can take it, the last few rows under
// a work shift's history say what is happening now, redrawn in place, while
// every history line still scrolls above it exactly once. The model and its
// rendering are livenow.go; this is the terminal half.
//
// The protocol is three moves, all inside ui.mu, so no writer can land
// between them:
//
//   - erase: back to column 0, up to the footer's first row, clear to the end
//     of the screen ("\r", CSI n A, CSI J).
//   - write the history line, if there is one.
//   - draw the footer again, with autowrap off (CSI ?7l … CSI ?7h).
//
// Autowrap off is what keeps this stdlib-only: a row wider than the terminal
// is clipped by the terminal instead of wrapping onto a second row, so the
// row count erase relies on stays exact without polako ever asking how wide
// the terminal is. Checked by replaying the bytes through xterm.js and
// through the test emulator in vtscreen_test.go; with autowrap on, a wrapped row
// is left behind as a stale line. Each move is wrapped in synchronized
// output (CSI ?2026h … l), which a terminal that knows it uses to paint the
// three as one frame and any other ignores.
//
// The footer never reaches the shift log or a pipe: it is drawn only when
// stderr is a terminal, and the log gets every line the history does.

import (
	"context"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	csiSyncOn      = "\x1b[?2026h"
	csiSyncOff     = "\x1b[?2026l"
	csiWrapOff     = "\x1b[?7l"
	csiWrapOn      = "\x1b[?7h"
	csiCursorHide  = "\x1b[?25l"
	csiCursorShow  = "\x1b[?25h"
	csiClearBelow  = "\x1b[J"
	csiTitlePush   = "\x1b[22;2t"
	csiTitlePop    = "\x1b[23;2t"
	liveTick       = time.Second            // redraws the clocks on the rows
	liveEventFloor = 100 * time.Millisecond // the most often an event redraws the spinner
)

// liveFooter is the footer's terminal state, owned by ui and touched only
// under ui.mu.
type liveFooter struct {
	now      shiftNow
	rows     []string // what is on screen, already styled
	drawn    int      // how many rows of it
	title    string   // the tab title last written
	shown    bool     // the cursor is hidden and the old title saved: what close undoes
	lastDraw time.Time
	stop     chan struct{}
	stopped  chan struct{}

	// Tab progress and history links (termprogress.go), each only on a
	// terminal known to show it.
	progress     bool
	sentProgress string    // the state last sent; "" before the first
	progressAt   time.Time // when it was sent
	links        bool
	base         string // the repo's web address, from the listing; "" until there is one
}

// liveWanted decides whether a work shift gets the footer: the -live flag,
// a terminal on stderr, a platform that renders ANSI (see ui_windows.go),
// and a TERM that doesn't call itself dumb. NO_COLOR is not a reason: it
// asks for no colour, and the footer draws uncoloured without it.
func liveWanted(flag, tty bool, term string) bool {
	return flag && tty && ansiCapable && term != "dumb"
}

// enableLive turns the footer on. heartbeat and stall are the two limits
// the quiet note names; getenv says which terminal this is, for tab
// progress and links. Nothing is drawn until there is something to say.
func (u *ui) enableLive(heartbeat, stall time.Duration, getenv func(string) string) {
	f := &liveFooter{stop: make(chan struct{}), stopped: make(chan struct{}),
		progress: termProgress(getenv), links: termLinks(getenv)}
	f.now.heartbeat, f.now.stall = heartbeat, stall
	u.mu.Lock()
	u.live = f
	u.mu.Unlock()
	u.liveOn.Store(true)
	go u.liveTicker(f)
}

// liveTicker redraws once a second, so the clocks on the rows keep moving.
// It never moves the spinner: that is the stream's job.
func (u *ui) liveTicker(f *liveFooter) {
	defer close(f.stopped)
	t := time.NewTicker(liveTick)
	defer t.Stop()
	for {
		select {
		case <-f.stop:
			return
		case <-t.C:
			u.mu.Lock()
			if u.live == f {
				u.liveRedraw(f, time.Now())
			}
			u.mu.Unlock()
		}
	}
}

// closeLive takes the footer down for good: erased, the cursor shown, the
// tab title handed back. Every way a shift ends calls it — the normal return,
// exitOnRunError, fatal, a panic — and it is a no-op without a footer, so
// calling it twice is fine.
func (u *ui) closeLive() {
	u.mu.Lock()
	f := u.live
	if f == nil {
		u.mu.Unlock()
		return
	}
	u.live = nil
	u.liveOn.Store(false)
	var b strings.Builder
	f.erase(&b)
	if f.sentProgress != "" && f.sentProgress != "0" {
		b.WriteString(oscProgress("0"))
	}
	if f.shown {
		// A terminal with no title stack keeps the last title set, so set
		// one that stays true.
		b.WriteString(oscTitle("polako · Shift over") + csiTitlePop + csiCursorShow)
	}
	io.WriteString(u.terminal, b.String())
	u.mu.Unlock()
	close(f.stop)
	<-f.stopped
}

// liveWrite is the terminal half of emit: s goes out above the footer.
// Called with u.mu held.
func (u *ui) liveWrite(s string) {
	f := u.live
	if f != nil && f.links {
		s = linkRefs(f.base, s)
	}
	if f == nil || f.drawn == 0 {
		io.WriteString(u.terminal, s)
		return
	}
	var b strings.Builder
	b.WriteString(csiSyncOn)
	f.erase(&b)
	b.WriteString(s)
	f.draw(&b, f.rows)
	b.WriteString(csiSyncOff)
	io.WriteString(u.terminal, b.String())
}

// liveRedraw renders the model and repaints the footer if anything on it
// changed. Called with u.mu held.
func (u *ui) liveRedraw(f *liveFooter, now time.Time) {
	f.lastDraw = now
	rows := footerRows(f.now, now, u.style)
	title := liveTitle(f.now, now)
	progress := progressState(f.now)
	if slices.Equal(rows, f.rows) && (title == f.title || !f.shown) {
		// The footer is as it was, but a progress state still goes out when
		// it changed or is due again.
		if f.progressDue(progress, now) {
			var b strings.Builder
			f.writeProgress(&b, progress, now)
			io.WriteString(u.terminal, b.String())
		}
		return
	}
	var b strings.Builder
	b.WriteString(csiSyncOn)
	f.erase(&b)
	f.draw(&b, rows)
	if f.shown && title != f.title {
		b.WriteString(oscTitle(title))
		f.title = title
	}
	f.writeProgress(&b, progress, now)
	b.WriteString(csiSyncOff)
	io.WriteString(u.terminal, b.String())
}

// erase takes the footer off the screen. The cursor rests at the end of its
// last row, so: column 0, up to its first row, clear to the end.
func (f *liveFooter) erase(b *strings.Builder) {
	if f.drawn == 0 {
		return
	}
	b.WriteString("\r")
	if f.drawn > 1 {
		b.WriteString("\x1b[" + strconv.Itoa(f.drawn-1) + "A")
	}
	b.WriteString(csiClearBelow)
	f.drawn = 0
}

// draw puts rows on screen with autowrap off and remembers them. The first
// draw also hides the cursor, which would otherwise blink at the end of the
// last row, and saves the tab title so closeLive can hand it back.
func (f *liveFooter) draw(b *strings.Builder, rows []string) {
	f.rows = rows
	if len(rows) == 0 {
		return
	}
	if !f.shown {
		f.shown = true
		b.WriteString(csiCursorHide + csiTitlePush)
	}
	b.WriteString(csiWrapOff + strings.Join(rows, "\n") + csiWrapOn)
	f.drawn = len(rows)
}

// oscTitle sets the tab title. The text is fixed words and numbers only
// (liveTitle), never issue text, so nothing in it can end the sequence.
func oscTitle(t string) string { return "\x1b]2;" + t + "\a" }

// liveUpdate applies change to the model and redraws. A no-op without a
// footer, which is every pipe, every test that doesn't ask for one, and
// every verb but work and design.
func (u *ui) liveUpdate(change func(*shiftNow)) {
	if !u.liveOn.Load() {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if f := u.live; f != nil {
		change(&f.now)
		u.liveRedraw(f, time.Now())
	}
}

// livePush makes a the current activity and returns the restore, for a
// caller to defer: the footer goes back to whatever it showed before.
func (u *ui) livePush(a activity) (restore func()) {
	if !u.liveOn.Load() {
		return func() {}
	}
	var old activity
	u.liveUpdate(func(n *shiftNow) {
		old = n.act
		n.act = a
	})
	return func() { u.liveUpdate(func(n *shiftNow) { n.act = old }) }
}

// liveRunStart marks a claude run starting. A fix run takes its words from
// the liveFix its caller pushed; any other run gets the stepper unless it is
// a design run, whose skill the implement-issue map doesn't describe.
func (u *ui) liveRunStart(design bool) (restore func()) {
	if !u.liveOn.Load() {
		return func() {}
	}
	var old activity
	u.liveUpdate(func(n *shiftNow) {
		old = n.act
		now := time.Now()
		a := activity{kind: liveRun, start: now, last: now, stepper: !design}
		if old.kind == liveFix {
			a.fix, a.stepper = old.fix, false
		}
		n.act = a
	})
	return func() { u.liveUpdate(func(n *shiftNow) { n.act = old }) }
}

// liveEvent folds one stream event into the run: the spinner moves, the
// clock that says "active" resets, and the tool count and phase catch up.
// Redrawn at most every liveEventFloor, since a busy run streams many
// events a second; the ticker paints whatever a burst left.
func (u *ui) liveEvent(tools int, tokens int64, phase stage) {
	if !u.liveOn.Load() {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	f := u.live
	if f == nil || f.now.act.kind != liveRun {
		return
	}
	now := time.Now()
	a := &f.now.act
	a.events++
	a.last = now
	a.tools, a.tokens = tools, tokens
	if phase > a.phase && phase != stageAsking {
		a.phase = phase
	}
	a.seen[a.phase] = true
	if now.Sub(f.lastDraw) >= liveEventFloor {
		u.liveRedraw(f, now)
	}
}

// liveIssue says which issue the shift is on now, what the shift has spent
// so far, and how much of that went on this issue — something only when the
// issue was put down earlier in the shift; issue 0 between issues. The PR
// and the activity start over.
func (u *ui) liveIssue(issue int, repo string, shift, own spendSoFar) {
	u.liveUpdate(func(n *shiftNow) {
		n.issue, n.repo, n.shift, n.own = issue, repo, shift, own
		n.pr, n.prURL = 0, ""
		n.act = activity{}
	})
}

// liveTitles hands the footer the latest listing's cleaned titles. A copy, so
// the drain can go on refreshing its own.
func (u *ui) liveTitles(titles map[int]string) {
	if !u.liveOn.Load() {
		return
	}
	c := maps.Clone(titles)
	u.liveUpdate(func(n *shiftNow) { n.titles = c })
}

// liveBase hands the history links the repo's web address, taken from a URL
// GitHub listed for one of its issues. The first one that parses sticks.
func (u *ui) liveBase(issueURL string) {
	if !u.liveOn.Load() {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if f := u.live; f != nil && f.base == "" {
		f.base = repoBase(issueURL)
	}
}

// liveParked marks a park, for the tab's error state.
func (u *ui) liveParked() {
	u.liveUpdate(func(n *shiftNow) { n.parked = true })
}

// livePR names the issue's open PR.
func (u *ui) livePR(number int, url string) {
	u.liveUpdate(func(n *shiftNow) { n.pr, n.prURL = number, url })
}

// liveSpent adds a finished run's cost and tokens to the shift's and the
// issue's. The run's
// streamed count goes in the same move: the run row is still up until its
// caller restores the footer, and showing both would count the run twice.
func (u *ui) liveSpent(cost float64, tokens int64) {
	u.liveUpdate(func(n *shiftNow) {
		n.shift.cost += cost
		n.shift.tokens += tokens
		n.own.cost += cost
		n.own.tokens += tokens
		if n.act.kind == liveRun {
			n.act.tokens = 0
		}
	})
}

// liveStep is a progress line the footer already shows — a stage the
// stepper marks, a wait the footer counts down: a milestone on a terminal
// without the footer, a detail line (the shift log, and -verbose) under it.
func (u *ui) liveStep(format string, args ...any) {
	if u.liveOn.Load() {
		u.detailf(format, args...)
		return
	}
	u.logf(format, args...)
}

// pauseFor sleeps d with the footer saying why, for the waits that are a
// fact about the account or the network rather than about an issue.
func pauseFor(ctx context.Context, cfg config, why string, d time.Duration) error {
	defer cfg.sink().livePush(activity{kind: livePause, why: why, until: time.Now().Add(d)})()
	return sleep(ctx, d)
}
