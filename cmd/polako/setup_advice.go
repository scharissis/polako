package main

// The advice rows: never required, never touched by -apply. Issue #418's
// three are the repository owner's own settings, not polako's to touch; the
// stats repo is the operator's to create, since creating it is the opt-in.
// Reported so an operator sees the gap without hunting for it, same spirit
// as the .gitignore/CLAUDE.md rows.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
)

// setupCIWorkflowRow is a plain tree read: any .yml/.yaml under
// .github/workflows counts, whatever it actually runs.
func setupCIWorkflowRow(cfg config) setupRow {
	const name = "CI workflow"
	dir := filepath.Join(cfg.dir, ".github", "workflows")
	entries, err := os.ReadDir(dir)
	// workflows existing as a plain file is ENOTDIR on Unix but collapses
	// into ErrNotExist on Windows, so os.IsNotExist alone can't tell
	// "missing" from "a real read failure" there — stat it first.
	if info, statErr := os.Lstat(dir); err != nil && statErr == nil && !info.IsDir() {
		return setupRow{name: name, status: setupUnknown, detail: fmt.Sprintf("could not read %s (%v)", dir, err)}
	}
	switch {
	case err == nil:
		for _, e := range entries {
			ext := filepath.Ext(e.Name())
			if ext == ".yml" || ext == ".yaml" {
				return setupRow{name: name, status: setupOK}
			}
		}
		return setupRow{name: name, status: setupMissing, detail: "advice only — no .github/workflows/*.yml found"}
	case os.IsNotExist(err):
		return setupRow{name: name, status: setupMissing, detail: "advice only — no .github/workflows/*.yml found"}
	default:
		return setupRow{name: name, status: setupUnknown, detail: fmt.Sprintf("could not read %s (%v)", dir, err)}
	}
}

// branchProtectionState is readBranchProtection's answer. "This token can't
// tell" is a real, common outcome (branch protection is an admin-only read)
// and must not be reported as "off" — nor as a token problem when the real
// answer is that the plan has no branch protection at all.
type branchProtectionState int

const (
	branchProtectionUnknown branchProtectionState = iota
	branchProtectionOff
	branchProtectionOn
	branchProtectionUnavailable
)

// readBranchProtection calls the one REST endpoint that answers this: 200
// means a rule exists, 404 means none does, and 403 means either the plan
// has no branch protection (a private repo on the free plan — the owner's
// own token gets this too) or the token can't tell (it needs admin). Any
// other failure is a real error for retryRead to retry.
func readBranchProtection(ctx context.Context, cfg config, branch string) (branchProtectionState, error) {
	_, err := gh(ctx, cfg, "api", "repos/{owner}/{repo}/branches/"+url.PathEscape(branch)+"/protection")
	switch {
	case err == nil:
		return branchProtectionOn, nil
	case isNotFoundError(err):
		return branchProtectionOff, nil
	case isForbiddenError(err) && isPlanGatedError(err):
		return branchProtectionUnavailable, nil
	case isForbiddenError(err):
		return branchProtectionUnknown, nil
	default:
		return branchProtectionUnknown, err
	}
}

// setupBranchProtectionRow reads the default branch through
// originDefaultBranch (setup.go), the same resolution setupOriginHeadRow
// makes — no extra git subprocess just to name it. Like that row, readSetup
// doesn't call it on a non-checkout (setupCheckoutGap).
func setupBranchProtectionRow(ctx context.Context, cfg config, repoGap string, gitOK bool) setupRow {
	const name = "branch protection"
	if repoGap != "" {
		return setupRow{name: name, status: setupUnknown, detail: repoGap}
	}
	if !gitOK {
		return setupRow{name: name, status: setupUnknown, detail: "git isn't on PATH"}
	}
	branch, notCheckout, err := originDefaultBranch(ctx, cfg)
	if err != nil {
		if notCheckout {
			return setupRow{name: name, status: setupUnknown, detail: fmt.Sprintf("-dir %s is not a git checkout", cfg.dir)}
		}
		return setupRow{name: name, status: setupUnknown, detail: "origin/HEAD does not resolve"}
	}
	state, err := retryRead(ctx, cfg, "branch protection", func() (branchProtectionState, error) {
		return readBranchProtection(ctx, cfg, branch)
	})
	if err != nil {
		return setupRow{name: name, status: setupUnknown,
			detail: fmt.Sprintf("could not read %s's branch protection (%v) — is gh authenticated?", branch, err)}
	}
	switch state {
	case branchProtectionOn:
		return setupRow{name: name, status: setupOK}
	case branchProtectionOff:
		// "Up to date" because polako updates a PR that falls behind (prupdate.go):
		// the rule then costs a CI rerun, not a human click, and stops two PRs
		// that each pass from merging into a main that fails.
		return setupRow{name: name, status: setupMissing, detail: "advice only — " + branch +
			" has no branch protection rule; consider one with \"Require branches to be up to date\""}
	case branchProtectionUnavailable:
		return setupRow{name: name, status: setupMissing,
			detail: "advice only — not available on this plan (a private repo needs GitHub Pro, or make it public)"}
	default:
		return setupRow{name: name, status: setupUnknown, detail: "this token can't check branch protection (needs admin)"}
	}
}

