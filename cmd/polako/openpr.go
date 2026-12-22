package main

// Which issues already have an open PR, so the next pick can put them first.
// One issue in flight at a time (CLAUDE.md) has to hold across a restart too:
// a shift stopped while a PR waits on its merge leaves that issue in flight,
// and an issue made ready since can have a lower number.

import (
	"context"
	"slices"
	"strings"
)

// listBranchPRs is the open PRs on the branches of issues still open, in issue
// order, among the newest 1,000 open. The shift, -dry-run and `status` all read
// it here, so the issue `status` calls next is the one a shift would take.
func listBranchPRs(ctx context.Context, cfg config, q issueQueues) ([]statusPR, error) {
	raw, err := retryRead(ctx, cfg, "listing open PRs", func() ([]byte, error) {
		return gh(ctx, cfg, "pr", "list", "--state", "open", "--limit", "1000",
			"--json", "number,headRefName,url,author,isCrossRepository")
	})
	if err != nil {
		return nil, err
	}
	return branchPRs(raw, cfg.branchPrefix, q)
}

// openPRIssues is the issues in q a shift would wait on because their PR is
// open. A backlog with nothing to work costs no read.
func openPRIssues(ctx context.Context, cfg config, q issueQueues) ([]int, error) {
	if len(q.ready)+len(q.blocked) == 0 {
		return nil, nil
	}
	prs, err := listBranchPRs(ctx, cfg, q)
	if err != nil {
		return nil, err
	}
	return waitingOnPR(cfg, q, prs), nil
}

// waitingOnPR is the ready and awaiting-answer issues among prs. An answer
// owed doesn't matter once the PR is open: processIssue waits on the PR.
//
// Four are left where they are. A fork's PR: anyone can open one on a public
// repo under any branch name, and it would hold the queue for as long as they
// liked. With claims on, a teammate's PR on an issue nobody holds: one in
// flight is per person, and their shift may still be on it. A held-back
// issue's: whoever named its blocker said what goes first, and waiting here
// for a merge that waits on that blocker would never end. A design request's:
// it changes one document, so it can't conflict with the next issue, and its
// review can take days.
func waitingOnPR(cfg config, q issueQueues, prs []statusPR) []int {
	var out []int
	for _, p := range prs {
		if p.crossRepo || !slices.Contains(q.ready, p.issue) && !slices.Contains(q.blocked, p.issue) {
			continue
		}
		if cfg.claims && !strings.EqualFold(p.author, cfg.claimsViewer) && !slices.Contains(q.mine, p.issue) {
			continue
		}
		out = append(out, p.issue)
	}
	return out
}
