// Command quality reads a repo's merged PRs out of git and prints how often
// they needed fixing: the fix share, what each fix repaired, how soon
// features needed one, and the files whose PRs were most often fixes. It is
// the post-merge audit of docs/continuous-improvement.md's Pillar 5, run from
// the history instead of by hand.
//
// Git alone, no network: a PR is the first-parent commit that landed it, so
// a clone holds everything this needs. Like scripts/health it reports and
// gates nothing.
//
// Why not count `fix:` commits: most of them are review-gate findings fixed
// inside the feature's own PR before it merged. A fix *PR* is one that
// shipped after something else had already merged, which is the signal.
//
// Run it through scripts/quality.sh (or quality.ps1). By hand:
// `go run ./scripts/quality [-since YYYY-MM-DD] [-json]`.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "quality:", err)
		os.Exit(1)
	}
}

func run(args []string, w io.Writer) error {
	fs := flag.NewFlagSet("quality", flag.ContinueOnError)
	repo := fs.String("repo", ".", "the git checkout to read")
	ref := fs.String("ref", "HEAD", "the commit whose first-parent history counts")
	sinceFlag := fs.String("since", "", "count PRs merged on or after this date, `YYYY-MM-DD` (default all history)")
	asJSON := fs.Bool("json", false, "print one JSON document instead of tables")
	topN := fs.Int("top", 10, "how many hotspot files to list")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var since time.Time
	if *sinceFlag != "" {
		t, err := time.Parse("2006-01-02", *sinceFlag)
		if err != nil {
			return fmt.Errorf("-since wants a date like 2026-08-24, got %q", *sinceFlag)
		}
		since = t
	}
	r, err := measure(*repo, *ref, since, *topN)
	if err != nil {
		return err
	}
	r.Since = *sinceFlag
	if *asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(r)
	}
	printReport(w, r)
	return nil
}

func measure(repo, ref string, since time.Time, topN int) (report, error) {
	// A shallow clone cuts merges off from their parents and blame off from
	// the commits that wrote a line, so every number would be quietly wrong.
	if out, err := git(repo, "rev-parse", "--is-shallow-repository"); err == nil && strings.TrimSpace(out) == "true" {
		return report{}, fmt.Errorf("%s is a shallow clone; run `git -C %s fetch --unshallow` first, since tracing a fix needs the full history", repo, repo)
	}
	commits, line, err := readHistory(repo, ref)
	if err != nil {
		return report{}, fmt.Errorf("%v (check that -repo is a git checkout and -ref names a commit in it)", err)
	}
	if len(line) == 0 {
		return report{}, fmt.Errorf("%s has no commits", ref)
	}
	prs, byCommit, err := readPRs(repo, commits, line)
	if err != nil {
		return report{}, err
	}
	var fixes []*pr
	files := map[*pr][]string{}
	for _, p := range prs {
		if p.when.Before(since) {
			continue
		}
		if files[p], err = changedFiles(repo, p); err != nil {
			return report{}, err
		}
		if p.isFix() {
			fixes = append(fixes, p)
		}
	}
	origins, err := traceAll(repo, fixes, byCommit)
	if err != nil {
		return report{}, err
	}
	tip := line[len(line)-1]
	r := build(prs, origins, files, since, commits[tip].when, topN)
	r.Ref = tip
	return r, nil
}

func printReport(w io.Writer, r report) {
	head := "quality: " + r.Ref[:min(7, len(r.Ref))]
	if r.Since != "" {
		head += ", PRs merged since " + r.Since
	}
	fmt.Fprintln(w, head)
	fmt.Fprintln(w)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(tw, "month\tPRs\tfix PRs\ttraced\tfix of a fix\tfeat fixed in 7d\tfeat fixed in 30d\tfix: per run feat\t")
	for _, m := range append(r.Months, r.All) {
		fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%s\t%s\t%s\t%s\t\n",
			m.Period, m.PRs, m.FixPRs, m.Traced,
			share(m.FixFix, m.Traced), share(m.Fixed7, m.Old7), share(m.Fixed30, m.Old30),
			perPR(m.RunFix, m.RunFeat))
	}
	tw.Flush()
	fmt.Fprintln(w)
	fmt.Fprintf(w, "traced: fix PRs whose changed lines blame back to an earlier PR (%d of them only by the line above an addition).\n", r.All.Weak)
	fmt.Fprintln(w, "feat fixed in Nd: features at least N days old that a fix traced to within N days.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "files whose PRs were most often fixes")
	if len(r.Hotspots) == 0 {
		fmt.Fprintln(w, "  (none)")
		return
	}
	tw = tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, h := range r.Hotspots {
		fmt.Fprintf(tw, "  %d of %d PRs\t%s\n", h.Fixes, h.PRs, h.File)
	}
	tw.Flush()
}

func share(n, of int) string {
	if of == 0 {
		return "-"
	}
	return fmt.Sprintf("%d/%d %d%%", n, of, (100*n+of/2)/of)
}

func perPR(n, of int) string {
	if of == 0 {
		return "-"
	}
	return fmt.Sprintf("%.1f", float64(n)/float64(of))
}
