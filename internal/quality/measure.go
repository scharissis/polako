// Package quality reads a repo's merged PRs out of git and works out how
// often they needed fixing: the fix share, what each fix repaired, how soon
// features needed one, and the files whose PRs were most often fixes.
// scripts/quality prints it; `polako health` hands it to its run.
// MeasureReading counts how much there is to read, for scripts/quality alone.
//
// Git alone, no network: a PR is the first-parent commit that landed it, so
// a clone holds everything this needs.
//
// Why not count `fix:` commits: most of them are review-gate findings fixed
// inside the feature's own PR before it merged. A fix *PR* is one that
// shipped after something else had already merged, which is the signal.
package quality

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ShallowError is Measure refusing a shallow clone. A shallow clone cuts
// merges off from their parents and blame off from the commits that wrote a
// line, so every number would be quietly wrong.
type ShallowError struct{ Repo string }

func (e *ShallowError) Error() string {
	return fmt.Sprintf("%s is a shallow clone; run `git -C %s fetch --unshallow` first, since tracing a fix needs the full history", e.Repo, e.Repo)
}

// Measure reads ref's first-parent history in repo: every PR merged on or
// after since (zero for all of it), and the topN hotspot files.
func Measure(repo, ref string, since time.Time, topN int) (Report, error) {
	repo, commits, line, err := open(repo, ref)
	if err != nil {
		return Report{}, err
	}
	prs, byCommit, err := readPRs(repo, commits, line, since)
	if err != nil {
		return Report{}, err
	}
	var fixes []*pr
	files := map[*pr][]string{}
	for _, p := range prs {
		if p.when.Before(since) {
			continue
		}
		if files[p], err = changedFiles(repo, p); err != nil {
			return Report{}, err
		}
		if p.isFix() {
			fixes = append(fixes, p)
		}
	}
	origins, err := traceAll(repo, fixes, byCommit)
	if err != nil {
		return Report{}, err
	}
	tip := line[len(line)-1]
	r := build(prs, origins, files, since, commits[tip].when, topN)
	r.Ref, r.Root = tip, repo
	return r, nil
}

// open reads ref's history in repo, refusing one that's cut off, and returns
// the checkout's top level with it.
func open(repo, ref string) (string, map[string]*commit, []string, error) {
	given := repo
	edges, err := shallowCommits(repo)
	if err != nil {
		return "", nil, nil, &ShallowError{Repo: given}
	}
	// Diffs name paths from the top and blame resolves them from where it
	// runs, so a repo given as a directory inside the checkout runs from the top.
	if out, err := git(repo, "rev-parse", "--show-toplevel"); err == nil {
		repo = strings.TrimSpace(out)
	}
	commits, line, err := readHistory(repo, ref)
	if err != nil {
		// The ref may only be missing because it's past the clone's edge, so
		// HEAD's history says whether fetching the rest could help.
		if len(edges) > 0 {
			if head, _, headErr := readHistory(repo, "HEAD"); headErr == nil && cutOff(head, edges) {
				return "", nil, nil, &ShallowError{Repo: given}
			}
		}
		return "", nil, nil, fmt.Errorf("%v (check that %s is a git checkout and %s names a commit in it)", err, repo, ref)
	}
	if cutOff(commits, edges) {
		return "", nil, nil, &ShallowError{Repo: given}
	}
	if len(line) == 0 {
		return "", nil, nil, fmt.Errorf("%s has no commits", ref)
	}
	return repo, commits, line, nil
}

// shallowCommits lists the commits git holds without their parents, none in a
// full clone. Git calls the whole repo shallow when it holds even one, and
// `git fetch --depth 1` of another repo leaves one that no branch here uses, so
// that answer alone can't refuse a checkout. An error means git says shallow
// and the list can't be read.
func shallowCommits(repo string) ([]string, error) {
	if out, err := git(repo, "rev-parse", "--is-shallow-repository"); err != nil || strings.TrimSpace(out) != "true" {
		return nil, nil // not a checkout is readHistory's to report
	}
	// --git-path, since a linked worktree's list is in the main checkout's .git.
	out, err := git(repo, "rev-parse", "--git-path", "shallow")
	if err != nil {
		return nil, err
	}
	path := strings.TrimRight(out, "\r\n")
	if !filepath.IsAbs(path) {
		path = filepath.Join(repo, path)
	}
	list, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(list)), nil
}

// cutOff says one of edges is in the history commits holds.
func cutOff(commits map[string]*commit, edges []string) bool {
	return slices.ContainsFunc(edges, func(sha string) bool { return commits[sha] != nil })
}
