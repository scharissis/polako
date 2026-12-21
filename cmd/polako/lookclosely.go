package main

// The look-closely block (issue #1031): one line in a PR body naming why this
// PR deserves more than a skim at merge. The merge is the one human gate on a
// run's work and it is usually a skim, while some PRs are much likelier than
// others to need a fix later. Facts only, each one checkable: no score, no
// model judgement.
//
// Written in writeRanOn's edit, so it costs no extra write. The facts come
// from git, the PR's file list and the run's own PLAN.md; the one thing read
// off the body is an `Introduced in #N`, and #N is checked against git before
// it counts. Nothing here reaches a record or the shift log, and nothing a
// supervisor decides reads it.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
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
type lookFacts struct {
	hot []quality.FileRate
	// repoPRs and repoFixes are the window's PRs and fix PRs, repo-wide.
	repoPRs, repoFixes int
	skills             []string
	specDismissed      bool
	// kind is a PR's conventional prefix per git, nil when history wouldn't
	// read: an `Introduced in #N` then counts for nothing.
	kind func(int) string
}

// key is the facts in a form writeRanOn can compare, so a remediation that
// changed none of them costs no read.
func (f lookFacts) key() string {
	return fmt.Sprint(f.hot, f.repoPRs, f.repoFixes, f.skills, f.specDismissed, f.kind != nil)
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
		f.repoPRs, f.repoFixes, f.kind = rates.PRs, rates.Fixes, rates.Kind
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
// opened it or a remediation that pushed to it. Best-effort: a read that fails
// drops the reasons it would have given, and a file list that won't read
// leaves the last facts standing rather than claiming there are none.
func noteLookClosely(ctx context.Context, cfg config, issue, prNumber int, st *issueState) {
	if issue <= 0 || prNumber == 0 || cfg.dryRun || st == nil {
		return
	}
	files, err := prFilePaths(ctx, cfg, prNumber)
	if err != nil {
		return
	}
	rates, ok := readLookRates(cfg.dir)
	f := lookFactsFor(files, rates, ok)
	f.specDismissed = specDismissedIn(issuePlan(ctx, cfg, issue))
	st.look = &f
}

// issuePlan is the issue worktree's PLAN.md, "" when there's none to read.
func issuePlan(ctx context.Context, cfg config, issue int) string {
	list, err := git(ctx, cfg, "worktree", "list", "--porcelain")
	if err != nil {
		return ""
	}
	dir := worktreeFor(string(list), issueBranch(cfg.branchPrefix, issue))
	if dir == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(dir, planFile))
	if err != nil {
		return ""
	}
	return string(b)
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

// introducedIn matches the skill's red-first line in a PR body.
var introducedIn = regexp.MustCompile(`Introduced in #(\d+)`)

// repairedFixes is the PRs body says this one repairs that git calls fixes.
func (f lookFacts) repairedFixes(body string) []int {
	if f.kind == nil {
		return nil
	}
	var out []int
	for _, m := range introducedIn.FindAllStringSubmatch(body, -1) {
		n, err := strconv.Atoi(m[1])
		if err == nil && f.kind(n) == "fix" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// reasons is each fact in words, quote wrapping a path. body is "" where
// none is read, as in status.
func (f lookFacts) reasons(body string, quote func(string) string) []string {
	var out []string
	for _, h := range f.hot {
		out = append(out, fmt.Sprintf("%s is a fix hotspot: %d of %d PRs in 90 days were fixes, against %d%% repo-wide",
			quote(h.File), h.Fixes, h.PRs, (100*f.repoFixes+f.repoPRs/2)/f.repoPRs))
	}
	if len(f.skills) > 0 {
		quoted := make([]string, len(f.skills))
		for i, s := range f.skills {
			quoted[i] = quote(s)
		}
		out = append(out, "changes "+strings.Join(quoted, ", "))
	}
	for _, n := range f.repairedFixes(body) {
		out = append(out, fmt.Sprintf("repairs #%d, itself a fix", n))
	}
	if f.specDismissed {
		out = append(out, "the spec check dismissed a finding")
	}
	return out
}

func backticks(s string) string { return "`" + s + "`" }

// statusReasons is reasons cut to what fits a needs-you line. No body, so no
// repaired fix, and no PLAN.md, so no spec check: status reads neither.
func (f lookFacts) statusReasons() []string {
	var out []string
	for _, h := range f.hot {
		out = append(out, fmt.Sprintf("%s is a fix hotspot (%d of %d PRs were fixes)", h.File, h.Fixes, h.PRs))
	}
	if len(f.skills) > 0 {
		out = append(out, "changes "+strings.Join(f.skills, ", "))
	}
	return out
}

// markLookClosely gives each PR status would ask you to merge its
// look-closely reasons.
// Best-effort like the rest of status's side reads: a PR whose files won't
// read gets none, and history that won't read drops the hotspots only. The
// one error is a cancelled context.
func markLookClosely(ctx context.Context, cfg config, prs []statusPR) error {
	var rates quality.Rates
	read, ratesOK := false, false
	for i := range prs {
		// Only a PR needsYouParts would ask you to merge shows reasons, so
		// only those cost a read.
		if v := prs[i].view; !prs[i].detailed || v.remediable() || v.checks == checksPending || v.checks == checksHuman {
			continue
		}
		files, err := prFilePaths(ctx, cfg, prs[i].number)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			continue
		}
		if !read {
			rates, ratesOK = readLookRates(cfg.dir)
			read = true
		}
		prs[i].look = lookFactsFor(files, rates, ratesOK).statusReasons()
	}
	return nil
}

// spliceLook returns body with its look-closely block rebuilt from f: one
// line when any reason holds, and no block at all when none does. A new
// block goes first, where a skim starts; one already there is rebuilt where
// it stands. Everything outside the markers is left byte for byte, bar the
// blank line between a removed block and its neighbours.
func spliceLook(body string, f lookFacts) string {
	// The block's own text never says "Introduced in", so reading the whole
	// body, block included, finds only the run's line.
	reasons := f.reasons(body, backticks)
	begin, end := blockMarkers(body, lookBegin, lookEnd)
	if len(reasons) == 0 {
		if begin < 0 {
			return body
		}
		before := strings.TrimRight(body[:begin], " \t\r\n")
		after := strings.TrimLeft(body[end+len(lookEnd):], " \t\r\n")
		switch {
		case before == "":
			return after
		case after == "":
			return before + "\n"
		}
		return before + "\n\n" + after
	}
	block := lookBegin + "\n**Look closely:** " + strings.Join(reasons, "; ") + ".\n" + lookEnd
	if begin < 0 {
		return block + "\n\n" + body
	}
	return body[:begin] + block + body[end+len(lookEnd):]
}
