package main

// An unattended PR: one a drain would remediate, broken long enough that a
// running shift would already have done so. needsYouParts leaves a
// remediable PR off "needs you" because a shift will fix it — true only while
// one is running, and status, reporting state not liveness, can't ask. The
// clock is the answer it can give instead: past unattendedAfter with nothing
// pushed, nobody is fixing it, whatever the reason.

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
)

// unattendedAfter is how long a broken PR sits before status calls it
// unattended. -max-issue-time (45m by default, budget.go) caps a remediation
// run too, so within an hour a running shift has pushed a fix or parked the
// issue — either of which takes the PR out of this check. That assumes the
// shift's defaults: status can't see a shift's flags, so one running with
// -max-issue-time 0 or a long one can be flagged mid-fix. Rare, and the
// clause still only tells the operator to look.
const unattendedAfter = time.Hour

// unattendedPR is one broken PR nothing has touched since it broke.
type unattendedPR struct {
	number int
	issue  int
	reason string // one of the broken* identifiers, also -json's reason
	broken time.Duration
	// holder is the teammate whose polako holds the issue, with claims on —
	// "" when it's this account's own or unclaimed. Their shift is the one
	// that would fix it, so the clause names them and how to take it over.
	holder string
	// assignees is every assignee, holder first: the hand-over removes them
	// all, since one assigned before you would otherwise hold the claim.
	assignees []string
}

// What's broken: fixed identifiers, so -json's reason is something a script
// can switch on, worded for the needs-you clause by brokenWords.
const (
	brokenChecks   = "checks"
	brokenConflict = "conflict"
	brokenReview   = "review"
	brokenComment  = "comment"
)

var brokenWords = map[string]string{
	brokenChecks:   "has failed checks",
	brokenConflict: "has a merge conflict",
	brokenReview:   "has changes requested",
	brokenComment:  "has a /polako comment waiting",
}

// failedAt is when the newest failing check in a rollup finished, or zero
// when none of them carries a readable date. Newest, not oldest: "red for
// three hours" should mean nothing has changed for three hours.
func failedAt(nodes []checkNode) time.Time {
	var at time.Time
	for _, n := range nodes {
		if n.neverStarted || n.replaced || n.Status != "" && n.Status != "COMPLETED" {
			continue
		}
		if !slices.Contains(checkFailures, cmp.Or(n.Conclusion, n.State)) {
			continue
		}
		if t, err := time.Parse(time.RFC3339, cmp.Or(n.CompletedAt, n.StartedAt)); err == nil && t.After(at) {
			at = t
		}
	}
	return at
}

// brokenSince is when this PR broke, and how, or a zero time when it isn't
// broken or no date says when. With more than one thing wrong it is the
// earliest: the PR has been broken at least that long. A failing check with
// no finish date counts from the last commit, the same as a conflict.
// GitHub doesn't say when a branch started conflicting, and the last commit
// is the earliest it can have — a conflict usually starts when the default
// branch moves, later — so a conflict's age can overstate. Overstated, it
// can flag a PR a running shift is about to rebase; that clears the moment
// the rebase is pushed, and a better date is a read status doesn't make.
func (p prView) brokenSince() (time.Time, string) {
	var at time.Time
	var why string
	consider := func(t time.Time, reason string) {
		if !t.IsZero() && (at.IsZero() || t.Before(at)) {
			at, why = t, reason
		}
	}
	if p.mergeable == "CONFLICTING" {
		consider(p.branchAt, brokenConflict)
	}
	if p.checks == checksFailing {
		if p.failedAt.IsZero() {
			consider(p.branchAt, brokenChecks)
		} else {
			consider(p.failedAt, brokenChecks)
		}
	}
	if p.reviewOutstanding() {
		consider(p.reviewedAt, brokenReview)
	}
	for _, c := range p.commands {
		consider(c.at, brokenComment)
	}
	return at, why
}

// unattendedPRs picks the PRs out of a snapshot that are broken, have been
// for over unattendedAfter, have had nothing pushed since, and whose issue
// `work` would take: ready, or awaiting an answer. A parked issue's PR is
// already on "needs you" through the park, and `work` never touches a
// proposed, design, container or held-back issue's PR, so telling the
// operator it would fix one is false. A teammate's claimed issue counts too —
// their `work` would fix it — and carries its holder; one worked by hand
// doesn't, since no polako would. Nor does a fork's PR, which no shift takes
// for its own (prForBranch).
func unattendedPRs(prs []statusPR, q issueQueues, now time.Time) []unattendedPR {
	var out []unattendedPR
	for _, p := range prs {
		if p.crossRepo {
			continue
		}
		var holder string
		var assignees []string
		if i := slices.IndexFunc(q.taken, func(t takenInfo) bool { return t.number == p.issue }); i >= 0 {
			if q.taken[i].byHand || q.taken[i].holder == "" {
				continue
			}
			holder, assignees = q.taken[i].holder, q.taken[i].assignees
		} else if !slices.Contains(q.ready, p.issue) && !slices.Contains(q.blocked, p.issue) {
			continue
		}
		if !p.detailed || !p.view.remediable() {
			continue
		}
		at, why := p.view.brokenSince()
		if at.IsZero() || p.view.branchAt.After(at) {
			continue
		}
		if d := now.Sub(at); d > unattendedAfter {
			out = append(out, unattendedPR{number: p.number, issue: p.issue, reason: why, broken: d,
				holder: holder, assignees: assignees})
		}
	}
	return out
}

// unattendedClause is one unattended PR's needs-you clause. A shift works
// one issue at a time and waits on its PR until it merges, so `work` only
// reaches this PR straight away when its issue is next; otherwise it says
// which issue comes first, rather than promise a fix a new shift won't make.
func unattendedClause(u unattendedPR, next int) needsYouAsk {
	if u.holder != "" {
		remove := u.holder
		if len(u.assignees) > 0 {
			remove = strings.Join(u.assignees, ",")
		}
		return needsYouAsk{
			say: fmt.Sprintf("PR #%d (%s's #%d) %s for %s, nothing pushed — hand it to your shift",
				u.number, u.holder, u.issue, brokenWords[u.reason], dur(u.broken.Truncate(time.Minute))),
			cmds: []string{fmt.Sprintf("gh issue edit %d --remove-assignee %s --add-assignee @me", u.issue, remove)},
		}
	}
	fix := "a shift would fix it"
	if next != 0 && next != u.issue {
		fix = fmt.Sprintf("a shift gets to it after #%d", next)
	}
	return needsYouAsk{
		say: fmt.Sprintf("PR #%d %s for %s, nothing pushed — %s",
			u.number, brokenWords[u.reason], dur(u.broken.Truncate(time.Minute)), fix),
		cmds: []string{"polako work"},
	}
}
