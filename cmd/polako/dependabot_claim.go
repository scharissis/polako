package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// othersAssigned is everyone but this account among a PR's assignees, with
// claims on; nobody with them off.
func othersAssigned(cfg config, assignees []string) []string {
	if !cfg.claims || cfg.claimsViewer == "" {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(assignees), func(login string) bool {
		return strings.EqualFold(login, cfg.claimsViewer)
	})
}

// claimDependabot is claim.go's rule on a PR: with claims on, a PR someone
// else is assigned to is theirs, and a free one is assigned to this account
// before its run, the first assignment winning. polako adds and removes only
// itself. mine false is a PR to leave alone this shift; the error is only
// ever Ctrl+C.
func claimDependabot(ctx context.Context, cfg config, n int, v dependabotView) (mine bool, err error) {
	if !cfg.claims || cfg.claimsViewer == "" {
		return true, nil
	}
	isMe := func(login string) bool { return strings.EqualFold(login, cfg.claimsViewer) }
	others := func(as []string) []string { return othersAssigned(cfg, as) }
	if o := others(v.assignees); len(o) > 0 {
		cfg.logf("Dependabot PR #%d: assigned to %s — leaving its fix to them", n, strings.Join(o, ", "))
		return false, nil
	}
	if slices.ContainsFunc(v.assignees, isMe) {
		return true, nil
	}
	if _, err := gh(ctx, cfg, "pr", "edit", strconv.Itoa(n), "--add-assignee", "@me"); err != nil {
		return false, dependabotSkip(ctx, cfg, n, fmt.Errorf("assigning it before its fix run: %w", err))
	}
	if err := sleep(ctx, cfg.claimSettle); err != nil {
		return false, err
	}
	after, err := readDependabotView(ctx, cfg, n)
	if err != nil {
		return false, dependabotSkip(ctx, cfg, n, fmt.Errorf("reading its assignees back: %w", err))
	}
	if len(others(after.assignees)) == 0 {
		cfg.logf("Dependabot PR #%d: claimed as %s", n, cfg.claimsViewer)
		return true, nil
	}
	if holder, err := claimHolder(ctx, cfg, n, after.assignees); err == nil && isMe(holder) {
		cfg.logf("Dependabot PR #%d: claimed as %s", n, cfg.claimsViewer)
		return true, nil
	}
	if _, err := gh(ctx, cfg, "pr", "edit", strconv.Itoa(n), "--remove-assignee", "@me"); err != nil && ctx.Err() == nil {
		cfg.detailf("Dependabot PR #%d: couldn't unassign %s (%v)", n, cfg.claimsViewer, err)
	}
	cfg.logf("Dependabot PR #%d: %s was assigned first — leaving its fix to them", n, strings.Join(others(after.assignees), ", "))
	return false, ctx.Err()
}
