package quality

import "time"

// FileRate is one file's PRs over a window, and how many of them were fixes.
type FileRate struct {
	File  string
	PRs   int
	Fixes int
}

// Rates is how often PRs were fixes over a window ending at the ref's tip:
// the repo's share, and each file's. No fix is traced, so it costs a log, a
// merge-base per PR in the window and a diff per PR, never a blame.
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
	since := commits[line[len(line)-1]].when.Add(-window)
	prs, _, err := readPRs(repo, commits, line, since)
	if err != nil {
		return Rates{}, err
	}
	r := Rates{Window: window, files: map[string]FileRate{}, kinds: map[int]string{}}
	for _, p := range prs {
		r.kinds[p.number] = p.kind
		if p.when.Before(since) {
			continue
		}
		files, err := changedFiles(repo, p)
		if err != nil {
			return Rates{}, err
		}
		r.PRs++
		if p.isFix() {
			r.Fixes++
		}
		for _, f := range files {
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
