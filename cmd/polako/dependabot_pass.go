package main

// The Dependabot pass (docs/designs/should-we-add-dependabot-support-to.md,
// ticket 3): once a shift's queue empties, ask Dependabot to rebase each of
// its open PRs and wait on their checks, so the exit summary can name the
// green ones as ready to merge. Its whole write surface is one
// `@dependabot rebase` comment per head. It never calls updateBranch: a push
// by anyone but Dependabot makes Dependabot stop managing the PR.

import (
	"context"
	"encoding/json"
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

// dependabotView is one read of a Dependabot PR: whether a rebase was already
// asked for its head, and where its checks stand.
type dependabotView struct {
	state string
	// mergeable is GitHub's word for it; only CONFLICTING decides anything.
	// UNKNOWN is normal right after a push and reads as no conflict.
	mergeable string
	head      string
	base      string // the base branch's name
	checks    string
	failing   []string
	// headAt is the newest commit's date; askedAt the newest trusted
	// `@dependabot rebase` comment's.
	headAt, askedAt time.Time
}

// asked reports a rebase already asked for this head. GitHub's own dates are
// the whole record, so a restarted shift reads the same answer: an ask newer
// than the newest commit covers that commit. Once Dependabot rebases, the
// head is newer than the ask, so the next shift asks once more; if nothing
// moved on the base, Dependabot leaves the head alone and that ask covers it.
//
// Dates, not the head sha, because the sha needs a marker in the comment,
// and the comment is a command Dependabot parses. Dependabot only ever moves
// its branch with fresh commits, so a head dated before the ask is the head
// that was asked about.
func (v dependabotView) asked() bool {
	return !v.askedAt.IsZero() && v.askedAt.After(v.headAt)
}

// askDue reports that a rebase would do something: this head has no ask, or
// the base branch moved after the last one. baseAt zero, when GitHub couldn't
// say, falls back to the head alone.
func (v dependabotView) askDue(baseAt time.Time) bool {
	return !v.asked() || !v.askedAt.After(baseAt)
}

// settled reports checks that are done moving. No checks at all is settled
// only once the head has held still across a poll: right after a rebase
// nothing has registered against the new commit yet.
func (v dependabotView) settled(prevHead string) bool {
	switch v.checks {
	case checksPassing, checksFailing, checksHuman:
		return true
	case checksNone:
		return v.head == prevHead
	}
	return false
}

// answered reports checks that can be read as the rebased head's: Dependabot
// pushed since the last ask, or the ask has had dependabotAskGrace polls.
func (v dependabotView) answered(poll time.Duration, now time.Time) bool {
	return !v.asked() || now.Sub(v.askedAt) >= dependabotAskGrace*poll
}

func readDependabotView(ctx context.Context, cfg config, n int) (dependabotView, error) {
	raw, err := retryRead(ctx, cfg, fmt.Sprintf("reading Dependabot PR #%d", n), func() ([]byte, error) {
		return gh(ctx, cfg, "pr", "view", strconv.Itoa(n), "--json", "state,mergeable,headRefOid,baseRefName,statusCheckRollup,commits,comments")
	})
	if err != nil {
		return dependabotView{}, err
	}
	return parseDependabotView(raw)
}

// parseDependabotView counts an ask only from an OWNER, MEMBER or
// COLLABORATOR, the people Dependabot itself takes commands from, so a
// passer-by's comment can't hold a rebase back.
func parseDependabotView(raw []byte) (dependabotView, error) {
	var p struct {
		State      string      `json:"state"`
		Mergeable  string      `json:"mergeable"`
		HeadRefOid string      `json:"headRefOid"`
		BaseRef    string      `json:"baseRefName"`
		Rollup     []checkNode `json:"statusCheckRollup"`
		Commits    []struct {
			CommittedDate string `json:"committedDate"`
		} `json:"commits"`
		Comments []prComment `json:"comments"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return dependabotView{}, fmt.Errorf("parsing Dependabot PR: %w", err)
	}
	v := dependabotView{state: p.State, mergeable: p.Mergeable, head: p.HeadRefOid, base: p.BaseRef}
	v.checks, v.failing = classifyChecks(p.Rollup)
	for i, name := range v.failing {
		v.failing[i] = safeTitle(name)
	}
	for _, c := range p.Commits {
		if at, err := time.Parse(time.RFC3339, c.CommittedDate); err == nil && at.After(v.headAt) {
			v.headAt = at
		}
	}
	for _, c := range p.Comments {
		if !trustedReviewer(c.AuthorAssociation) || strings.TrimSpace(c.Body) != dependabotRebase {
			continue
		}
		if at, err := time.Parse(time.RFC3339, c.CreatedAt); err == nil && at.After(v.askedAt) {
			v.askedAt = at
		}
	}
	return v, nil
}

// dependabotWatch is one PR the pass is waiting on.
type dependabotWatch struct {
	pr   dependabotPR
	v    dependabotView
	prev string // the head at the read before v
	// justAsked is a v read before this shift's ask: it says nothing about
	// the rebase, so it can't settle the PR.
	justAsked bool
	done      bool
}

// askDependabot reads one PR and asks for a rebase unless this head has one.
// nil is nothing to wait on: the PR closed, or a read or the ask failed,
// which it says. The error is only ever Ctrl+C.
func askDependabot(ctx context.Context, cfg config, pr dependabotPR, bases map[string]time.Time) (*dependabotWatch, error) {
	v, err := readDependabotView(ctx, cfg, pr.number)
	if err != nil {
		return nil, dependabotSkip(ctx, cfg, pr.number, err)
	}
	if v.state != "OPEN" {
		cfg.logf("Dependabot PR #%d: no longer open", pr.number)
		return nil, nil
	}
	w := &dependabotWatch{pr: pr, v: v, prev: v.head}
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
			if (i > 0 || !w.justAsked) && w.v.settled(w.prev) && w.v.answered(cfg.poll, time.Now()) {
				s.reportDependabot(w)
				w.done = true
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
			v, err := readDependabotView(ctx, cfg, w.pr.number)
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

// reportDependabot says where one settled PR stands.
func (s *shift) reportDependabot(w *dependabotWatch) {
	cfg, n, v := s.cfg, w.pr.number, w.v
	switch {
	case v.mergeable == "CONFLICTING":
		// A rebase Dependabot couldn't do leaves the old head and its green
		// checks behind, and GitHub refuses the merge.
		cfg.narrate(sevWarning, "Dependabot PR #%d: has conflicts Dependabot couldn't resolve — left for a human", n)
	case v.checks == checksPassing:
		s.dependabotReady = append(s.dependabotReady, w.pr)
		cfg.narrate(sevSuccess, "Dependabot PR #%d: checks passing — ready to merge", n)
	case v.checks == checksFailing:
		cfg.narrate(sevWarning, "Dependabot PR #%d: checks failing (%s) — left for a human", n, strings.Join(v.failing, ", "))
	default:
		cfg.narrate(sevWarning, "Dependabot PR #%d: checks %s — left for a human", n, v.checks)
	}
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
	var ws []*dependabotWatch
	bases := map[string]time.Time{}
	for _, pr := range prs {
		w, err := askDependabot(ctx, cfg, pr, bases)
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
