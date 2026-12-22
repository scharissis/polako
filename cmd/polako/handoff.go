package main

// Stepping back (docs/designs/done/shared-backlog.md, ticket 6): reassigning an
// issue on GitHub is how a team hands it over. The old shift notices before
// its next run, or before its next fix run on an open PR, pushes what it has
// and stops. The new owner waits a minute before its first run when the
// branch is already on origin, so the old shift has time to push.
//
// A run already going when the issue is reassigned finishes first: stopping
// it mid-flight could kill it while it opens its PR, and one wasted run is
// the most it costs.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// errHandedOff is processIssue's exit when this shift no longer holds the
// claim: unassigned, the `polako` label taken off, or someone else assigned
// first. Not a park — the issue is someone else's now.
var errHandedOff = errors.New("the issue was handed over to someone else on GitHub, so this shift stepped back")

// handOverGraceDelay is how long a new owner waits, from its claim, before the
// first run on a branch that's already on origin. The old shift notices at its
// next full check, within -poll, so this covers the push that follows, not the
// noticing.
const handOverGraceDelay = time.Minute

// claimMoved reports whether this account no longer holds issue's claim.
func claimMoved(ctx context.Context, cfg config, issue int) (bool, error) {
	c, err := readClaim(ctx, cfg, issue)
	if err != nil {
		return false, err
	}
	return !c.mine(), nil
}

// handedOff is the issue loop's step back: push what's here, clean up what's
// safe to, say so, and record the outcome.
func (r *issueLoop) handedOff(prNumber int) error {
	did := stepBack(r.ctx, r.cfg, r.issue)
	r.cfg.narrate(sevWarning, "Issue #%d was handed over on GitHub — stepping back: %s", r.issue, did)
	r.terminal(prNumber, issueHandedOff, "")
	return errHandedOff
}

// stepBackFromPutDown steps back from each issue this shift put down for an
// answer that someone else holds now. A taken issue is never picked, so
// processIssue — where every other step back happens — would never see it,
// and the summary would go on calling it this shift's to wait on.
func (s *shift) stepBackFromPutDown(ctx context.Context, taken []takenInfo) {
	for _, t := range taken {
		st := s.states[t.number]
		if st == nil || !st.awaiting {
			continue
		}
		r := &issueLoop{ctx: ctx, cfg: s.cfg, issue: t.number, st: st, tally: &st.tally}
		_ = r.handedOff(0)
		_ = s.handleOutcome(ctx, t.number, st, errHandedOff) // never fatal for errHandedOff
	}
}

// pickSkip is s.skip plus the issues this shift stepped back from, less any
// assigned back to this account since.
func (s *shift) pickSkip(mine []int) map[int]bool {
	if len(s.handedOff) == 0 {
		return s.skip
	}
	skip := maps.Clone(s.skip)
	for n := range s.handedOff {
		if slices.Contains(mine, n) {
			delete(s.handedOff, n)
			continue
		}
		skip[n] = true
	}
	return skip
}

// stepBack pushes the issue branch's unpushed commits, then removes its
// worktree and local branch if nothing would be lost. Left in place, a stale
// local branch is what the skill would build on if the issue ever came back,
// and its push would fail. Best-effort, like budgetPark's push: it returns
// what it did, for the log.
func stepBack(ctx context.Context, cfg config, issue int) string {
	w := inspectLeftWork(ctx, cfg, issue)
	if _, err := git(ctx, cfg, "rev-parse", "--verify", "-q", "refs/heads/"+w.branch); err != nil {
		return "no local branch to clean up"
	}
	if foreignBranch(ctx, cfg, w.branch) {
		return "left its branch alone: it came from someone else's PR"
	}
	var did []string
	if w.commits > 0 && !w.pushed && behindOrigin(ctx, cfg, w.branch) {
		// Someone moved origin's branch past ours — the new owner, or
		// update-branch — so every commit here is already there.
		w.pushed = true
	}
	if w.commits > 0 && !w.pushed {
		if _, err := git(ctx, cfg, "push", "origin", w.branch); err != nil {
			return fmt.Sprintf("couldn't push %s (%v), so its commits are only on this machine — "+
				"push them by hand (`git push origin %s`) for the new owner", w.branch, err, w.branch)
		}
		w.pushed = true
		did = append(did, "pushed "+w.branch)
	}
	if why := keepReason(cfg, w); why != "" {
		return strings.Join(append(did, "left "+why), "; ")
	}
	if w.path != "" {
		// --force only past keepReason, which already discounts the skill's
		// own PLAN.md and scratch — what a plain remove would refuse.
		if _, err := git(ctx, cfg, "worktree", "remove", "--force", w.path); err != nil {
			return strings.Join(append(did, fmt.Sprintf("couldn't remove its worktree %s (%v)", w.path, err)), "; ")
		}
	}
	// -D: the branch isn't merged, but every commit on it is on origin, or it
	// has none past the default branch.
	if _, err := git(ctx, cfg, "branch", "-D", w.branch); err != nil {
		return strings.Join(append(did, fmt.Sprintf("couldn't delete local branch %s (%v)", w.branch, err)), "; ")
	}
	if w.path != "" {
		return strings.Join(append(did, "removed its worktree and local branch"), "; ")
	}
	return strings.Join(append(did, "deleted local branch "+w.branch), "; ")
}

