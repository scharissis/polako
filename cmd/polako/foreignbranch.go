package main

import (
	"context"
	"strings"
)

// foreignBranch reports whether the local branch came from somebody else's PR.
// `gh pr checkout` on a fork's PR makes a local branch of the PR's own name,
// so reviewing one from issue-12 leaves an issue-12 here. The skill takes any
// local issue-N for a killed run's work and builds on it, which would put the
// fork's commits in polako's own PR. gh leaves its mark in the branch's
// config: it tracks refs/pull/N/head, or the fork itself as its remote. A
// branch polako made tracks origin, or nothing. An unreadable config reads as
// ours, since a branch with no config at all is the usual case.
func foreignBranch(ctx context.Context, cfg config, branch string) bool {
	if merge, err := git(ctx, cfg, "config", "--get", "branch."+branch+".merge"); err == nil &&
		strings.HasPrefix(string(merge), "refs/pull/") {
		return true
	}
	out, err := git(ctx, cfg, "config", "--get", "branch."+branch+".remote")
	if err != nil {
		return false
	}
	switch strings.TrimSpace(string(out)) {
	case "", "origin", ".": // "." is a branch tracking a local one
		return false
	}
	return true
}

// foreignBranchPark is the park for a branch foreignBranch names. The remote
// stays out of it: a remote URL can carry a token, and the thread is public.
func foreignBranchPark(branch string) error {
	return park(parkBranch, "the local branch %s on the machine running polako came from someone else's PR "+
		"(`gh pr checkout` does that), and a run would build on its commits — rename it there "+
		"(`git branch -m %s review-%s`), then remove %s", branch, branch, branch, needsHumanLabel)
}
