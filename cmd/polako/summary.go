package main

// The exit summary: what a shift did, one issue a line, and what is left for
// the person who reads it. Someone who was away reads this first, so each
// line names the issue by number and title, and the closing block says what
// to do next in the words `status` uses.

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// summaryLine is one line of the exit summary and the severity it is narrated
// at, so a terminal gets the mark and colour and a pipe gets the words alone.
type summaryLine struct {
	sev  severity
	text string
}

// stillWaiting is what the summary owes an operator about the issues this drain
// put down: each one is flagged on GitHub and waiting on them, and an exit that
// does not name them reads as though they were never reached.
func stillWaiting(states map[int]*issueState) []issueResult {
	var out []issueResult
	for issue, st := range states {
		if st.awaiting {
			out = append(out, spend(st, issueResult{issue: issue, awaiting: true}))
		}
	}
	slices.SortFunc(out, func(a, b issueResult) int { return a.issue - b.issue })
	return out
}

// stoppedOn is the issue the shift was working when it stopped, or nothing:
// one with no run and no PR was barely picked up, and one waiting on an answer
// is stillWaiting's. A PR seen merged is a merge, even if the shift stopped
// before it had cleaned up.
func stoppedOn(issue int, states map[int]*issueState) []issueResult {
	st := states[issue]
	if issue == 0 || st == nil || st.awaiting || (st.tally.runs == 0 && st.openPR == 0 && !st.merged) {
		return nil
	}
	return []issueResult{spend(st, issueResult{issue: issue, unfinished: !st.merged, openPR: st.openPR,
		maybePR: st.furthest == stagePR})}
}

// strayRuns is the runs no issue's line stands for — Dependabot fixes, and an
// issue that left the queue after a run — as results with no issue number, so
// the summary's total still comes to sessionSpend.
func strayRuns(unfinished int, states map[int]*issueState) []issueResult {
	var out []issueResult
	for issue, st := range states {
		if !st.awaiting && st.tally.runs > 0 && (issue == 0 || issue != unfinished) {
			out = append(out, spend(st, issueResult{}))
		}
	}
	return out
}

// drainSummary is what the process says on its way out: a Shift over block
// with how the shift went (shiftHead, shiftRows), one line per issue with its
// ending and cost, then a Your turn block with one step per thing only a
// person can move. Returned as lines rather than one blob so each carries the
// log's own timestamp. Your turn appears only when there is something in it.
//
// titles is the cleaned title of each listed issue (cleanTitle); an issue
// missing from it is named by number alone. repo, when known, puts the
// thread's link on a reply step.
//
// closed is the containers this shift closed itself; containers is the most
// recent listing the drain made. An epic earns a line either way, but a
// different one: "closed it" for one polako closed, and the older "close it
// when the design is satisfied" for one still open at the last look — which,
// now that a finished unheld container is closed on sight, means one a human
// held with needs-human or proposed (or, rarely, one whose close failed and
// was already warned about). Scope is decided upstream: a container outside
// `-label` was in neither set to begin with. A container closed just before a
// stop that skips the re-list is in both — named once, from closed.
//
// retired is the retire issues (retire.go) any of those closes triggered —
// keyed by the container that triggered it, so its line prints right after
// that container's own "closed it".
func drainSummary(results []issueResult, titles map[int]string, repo string,
	containers, closed []containerInfo, retired []retiredDoc, elapsed time.Duration) []summaryLine {
	epics, held := epicLines(containers, closed, retired)
	// A shift that touched no issue has nothing to summarize in the usual
	// sense, but a container the queue already shows finished is still worth
	// naming on its own.
	if len(results) == 0 {
		return append(epics, yourTurn(nil, nil, held, repo)...)
	}
	total := 0.0
	for _, r := range results {
		total += r.cost
	}
	// Per issue only once there is a total to break down, so an uncosted drain
	// prints no "($0.00)" on every line.
	price := func(c float64) string {
		if total <= 0 {
			return ""
		}
		return " (" + usd(c) + ")"
	}
	lines := append([]summaryLine{{sevSection, shiftHead(results, elapsed)}}, shiftRows(results)...)
	var replies, parks []int
	for _, r := range results {
		if r.issue == 0 {
			continue // shiftRows priced it
		}
		ref := titled(r.issue, titles[r.issue])
		var l summaryLine
		switch {
		case r.awaiting:
			l = summaryLine{sevTurn, ref + " — waiting on your answer"}
			replies = append(replies, r.issue)
		case r.parked:
			// A permission park's reason paragraph already ran once — narrated
			// when it happened, and posted to the issue thread — so this line
			// shortens to naming the entries rather than repeating it; the
			// grants block below carries the paste-ready form. Every other park
			// keeps its full reason, the only place it appears.
			why := r.reason
			if len(r.parkEntries) > 0 {
				why = "refused " + quotedEntries(r.parkEntries)
			}
			l = summaryLine{sevWarning, ref + " — parked: " + why}
			parks = append(parks, r.issue)
		case r.closedNoChange:
			l = summaryLine{sevAside, ref + " — closed with no change needed"}
		case r.handedOff:
			l = summaryLine{sevAside, ref + " — handed off: reassigned on GitHub, so this shift stepped back"}
		case r.unfinished && r.openPR != 0:
			l = summaryLine{sevTurn, fmt.Sprintf("%s — PR #%d is open", ref, r.openPR)}
		case r.unfinished && r.maybePR:
			l = summaryLine{sevWarning, ref + " — interrupted while opening its PR, so check GitHub for one"}
		case r.unfinished:
			l = summaryLine{sevWarning, ref + " — interrupted before a PR"}
		default:
			l = summaryLine{sevSuccess, ref + " — merged"}
		}
		l.text += price(r.cost)
		lines = append(lines, l)
	}
	lines = append(lines, parkGrantsBlock(results)...)
	lines = append(lines, epics...)
	return append(lines, yourTurn(replies, parks, held, repo)...)
}

