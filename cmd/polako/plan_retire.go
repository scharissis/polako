package main

// `polako plan -retire docs/designs/<x>.md` files the retire issue a work
// shift's sweep (retire.go) would, for a design the sweep won't retire on its
// own: every ticket closed as not planned, none carrying the gate label,
// untrusted footers only, or planned by hand with no footers at all. A person
// can make that call; a hand `git mv` in -dir authors in the mirror, and one
// committed straight to main skips the PR. The retire issue does the move in
// its own issue-N worktree, behind a PR a human merges.
//
// No claude run. The write surface is one `gh issue create`: fixed wording
// and a path that exists on origin's default branch, the same body the sweep
// files.
// Never `proposed` — naming the doc at the command line is the opt-in, the
// way `design -brief` is — and the sweep's trust rule doesn't apply, since
// no footer decides anything here: the operator picked the doc.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"path"
	"slices"
	"strconv"
	"strings"
)

// retireDocPath refuses a -retire path that isn't a design directly under
// docs/designs/. Pure, so planConfig can check it before anything runs. The
// name has to be plain because the body puts it in a `git mv`.
func retireDocPath(p string) error {
	dir, name := path.Split(p)
	switch {
	case strings.HasPrefix(p, planDocsDoneDir+"/"):
		return fmt.Errorf("%s is already in %s/ — nothing to retire", p, planDocsDoneDir)
	case p == designsReadmePath:
		return fmt.Errorf("%s is the designs index, not a design — it stays where it is", p)
	case dir != planDocsDir+"/" || !plainDesignName.MatchString(name):
		return fmt.Errorf("-retire takes a design doc directly under %s/, a plain <name>.md — got %q", planDocsDir, p)
	}
	return nil
}

// planRetire is `plan -retire`: preflight, the refusals, then one create —
// or, on a dry run, the issue it would file.
func planRetire(ctx context.Context, cfg config, doc string, out io.Writer) error {
	if err := retirePreflight(ctx, &cfg); err != nil {
		return err
	}
	if err := retireRefusal(ctx, cfg, doc); err != nil {
		return err
	}
	labels, err := markedGateLabels(ctx, cfg)
	if err != nil {
		return fmt.Errorf("could not read the repo's labels to find the gate label: %w — check gh can read %s", err, cfg.repo)
	}
	if len(labels) > 1 {
		slices.Sort(labels)
		return fmt.Errorf("more than one label is marked as the gate label (%s), so polako can't tell which one queues work — "+
			"clear the description on all but one with gh label edit <name> --description \"\"", strings.Join(labels, ", "))
	}
	label := ""
	if len(labels) == 1 {
		label = labels[0]
	}

	title, body := retireIssueTitle(doc), retireIssueBodyBy(doc, 0, "plan")
	if cfg.dryRun {
		fmt.Fprintf(out, "Would file, and nothing filed on a dry run:\n\n%s\n", title)
		if label != "" {
			fmt.Fprintf(out, "labelled %s\n", label)
		} else {
			fmt.Fprintln(out, "unlabelled — no label is marked as the gate label")
		}
		fmt.Fprintf(out, "\n%s\n", body)
		return nil
	}

	args := []string{"issue", "create", "--title", title, "--body", body}
	if label != "" {
		args = append(args, "--label", label)
	}
	raw, err := gh(ctx, cfg, args...)
	if err != nil {
		return fmt.Errorf("could not file the retire issue for %s: %w — check gh can create issues on %s", doc, err, cfg.repo)
	}
	fmt.Fprintln(out, strings.TrimSpace(string(raw)))
	if label == "" {
		fmt.Fprintln(out, "No label is marked as the gate label, so it's filed unlabelled: add your gate label to queue it.")
	}
	fmt.Fprintln(out, "the next polako work shift moves it")
	return nil
}

