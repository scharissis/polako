package main

// The "fixed later" column every -by table carries: for each merged PR in
// scope, whether a later fix PR repaired its lines within 30 days, traced in
// git with the blame code scripts/quality uses (internal/quality). It lets a
// cheaper model or a new skill version that ships more bugs stop looking like
// a win on cost alone.
//
// It reads the checkout stats runs in and nothing else: no GitHub call, and
// nothing it works out is written anywhere. Git history isn't run data, so
// the run-data invariant is untouched.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/scharissis/polako/internal/quality"
)

// fixedWindow is how long a fix has to land to count, the same 30 days
// scripts/quality's "feat fixed in 30d" uses.
const fixedWindow = 30 * 24 * time.Hour

// fixedLater is what the git read found, for the note under each table. read
// is false when nothing was asked; skip says why a read was asked and failed.
type fixedLater struct {
	read bool
	skip string
	// repo is the checkout's owner/name, ref the branch traced ("origin/main")
	// and tip the commit it was read at.
	repo, ref, tip string
	// recent counts merged PRs younger than the window; missing, ones git
	// doesn't show on the line (a checkout behind origin, or a rebase merge);
	// elsewhere, merged PRs for another repo than the checkout's.
	recent, missing, elsewhere int
}

// readFixedLater sets is.fate on every merged issue whose PR the checkout at
// cfg.dir holds. Every failure is a skip reason, never an error: the rest of
// the report stands without the column.
func readFixedLater(ctx context.Context, cfg config, issues []*issueStats) fixedLater {
	merged := map[int][]*issueStats{}
	var mergedAny []*issueStats
	for _, is := range issues {
		if is.terminal != nil && is.terminal.Outcome == issueMerged && is.terminal.PR > 0 {
			mergedAny = append(mergedAny, is)
		}
	}
	// No checkout named (a test, `help`), or nothing to trace: say nothing,
	// since every cell reads "-" for a reason the table already shows.
	if cfg.dir == "" || len(mergedAny) == 0 {
		return fixedLater{}
	}
	fl := fixedLater{read: true}
	repo, err := repoFromOriginURL(ctx, cfg)
	if err != nil || repo == "" {
		fl.skip = "this folder isn't a clone with a GitHub origin; run stats from a clone of the repo the runs worked"
		return fl
	}
	fl.repo = repo
	var prs []int
	for _, is := range mergedAny {
		if !strings.EqualFold(is.key.repo, repo) {
			fl.elsewhere++
			continue
		}
		n := is.terminal.PR
		if merged[n] == nil {
			prs = append(prs, n)
		}
		merged[n] = append(merged[n], is)
	}
	if len(prs) == 0 {
		fl.skip = fmt.Sprintf("no merged PR in scope is for %s, the repo this folder clones", repo)
		return fl
	}
	// Origin's default branch, not HEAD: from a feature branch or an issue-N
	// worktree, HEAD's line lacks every fix merged since the cut, while the
	// PRs before it still look old enough, so they would read clean.
	ref, _, err := originHead(ctx, cfg)
	if err != nil {
		fl.skip = "origin/HEAD isn't set, so there's no default branch to trace; `git remote set-head origin -a` sets it"
		return fl
	}
	fl.ref = ref
	fates, tip, err := quality.Fates(cfg.dir, ref, prs, fixedWindow)
	var shallow *quality.ShallowError
	switch {
	case errors.As(err, &shallow):
		fl.skip = "this is a shallow clone, so fixes can't be traced; `git fetch --unshallow` reads the rest"
		return fl
	case err != nil:
		fl.skip = "git couldn't read the history: " + err.Error()
		return fl
	}
	fl.tip = tip
	for n, iss := range merged {
		f, ok := fates[n]
		if !ok {
			fl.missing++
			continue
		}
		if f == quality.FateRecent {
			fl.recent++
		}
		for _, is := range iss {
			is.fate = f
		}
	}
	return fl
}

// fixedTally is one group's fixed-later numbers: of its merged PRs old
// enough to tell, how many a fix repaired, and how many are too young.
type fixedTally struct{ fixed, of, recent int }

func tallyFixed(issues []*issueStats, keys map[issueKey]bool) fixedTally {
	var t fixedTally
	for _, is := range issues {
		if !keys[is.key] {
			continue
		}
		switch is.fate {
		case quality.FateFixed:
			t.fixed++
			t.of++
		case quality.FateClean:
			t.of++
		case quality.FateRecent:
			t.recent++
		}
	}
	return t
}

// cell is the group table's "Fixed later" cell, "1/3 33%", or noValue when
// no merged PR in the group is old enough to tell.
func (t fixedTally) cell() string {
	if t.of == 0 {
		return noValue
	}
	return fmt.Sprintf("%d/%d %d%%", t.fixed, t.of, (100*t.fixed+t.of/2)/t.of)
}

// fateCell is the -by issue table's cell.
func fateCell(f quality.Fate) string {
	switch f {
	case quality.FateFixed, quality.FateClean:
		return string(f)
	case quality.FateRecent:
		return "too recent"
	}
	return noValue
}

// note is the line under a -by table, "" when nothing was read.
func (fl fixedLater) note() string {
	if !fl.read {
		return ""
	}
	if fl.skip != "" {
		return "Fixed later: skipped — " + fl.skip + "."
	}
	s := fmt.Sprintf("Fixed later: of merged PRs 30 days old or more, how many a fix PR repaired within 30 days, traced in %s's %s at %s.",
		fl.repo, fl.ref, shortSHA(fl.tip))
	var also []string
	if fl.recent > 0 {
		also = append(also, fmt.Sprintf("%s too recent to tell", plural(fl.recent, "PR")))
	}
	if fl.missing > 0 {
		also = append(also, fmt.Sprintf("%s not in this checkout's history (pull, or it was rebase-merged)", plural(fl.missing, "PR")))
	}
	if fl.elsewhere > 0 {
		also = append(also, fmt.Sprintf("%s on other repos not counted", plural(fl.elsewhere, "PR")))
	}
	if len(also) > 0 {
		s += " " + upperFirst(strings.Join(also, ", ")) + "."
	}
	return s
}
