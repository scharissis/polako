package main

// The report's last line (issue #734): the one command to run next. Setup is
// the first thing a new user runs, so its last line is where they look —
// and a `polako work` line is the wrong answer on a repo that isn't ready
// yet, or on one with nothing in its queue, where the answer is `plan`.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// rootVisionPath is the other place a vision doc lives: plenty of repos keep
// it at the root rather than under docs/. `plan -design` reads either.
const rootVisionPath = "VISION.md"

// setupNextStep picks the last line from the rows already read. rerun is the
// setup command itself, rebuilt from the operator's own flags, so a "fix
// this, then rerun" line stays true for a -repo run on a non-checkout too.
func setupNextStep(ctx context.Context, cfg config, rows []setupRow, rerun string) string {
	for _, r := range rows {
		if r.status == setupMissing && r.required {
			return fmt.Sprintf("Next: fix the %s row, then rerun `%s`", r.name, rerun)
		}
	}
	open, err := hasOpenIssues(ctx, cfg)
	if err != nil || open {
		// A listing gh couldn't answer says nothing about the queue, so the
		// line stays what it always was rather than guessing an empty one.
		return suggestedWorkLine(cfg)
	}
	flags := setupDirFlag(cfg.dir) + setupStatsRepoFlag(cfg.statsRepoSpec)
	if doc := setupPlanDoc(cfg.dir); doc != "" {
		return fmt.Sprintf("polako plan%s -design %s -dry-run", flags, doc)
	}
	return fmt.Sprintf("No issues and no design doc yet — start with `polako design%s -brief \"<idea>\"` "+
		"or `polako health%s`", flags, flags)
}

// setupStatsRepoFlag is " -stats-repo <spec>" for a command the report prints.
// Without it, an operator who checked with `-stats-repo off` would be handed a
// command that uploads.
func setupStatsRepoFlag(spec string) string {
	if spec == "" {
		return ""
	}
	return " -stats-repo " + spec
}

// setupDirFlag is " -dir <dir>" for a command the report prints, or "" when
// the command would find dir without it: run from that folder, with no
// POLAKO_DIR saying otherwise. Spelling out the folder the operator is
// already in made every suggestion longer for nothing.
func setupDirFlag(dir string) string {
	wd, err := os.Getwd()
	if err != nil {
		return " -dir " + dir
	}
	return dirFlagFrom(dir, wd, os.Getenv(envVarName("dir")))
}

// dirFlagFrom is setupDirFlag with the process's state passed in: the
// folder the command would run in, and POLAKO_DIR, which a bare command
// would take instead of it.
func dirFlagFrom(dir, wd, envDir string) string {
	target := wd
	if envDir != "" {
		target = envDir
		if !filepath.IsAbs(target) {
			target = filepath.Join(wd, target)
		}
	}
	if sameDir(target, dir) {
		return ""
	}
	return " -dir " + dir
}

// sameDir reports whether a and b name one directory, however each is
// spelled: a symlink, or a case-insensitive file system.
func sameDir(a, b string) bool {
	ai, err := os.Stat(a)
	if err != nil {
		return false
	}
	bi, err := os.Stat(b)
	return err == nil && os.SameFile(ai, bi)
}

// setupNextWhy is a second, dim line under a dry-run suggestion on a
// terminal: what the dry run does, since "why a dry run?" is the obvious
// question, and how to go for real. "" for every other line.
func setupNextWhy(next string) string {
	if !strings.HasSuffix(next, " -dry-run") {
		return ""
	}
	switch {
	case strings.HasPrefix(next, "polako work"):
		return "Shows which issue a shift would start on, and runs nothing. Drop -dry-run to start one."
	case strings.HasPrefix(next, "polako plan"):
		return "Shows the run plan would make, and files nothing. Drop -dry-run to file the issues."
	}
	return ""
}

// hasOpenIssues asks for one open issue — any at all, held or not. Holds
// (proposed, needs-human, design) all name their own next step in `status`;
// this line only has to tell an empty repo from one with something in it.
func hasOpenIssues(ctx context.Context, cfg config) (bool, error) {
	out, err := gh(ctx, cfg, "issue", "list", "--state", "open", "--limit", "1", "--json", "number")
	if err != nil {
		return false, err
	}
	var issues []struct{}
	if err := json.Unmarshal(out, &issues); err != nil {
		return false, fmt.Errorf("parsing issue list: %w", err)
	}
	return len(issues) > 0, nil
}

// setupPlanDoc finds the doc `plan -design` would start from: docs/VISION.md,
// then a root VISION.md, then the first draft under docs/designs/. The
// designs README is the scaffold's index of that folder, not a plan.
func setupPlanDoc(dir string) string {
	for _, rel := range []string{visionMdPath, rootVisionPath} {
		if fileExistsIn(dir, filepath.FromSlash(rel)) {
			return rel
		}
	}
	docs, _ := localPlanDocs(dir)
	for _, d := range docs {
		if d != designsReadmePath {
			return d
		}
	}
	return ""
}

// fillBacklogHint names the commands that fill an empty backlog, for `work`
// and `status` (issue #736), dir-free like every other command those two
// print. Unlike setup's last line it names a design doc only when GitHub
// says it's a draft: an empty backlog is just when a finished design sits in
// docs/designs/ not yet moved to done/, and planning it again files its
// tickets twice. A vision is never done, so it needs no such check. A draft
// goes first, the newest one, the same doc status's needs-you line names
// first: it's the newer, narrower plan. A draft with mentions is skipped:
// closed issues name it, so it may have shipped by hand, and this one line
// has no room for needs-you's warning (issue #910).
func fillBacklogHint(dir string, plans planDocsSnapshot) string {
	mentioned := map[string]bool{}
	for _, d := range plans.docs {
		mentioned[d.path] = len(d.mentions) > 0
	}
	for _, d := range draftDocs(plans) {
		if !mentioned[d] {
			return "fill it with `polako plan -design " + d + "`"
		}
	}
	for _, rel := range []string{visionMdPath, rootVisionPath} {
		if fileExistsIn(dir, filepath.FromSlash(rel)) {
			return "fill it with `polako plan -design " + rel + "`"
		}
	}
	return "fill it with `polako design -brief \"<idea>\"` or `polako health`"
}

// setupRerunLine is `polako setup` with the flags that pick what it checks.
// -label only when the operator named one: a label setup found by its
// marker, or just created, is found again on the rerun.
func setupRerunLine(opt setupOptions, cfg config) string {
	cmd := "polako setup" + setupDirFlag(cfg.dir)
	if opt.repo != "" {
		cmd += " -repo " + opt.repo
	}
	if opt.label != "" {
		cmd += " -label " + opt.label
	}
	cmd += setupStatsRepoFlag(opt.statsRepo)
	if opt.policyLabels {
		cmd += " -policy-labels"
	}
	return cmd
}
