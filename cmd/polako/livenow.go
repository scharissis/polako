package main

// The live footer's model: what a shift is doing at this moment, kept apart
// from how it reaches the terminal (live.go) so that footerRows and
// liveTitle are pure functions of it and a clock — the two things the footer
// tests pin.
//
// None of this is orchestration state. The call sites that already narrate
// feed it, only the footer and the tab title read it, and it dies with the
// process. Nothing branches on it, and nothing in it reaches the shift log,
// a pipe, a record or GitHub.

import (
	"fmt"
	"strings"
	"time"
)

// liveKind is what the shift is doing right now, as far as the footer cares.
type liveKind int

const (
	liveIdle   liveKind = iota // between things: listing, fetching, cleaning up — no footer
	liveRun                    // a claude run is going
	liveFix                    // a fix run on an open PR is about to start; the run takes its words
	liveMerge                  // a PR waits on a person's merge
	liveAnswer                 // a question waits on a person's reply
	livePause                  // the shift waits out a limit or a hold
)

// activity is one thing the shift is doing. livePush swaps one in and hands
// back the restore, which is how a fix run nested in a PR wait hands the
// footer back to the wait when it ends.
type activity struct {
	kind liveKind

	// liveRun. start and last are when the run began and when it last
	// streamed an event; events turns the spinner, one frame per event, so a
	// still spinner means a quiet run. seen is every chain stage the run has
	// shown, for the stepper, which never backfills: a phase it skipped
	// shows "-", the way gh shows a skipped step.
	start, last time.Time
	events      int
	tools       int
	phase       stage
	seen        [stageAsking + 1]bool
	stepper     bool // the implement-issue map fits this run (not a design or a fix run)

	// tokens is the run's own tokens as they stream (runReport.observed):
	// what the shift's count adds while the run goes, until the run ends
	// and its recorded figure joins shiftNow.tokens instead.
	tokens int64

	// liveFix, and the run started from it: what the fix is for.
	fix string

	// liveMerge and liveAnswer. since is when this wait began, next when the
	// next full check is due.
	since, next time.Time
	checks      string // the PR's own words, prView.waitWords
	issues      []int  // liveAnswer: the issues a reply is owed on

	// livePause.
	why   string
	until time.Time
}

// shiftNow is the whole model: the activity plus what outlives any one of
// them — the issue the shift is on, its PR, what the shift has spent, and
// the two limits the footer names.
type shiftNow struct {
	issue int
	pr    int
	prURL string
	repo  string // owner/name, for the issue link; empty until preflight knows it
	// shift and own are what the shift's finished runs cost, and the part of
	// that spent on this issue: the same figures the issues' tallies hold.
	// The footer names both, since a shift total read beside one issue's
	// row passes for that issue's.
	shift, own spendSoFar
	// parked is whether this shift parked anything: the tab shows an error
	// from then until the shift ends (progressState).
	parked bool
	// titles is each listed issue's cleaned title (cleanTitle), for the run
	// and wait rows. The tab title never reads it.
	titles map[int]string

	heartbeat time.Duration // quiet this long and "active" turns into "quiet"
	stall     time.Duration // the stall limit the quiet note names

	act activity
}

// spinnerFrames is the braille spinner most CLIs use. It advances on events,
// never on the clock.
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// stepperStages and stepperLabels are the implement-issue chain as the
// stepper names it: one short word per phase, in order.
var (
	stepperStages = []stage{stageContext, stageWorkspace, stageStudy, stagePlan, stageImplement, stageReview, stagePR}
	stepperLabels = []string{"issue", "branch", "code", "plan", "build", "review", "PR"}
)

