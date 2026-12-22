package main

// The Dependabot pass
// (docs/designs/done/should-we-add-dependabot-support-to.md, ticket 3): once a shift's queue empties, ask Dependabot to rebase each of
// its open PRs and wait on their checks, so the exit summary can name the
// green ones as ready to merge. Its whole write surface is one
// `@dependabot rebase` comment per head, plus ticket 4's: a note on a major
// bump and a `proposed` issue for a red one (dependabot_triage.go); and in
// auto mode ticket 5's: auto-merge on a green minor or patch head, with a
// note, and an ignore on a single-dependency major (dependabot_auto.go); and
// ticket 6's: one fix run on a red minor or patch, then an ignore
// (dependabot_fix.go). It calls updateBranch only on an auto-mode PR that
// already holds a commit Dependabot didn't make: a push by anyone else makes
// Dependabot stop managing the PR, so until then the rebase ask keeps it
// Dependabot's.

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	dependabotRebase = "@dependabot rebase"
	// dependabotLockName has no queueLockPrefix, so no queue reads it as an
	// overlap: it keeps two shifts in one checkout from both running the
	// pass, and nothing else.
	dependabotLockName = "dependabot.lock"
	// dependabotMaxPolls bounds the pass's wait on checks, all PRs at once. A
	// suite still running after this many -poll intervals is the next
	// shift's to read, not a reason to hold this one's exit.
	dependabotMaxPolls = 12
	// dependabotAskGrace is how many -poll intervals an ask gets before the
	// head it was made on is taken as Dependabot's answer: it had nothing to
	// rebase. Before that, that head's checks may be about to be replaced.
	dependabotAskGrace = 3
)

// dependabotWatch is one PR the pass is waiting on.
type dependabotWatch struct {
	pr   dependabotPR
	v    dependabotView
	prev string // the head at the read before v
	// justAsked is a v read before this shift's ask: it says nothing about
	// the rebase, so it can't settle the PR.
	justAsked bool
	done      bool
	// method is auto mode's merge flag, "" in manual (dependabotAutoOn).
	method string
	// fixRan is this shift having sent the PR its fix run. The note on
	// GitHub is the record across shifts; this covers one that didn't post.
	fixRan bool
	// updatedHead is the head an update-branch was asked on, and updatedAt
	// when. GitHub makes the merge commit a moment later, so until the head
	// moves or the grace runs out, its checks are the old base's.
	updatedHead string
	updatedAt   time.Time
}

// updateAnswered is answered for an update-branch: nothing asked, the head
// moved, or the ask has had dependabotAskGrace polls.
func (w *dependabotWatch) updateAnswered(poll time.Duration, now time.Time) bool {
	return w.updatedHead == "" || w.v.head != w.updatedHead || now.Sub(w.updatedAt) >= dependabotAskGrace*poll
}

// askDependabot reads one PR and asks for a rebase unless this head has one.
// nil is nothing to wait on: the PR closed, auto mode asked Dependabot to
// ignore it, or a read or the ask failed, which it says. The error is only
// ever Ctrl+C.
func askDependabot(ctx context.Context, cfg config, pr dependabotPR, bases map[string]time.Time, method string) (*dependabotWatch, error) {
	v, err := readDependabotChecks(ctx, cfg, pr.number)
	if err != nil {
		return nil, dependabotSkip(ctx, cfg, pr.number, err)
	}
	if v.state != "OPEN" {
		cfg.logf("Dependabot PR #%d: no longer open", pr.number)
		return nil, nil
	}
	// The ignore closes the PR whatever its checks say, so nothing to wait on.
	if method != "" && autoIgnores(pr.bump) {
		return nil, ignoreMajor(ctx, cfg, pr.number, v)
	}
	w := &dependabotWatch{pr: pr, v: v, prev: v.head, method: method}
	// A fix note counts too: a fix that kept Dependabot as author would
	// still be lost to a rebase.
	if method != "" && (v.foreign || len(v.fixed) > 0) {
		// Dependabot won't rebase a branch its fix run pushed to, and
		// `@dependabot recreate` would drop the fix: GitHub freshens it.
		// A failed update leaves the head's own checks to read.
		if v.mergeState == "BEHIND" && updateBranch(ctx, cfg, pr.number, v.head) == nil {
			w.updatedHead, w.updatedAt = v.head, time.Now()
		}
		return w, ctx.Err()
	}
	if v.askDue(baseMovedAt(ctx, cfg, v.base, bases)) {
		if _, err := gh(ctx, cfg, "pr", "comment", strconv.Itoa(pr.number), "--body", dependabotRebase); err != nil {
			return nil, dependabotSkip(ctx, cfg, pr.number, fmt.Errorf("asking Dependabot to rebase: %w", err))
		}
		cfg.logf("Dependabot PR #%d: asked Dependabot to rebase it", pr.number)
		w.justAsked = true
	}
	return w, nil
}