// deleteBranchOnMergeResult is readDeleteBranchOnMerge's answer: known is
// false on a gh too old to report the field at all — a terminal, not-erroring
// outcome, the same shape hasIssuesEnabled's own fallback takes.
type deleteBranchOnMergeResult struct {
	known bool
	value bool
}

func readDeleteBranchOnMerge(ctx context.Context, cfg config) (deleteBranchOnMergeResult, error) {
	out, err := gh(ctx, cfg, "repo", "view", "--json", "deleteBranchOnMerge")
	if unknownJSONField(err) {
		return deleteBranchOnMergeResult{}, nil
	}
	if err != nil {
		return deleteBranchOnMergeResult{}, err
	}
	var v struct {
		DeleteBranchOnMerge bool `json:"deleteBranchOnMerge"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return deleteBranchOnMergeResult{}, fmt.Errorf("parsing repository view: %w", err)
	}
	return deleteBranchOnMergeResult{known: true, value: v.DeleteBranchOnMerge}, nil
}

func setupDeleteBranchOnMergeRow(ctx context.Context, cfg config, repoGap string) setupRow {
	const name = "delete branches on merge"
	if repoGap != "" {
		return setupRow{name: name, status: setupUnknown, detail: repoGap}
	}
	result, err := retryRead(ctx, cfg, "repo view deleteBranchOnMerge", func() (deleteBranchOnMergeResult, error) {
		return readDeleteBranchOnMerge(ctx, cfg)
	})
	if err != nil {
		return setupRow{name: name, status: setupUnknown,
			detail: fmt.Sprintf("could not read the repository's setting (%v) — is gh authenticated?", err)}
	}
	if !result.known {
		return setupRow{name: name, status: setupUnknown, detail: "this gh does not report deleteBranchOnMerge"}
	}
	if result.value {
		return setupRow{name: name, status: setupOK}
	}
	return setupRow{name: name, status: setupMissing,
		detail: "advice only — turn on \"automatically delete head branches\" in the repository's settings"}
}

const statsRepoRowName = "stats repo"

// setupStatsRepoRow says whether the other verbs would find a stats repo to
// share run data through. Every one of them stays silent about a missing one,
// so this row is where an operator learns the feature exists, or that the repo
// they made isn't seen. It takes no repoGap: the stats repo isn't the repo
// being set up.
func setupStatsRepoRow(ctx context.Context, cfg config) setupRow {
	row := setupRow{name: statsRepoRowName, optional: true}
	// The lookup names no local path, and a -dir that doesn't exist would
	// otherwise fail it.
	cfg.dir = ""
	l := lookUpStatsRepo(ctx, cfg, cfg.statsRepoSpec)
	switch {
	case l.why == "":
		row.status, row.detail, row.detailAsIs = setupOK, l.repo.NameWithOwner, true
	case l.why == statsRepoOff:
		row.status, row.detail = setupOK, "off"
	case l.why == statsRepoMissing:
		row.status, row.detail = setupMissing, statsRepoMissingDetail(l.repo.NameWithOwner)
	case l.why == statsRepoIsWorkRepo, l.why == statsRepoNotPrivate:
		row.status, row.warn, row.detail = setupOK, true, "off — "+l.refusal()
	case l.badSpec:
		row.status = setupUnknown
		row.detail = fmt.Sprintf("-stats-repo %q isn't owner/name or off — fix the flag or %s",
			cfg.statsRepoSpec, envVarName("stats-repo"))
	default:
		row.status, row.detail = setupUnknown, "could not look it up ("+l.failure+") — rerun setup, or pass -stats-repo off to skip it"
	}
	return row
}

// statsRepoMissingDetail says gh can't see the repo, not that there isn't one:
// GitHub answers the same for a repo this account has no access to.
func statsRepoMissingDetail(repo string) string {
	return fmt.Sprintf("advice only — gh can't see %s. To share run data between machines, create it with "+
		"`gh repo create %[1]s --private --add-readme`. If it already exists, check the name and that your account has access", repo)
}
