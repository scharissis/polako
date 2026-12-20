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
	// dependabotMaxPolls bounds the wait on one PR's checks. A suite still
	// running after this many -poll intervals is the next shift's to read,
	// not a reason to hold this one's exit.
	dependabotMaxPolls = 12
)

// dependabotView is one read of a Dependabot PR: whether a rebase was already
// asked for its head, and where its checks stand.
type dependabotView struct {
	state   string
	head    string
	checks  string
	failing []string
	// headAt is the newest commit's date; askedAt the newest trusted
	// `@dependabot rebase` comment's.
	headAt, askedAt time.Time
}

// asked reports a rebase already asked for this head. GitHub's own dates are
// the whole record, so a restarted shift reads the same answer: an ask newer
// than the newest commit covers that commit. Once Dependabot rebases, the
// head is newer than the ask, so the next shift asks once more; if nothing
// moved on the base, Dependabot leaves the head alone and that ask covers it
// for good.
func (v dependabotView) asked() bool {
	return !v.askedAt.IsZero() && v.askedAt.After(v.headAt)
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

func readDependabotView(ctx context.Context, cfg config, n int) (dependabotView, error) {
	raw, err := retryRead(ctx, cfg, fmt.Sprintf("reading Dependabot PR #%d", n), func() ([]byte, error) {
		return gh(ctx, cfg, "pr", "view", strconv.Itoa(n), "--json", "state,headRefOid,statusCheckRollup,commits,comments")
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
		HeadRefOid string      `json:"headRefOid"`
		Rollup     []checkNode `json:"statusCheckRollup"`
		Commits    []struct {
			CommittedDate string `json:"committedDate"`
		} `json:"commits"`
		Comments []prComment `json:"comments"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return dependabotView{}, fmt.Errorf("parsing Dependabot PR: %w", err)
	}
	v := dependabotView{state: p.State, head: p.HeadRefOid}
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

// freshenDependabotPR asks for a rebase unless this head has one, then waits
// for the checks to settle. settled is false when they never did within
// dependabotMaxPolls, or the PR stopped being open.
func freshenDependabotPR(ctx context.Context, cfg config, n int) (v dependabotView, settled bool, err error) {
	if v, err = readDependabotView(ctx, cfg, n); err != nil || v.state != "OPEN" {
		return v, false, err
	}
	prev := v.head
	if v.asked() {
		if v.settled(prev) {
			return v, true, nil
		}
	} else {
		if _, err := gh(ctx, cfg, "pr", "comment", strconv.Itoa(n), "--body", dependabotRebase); err != nil {
			return v, false, fmt.Errorf("asking Dependabot to rebase: %w", err)
		}
		cfg.logf("Dependabot PR #%d: asked Dependabot to rebase it", n)
	}
	for range dependabotMaxPolls {
		if err := pauseFor(ctx, cfg, fmt.Sprintf("waiting on Dependabot PR #%d's checks", n), cfg.poll); err != nil {
			return v, false, err
		}
		if v, err = readDependabotView(ctx, cfg, n); err != nil || v.state != "OPEN" {
			return v, false, err
		}
		if v.settled(prev) {
			return v, true, nil
		}
		prev = v.head
	}
	return v, false, nil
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
	for _, pr := range prs {
		v, settled, err := freshenDependabotPR(ctx, cfg, pr.number)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			cfg.narrate(sevWarning, "Dependabot PR #%d: %v — skipped this shift", pr.number, err)
		case v.state != "OPEN":
			cfg.logf("Dependabot PR #%d: no longer open", pr.number)
		case !settled:
			cfg.logf("Dependabot PR #%d: checks still %s after %s — left for the next shift",
				pr.number, v.checks, plural(dependabotMaxPolls, "poll"))
		case v.checks == checksPassing:
			s.dependabotReady = append(s.dependabotReady, pr)
			cfg.narrate(sevSuccess, "Dependabot PR #%d: checks passing — ready to merge", pr.number)
		case v.checks == checksFailing:
			cfg.narrate(sevWarning, "Dependabot PR #%d: checks failing (%s) — left for a human",
				pr.number, strings.Join(v.failing, ", "))
		default:
			cfg.narrate(sevWarning, "Dependabot PR #%d: checks %s — left for a human", pr.number, v.checks)
		}
	}
	return nil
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
