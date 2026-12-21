package main

// The look-closely block (issue #1031): one line in a PR body naming why this
// PR deserves more than a skim at merge. The merge is the one human gate on a
// run's work and it is usually a skim, while some PRs are much likelier than
// others to need a fix later. Facts only, each one checkable: no score, no
// model judgement.
//
// Written in writeRanOn's edit, so it costs no extra write. The facts come
// from git, the PR's file list and the run's own PLAN.md. Read off the body
// are an `Introduced in #N`, with #N checked against git before it counts,
// and the block's own line, to keep a reason whose source won't read this
// time. Nothing here reaches a record or the shift log, and nothing a
// supervisor decides reads it.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/scharissis/polako/internal/quality"
)

const (
	lookBegin = "<!-- polako:look-closely -->"
	lookEnd   = "<!-- /polako:look-closely -->"
	// lookWindow is how far back a file's fix rate is read: recent enough to
	// be about the code as it is, long enough to hold more than a handful of
	// PRs.
	lookWindow = 90 * 24 * time.Hour
)

// lookFacts is what the binary found about one PR, before its body is read.
// A source that wouldn't read — history, or PLAN.md once the worktree has
// gone — isn't proof its reasons stopped holding, so its known flag is false
// and spliceLook keeps what the block already says for it.
type lookFacts struct {
	hot []quality.FileRate
	// repoPRs and repoFixes are the window's PRs and fix PRs, repo-wide.
	repoPRs, repoFixes int
	skills             []string
	specDismissed      bool
	// rates is the history the hotspots and the repaired fix came from, kept
	// so a later read that fails can reuse it.
	rates                 quality.Rates
	ratesKnown, planKnown bool
}

// key is the facts in a form writeRanOn can compare, so a remediation that
// changed none of them costs no read.
func (f lookFacts) key() string {
	return fmt.Sprint(f.hot, f.repoPRs, f.repoFixes, f.skills, f.specDismissed, f.ratesKnown, f.planKnown)
}

// prFilePaths is the paths a PR changes, as GitHub lists them.
func prFilePaths(ctx context.Context, cfg config, pr int) ([]string, error) {
	out, err := gh(ctx, cfg, "pr", "view", strconv.Itoa(pr), "--json", "files")
	if err != nil {
		return nil, err
	}
	var view struct {
		Files []struct {
			Path string `json:"path"`
		} `json:"files"`
	}
	if err := json.Unmarshal(out, &view); err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(view.Files))
	for _, f := range view.Files {
		paths = append(paths, f.Path)
	}
	return paths, nil
}

// readLookRates reads the repo's fix rates at the checkout's HEAD, the
// default branch a drain keeps mirroring origin. ok is false when git
// couldn't: a shallow clone, no history.
func readLookRates(dir string) (quality.Rates, bool) {
	r, err := quality.ReadRates(dir, "HEAD", lookWindow)
	return r, err == nil
}

// lookFactsFor is the facts that come from git and the file list.
func lookFactsFor(files []string, rates quality.Rates, ratesOK bool) lookFacts {
	var f lookFacts
	if ratesOK {
		f.repoPRs, f.repoFixes, f.rates, f.ratesKnown = rates.PRs, rates.Fixes, rates, true
	}
	for _, p := range files {
		// A path is merged-PR content; one with a backtick or a line break
		// could forge structure in the body.
		if !historyPathIsPlain(p) {
			continue
		}
		if path.Base(p) == "SKILL.md" {
			f.skills = append(f.skills, p)
		}
		if ratesOK {
			if fr, hot := rates.Hot(p); hot {
				f.hot = append(f.hot, fr)
			}
		}
	}
	return f
}

// noteLookClosely works the facts out for the PR's block, after the run that
// opened it or a remediation that pushed to it. Best-effort: a file list that
// won't read leaves the last facts standing, and a source that won't read
// falls back to what this shift last read from it, then to the block.
func noteLookClosely(ctx context.Context, cfg config, issue, prNumber int, st *issueState) {
	if issue <= 0 || prNumber == 0 || cfg.dryRun || st == nil {
		return
	}
	files, err := prFilePaths(ctx, cfg, prNumber)
	if err != nil {
		return
	}
	prev := st.look
	rates, ok := readLookRates(cfg.dir)
	if !ok && prev != nil && prev.ratesKnown {
		rates, ok = prev.rates, true
	}
	f := lookFactsFor(files, rates, ok)
	if plan, ok := issuePlan(ctx, cfg, issue); ok {
		f.specDismissed, f.planKnown = specDismissedIn(plan), true
	} else if prev != nil && prev.planKnown {
		f.specDismissed, f.planKnown = prev.specDismissed, true
	}
	st.look = &f
}

// issuePlan is the issue worktree's PLAN.md; ok is false when there's none
// to read.
func issuePlan(ctx context.Context, cfg config, issue int) (string, bool) {
	list, err := git(ctx, cfg, "worktree", "list", "--porcelain")
	if err != nil {
		return "", false
	}
	dir := worktreeFor(string(list), issueBranch(cfg.branchPrefix, issue))
	if dir == "" {
		return "", false
	}
	b, err := os.ReadFile(filepath.Join(dir, planFile))
	if err != nil {
		return "", false
	}
	return string(b), true
}

// specDismissedIn says the review gate's spec check reported something the
// run chose not to act on: in PLAN.md's `## Review`, a line under `Spec
// check:` marked "not fixed". The skill's own triage words, so only a run
// that dismissed a finding writes one.
func specDismissedIn(plan string) bool {
	inReview, inSpec := false, false
	for _, line := range strings.Split(plan, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "#") {
			inReview = strings.TrimSpace(strings.TrimLeft(t, "#")) == "Review"
			inSpec = false
			continue
		}
		if !inReview {
			continue
		}
		bare := strings.Trim(strings.TrimLeft(t, "-* "), "*")
		switch {
		case strings.HasPrefix(bare, "Spec check:"):
			inSpec = !strings.Contains(bare, "unavailable")
		case strings.HasPrefix(bare, "Edge probe:"), strings.HasPrefix(bare, "Reviewed through:"):
			inSpec = false
		case inSpec && strings.Contains(strings.ToLower(t), "not fixed"):
			return true
		}
	}
	return false
}
