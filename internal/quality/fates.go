package quality

import "time"

// Fate is what became of one merged PR in the window after it merged.
type Fate string

const (
	// FateFixed: a fix PR traced to it merged within the window.
	FateFixed Fate = "fixed"
	// FateClean: the window has passed and no fix traced to it inside it.
	FateClean Fate = "clean"
	// FateRecent: the window hasn't passed yet. A fix traced to it already
	// still reads this way, the same rule Row's Old30 and Fixed30 keep:
	// counting young PRs only when they were fixed would inflate the share.
	FateRecent Fate = "too_recent"
)

// Fates says what became of each of the named PRs that landed on ref's
// first-parent line in repo, measured at the ref's own commit time so the
// same ref always gives the same answer. A PR not on the line, or one
// readPRs leaves out (a release, a Dependabot bump), has no entry. Only
// fixes merged on or after the earliest named PR are traced, since no
// earlier one can have repaired it. tip is the commit the answer was read at.
func Fates(repo, ref string, prs []int, window time.Duration) (fates map[int]Fate, tip string, err error) {
	repo, commits, line, err := open(repo, ref)
	if err != nil {
		return nil, "", err
	}
	tip = line[len(line)-1]
	now := commits[tip].when
	want := map[int]bool{}
	for _, n := range prs {
		want[n] = true
	}
	// Where tracing starts: a cheap pass over the line's subjects, so readPRs
	// resolves bases (a git call apiece) only from there on.
	since := now.Add(time.Hour)
	for _, sha := range line {
		c, ok := commits[sha]
		if !ok {
			continue
		}
		if p := parsePR(c); p != nil && want[p.number] && p.when.Before(since) {
			since = p.when
		}
	}
	all, byCommit, err := readPRs(repo, commits, line, since)
	if err != nil {
		return nil, "", err
	}
	var fixes []*pr
	for _, p := range all {
		if p.isFix() && !p.when.Before(since) {
			fixes = append(fixes, p)
		}
	}
	origins, err := traceAll(repo, fixes, byCommit)
	if err != nil {
		return nil, "", err
	}
	fixedAfter := map[*pr][]time.Duration{}
	for f, o := range origins {
		if o.pr != nil {
			fixedAfter[o.pr] = append(fixedAfter[o.pr], f.when.Sub(o.pr.when))
		}
	}
	fates = map[int]Fate{}
	for _, p := range all {
		if !want[p.number] {
			continue
		}
		switch {
		case now.Sub(p.when) < window:
			fates[p.number] = FateRecent
		case fixedWithin(fixedAfter[p], window):
			fates[p.number] = FateFixed
		default:
			fates[p.number] = FateClean
		}
	}
	return fates, tip, nil
}