// baseMovedAt is when a base branch's tip was committed, one read per branch
// per pass. Zero when GitHub can't say.
func baseMovedAt(ctx context.Context, cfg config, base string, memo map[string]time.Time) time.Time {
	if base == "" {
		return time.Time{}
	}
	if at, ok := memo[base]; ok {
		return at
	}
	segs := strings.Split(base, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	var at time.Time
	out, err := gh(ctx, cfg, "api", "repos/{owner}/{repo}/commits/"+strings.Join(segs, "/"), "--jq", ".commit.committer.date")
	if err == nil {
		at, _ = time.Parse(time.RFC3339, strings.TrimSpace(string(out)))
	} else {
		cfg.detailf("Dependabot pass: couldn't read when %s last moved (%v) — asking by head alone", base, err)
	}
	memo[base] = at
	return at
}

// dependabotSkip says a PR is skipped this shift, and passes Ctrl+C through.
func dependabotSkip(ctx context.Context, cfg config, n int, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	cfg.narrate(sevWarning, "Dependabot PR #%d: %v — skipped this shift", n, err)
	return nil
}

// waitDependabot polls every PR together, one -poll apart, until each has
// settled or dependabotMaxPolls have passed. The cap is on the pass, not on
// each PR, so many PRs with slow checks still hold the shift's exit, and any
// issue opened meanwhile, for one bounded wait.
func (s *shift) waitDependabot(ctx context.Context, ws []*dependabotWatch) error {
	cfg := s.cfg
	for i := 0; ; i++ {
		left := 0
		for _, w := range ws {
			if w.done {
				continue
			}
			now := time.Now()
			if (i > 0 || !w.justAsked) && w.v.settled(w.prev) && w.v.answered(cfg.poll, now) && w.updateAnswered(cfg.poll, now) {
				w.done = true
				if err := s.reportDependabot(ctx, w); err != nil {
					return err
				}
				// A pushed fix puts the PR back on the wait.
				if !w.done {
					left++
				}
				continue
			}
			left++
		}
		if left == 0 {
			return nil
		}
		if i == dependabotMaxPolls {
			break
		}
		if err := pauseFor(ctx, cfg, "waiting on "+plural(left, "Dependabot PR")+"'s checks", cfg.poll); err != nil {
			return err
		}
		for _, w := range ws {
			if w.done {
				continue
			}
			v, err := readDependabotChecks(ctx, cfg, w.pr.number)
			switch {
			case err != nil:
				if err := dependabotSkip(ctx, cfg, w.pr.number, err); err != nil {
					return err
				}
				w.done = true
			case v.state != "OPEN":
				cfg.logf("Dependabot PR #%d: no longer open", w.pr.number)
				w.done = true
			default:
				w.prev, w.v = w.v.head, v
			}
		}
	}
	for _, w := range ws {
		if !w.done {
			cfg.logf("Dependabot PR #%d: checks still %s after %s — left for the next shift",
				w.pr.number, w.v.checks, plural(dependabotMaxPolls, "poll"))
		}
	}
	return nil
}

// reportDependabot says where one settled PR stands, and makes manual mode's
// writes: a major bump's note and a red head's issue. Auto mode turns on
// auto-merge for a green minor or patch instead of calling it ready, and
// sends a red one its fix run; its majors that reach here are the grouped and
// unread ones, which get the note, and a red one manual's issue. The error is
// only ever Ctrl+C.
func (s *shift) reportDependabot(ctx context.Context, w *dependabotWatch) error {
	cfg, n, v := s.cfg, w.pr.number, w.v
	major := w.pr.bump.kind == bumpMajor
	if major {
		if err := noteMajor(ctx, cfg, n, v); err != nil {
			return err
		}
	}
	switch {
	case v.mergeable == "CONFLICTING":
		// A rebase Dependabot couldn't do leaves the old head and its green
		// checks behind, and GitHub refuses the merge.
		cfg.narrate(sevWarning, "Dependabot PR #%d: has conflicts Dependabot couldn't resolve — left for a human", n)
	case v.checks == checksPassing && major:
		cfg.narrate(sevWarning, "Dependabot PR #%d: checks passing, but a major bump — left for a human", n)
	case v.checks == checksPassing:
		if w.method != "" {
			on, err := enableAutoMerge(ctx, cfg, n, v, w.method)
			if err != nil || on {
				return err
			}
		}
		s.dependabotReady = append(s.dependabotReady, w.pr)
		cfg.narrate(sevSuccess, "Dependabot PR #%d: checks passing — ready to merge", n)
	case v.checks == checksFailing && w.method != "" && !major:
		return s.fixDependabot(ctx, w)
	case v.checks == checksFailing:
		cfg.narrate(sevWarning, "Dependabot PR #%d: checks failing (%s) — left for a human", n, strings.Join(v.failing, ", "))
		return fileDependabotIssue(ctx, cfg, n, v)
	case v.checks == checksMissing:
		// Never auto-merged: gh merges at once for a token allowed past the
		// rule, required check or not.
		cfg.narrate(sevWarning, "Dependabot PR #%d: %s — left for a human", n, missingWords(v.missing))
	case v.checks == checksLost:
		// Nothing's wrong with the bump, so no fix run, issue or ignore.
		cfg.narrate(sevWarning, "Dependabot PR #%d: %s", n, lostWords(v.lost))
	default:
		cfg.narrate(sevWarning, "Dependabot PR #%d: checks %s — left for a human", n, v.checks)
	}
	return nil
}

// dependabotPassDue is whether pick should run the pass before calling the
// queue empty: once a shift, and never under -dependabot=false.
func (s *shift) dependabotPassDue() bool {
	return s.cfg.dependabot && !s.dependabotRan
}

// dependabotPass runs once the queue is empty. The switch is read here, not
// at shift start, so a label added mid-shift counts. Nothing in it stops the
// shift: a failed read, a held lock or a PR that won't settle each log and
// move on. Only Ctrl+C comes back as an error.
func (s *shift) dependabotPass(ctx context.Context) error {
	s.dependabotRan = true
	cfg := s.cfg
	mode, err := readDependabot(ctx, cfg)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		cfg.narrate(sevWarning, "Could not read the Dependabot switch (%v) — skipping the Dependabot pass this shift", err)
		return nil
	}
	if mode == dependabotOff {
		cfg.detailf("Dependabot pass: off here (polako setup -apply turns it on)")
		return nil
	}
	lock, held := takeDependabotLock(ctx, cfg)
	if held {
		cfg.logf("Another shift in this checkout is running the Dependabot pass — skipping it here")
		return nil
	}
	defer lock.Close()
	prs, err := listDependabotPRs(ctx, cfg)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		cfg.narrate(sevWarning, "Could not list Dependabot PRs (%v) — skipping the Dependabot pass this shift", err)
		return nil
	}
	if len(prs) == 0 {
		cfg.detailf("Dependabot pass: no open Dependabot PRs")
		return nil
	}
	cfg.logf("Queue empty — checking %s", plural(len(prs), "open Dependabot PR"))
	method := dependabotAutoOn(ctx, cfg, mode)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var ws []*dependabotWatch
	bases := map[string]time.Time{}
	for _, pr := range prs {
		w, err := askDependabot(ctx, cfg, pr, bases, method)
		if err != nil {
			return err
		}
		if w != nil {
			ws = append(ws, w)
		}
	}
	return s.waitDependabot(ctx, ws)
}

