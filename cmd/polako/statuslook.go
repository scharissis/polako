package main

// status's half of the look-closely line (lookclosely.go): the same facts,
// worked out again from git and the PR's files, beside the PR in needs you.

import (
	"context"
	"fmt"
	"strings"

	"github.com/scharissis/polako/internal/quality"
)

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
		if v := prs[i].view; !prs[i].detailed || v.remediable() || v.checks == checksPending || v.checks == checksHuman || v.checks == checksLost || len(v.missing) > 0 || v.checks == unknownCell {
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