// retirePreflight is intakePreflight's checkout and repo steps without the
// claude ones: nothing here starts a run.
func retirePreflight(ctx context.Context, cfg *config) error {
	for _, bin := range []string{cfg.ghBin, "git"} {
		if _, err := exec.LookPath(bin); err != nil {
			return fmt.Errorf("%q not found on PATH: %w — plan -retire needs it to read the checkout and file the issue", bin, err)
		}
	}
	if err := checkoutError(ctx, *cfg); err != nil {
		return err
	}
	raw, err := gh(ctx, *cfg, "repo", "view", "--json", "nameWithOwner")
	if err != nil {
		return repoViewError(ctx, *cfg, err, "")
	}
	var v struct {
		NameWithOwner string `json:"nameWithOwner"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return fmt.Errorf("unreadable `gh repo view` reply (is gh current?): %w", err)
	}
	cfg.repo, cfg.ghRepo = v.NameWithOwner, v.NameWithOwner
	// The retire run branches from origin, so the doc has to be there, not
	// just in whatever -dir has checked out. Fetched first, so a doc moved
	// to done/ since the mirror last synced is seen.
	return syncDefaultBranch(ctx, *cfg, nil)
}

// recentRetireLimit is how many of the newest issues recentRetireIssues reads.
// A rerun seconds after a create is the case it's for, so a handful does.
const recentRetireLimit = 30

// retireRefusal is why doc can't get a retire issue now, nil when it can.
// Only a trusted author's retire issue counts, as in the sweep, so a
// stranger's copy can't block the operator's. Any open issue naming the doc
// refuses, by footer (trusted or not: it's one close away, and naming it is
// the fix) or by link, as does an open refresh request for it, an open PR
// changing it, or local edits to it in -dir (retirewait.go).
func retireRefusal(ctx context.Context, cfg config, doc string) error {
	where, onDefault := defaultBranchHas(ctx, cfg)
	if !onDefault(doc) {
		return fmt.Errorf("%s isn't on %s — check the path, or merge its design PR first", doc, where)
	}
	if onDefault(planDocsDoneDir + "/" + path.Base(doc)) {
		return fmt.Errorf("%s/ already has %s, so the move would overwrite it — rename this one first", planDocsDoneDir, path.Base(doc))
	}
	d, err := docPlanStatus(ctx, cfg, doc)
	if err != nil {
		return fmt.Errorf("could not list the issues naming %s: %w — try again, or check gh can read %s", doc, err, cfg.repo)
	}
	recent, err := recentRetireIssues(ctx, cfg, doc)
	if err != nil {
		return fmt.Errorf("could not list the newest issues to look for a retire issue for %s: %w — try again", doc, err)
	}
	retire := slices.Compact(slices.Sorted(slices.Values(append(d.retire, recent...))))
	if len(retire) > 0 {
		facts, err := retireFacts(ctx, cfg, retire)
		if err != nil {
			return fmt.Errorf("could not check who opened the retire issues for %s: %w — try again", doc, err)
		}
		for _, n := range retire {
			if facts[n].trusted {
				return fmt.Errorf("#%d already asks to retire %s — a closed one is someone saying no; reopen it rather than file another", n, doc)
			}
		}
	}
	open := slices.Clone(d.open)
	linked, complete := readDocLinks(ctx, cfg)
	for _, is := range linked[doc] {
		if strings.EqualFold(is.State, "open") {
			open = append(open, is.Number)
		}
	}
	if len(open) > 0 {
		open = slices.Compact(slices.Sorted(slices.Values(open)))
		return fmt.Errorf("%s still has open issues naming it (%s) — close them first, or let the work shift retire it once they're done",
			doc, issueRefs(open))
	}
	if !complete {
		cfg.narrate(sevWarning, "Could not read every issue that links %s (the search failed or hit its bound) — "+
			"check none is still open before you merge the move", doc)
	}
	n, err := findRefreshIssue(ctx, cfg, doc)
	if err != nil {
		return fmt.Errorf("could not look for an open refresh request for %s: %w — try again", doc, err)
	}
	if n != 0 {
		return fmt.Errorf("#%d asks to refresh %s — finish or close it first", n, doc)
	}
	prs, partial, err := openPRsByFile(ctx, cfg)
	if err != nil {
		return fmt.Errorf("could not list open PRs to check none changes %s: %w — try again", doc, err)
	}
	if partial {
		partialPRsWarning(cfg)
	}
	if h := retireHoldFor(ctx, cfg, doc, prs); h.pr != 0 {
		return fmt.Errorf("PR #%d changes %s, and the move would conflict with it — merge or close it first", h.pr, doc)
	} else if h.local {
		return fmt.Errorf("%s has local edits in %s, and the mirror can't fast-forward past the move — stash them, or commit them on a branch of their own, first", doc, cfg.dir)
	}
	return nil
}

// defaultBranchHas answers whether a path is on origin's default branch, the
// tree the retire run will branch from, and names that branch for an error.
// With no origin to ask it falls back to -dir's working tree.
func defaultBranchHas(ctx context.Context, cfg config) (where string, has func(string) bool) {
	remote, _, err := originHead(ctx, cfg)
	if err != nil {
		return "the checkout at " + cfg.dir, func(p string) bool { return planDocOnDisk(cfg.dir, p) }
	}
	return remote, func(p string) bool {
		_, err := git(ctx, cfg, "cat-file", "-e", remote+":"+p)
		return err == nil
	}
}

// recentRetireIssues is the retire issues for doc among the newest issues,
// read without the search index: a create from seconds ago may not be in
// search yet, and a quick rerun would otherwise file a second one.
func recentRetireIssues(ctx context.Context, cfg config, doc string) ([]int, error) {
	raw, err := retryRead(ctx, cfg, "listing the newest issues", func() ([]byte, error) {
		return gh(ctx, cfg, "issue", "list", "--state", "all", "--limit", strconv.Itoa(recentRetireLimit), "--json", "number,body")
	})
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Number int    `json:"number"`
		Body   string `json:"body"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, fmt.Errorf("unreadable `gh issue list` reply (is gh current?): %w", err)
	}
	var found []int
	for _, r := range rows {
		if f, ok := parsePlanFooter(r.Body); ok && isRetireIssue(r.Body) && canonicalPlanDocPath(f.doc) == doc {
			found = append(found, r.Number)
		}
	}
	return found, nil
}