// merged is the ending with no flag of its own.
func (r issueResult) merged() bool {
	return r.issue != 0 && !r.parked && !r.awaiting && !r.closedNoChange && !r.handedOff && !r.unfinished
}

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

// yourTurn is the closing block: one step per line, replies first, in the
// words `status` uses for needs you. held is the finished epics polako left
// for a person to close. Nil when nothing is left for a person.
func yourTurn(replies, parks, held []int, repo string) []summaryLine {
	if len(replies) == 0 && len(parks) == 0 && len(held) == 0 {
		return nil
	}
	lines := []summaryLine{{sevSection, "Your turn"}}
	for _, n := range replies {
		step := fmt.Sprintf("Reply on #%d", n)
		if repo != "" {
			step += fmt.Sprintf(": https://github.com/%s/issues/%d", repo, n)
		}
		lines = append(lines, summaryLine{sevTurn, step})
	}
	for _, n := range parks {
		lines = append(lines, summaryLine{sevTurn,
			fmt.Sprintf("Read the park on #%d, then run %s", n, unparkCommand(n))})
	}
	for _, n := range held {
		lines = append(lines, summaryLine{sevTurn, fmt.Sprintf("Close epic #%d if the design is satisfied", n)})
	}
	return lines
}

// epicLines names the epics this shift closed or saw finished, each with any
// retire issue it triggered, and returns the finished ones it left open —
// a person's to close.
func epicLines(containers, closed []containerInfo, retired []retiredDoc) (epics []summaryLine, held []int) {
	add := func(format string, args ...any) {
		epics = append(epics, summaryLine{sevProgress, fmt.Sprintf(format, args...)})
	}
	retiredByContainer := make(map[int]retiredDoc, len(retired))
	for _, r := range retired {
		retiredByContainer[r.container] = r
	}
	closedNums := make(map[int]bool, len(closed))
	for _, c := range closed {
		closedNums[c.number] = true
		add("  Epic    #%d: all %s closed — closed it", c.number, plural(c.total, "sub-issue"))
		if r, ok := retiredByContainer[c.number]; ok {
			add("  Retire  #%d: %s — every issue it proposed is closed", r.issue, r.doc)
		}
	}
	for _, c := range containers {
		if c.finished() && !closedNums[c.number] {
			add("  Epic    #%d: all %s closed — close it when the design is satisfied",
				c.number, plural(c.total, "sub-issue"))
			held = append(held, c.number)
		}
	}
	// The plain route: no epic closed this shift to hang the line under.
	for _, r := range retired {
		if !closedNums[r.container] {
			add("  Retire  #%d: %s — every issue it proposed is closed", r.issue, r.doc)
		}
	}
	return epics, held
}

// parkGrantsBlock is the exit summary's paste-ready line for every permission
// park this shift made: the union of every entry across every parked issue
// (deduped, first-seen order), as both the -add-tools flag and the
// POLAKO_ADD_TOOLS form, then `polako unpark` to clear whichever of them the
// operator approves. Nil when no parked result carried an entry — most
// drains, which print nothing here.
func parkGrantsBlock(results []issueResult) []summaryLine {
	seen := make(map[string]bool)
	var union []string
	for _, r := range results {
		for _, e := range r.parkEntries {
			if !seen[e] {
				seen[e] = true
				union = append(union, e)
			}
		}
	}
	if len(union) == 0 {
		return nil
	}
	value := strings.Join(union, ",")
	return []summaryLine{
		{sevProgress, fmt.Sprintf("  Grants  -add-tools %q", value)},
		{sevProgress, fmt.Sprintf("  Grants  POLAKO_ADD_TOOLS=%s", value)},
		{sevProgress, "  Grants  polako unpark -apply"},
	}
}
