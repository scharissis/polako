package main

// The top of the exit summary: the Shift over heading and the rows under it
// that say how the shift went. summary.go has the issue lines and the rest.

import (
	"fmt"
	"strings"
	"time"
)

// shiftHead is the Shift over line: issues resolved and parked, the spend and
// the wall clock, each part left out when there is none of it.
//
// Dollars appear only when there are some: a drain that spent nothing — one
// that only waited on a PR an earlier process opened — would otherwise report
// "$0.00 spent", which reads as a free backlog rather than as an absent
// number.
func shiftHead(results []issueResult, elapsed time.Duration) string {
	total, approximated, resolved, parked := 0.0, 0, 0, 0
	for _, r := range results {
		total += r.cost
		approximated += r.approximated
		if r.merged() || r.closedNoChange {
			resolved++
		}
		if r.parked {
			parked++
		}
	}
	var parts []string
	if resolved > 0 {
		parts = append(parts, plural(resolved, "issue")+" resolved")
	}
	switch {
	case parked > 0 && resolved > 0:
		parts = append(parts, fmt.Sprintf("%d parked", parked))
	case parked > 0:
		parts = append(parts, plural(parked, "issue")+" parked")
	}
	// A run that crashed, stalled or was interrupted never emitted a result
	// event, and pricing belongs to the CLI rather than to this binary — so it
	// contributed nothing to the total. Unqualified, the total would read as
	// the whole bill, and the caps that read the same number would look broken
	// rather than conservative.
	switch {
	case total > 0 && approximated > 0:
		parts = append(parts, fmt.Sprintf("%s spent (%s reported none, so that is an undercount)",
			usd(total), plural(approximated, "run")))
	case total > 0:
		parts = append(parts, usd(total)+" spent")
	case approximated > 0:
		parts = append(parts, fmt.Sprintf("cost unknown (%s reported none)", plural(approximated, "run")))
	}
	return "Shift over: " + strings.Join(append(parts, dur(elapsed)+" of wall clock"), ", ")
}

// shiftRows is how the shift went, under its heading: how many of its own PRs
// merged with no fix run, where the time went, and any spend no issue line
// below accounts for. A row with nothing to say is left out.
//
// First try counts only PRs this shift opened, because it can't know what an
// earlier shift had to fix. The PR time isn't called waiting on you, because
// it takes in CI.
func shiftRows(results []issueResult) []summaryLine {
	var opened, clean, waits int
	var worked, waited time.Duration
	var longest issueResult
	stray := 0.0
	for _, r := range results {
		if r.merged() && r.openedPR {
			opened++
			if r.fixRuns == 0 {
				clean++
			}
		}
		worked += r.worked
		waited += r.prWait
		if shows(r.prWait) {
			waits++
			if r.prWait > longest.prWait {
				longest = r
			}
		}
		if r.issue == 0 {
			stray += r.cost
		}
	}
	var rows []summaryLine
	add := func(label, text string) {
		rows = append(rows, summaryLine{sevProgress, fmt.Sprintf("  %-10s %s", label, text)})
	}
	if opened > 0 {
		add("First try", fmt.Sprintf("%d of %d merged with no fix run", clean, opened))
	}
	var times []string
	if shows(worked) {
		times = append(times, dur(worked)+" working")
	}
	if shows(waited) {
		t := dur(waited) + " with a PR open"
		if waits > 1 {
			t += fmt.Sprintf(" (longest: #%d, %s)", longest.issue, dur(longest.prWait))
		}
		times = append(times, t)
	}
	if len(times) > 0 {
		add("Time", strings.Join(times, ", "))
	}
	if stray > 0 {
		add("Other runs", usd(stray)+" on Dependabot fixes or issues no longer in the queue")
	}
	return rows
}

// shows reports whether dur renders d as more than "0s".
func shows(d time.Duration) bool { return d.Round(time.Second) > 0 }
