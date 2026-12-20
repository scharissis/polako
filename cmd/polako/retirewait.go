package main

// What holds a finished design's retire back (issue #913). The retire PR
// renames the doc and edits its inbound links, so it conflicts with any open
// PR that changes the doc. And once it merges, uncommitted edits to the doc
// in -dir make the mirror's --ff-only refuse (syncDefaultBranch), so every
// later run starts from a stale base until a person sorts it out. Both clear
// without polako: the PR merges or closes, the person stashes or moves the
// edits to a branch — never a commit on the mirror's default branch, which
// wedges the fast-forward the same way. So
// the sweep waits and tries again next time, status shows the wait, and
// `plan -retire` refuses. Edits in other clones or on unpushed branches are
// out of reach, and git's rename detection carries them across a rebase onto
// the moved file anyway.

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// retireOpenPRLimit bounds the open-PR read. Past it the read can't say no
// PR touches a doc, so it errors rather than guess.
const retireOpenPRLimit = 200

// openPRsByFile maps each path an open PR changes to the lowest-numbered such
// PR, from one listing. gh reads a PR's first 100 files, so a doc buried in a
// bigger PR is missed: that PR then pays a remediation run, today's cost.
// A fork's PR never holds: anyone can open one on a public repo and leave it,
// the same reason retire counts only trusted authors' footers. A branch on
// the repo itself takes write access to push.
func openPRsByFile(ctx context.Context, cfg config) (map[string]int, error) {
	raw, err := retryRead(ctx, cfg, "listing open pull requests", func() ([]byte, error) {
		return gh(ctx, cfg, "pr", "list", "--state", "open", "--limit", strconv.Itoa(retireOpenPRLimit+1),
			"--json", "number,files,isCrossRepository")
	})
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Number int `json:"number"`
		Files  []struct {
			Path string `json:"path"`
		} `json:"files"`
		CrossRepo bool `json:"isCrossRepository"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, fmt.Errorf("unreadable `gh pr list` reply (is gh current?): %w", err)
	}
	if len(rows) > retireOpenPRLimit {
		return nil, fmt.Errorf("more than %d open pull requests, so polako can't tell whether one changes a design", retireOpenPRLimit)
	}
	byFile := map[string]int{}
	for _, r := range rows {
		if r.CrossRepo {
			continue
		}
		for _, f := range r.Files {
			if n, ok := byFile[f.Path]; !ok || r.Number < n {
				byFile[f.Path] = r.Number
			}
		}
	}
	return byFile, nil
}

// docLocalEdits reports whether doc has uncommitted changes in -dir, untracked
// included. A git that can't answer reads as none: -dir that git can't read
// has no mirror for the merge to wedge, and preflight has already proved it a
// checkout on every real shift.
func docLocalEdits(ctx context.Context, cfg config, doc string) bool {
	out, err := git(ctx, cfg, "status", "--porcelain", "--", doc)
	return err == nil && strings.TrimSpace(string(out)) != ""
}

// retireHold is what holds a doc's retire back: the open PR changing it, or
// local edits in -dir. The zero value holds nothing.
type retireHold struct {
	pr    int
	local bool
}

func (h retireHold) held() bool { return h.pr != 0 || h.local }

// retireHoldFor checks doc against prs, from openPRsByFile, then -dir. A PR
// wins: it's the one that clears without anyone's hand.
func retireHoldFor(ctx context.Context, cfg config, doc string, prs map[string]int) retireHold {
	if n := prs[doc]; n != 0 {
		return retireHold{pr: n}
	}
	return retireHold{local: docLocalEdits(ctx, cfg, doc)}
}

// why is the hold as a clause after "<doc>", for the shift log.
func (h retireHold) why(dir string) string {
	if h.pr != 0 {
		return fmt.Sprintf("PR #%d changes it", h.pr)
	}
	return "it has local edits in " + dir
}
