package main

import (
	"context"
	"fmt"
	"strings"
)

// wantsUpdate reports a PR whose only hold-up is a repo rule that branches be
// up to date with the base: GitHub's "Update branch" button, no run needed.
//
// Only with no review pending — none required, or approved. GitHub doesn't
// promise BLOCKED wins over BEHIND while a required review is missing, and
// updating then reruns CI after every merge for a PR nobody can merge yet.
// A request for changes waits too: the run that answers it pushes anyway.
func (p prView) wantsUpdate() bool {
	return p.mergeState == "BEHIND" && (p.reviewDecision == "" || p.reviewDecision == reviewApproved)
}

// updateBranch asks GitHub to merge the base into the PR's branch, pinned to
// the head this poll saw so a push in between turns it down rather than
// being merged over. Best-effort: a failure is logged and the wait goes on.
// It never merges the PR and never writes to the base branch. The pin also
// makes a retry safe: a second call after one that landed is turned down.
func updateBranch(ctx context.Context, cfg config, prNumber int, head string) error {
	cfg.logf("PR #%d is behind its base — asking GitHub to update the branch", prNumber)
	_, err := gh(ctx, cfg, "api", "-X", "PUT",
		fmt.Sprintf("repos/{owner}/{repo}/pulls/%d/update-branch", prNumber),
		"-f", "expected_head_sha="+head)
	if err != nil {
		cfg.narrate(sevWarning, "updating PR #%d's branch failed (%v) — still waiting; "+
			"click \"Update branch\" on the PR if it stays behind", prNumber, err)
	}
	return err
}

// updateRefused reports an update GitHub answered and turned down — a moved
// head, no permission — matched on gh's "(HTTP 4xx)" wording, as
// isNotFoundError is. Anything else (a 5xx, a timeout) is worth another try.
func updateRefused(err error) bool {
	return err != nil && strings.Contains(err.Error(), "(HTTP 4")
}
