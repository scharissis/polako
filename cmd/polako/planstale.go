package main

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// warnStaleDesign says, once, that the draft plan is about to file tickets
// from has drifted from the code (issue #879). The run reads the code fresh;
// the design's decisions are what may not hold. It never refuses and never
// asks: the operator may plan a stale draft on purpose. Only a doc status
// calls a draft is judged — directly under docs/designs/, nothing filed from
// it yet. VISION.md and paths elsewhere name no code to drift from, and a
// design whose tickets already merged built the very files it proposes.
// Best-effort: a doc, tree or issue search that can't be read says nothing.
func warnStaleDesign(ctx context.Context, cfg config, doc string) {
	rel := path.Clean(filepath.ToSlash(doc))
	if path.Dir(rel) != planDocsDir || !strings.HasSuffix(rel, ".md") || rel == designsReadmePath {
		return
	}
	plans, err := readPlanDocs(ctx, cfg)
	if err != nil || !slices.Contains(draftDocs(plans), rel) {
		return
	}
	text, err := os.ReadFile(filepath.Join(cfg.dir, filepath.FromSlash(rel)))
	if err != nil {
		return
	}
	head, err := readGitTree(ctx, cfg, "HEAD")
	if err != nil {
		return
	}
	drift, ok := readDesignDrift(ctx, cfg, rel, string(text), head)
	if !ok {
		return
	}
	if reasons := drift.reasons(); len(reasons) > 0 {
		cfg.narrate(sevWarning, "plan: %s is stale: %s. The run reads the code fresh, but the design's decisions don't. "+
			"To refresh it first: polako design -refresh %s", rel, strings.Join(reasons, "; "), rel)
	}
}