// takeDependabotLock takes the pass's lock. held means another shift has it.
// A lock that can't be taken at all only warns, and the pass runs unlocked,
// as workQueueLock lets a shift run.
func takeDependabotLock(ctx context.Context, cfg config) (lock *queueLock, held bool) {
	dir, err := queueLockDir(ctx, cfg)
	if err == nil {
		lock, held, err = takeNamedLock(dir, dependabotLockName)
	}
	if err != nil {
		cfg.narrate(sevWarning, "Could not take the Dependabot pass's lock, so nothing stops a second shift running it too: %v", err)
		return nil, false
	}
	return lock, held
}

// takeNamedLock is takeQueueLock's own-lock half, with no overlap to check.
func takeNamedLock(dir, name string) (*queueLock, bool, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, false, err
	}
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, false, err
	}
	held, err := takeOwnLock(f)
	if err != nil || held {
		f.Close()
		return nil, held, err
	}
	return &queueLock{f: f}, false, nil
}

// dependabotReadyLines are the exit summary's lines for the green PRs the
// pass found: merging them is a person's call.
func dependabotReadyLines(ready []dependabotPR) []summaryLine {
	lines := make([]summaryLine, 0, len(ready))
	for _, p := range ready {
		text := fmt.Sprintf("Dependabot PR %s — ready to merge", titled(p.number, cleanTitle(p.title)))
		if p.url != "" {
			text += ": " + p.url
		}
		lines = append(lines, summaryLine{sevTurn, text})
	}
	return lines
}
