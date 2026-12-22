package main

// Health's history lens. review-health reads only the tree in front of it,
// but fixes cluster where the tree can't show them: in the files whose PRs
// kept needing one. So before the run the binary reads the repo's merged PRs
// out of git (internal/quality, the counting scripts/quality prints), prints
// three shares, and hands the run a file naming the hotspots and the fixes
// behind them, the way plan hands its items file.
//
// The file holds numbers, shas and paths only. A PR title is commit text an
// outside contributor may have written, and the run can read any of it
// itself with `git show` when it needs to. Git history isn't run data, so
// the run-data invariant is untouched.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/scharissis/polako/internal/quality"
)

// healthHistoryPath is where health writes the history file, under the
// checkout's scratch directory, which setup's .gitignore already covers.
const healthHistoryPath = ".polako-scratch/health-history.md"

const (
	// historyHotspots is how many files the run is handed: one issue each,
	// so it stays well inside the default -max-issues.
	historyHotspots = 5
	// historyFixes caps the fixes listed per file and the fix-of-fix pairs,
	// latest first, so a long history doesn't become a long file.
	historyFixes = 10
)

// healthHistory is what git could tell about the repo's fixes. skip is set,
// and nothing is handed to the run, when it couldn't.
type healthHistory struct {
	report quality.Report
	skip   string
}

func (h healthHistory) ok() bool { return h.skip == "" }

// readHealthHistory measures dir's history at HEAD. Every way it can fail
// ends in a skip reason, never an error: the other lenses still work.
func readHealthHistory(dir string) healthHistory {
	// More than historyHotspots, since hotspots in files gone from the tree
	// are dropped below.
	r, err := quality.Measure(dir, "HEAD", time.Time{}, 4*historyHotspots)
	var shallow *quality.ShallowError
	switch {
	case errors.As(err, &shallow):
		return healthHistory{skip: "this is a shallow clone, so fixes can't be traced; `git fetch --unshallow` reads the rest"}
	case err != nil:
		return healthHistory{skip: "git couldn't read it: " + err.Error()}
	case r.All.PRs == 0:
		return healthHistory{skip: "git shows no merged PRs; rebase merges leave none to count"}
	case r.All.FixPRs == 0 && r.All.Feature == 0:
		return healthHistory{skip: "no PR title starts with fix: or feat:, so every share would read 0%"}
	}
	var kept []quality.Hotspot
	for _, h := range r.Hotspots {
		if len(kept) == historyHotspots {
			break
		}
		if !historyPathIsPlain(h.File) {
			continue
		}
		if _, err := os.Stat(filepath.Join(r.Root, filepath.FromSlash(h.File))); err == nil {
			kept = append(kept, h)
		}
	}
	r.Hotspots = kept
	return healthHistory{report: r}
}

// historyPathIsPlain says a path can sit on its heading line as it is. A
// file name is merged-PR content, and one with a line break or a backtick
// could forge structure in the file the run reads.
func historyPathIsPlain(p string) bool {
	for _, r := range p {
		if unicode.IsControl(r) || r == '`' || r == '\u2028' || r == '\u2029' {
			return false
		}
	}
	return true
}

// line is the one line health prints before its run.
func (h healthHistory) line() string {
	if !h.ok() {
		return "History: skipped — " + h.skip
	}
	a := h.report.All
	fixed := "no feature is 30 days old yet"
	if a.Old30 > 0 {
		fixed = fmt.Sprintf("%s features needed a fix within 30 days", ofShare(a.Fixed30, a.Old30))
	}
	fixFix := "no fix traced back to an earlier PR"
	if a.Traced > 0 {
		fixFix = fmt.Sprintf("%s traced fixes repaired a fix", ofShare(a.FixFix, a.Traced))
	}
	return fmt.Sprintf("History: %s PRs were fixes, %s, %s", ofShare(a.FixPRs, a.PRs), fixed, fixFix)
}

