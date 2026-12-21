// Command edges probes implement-issue's review gate for untested boundaries
// (SKILL.md, Phase 3 step 2d): for each `<`, `<=`, `>` or `>=` on a changed
// line of non-test Go, it moves the boundary by one, runs that package's tests
// against the moved copy and prints the flips the tests still pass. A suite
// catches a flipped condition reliably and an off-by-one rarely: on polako's
// six most-fixed files all 12 flipped conditions failed it, but 7 of 12
// off-by-one flips passed (issue #1009).
//
// The moved copy reaches `go test` through -overlay, so the worktree is never
// edited and a kill mid-probe leaves nothing behind to undo.
//
// Usage: go -C <skill-dir> run ./edges -repo <worktree> -base <ref>
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// About 30 seconds a flip on polako's own suite, so eight keeps a typical
// probe near five minutes; flipTimeout bounds the ones that hang.
const defaultMax = 8

func main() {
	repo := flag.String("repo", ".", "the worktree to probe")
	base := flag.String("base", "", "the ref the branch was cut from, e.g. origin/main")
	limit := flag.Int("max", defaultMax, "most flips to try")
	timeout := flag.Duration("timeout", 5*time.Minute, "go test's -timeout for the clean run; a flip gets less")
	flag.Parse()
	if *base == "" {
		fmt.Fprintln(os.Stderr, "edges: -base is required — pass the origin/… ref the branch was cut from")
		os.Exit(2)
	}
	if err := run(os.Stdout, *repo, *base, *limit, *timeout); err != nil {
		fmt.Fprintln(os.Stderr, "edges:", err)
		os.Exit(1)
	}
}

func run(w io.Writer, repo, base string, limit int, timeout time.Duration) error {
	// Resolved, so the overlay's keys and go's own idea of each file's path
	// agree: on macOS a temp dir under /var is really /private/var, and a key
	// that misses is silently ignored, which reads as every flip surviving.
	repo, err := filepath.Abs(repo)
	if err != nil {
		return err
	}
	if repo, err = filepath.EvalSymlinks(repo); err != nil {
		return err
	}
	changed, err := changedGoLines(repo, base)
	if err != nil {
		return err
	}
	if len(changed) == 0 {
		fmt.Fprintln(w, "edges: no non-test Go changed since the base — nothing to probe")
		return nil
	}
	var flips []flip
	builtIn := map[string]map[string]bool{}
	for _, f := range changed {
		abs := filepath.Join(repo, filepath.FromSlash(f.path))
		dir := filepath.Dir(abs)
		built, seen := builtIn[dir]
		if !seen {
			built, _ = builtFiles(dir) // a package go can't list builds nothing
			builtIn[dir] = built
		}
		if !built[filepath.Base(abs)] {
			fmt.Fprintf(w, "skipped   %s: go test doesn't build it here\n", f.path)
			continue
		}
		found, err := findFlips(abs, f.path, f.lines)
		if err != nil {
			fmt.Fprintf(w, "skipped   %s: %v\n", f.path, err)
			continue
		}
		flips = append(flips, found...)
	}
	if len(flips) == 0 {
		fmt.Fprintln(w, "edges: no comparison on a changed line — nothing to probe")
		return nil
	}

	scratch, err := os.MkdirTemp("", "edges-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)

	// A package whose tests fail, or that has none, makes every flip in it
	// look caught or survived for reasons that aren't the flip.
	pkgOK := map[string]bool{}
	pkgTimeout := map[string]time.Duration{}
	var runnable []flip
	for _, fl := range flips {
		dir := filepath.Dir(fl.abs)
		ok, seen := pkgOK[dir]
		if !seen {
			res := goTest(dir, "", timeout)
			pkgTimeout[dir] = flipTimeout(res.took, timeout)
			switch {
			case !res.passed:
				fmt.Fprintf(w, "skipped   %s: its tests fail without any flip — fix them, then rerun\n", relDir(repo, dir))
			case res.noTests:
				fmt.Fprintf(w, "skipped   %s: no tests\n", relDir(repo, dir))
			default:
				ok = true
			}
			pkgOK[dir] = ok
		}
		if ok {
			runnable = append(runnable, fl)
		}
	}
	tried := runnable
	if limit >= 0 && len(tried) > limit {
		tried = tried[:limit]
	}
	fmt.Fprintf(w, "edges: %d comparisons on changed lines; trying %d\n", len(flips), len(tried))

	survived := 0
	for i, fl := range tried {
		overlay, err := writeOverlay(scratch, i, fl)
		if err != nil {
			return err
		}
		dir := filepath.Dir(fl.abs)
		res := goTest(dir, overlay, pkgTimeout[dir])
		verdict := "caught  "
		if res.passed {
			verdict = "survived"
			survived++
		}
		fmt.Fprintf(w, "%s  %s:%d  %s  →  %s\n", verdict, fl.path, fl.line, fl.before, fl.after)
	}
	if left := len(runnable) - len(tried); left > 0 {
		fmt.Fprintf(w, "edges: %d more left untried (-max %d)\n", left, limit)
	}
	fmt.Fprintf(w, "edges: %d of %d flips survived\n", survived, len(tried))
	return nil
}

func relDir(repo, dir string) string {
	if rel, err := filepath.Rel(repo, dir); err == nil {
		return "./" + filepath.ToSlash(rel)
	}
	return dir
}

func oneLine(s string) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > 70 {
		return string(r[:67]) + "..."
	}
	return string(r)
}
