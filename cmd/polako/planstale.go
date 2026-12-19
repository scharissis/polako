package main

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// warnStaleDesign says, once, that the draft plan is about to file tickets
// from has drifted from the code (issue #879). The run reads the code fresh;
// the design's decisions are what may not hold. It never refuses and never
// asks: the operator may plan a stale draft on purpose. Only a doc directly
// under docs/designs/ is a draft with a Measured line to judge — VISION.md
// and anything else name no code to drift from. Best-effort: a doc or tree
// git can't read says nothing.
func warnStaleDesign(ctx context.Context, cfg config, doc string) {
	rel := path.Clean(filepath.ToSlash(doc))
	if path.Dir(rel) != planDocsDir || !strings.HasSuffix(rel, ".md") || rel == designsReadmePath {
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
		cfg.narrate(sevWarning, "plan: %s is stale: %s. The run reads the code fresh, but the design's decisions don't.",
			rel, strings.Join(reasons, "; "))
	}
}
