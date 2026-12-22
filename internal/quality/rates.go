package quality

import (
	"strconv"
	"strings"
	"time"
)

// FileRate is one file's PRs over a window, and how many of them were fixes.
type FileRate struct {
	File  string
	PRs   int
	Fixes int
}

// Rates is how often PRs were fixes over a window ending at the ref's tip:
// the repo's share, and each file's. No fix is traced, so it costs three git
// calls whatever the window holds, never a blame.
type Rates struct {
	Window time.Duration
	PRs    int
	Fixes  int
	files  map[string]FileRate
	// kinds is every PR's conventional prefix, whatever its age.
	kinds map[int]string
}

// ReadRates reads ref's first-parent history in repo for the PRs merged in
// the window before its tip.
func ReadRates(repo, ref string, window time.Duration) (Rates, error) {
	repo, commits, line, err := open(repo, ref)
	if err != nil {
		return Rates{}, err
	}
	tip := commits[line[len(line)-1]].when
	since := tip.Add(-window)
	// No PR's base is resolved: the files come from one log below.
	prs, _, err := readPRs(repo, commits, line, tip.Add(time.Hour))
	if err != nil {
		return Rates{}, err
	}
	files, err := landedFiles(repo, ref, since)
	if err != nil {
		return Rates{}, err
	}
	r := Rates{Window: window, files: map[string]FileRate{}, kinds: map[int]string{}}
	for _, p := range prs {
		r.kinds[p.number] = p.kind
		if p.when.Before(since) {
			continue
		}
		r.PRs++
		if p.isFix() {
			r.Fixes++
		}
		for _, f := range files[p.merge] {
			fr := r.files[f]
			fr.File = f
			fr.PRs++
			if p.isFix() {
				fr.Fixes++
			}
			r.files[f] = fr
		}
	}
	return r, nil
}

// landedFiles maps each first-parent commit since then to the counted files
// it changed against its first parent: what the PR brought into the line.
// For a merge that is the PR's own change, the same files a three-dot diff
// of its branch names bar a conflict's resolution, in one call for the
// whole window rather than two per PR.
func landedFiles(repo, ref string, since time.Time) (map[string][]string, error) {
	out, err := git(repo, "-c", "core.quotePath=false", "log", "--first-parent", "-m", "--no-renames",
		"--name-only", "--format=%x1e%H", "--since="+strconv.FormatInt(since.Unix(), 10), ref)
	if err != nil {
		return nil, err
	}
	files := map[string][]string{}
	for _, rec := range strings.Split(out, "\x1e") {
		lines := strings.Split(rec, "\n")
		sha := strings.TrimSpace(lines[0])
		if sha == "" {
			continue
		}
		for _, f := range lines[1:] {
			if f != "" && counted(f) {
				files[sha] = append(files[sha], f)
			}
		}
	}
	return files, nil
}

// Hot says file's PRs were fixes at twice the repo's rate or more. One fix
// is never enough: a file one fix ever touched reads 100%.
func (r Rates) Hot(file string) (FileRate, bool) {
	fr, ok := r.files[file]
	if !ok || r.Fixes == 0 || fr.Fixes < 2 {
		return FileRate{}, false
	}
	// fixes/prs >= 2·repoFixes/repoPRs, kept in integers.
	return fr, fr.Fixes*r.PRs >= 2*r.Fixes*fr.PRs
}

// Kind is PR n's conventional prefix — "fix", "feat" — or "" when no PR n
// landed on the ref, or its title has none.
func (r Rates) Kind(n int) string { return r.kinds[n] }
