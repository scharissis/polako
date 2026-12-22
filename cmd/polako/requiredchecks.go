package main

// The checks a repo requires before a PR merges, and the ones GitHub is still
// waiting on. gh's rollup lists only checks that reported, so a required one
// that never started isn't in it: PR #1067 read as "checks passing" while
// GitHub held the merge for a CodeQL run it had never started.
//
// mergeStateStatus says BLOCKED for that, but for a missing review too, and
// it's worked out for the token asking, which may be allowed past the rule.
// So this reads the rules themselves.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"time"
)

// requiredChecks names the checks a merge into base has to have, from the two
// places a repo can ask for them: rulesets and a classic protection rule.
// Both reads work without admin, unlike .../protection. An answer of 403 or
// 404 (a plan or a GitHub without rules) means none it can know of; anything
// else is an error, so a blip never reads as "nothing is required".
//
// memo saves the two calls when many PRs share a base; nil reads afresh.
func requiredChecks(ctx context.Context, cfg config, base string, memo map[string][]string) ([]string, error) {
	if names, ok := memo[base]; ok {
		return names, nil
	}
	branch := url.PathEscape(base)
	var rules []struct {
		Parameters struct {
			Checks []struct {
				Context string `json:"context"`
			} `json:"required_status_checks"`
		} `json:"parameters"`
	}
	if err := readRules(ctx, cfg, "rules/branches/"+branch+"?per_page=100", &rules); err != nil {
		return nil, err
	}
	var classic struct {
		Protection struct {
			Checks struct {
				Contexts []string `json:"contexts"`
			} `json:"required_status_checks"`
		} `json:"protection"`
	}
	if err := readRules(ctx, cfg, "branches/"+branch, &classic); err != nil {
		return nil, err
	}
	names := classic.Protection.Checks.Contexts
	for _, r := range rules {
		for _, c := range r.Parameters.Checks {
			names = append(names, c.Context)
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	if memo != nil {
		memo[base] = names
	}
	return names, nil
}

func readRules(ctx context.Context, cfg config, path string, into any) error {
	out, err := gh(ctx, cfg, "api", "repos/{owner}/{repo}/"+path)
	if err != nil {
		// GitHub answers a spent rate limit with a 403 too, and that one says
		// nothing about the rules.
		if isNotFoundError(err) || isForbiddenError(err) && !isRateLimitError(err) {
			return nil
		}
		return fmt.Errorf("reading which checks are required: %w", err)
	}
	if err := json.Unmarshal(out, into); err != nil {
		return fmt.Errorf("parsing which checks are required: %w", err)
	}
	return nil
}

// checkNames is every check a rollup lists, whatever became of it. A skipped
// one counts: GitHub lets it satisfy the rule.
func checkNames(nodes []checkNode) []string {
	names := make([]string, len(nodes))
	for i, n := range nodes {
		names[i] = n.Name
		if n.Name == "" {
			names[i] = n.Context
		}
	}
	return names
}

// withRequired holds a rollup's verdict to what base requires: the required
// checks that haven't reported, and checksMissing in place of a checksPassing
// they make false. checksNone stays, since it's already true. No other
// verdict needs the reads: it isn't green either way.
func withRequired(ctx context.Context, cfg config, base, verdict string, reported []string, memo map[string][]string) (string, []string, error) {
	if base == "" || verdict != checksPassing && verdict != checksNone {
		return verdict, nil, nil
	}
	required, err := requiredChecks(ctx, cfg, base, memo)
	if err != nil {
		return verdict, nil, err
	}
	var missing []string
	for _, name := range required {
		if !slices.Contains(reported, name) {
			missing = append(missing, safeTitle(name))
		}
	}
	if len(missing) > 0 && verdict == checksPassing {
		verdict = checksMissing
	}
	return verdict, missing, nil
}

// readMissing fills in an open PR's missing checks. A PR a fix run is due on
// skips it, so a failed read can't hold that run up.
func (p *prView) readMissing(ctx context.Context, cfg config, memo map[string][]string) (err error) {
	if p.state != "OPEN" || p.remediable() {
		return nil
	}
	p.checks, p.missing, err = withRequired(ctx, cfg, p.base, p.checks, p.reported, memo)
	return err
}

// markMissing is status's read of the same thing, retried on its own so a
// blip never costs a PR its row: rules that still won't read leave the checks
// alone unread. The error is only ever a cancelled context.
func markMissing(ctx context.Context, cfg config, prNumber int, checks *string, read func() error) error {
	_, err := retryRead(ctx, cfg, fmt.Sprintf("reading PR #%d's required checks", prNumber),
		func() (struct{}, error) { return struct{}{}, read() })
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		*checks = unknownCell
	}
	return nil
}

// missingGrace is how long a required check gets to turn up, once nothing
// else on the PR has moved, before a person is asked to look. Checks
// normally register within seconds of a push, so this only has to outlast a
// slow queue.
const missingGrace = 10 * time.Minute

// checksMovedAt is the last sign of life on a PR's checks: its newest commit,
// or a check starting or finishing after it.
func checksMovedAt(branchAt time.Time, nodes []checkNode) time.Time {
	for _, n := range nodes {
		for _, s := range []string{n.StartedAt, n.CompletedAt} {
			if at, err := time.Parse(time.RFC3339, s); err == nil && at.After(branchAt) {
				branchAt = at
			}
		}
	}
	return branchAt
}

// checksListed is how many checks a line names before it counts.
const checksListed = 3

// fewNames lists check names, counting the ones past checksListed.
func fewNames(names []string) string {
	if len(names) > checksListed {
		names = append(slices.Clone(names[:checksListed]), fmt.Sprintf("%d more", len(names)-checksListed))
	}
	return andList(names)
}

// missingWords says which required checks GitHub is waiting on.
func missingWords(missing []string) string {
	if len(missing) == 1 {
		return "required check " + missing[0] + " hasn't reported"
	}
	return "required checks " + fewNames(missing) + " haven't reported"
}

// missingAsk is status's needs-you line for a PR held by missing checks. More
// than one is counted, since the PR table names them.
func missingAsk(prNumber int, missing []string) string {
	if len(missing) == 1 {
		return fmt.Sprintf("get %s to run on PR #%d: it's required and hasn't reported; a new commit may start it",
			cleanTitle(missing[0]), prNumber)
	}
	return fmt.Sprintf("get PR #%d's %d missing required checks to run; a new commit may start them",
		prNumber, len(missing))
}

// dropped reports missing checks that look dropped rather than slow: nothing
// on the PR has moved for missingGrace, so waiting longer won't bring them.
func (p prView) dropped(now time.Time) bool {
	return len(p.missing) > 0 && now.Sub(p.checksMovedAt) >= missingGrace
}

// missingWait is the wait's half of that: nothing polako waits for will start
// a dropped check, so it says so, once per head.
type missingWait struct {
	saidOf string
	said   bool
}

func (m *missingWait) see(cfg config, prNumber int, branch string, pr prView, now time.Time) {
	if !pr.dropped(now) || m.said && m.saidOf == pr.head {
		return
	}
	m.said, m.saidOf = true, pr.head
	cfg.narrate(sevWarning, "GitHub won't merge PR #%d yet: %s, and no check is running. "+
		"Try pushing a commit to %s; if that doesn't start it, look at how the check is set up", prNumber, missingWords(pr.missing), branch)
}
