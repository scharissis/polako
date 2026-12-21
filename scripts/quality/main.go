// Command quality reads a repo's merged PRs out of git and prints how often
// they needed fixing: the fix share, what each fix repaired, how soon
// features needed one, and the files whose PRs were most often fixes. It is
// the post-merge audit of docs/continuous-improvement.md's Pillar 5, run from
// the history instead of by hand. The counting lives in internal/quality,
// which `polako health` shares; this is its flags and its tables.
//
// Like scripts/health it reports and gates nothing.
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
	"text/tabwriter"
	"time"

	"github.com/scharissis/polako/internal/quality"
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
	r, err := quality.Measure(*repo, *ref, since, *topN)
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

func printReport(w io.Writer, r quality.Report) {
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
