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
// and a path that exists in the checkout, the same body the sweep files.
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
	return nil
}

// retireRefusal is why doc can't get a retire issue now, nil when it can.
// Only a trusted author's retire issue counts, as in the sweep, so a
// stranger's copy can't block the operator's. Any open footer issue refuses,
// trusted or not: it's one close away, and naming it is the fix.
func retireRefusal(ctx context.Context, cfg config, doc string) error {
	if !planDocOnDisk(cfg.dir, doc) {
		return fmt.Errorf("%s isn't in the checkout at %s — check the path, or merge its design PR first", doc, cfg.dir)
	}
	if planDocArchived(cfg.dir, doc) {
		return fmt.Errorf("%s/ already has %s, so the move would overwrite it — rename this one first", planDocsDoneDir, path.Base(doc))
	}
	d, err := docPlanStatus(ctx, cfg, doc)
	if err != nil {
		return fmt.Errorf("could not list the issues naming %s: %w — try again, or check gh can read %s", doc, err, cfg.repo)
	}
	if len(d.retire) > 0 {
		facts, err := retireFacts(ctx, cfg, d.retire)
		if err != nil {
			return fmt.Errorf("could not check who opened the retire issues for %s: %w — try again", doc, err)
		}
		for _, n := range d.retire {
			if facts[n].trusted {
				return fmt.Errorf("#%d already asks to retire %s — a closed one is someone saying no; reopen it rather than file another", n, doc)
			}
		}
	}
	if len(d.open) > 0 {
		slices.Sort(d.open)
		return fmt.Errorf("%s still has open issues naming it (%s) — close them first, or let the work shift retire it once they're done",
			doc, issueRefs(d.open))
	}
	return nil
}