// behindOrigin reports whether branch's tip is already in its remote-tracking
// ref's history.
func behindOrigin(ctx context.Context, cfg config, branch string) bool {
	_, err := git(ctx, cfg, "merge-base", "--is-ancestor", branch, "refs/remotes/origin/"+branch)
	return err == nil
}

// keepReason is why stepBack leaves the worktree and branch alone, or "".
func keepReason(cfg config, w leftWork) string {
	switch {
	case w.unreadable:
		return "its worktree alone: it couldn't be read for uncommitted work"
	case w.dirty > 0:
		return fmt.Sprintf("its worktree at %s alone: it has uncommitted changes in %s", w.path, plural(w.dirty, "file"))
	case !w.counted:
		return "its branch alone: it couldn't be compared with the default branch"
	case w.commits > 0 && !w.pushed:
		return "its branch alone: it has commits not on origin"
	case w.path != "" && samePath(w.path, cfg.dir):
		return "its worktree alone: it's the checkout polako runs from"
	}
	return ""
}

// handOverWait is the new owner's half: with the issue's branch already on
// origin and this account's claim under handOverGrace old, wait out the rest
// before the first run, so the old shift can push. A claim whose age won't
// read waits nothing — the wait is a courtesy, and one wasted run the worst
// case without it.
func handOverWait(ctx context.Context, cfg config, issue int, branch string) error {
	if cfg.handOverGrace <= 0 {
		return nil
	}
	if _, err := git(ctx, cfg, "rev-parse", "--verify", "-q", "refs/remotes/origin/"+branch); err != nil {
		return nil
	}
	at, err := claimedAt(ctx, cfg, issue)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		cfg.detailf("Issue #%d: couldn't read when it was claimed (%v) — not waiting", issue, err)
		return nil
	}
	d := handOverDelay(at, time.Now(), cfg.handOverGrace)
	if d <= 0 {
		return nil
	}
	cfg.logf("Issue #%d: %s is already on origin and your claim is new — waiting %s so its last holder's shift can push",
		issue, branch, dur(d))
	return sleep(ctx, d)
}

// handOverDelay is how much of grace is left since claimedAt. Zero for an
// unknown time, and never more than grace: claimedAt is GitHub's clock and now
// this machine's, and a local clock running behind must not stretch the wait.
func handOverDelay(claimedAt, now time.Time, grace time.Duration) time.Duration {
	if claimedAt.IsZero() {
		return 0
	}
	return min(max(claimedAt.Add(grace).Sub(now), 0), grace)
}

// claimedAt is when GitHub last assigned this account to issue, off the
// issue's events. Zero when no standing assignment of it is listed.
func claimedAt(ctx context.Context, cfg config, issue int) (time.Time, error) {
	out, err := readIssueEvents(ctx, cfg, issue)
	if err != nil {
		return time.Time{}, err
	}
	events, err := decodeEvents(out, issue)
	if err != nil {
		return time.Time{}, err
	}
	return standingAssignment(events, cfg.claimsViewer), nil
}

// standingAssignment is the time of who's standing assignment in events: the
// last `assigned` event naming them with no `unassigned` after it.
func standingAssignment(events []issueEvent, who string) time.Time {
	var at time.Time
	for _, e := range slices.Backward(events) {
		if !strings.EqualFold(e.Assignee.Login, who) {
			continue
		}
		if e.Event == "assigned" {
			at, _ = time.Parse(time.RFC3339, e.CreatedAt)
		}
		break
	}
	return at
}