// footerRows renders the footer: a blank row that keeps it off the history,
// the row that says what is happening, and usually a second with where to
// look. Most important first on each row, so a narrow terminal, which clips
// a row rather than wrapping it (see live.go), cuts the least useful part.
// nil means no footer.
func footerRows(n shiftNow, now time.Time, s styler) []string {
	var first, second string
	switch n.act.kind {
	case liveRun:
		first, second = liveRunRows(n, now, s)
	case liveMerge:
		first = s.wrap("\x1b[36m", markTurn) + " " +
			s.wrap("\x1b[1m", fmt.Sprintf("Your turn: review and merge PR #%d", n.pr)) +
			titleWords(n.titles[n.issue], s) +
			s.dim(" · "+n.act.checks+" · waiting "+coarse(now.Sub(n.act.since)))
		second = joinRow(s.wrap("\x1b[36m", n.prURL), s.dim(nextCheckWords(n.act.next, now)), spentWords(n, s))
	case liveAnswer:
		ask := "Your turn: answer the question on " + issueRefs(n.act.issues)
		if len(n.act.issues) > 1 {
			ask = "Your turn: reply on " + issueRefs(n.act.issues)
		}
		first = s.wrap("\x1b[36m", markTurn) + " " + s.wrap("\x1b[1m", ask)
		if len(n.act.issues) == 1 {
			first += titleWords(n.titles[n.act.issues[0]], s)
		}
		first += s.dim(" · waiting " + coarse(now.Sub(n.act.since)))
		link := ""
		if len(n.act.issues) == 1 && n.repo != "" {
			link = s.wrap("\x1b[36m", fmt.Sprintf("https://github.com/%s/issues/%d", n.repo, n.act.issues[0]))
		}
		second = joinRow(link, s.dim(nextCheckWords(n.act.next, now)))
	case livePause:
		first = s.wrap("\x1b[33m", markWarning) + " " + s.wrap("\x1b[1m", "Paused: "+n.act.why)
		if !n.act.until.IsZero() {
			first += s.dim(fmt.Sprintf(" · resumes %s, in %s", n.act.until.Format("15:04"), coarse(n.act.until.Sub(now))))
		}
	default:
		return nil
	}
	rows := []string{"", first}
	if second != "" {
		rows = append(rows, "  "+second)
	}
	return rows
}

// liveRunRows is footerRows for a run: the spinner, what it is doing, for how
// long, how busy, and whether it is still streaming; then the stepper, or
// the PR a fix run is fixing.
func liveRunRows(n shiftNow, now time.Time, s styler) (string, string) {
	a := n.act
	what := runWords(n)
	if title := n.titles[n.issue]; n.issue > 0 && title != "" {
		what = fmt.Sprintf("#%d %s · %s", n.issue, title, what)
	} else if n.issue > 0 {
		what = fmt.Sprintf("#%d %s", n.issue, what)
	}
	first := s.wrap("\x1b[33m", spinnerFrames[a.events%len(spinnerFrames)]) + " " + s.wrap("\x1b[1m", what) +
		s.dim(" · "+coarse(now.Sub(a.start))+" · "+plural(a.tools, "tool call")+" · ") + liveness(n, now, s)
	var second string
	switch {
	case a.fix != "":
		second = joinRow(s.wrap("\x1b[36m", n.prURL), spentWords(n, s))
	case a.stepper:
		second = joinRow(stepperRow(a, s), spentWords(n, s))
	default:
		second = spentWords(n, s)
	}
	return first, second
}

// runWords names what a run is doing, the words the history's stage lines
// use: "implementing", "fixing PR #61 · test-mac failed".
func runWords(n shiftNow) string {
	switch {
	case n.act.fix != "":
		return fmt.Sprintf("fixing PR #%d · %s", n.pr, n.act.fix)
	case n.act.phase != stageNone && n.act.phase != stageAsking:
		return stagePhrase(n.act.phase)
	}
	return "starting"
}

// liveness is the honest half of the row: "active 3s ago" while events
// arrive, and once the run has been quiet for -heartbeat, a yellow note
// that says so and names the limit that acts on it.
func liveness(n shiftNow, now time.Time, s styler) string {
	quiet := now.Sub(n.act.last)
	if n.heartbeat > 0 && quiet >= n.heartbeat {
		note := "quiet " + coarse(quiet)
		if n.stall > 0 {
			note += " — the stall limit restarts it at " + coarse(n.stall)
		}
		return s.wrap("\x1b[33m", note)
	}
	if quiet < time.Second {
		return s.dim("active just now")
	}
	return s.dim("active " + coarse(quiet) + " ago")
}

