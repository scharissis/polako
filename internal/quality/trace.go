package quality

import (
	"path"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// counted says a path is code a fix can repair: non-test Go, a skill, a
// script, a workflow. Docs, tests and fixtures churn for other reasons, and
// counting them would trace a fix to whoever last touched a README.
func counted(p string) bool {
	switch {
	case strings.HasSuffix(p, ".go"):
		return !strings.HasSuffix(p, "_test.go") && !strings.Contains(p, "/testdata/") && !strings.HasPrefix(p, "testdata/")
	case path.Base(p) == "SKILL.md":
		return true
	case strings.HasPrefix(p, "scripts/"), strings.HasPrefix(p, ".github/"):
		return true
	}
	return false
}

// hunk is one changed range on a diff's old side. weak marks a pure
// addition: nothing old changed, so the line above stands in for it.
type hunk struct {
	start, end int
	weak       bool
}

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+\d+(?:,\d+)? @@`)

// diffFlags pins what a user's config could otherwise change about output
// this file parses.
var diffFlags = []string{"-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/", "-M"}

// oldHunks reads the base-side ranges a diff changed, per counted file. A new
// file has no old side, so it contributes nothing.
func oldHunks(repo, base, head string) (map[string][]hunk, error) {
	out, err := git(repo, append(diffFlags, "-U0", base, head)...)
	if err != nil {
		return nil, err
	}
	files := map[string][]hunk{}
	cur := ""
	// A removed line reading "-- x" prints as "--- x", so the old path is
	// only read in a file's header, before its first hunk.
	header := false
	for _, ln := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(ln, "diff --git "):
			cur, header = "", true
		case header && strings.HasPrefix(ln, "--- "):
			// git ends the path with a tab when it holds a space.
			if p, ok := strings.CutPrefix(strings.TrimSuffix(ln, "\t"), "--- a/"); ok && counted(p) {
				cur = p
			}
		case strings.HasPrefix(ln, "@@ "):
			header = false
			if cur == "" {
				continue
			}
			m := hunkHeader.FindStringSubmatch(ln)
			if m == nil {
				continue
			}
			start, _ := strconv.Atoi(m[1])
			n := 1
			if m[2] != "" {
				n, _ = strconv.Atoi(m[2])
			}
			switch {
			case n > 0:
				files[cur] = append(files[cur], hunk{start: start, end: start + n - 1})
			case start > 0: // -start,0: added after line start
				files[cur] = append(files[cur], hunk{start: start, end: start, weak: true})
			}
		}
	}
	return files, nil
}

// changedFiles lists the counted files a PR's own diff touches.
func changedFiles(repo string, p *pr) ([]string, error) {
	out, err := git(repo, append(diffFlags, "--name-only", "-z", p.base, p.head)...)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range strings.Split(out, "\x00") {
		if f != "" && counted(f) {
			files = append(files, f)
		}
	}
	return files, nil
}

// blameLines returns the commit behind each of the given base-side lines,
// split into the strong (changed) and weak (context above an addition) ones.
func blameLines(repo, base, file string, hunks []hunk) (strong, weak []string, err error) {
	args := []string{"blame", "-w", "-M", "-C", "-C", "--porcelain"}
	isStrong := map[int]bool{}
	for _, h := range hunks {
		args = append(args, "-L", strconv.Itoa(h.start)+","+strconv.Itoa(h.end))
		if !h.weak {
			for l := h.start; l <= h.end; l++ {
				isStrong[l] = true
			}
		}
	}
	out, err := git(repo, append(args, base, "--", file)...)
	if err != nil {
		return nil, nil, err
	}
	for _, ln := range strings.Split(out, "\n") {
		// Porcelain starts each blamed line with "<sha> <orig> <final>[ <n>]";
		// metadata lines start with a word and content lines with a tab.
		f := strings.Fields(ln)
		if len(f) < 3 || len(f[0]) != 40 || strings.HasPrefix(ln, "\t") || !isHex(f[0]) {
			continue
		}
		final, err := strconv.Atoi(f[2])
		if err != nil {
			continue
		}
		if isStrong[final] {
			strong = append(strong, f[0])
		} else {
			weak = append(weak, f[0])
		}
	}
	return strong, weak, nil
}

func isHex(s string) bool {
	for _, r := range s {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return false
		}
	}
	return true
}

// origin is what a fix repaired: the PR behind most of the lines it changed.
// Changed lines outvote context lines; context only decides when nothing old
// changed at all.
type origin struct {
	pr   *pr
	weak bool
}

func traceFix(repo string, fix *pr, byCommit map[string]*pr) (origin, error) {
	files, err := oldHunks(repo, fix.base, fix.head)
	if err != nil {
		return origin{}, err
	}
	strong, weak := map[*pr]int{}, map[*pr]int{}
	for file, hunks := range files {
		s, w, err := blameLines(repo, fix.base, file, hunks)
		if err != nil {
			return origin{}, err
		}
		tally(strong, s, byCommit, fix)
		tally(weak, w, byCommit, fix)
	}
	if p := top(strong); p != nil {
		return origin{pr: p}, nil
	}
	if p := top(weak); p != nil {
		return origin{pr: p, weak: true}, nil
	}
	return origin{}, nil
}

func tally(votes map[*pr]int, shas []string, byCommit map[string]*pr, self *pr) {
	for _, sha := range shas {
		if p, ok := byCommit[sha]; ok && p != self {
			votes[p]++
		}
	}
}

// top picks the most-voted PR; a tie goes to the later one, the nearer cause.
func top(votes map[*pr]int) *pr {
	var best *pr
	for p, n := range votes {
		if best == nil || n > votes[best] || (n == votes[best] && p.when.After(best.when)) ||
			(n == votes[best] && p.when.Equal(best.when) && p.number > best.number) {
			best = p
		}
	}
	return best
}

// traceAll traces every fix at once, a worker per CPU: blame with -C -C is
// the slow part, and each call is independent.
func traceAll(repo string, fixes []*pr, byCommit map[string]*pr) (map[*pr]origin, error) {
	out := make(map[*pr]origin, len(fixes))
	var mu sync.Mutex
	var firstErr error
	work := make(chan *pr)
	var wg sync.WaitGroup
	for range runtime.NumCPU() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for f := range work {
				o, err := traceFix(repo, f, byCommit)
				mu.Lock()
				if err != nil && firstErr == nil {
					firstErr = err
				}
				out[f] = o
				mu.Unlock()
			}
		}()
	}
	for _, f := range fixes {
		work <- f
	}
	close(work)
	wg.Wait()
	return out, firstErr
}
