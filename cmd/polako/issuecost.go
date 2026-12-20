package main

// What one issue has cost, said where a person reads about the issue: a
// line when the shift is done with it, and a running total under each run
// after its first. Both read the issue's tally (issueTally), so they agree
// with the exit summary and -post-summary, and both cover this shift only:
// the drain never reads run records back, so a restart starts the count
// over, and `stats -by issue` is the place that adds shifts together.

import (
	"fmt"
	"strings"
	"time"
)

// tallyWords is "2 runs · $3.40 · 5.1M tokens · 11m of run time", or nothing
// when no run was made. Dollars are left off while they are zero, so a run
// that never priced itself doesn't read as free; the caveat says so instead.
func tallyWords(t issueTally) string {
	if t.runs == 0 {
		return ""
	}
	parts := []string{plural(t.runs, "run")}
	if t.costUSD > 0 {
		parts = append(parts, usd(t.costUSD))
	}
	if total := t.tokens.total(); total > 0 {
		parts = append(parts, count(total)+" tokens")
	}
	parts = append(parts, dur(time.Duration(t.wallMS)*time.Millisecond)+" of run time")
	words := strings.Join(parts, " · ")
	if t.approximated > 0 {
		words += fmt.Sprintf(" (%d reported no cost, so that is an undercount)", t.approximated)
	}
	return words
}

// issueCostLine closes an issue's part of the history: what its runs cost
// and how long since the shift picked it up. The two times answer different
// questions — run time is the machine's, the time since pickup is what a
// person waited, review and replies included. done is false for an issue
// put down to wait on an answer, which is not finished costing yet.
func issueCostLine(cfg config, issue int, st *issueState, done bool) {
	cfg.logf("%s", issueCostWords(issue, st, done, time.Now()))
}

func issueCostWords(issue int, st *issueState, done bool, now time.Time) string {
	head := fmt.Sprintf("Issue #%d cost: ", issue)
	if !done {
		head = fmt.Sprintf("Issue #%d so far: ", issue)
	}
	words := tallyWords(st.tally)
	if words == "" {
		words = "no runs this shift"
	}
	if !st.pickedUp.IsZero() {
		words += " · " + dur(now.Sub(st.pickedUp).Round(time.Second)) + " since pickup"
	}
	return head + words
}

// noteIssueRunning is the running total after a run that isn't the issue's
// first, when the issue's cost is no longer the run's alone. The live footer
// already shows it, so under the footer it goes to the shift log only.
func noteIssueRunning(cfg config, issue int, t issueTally) {
	if issue == 0 || t.runs < 2 {
		return
	}
	cfg.sink().liveStep("Issue #%d so far: %s", issue, tallyWords(t))
}
