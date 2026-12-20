package main

// The per-issue details `status` hangs on its queue rows, all from the one
// listing it already paid for (issueDetail): how long a parked or proposed
// issue has sat, and what a ready or held-back issue's own model:/effort:
// labels will make its run cost. Labels and a timestamp only — no issue text.

import (
	"slices"
	"strings"
	"time"
)

// idleSpans is how long each parked and proposed issue has gone untouched,
// by GitHub's updatedAt. Those two rows only: a parked or proposed issue waits
// on a person, so its age is the thing worth seeing, while a ready issue's age
// says nothing about what a drain does next. An issue whose updatedAt did not
// read is left out rather than shown as fresh.
func idleSpans(q issueQueues, now time.Time) map[int]time.Duration {
	idle := map[int]time.Duration{}
	for _, n := range slices.Concat(q.parked, q.proposed) {
		at := q.detail[n].updated
		if at.IsZero() {
			continue
		}
		// A clock disagreement is not an update from the future — fresh, as
		// quietFor reads the same case.
		idle[n] = max(now.Sub(at), 0)
	}
	return idle
}

// policyNote is one issue's own model:/effort: labels as `status` shows them
// — "opus, high" — or "" when neither family resolved. A malformed or doubled
// label resolves to nothing (parseLabelPolicy), so it shows nothing here
// either, the same fallthrough a pickup takes.
func (q issueQueues) policyNote(n int) string {
	lc := q.detail[n].policy
	var parts []string
	switch {
	case lc.modelSet && lc.model == "":
		parts = append(parts, "default model")
	case lc.modelSet:
		parts = append(parts, lc.model)
	}
	if lc.effortSet {
		parts = append(parts, lc.effort)
	}
	return strings.Join(parts, ", ")
}

// heldBackNote is one held-back issue's brackets: "behind #23; max", the
// wording heldBackRefs (work.go) uses plus the issue's labels. A semicolon,
// not a comma, before the labels: the blocker list is itself
// comma-separated, and `behind #3, #4, high` reads as three.
func heldBackNote(q issueQueues, h heldBackInfo) string {
	note := "behind " + issueRefs(h.blockers)
	if policy := q.policyNote(h.number); policy != "" {
		note += "; " + policy
	}
	return note
}

// statusDocDetail is one issue's entry in `status -json`'s queue.details: the
// same facts the text rows annotate, for the same issues. IdleSeconds is a
// pointer for the reason statusDocBlocked's QuietSeconds is, and named apart
// from it because it measures something else: updatedAt, which any edit
// resets, not the newest comment. Model is "default" for model:default.
type statusDocDetail struct {
	Issue       int    `json:"issue"`
	IdleSeconds *int64 `json:"idle_seconds,omitempty"`
	Model       string `json:"model,omitempty"`
	Effort      string `json:"effort,omitempty"`
}

// statusDocDetails lists, ascending, every issue a text row annotates —
// parked and proposed with their idle span, ready and held back with their
// labels — and leaves out any with nothing to say.
func statusDocDetails(snap statusSnapshot) []statusDocDetail {
	q := snap.queues
	var out []statusDocDetail
	for n, d := range snap.idle {
		secs := int64(d.Seconds())
		out = append(out, statusDocDetail{Issue: n, IdleSeconds: &secs})
	}
	workable := slices.Clone(q.ready)
	for _, h := range q.heldBack {
		workable = append(workable, h.number)
	}
	for _, n := range workable {
		lc := q.detail[n].policy
		d := statusDocDetail{Issue: n, Model: lc.model, Effort: lc.effort}
		if lc.modelSet && lc.model == "" {
			d.Model = "default"
		}
		if d.Model != "" || d.Effort != "" {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b statusDocDetail) int { return a.Issue - b.Issue })
	return nonNilSlice(out)
}