// ofShare spells n of m with its share, "43 of 121 (36%)".
func ofShare(n, of int) string {
	return fmt.Sprintf("%d of %d (%d%%)", n, of, (100*n+of/2)/of)
}

// file renders the history file the run is handed.
func (h healthHistory) file() string {
	r := h.report
	merges := map[int]string{}
	for _, rp := range r.Repairs {
		merges[rp.PR] = shortSHA(rp.Merge)
	}
	fixRef := func(n int) string { return fmt.Sprintf("#%d %s", n, merges[n]) }

	var b strings.Builder
	fmt.Fprintf(&b, "# History\n\nRead from git at %s: every merged PR. Show a fix's change with\n"+
		"`git show -m --first-parent <sha>`.\n\n", shortSHA(r.Ref))
	a := r.All
	fmt.Fprintf(&b, "## Numbers\n\n- Fix PRs: %s.\n", ofShare(a.FixPRs, a.PRs))
	if a.Old30 > 0 {
		fmt.Fprintf(&b, "- Features fixed within 30 days: %s.\n", ofShare(a.Fixed30, a.Old30))
	}
	if a.Traced > 0 {
		fmt.Fprintf(&b, "- Fixes that repaired a fix: %s of the traced ones.\n", ofShare(a.FixFix, a.Traced))
	}

	b.WriteString("\n## Hotspots\n\nFiles whose PRs were most often fixes, hottest first.\n")
	if len(r.Hotspots) == 0 {
		b.WriteString("\nNone: no fix touched a file that's still in the tree.\n")
	}
	for _, hs := range r.Hotspots {
		fixes := latest(hs.FixedBy)
		fmt.Fprintf(&b, "\n### %s\n\n%d of %d PRs that touched it were fixes. ", hs.File, hs.Fixes, hs.PRs)
		if len(fixes) < len(hs.FixedBy) {
			fmt.Fprintf(&b, "The latest %d:\n\n", len(fixes))
		} else {
			b.WriteString("They were:\n\n")
		}
		for _, n := range fixes {
			fmt.Fprintf(&b, "- %s\n", fixRef(n))
		}
	}

	var pairs []string
	for _, rp := range r.Repairs {
		if rp.Origin != 0 && rp.OriginKind == "fix" {
			pairs = append(pairs, fmt.Sprintf("- %s repaired %s\n", fixRef(rp.PR), fixRef(rp.Origin)))
		}
	}
	if len(pairs) > 0 {
		b.WriteString("\n## Fixes that repaired a fix\n\nLatest first.\n\n")
		b.WriteString(strings.Join(latest(pairs), ""))
	}
	return b.String()
}

// latest is the last historyFixes of an oldest-first list, newest first.
func latest[T any](xs []T) []T {
	var out []T
	for i := len(xs) - 1; i >= 0 && len(out) < historyFixes; i-- {
		out = append(out, xs[i])
	}
	return out
}

// writeHealthHistory writes the file for the run and returns the path the
// prompt names, or "" when it can't: the run goes on without the lens.
func writeHealthHistory(cfg config, h healthHistory) (prompt string, cleanup func()) {
	if !h.ok() {
		return "", func() {}
	}
	return writeHealthScratch(cfg, healthHistoryPath, h.file(), "history")
}

// writeHealthScratch writes body to rel under cfg.dir for the run, and
// returns rel and its removal, or "" when it can't: the run goes on without
// that lens.
func writeHealthScratch(cfg config, rel, body, what string) (prompt string, cleanup func()) {
	path := filepath.Join(cfg.dir, filepath.FromSlash(rel))
	err := os.MkdirAll(filepath.Dir(path), 0o755)
	if err == nil {
		err = os.WriteFile(path, []byte(body), 0o600)
	}
	if err != nil {
		cfg.narrate(sevWarning, "Couldn't write the %s file, so this run goes without it: %v", what, err)
		return "", func() {}
	}
	return rel, func() { os.Remove(path) }
}