// stepperRow renders the implement-issue chain: ✓ for a phase the run
// showed, - for one it skipped, ● for where it is, · for what is still to
// come.
func stepperRow(a activity, s styler) string {
	parts := make([]string, len(stepperStages))
	for i, st := range stepperStages {
		label := stepperLabels[i]
		switch {
		case st == a.phase:
			parts[i] = s.wrap("\x1b[1m", label) + " " + s.wrap("\x1b[33m", "●")
		case st < a.phase && a.seen[st]:
			parts[i] = label + " " + s.wrap("\x1b[32m", markSuccess)
		case st < a.phase:
			parts[i] = s.dim(label + " -")
		default:
			parts[i] = s.dim(label + " ·")
		}
	}
	return strings.Join(parts, "  ")
}

// spendSoFar is dollars and tokens finished runs reported.
type spendSoFar struct {
	cost   float64
	tokens int64
}

// spentWords is what the issue and the shift have spent so far, or nothing
// before there is any: the issue first, so a narrow terminal clips the
// shift's part. The shift's part is left off while it equals the issue's —
// the first issue of a shift — since it would only say the same thing
// twice. The tokens count up while a run streams, in both; the dollars wait
// for the run to end, since only Claude Code prices a run and it says the
// price only in its result. Tokens are all four kinds added up, the figure
// stats and the finish line call a run's tokens; cache reads are most of it.
func spentWords(n shiftNow, s styler) string {
	own := spendSoFar{n.own.cost, n.own.tokens + n.act.tokens}
	shift := spendSoFar{n.shift.cost, n.shift.tokens + n.act.tokens}
	var parts []string
	if w := spendWords(own); w != "" && n.issue > 0 {
		parts = append(parts, fmt.Sprintf("#%d %s", n.issue, w))
	}
	if w := spendWords(shift); w != "" && (shift != own || n.issue == 0) {
		parts = append(parts, "shift "+w)
	}
	return s.dim(strings.Join(parts, "    "))
}

// spendWords is "$1.20 · 2.1M tokens", either half dropped while it is zero.
func spendWords(sp spendSoFar) string {
	var parts []string
	if sp.cost > 0 {
		parts = append(parts, usd(sp.cost))
	}
	if sp.tokens > 0 {
		parts = append(parts, count(sp.tokens)+" tokens")
	}
	return strings.Join(parts, " · ")
}

// nextCheckWords says when the wait looks again.
func nextCheckWords(next, now time.Time) string {
	if next.IsZero() {
		return ""
	}
	if !next.After(now) {
		return "checking now"
	}
	return "next check in " + coarse(next.Sub(now))
}

// titleWords is an issue's title as it follows the number on a wait row, or
// nothing when the listing gave none.
func titleWords(title string, s styler) string {
	if title == "" {
		return ""
	}
	return s.wrap("\x1b[1m", " "+title)
}

// joinRow puts a row's parts side by side, skipping the empty ones.
func joinRow(parts ...string) string {
	var kept []string
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, "    ")
}

// coarse is dur for a footer that redraws every second: seconds under a
// minute, whole minutes after, so a row doesn't tick at a glance-irrelevant
// rate.
func coarse(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d/time.Second))
	}
	return dur(d.Truncate(time.Minute))
}

// liveTitle is the tab title for the model, so a background tab still says
// whether the shift needs you. Numbers and fixed words only.
func liveTitle(n shiftNow, now time.Time) string {
	const app = "polako"
	switch n.act.kind {
	case liveRun:
		if n.act.fix != "" {
			return fmt.Sprintf("%s · #%d fixing PR #%d", app, n.issue, n.pr)
		}
		phase := "starting"
		for i, st := range stepperStages {
			if st == n.act.phase {
				phase = stepperLabels[i]
			}
		}
		// Whole minutes only: a tab title that ticks every second flickers
		// in some tab bars, and nobody reads a background tab that closely.
		if d := now.Sub(n.act.start); d >= time.Minute {
			phase += " " + coarse(d)
		}
		if n.issue == 0 {
			return app + " · " + phase
		}
		return fmt.Sprintf("%s · #%d %s", app, n.issue, phase)
	case liveMerge:
		return fmt.Sprintf("%s · Your turn: merge PR #%d", app, n.pr)
	case liveAnswer:
		return fmt.Sprintf("%s · Your turn: answer %s", app, issueRefs(n.act.issues))
	case livePause:
		return app + " · Paused"
	}
	if n.issue > 0 {
		return fmt.Sprintf("%s · #%d", app, n.issue)
	}
	return app
}
