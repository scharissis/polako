package main

// The write half of claims (docs/designs/shared-backlog.md, ticket 5): with
// claims on, a shift assigns itself and adds the `polako` label before it
// works an issue, then reads the claim back. The first assignment wins
// (claimHolder), so two shifts that pick one issue at once never both work it.
//
// polako adds and removes only itself, and never removes the label: after a
// lost race the label belongs to whoever won.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// errClaimLost is processIssue's exit when someone else holds the issue —
// assigned first in a race, or already by the time this shift read it. Not a
// park: the issue is theirs, and the drain picks again at once.
var errClaimLost = errors.New("someone else claimed this issue first, so it's theirs — no run started")

// errClaimWriteHeld is processIssue's exit when the claim couldn't be written
// or read back: no run starts on an issue nobody can see this shift holds.
// The drain waits a -poll and tries again (shift.claimHold); design, a
// one-issue verb, stops on it.
var errClaimWriteHeld = errors.New("polako couldn't claim the issue on GitHub, so no run was started — " +
	"check `gh auth status` and this account's access to the repository, then start it again")

// claimSettleDelay is how long a claim waits before reading itself back. The
// later of two writers always reads after its own write, which landed after
// the first writer's, so it sees both and backs off; the first writer needs to
// see nothing. The wait only covers GitHub's read-after-write lag, which is
// well under this (open question 5 in the design).
const claimSettleDelay = 2 * time.Second

// claimHoldLimit is how many failed claims in a row the drain waits out
// before it stops the shift — the same count authHoldLimit uses for a fetch.
const claimHoldLimit = 3

// claimRead is one fresh read of an issue's claim.
type claimRead struct {
	issue ghIssue
	view  claimView
}

func (c claimRead) mine() bool { return c.view.mine(c.issue) }

func (c claimRead) taken() (takenInfo, bool) { return c.view.taken(c.issue) }

// readClaim reads issue's assignees and labels, and — for two or more
// assignees under the label — who was assigned first.
func readClaim(ctx context.Context, cfg config, issue int) (claimRead, error) {
	n := strconv.Itoa(issue)
	out, err := retryRead(ctx, cfg, fmt.Sprintf("reading #%d's claim", issue), func() ([]byte, error) {
		return gh(ctx, cfg, "issue", "view", n, "--json", "number,assignees,labels")
	})
	if err != nil {
		return claimRead{}, err
	}
	var is ghIssue
	if err := json.Unmarshal(out, &is); err != nil {
		return claimRead{}, fmt.Errorf("parsing #%d's claim: %w", issue, err)
	}
	is.Number = issue
	v := claimView{on: true, viewer: cfg.claimsViewer}
	if len(is.Assignees) >= 2 && is.hasLabel(claimsLabel) {
		current := make([]string, len(is.Assignees))
		for i, a := range is.Assignees {
			current[i] = a.Login
		}
		holder, err := claimHolder(ctx, cfg, issue, current)
		if err != nil {
			return claimRead{}, err
		}
		v.holders = map[int]string{issue: holder}
	}
	return claimRead{issue: is, view: v}, nil
}

// claimIssue claims issue for this shift before any run works it. A no-op
// with claims off, on a dry run (no viewer), or when this account already
// holds it.
func claimIssue(ctx context.Context, cfg config, issue int) error {
	if !cfg.claims || cfg.claimsViewer == "" {
		return nil
	}
	before, err := readClaim(ctx, cfg, issue)
	if err != nil {
		return claimHeld(ctx, cfg, issue, "reading its claim", err)
	}
	if before.mine() {
		return nil
	}
	n := strconv.Itoa(issue)
	if t, ok := before.taken(); ok {
		if !t.byHand && t.holder != "" && before.assigned() {
			// Left on by an earlier attempt whose read-back hadn't settled.
			concede(ctx, cfg, issue, t)
		} else {
			cfg.logf("issue #%d: %s — leaving it alone", issue, takenRefs([]takenInfo{t}))
		}
		return errClaimLost
	}
	if _, err := gh(ctx, cfg, "issue", "edit", n, "--add-assignee", "@me", "--add-label", claimsLabel); err != nil {
		undoHalfClaim(ctx, cfg, issue)
		return claimHeld(ctx, cfg, issue, "assigning it", err)
	}
	if err := sleep(ctx, cfg.claimSettle); err != nil {
		return err
	}
	after, err := readClaim(ctx, cfg, issue)
	if err != nil {
		return claimHeld(ctx, cfg, issue, "reading its claim back", err)
	}
	if after.mine() {
		cfg.logf("issue #%d: claimed as %s", issue, cfg.claimsViewer)
		return nil
	}
	t, ok := after.taken()
	if !ok || t.byHand || t.holder == "" {
		// Neither mine nor plainly someone else's: GitHub hasn't shown the
		// whole write yet — the label, or the assignment events that say who
		// came first. Conceding would drop a claim that may well have won, and
		// with both racers conceding nobody would work it, so hold and read
		// again next pickup.
		return claimHeld(ctx, cfg, issue, "reading its claim back", errors.New("the claim isn't visible yet"))
	}
	concede(ctx, cfg, issue, t)
	return errClaimLost
}

// undoHalfClaim cleans up after a claim write that failed. gh applies the
// assignee and the label separately, so one can land without the other — and
// assigned without the label reads as working it by hand, which every shift,
// this one included, would skip for good. Best-effort: a write that landed
// whole is this account's, and the next pickup finds it so.
func undoHalfClaim(ctx context.Context, cfg config, issue int) {
	c, err := readClaim(ctx, cfg, issue)
	if err != nil || !c.assigned() || c.issue.hasLabel(claimsLabel) {
		return
	}
	if _, err := gh(ctx, cfg, "issue", "edit", strconv.Itoa(issue), "--remove-assignee", "@me"); err != nil {
		cfg.narrate(sevWarning, "issue #%d: the claim half landed — you're assigned without the %s label, "+
			"so every polako reads it as worked by hand. Unassign yourself, or add the label, by hand (%v)",
			issue, claimsLabel, err)
	}
}

// assigned reports whether this account is among the issue's assignees.
func (c claimRead) assigned() bool {
	return slices.ContainsFunc(c.issue.Assignees, func(a ghLogin) bool {
		return strings.EqualFold(a.Login, c.view.viewer)
	})
}

// concede is a lost claim: unassign this account only, and leave the label —
// it's the holder's now.
func concede(ctx context.Context, cfg config, issue int, t takenInfo) {
	if _, err := gh(ctx, cfg, "issue", "edit", strconv.Itoa(issue), "--remove-assignee", "@me"); err != nil {
		// Harmless left in place: the holder is whoever was assigned first,
		// and that isn't this account.
		cfg.narrate(sevWarning, "issue #%d: lost the claim to %s, and couldn't unassign %s (%v) — "+
			"unassign yourself by hand if you like; it stays theirs either way",
			issue, takenRefs([]takenInfo{t}), cfg.claimsViewer, err)
	}
	cfg.logf("issue #%d: %s was assigned first — it's theirs, picking another issue", issue, takenRefs([]takenInfo{t}))
}

// claimHeld logs a claim step that failed and returns errClaimWriteHeld, or
// the context's own error when the failure was a Ctrl+C.
func claimHeld(ctx context.Context, cfg config, issue int, step string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	cfg.narrate(sevWarning, "issue #%d: claim failed %s (%v)", issue, step, err)
	return errClaimWriteHeld
}

// claimHold is the drain's answer to errClaimWriteHeld, the same shape as
// authHold: nothing ran and nothing parked, so the pickup is tried again after
// a -poll — until claimHoldLimit in a row, when GitHub refusing every claim
// is no longer a blip.
func (s *shift) claimHold(ctx context.Context, issue int) error {
	s.claimStreak++
	if s.claimStreak >= claimHoldLimit {
		return fmt.Errorf("claiming an issue failed at %s in a row: %w",
			plural(s.claimStreak, "pickup"), errClaimWriteHeld)
	}
	s.cfg.narrate(sevWarning, "issue #%d: no run started and nothing parked, since the claim didn't land — "+
		"trying the pickup again in %s (%d of %d before the shift stops)",
		issue, s.cfg.poll, s.claimStreak, claimHoldLimit)
	return sleep(ctx, s.cfg.poll)
}

// designClaimRefusal is design's check of the issue it was named: one someone
// else holds is refused, naming the command that takes it over. nil with
// claims off, or when the issue is free or already this account's.
func designClaimRefusal(ctx context.Context, cfg config, issue int) error {
	if !cfg.claims || cfg.claimsViewer == "" {
		return nil
	}
	c, err := readClaim(ctx, cfg, issue)
	if err != nil {
		return fmt.Errorf("could not read who holds #%d: %w", issue, err)
	}
	t, ok := c.taken()
	if !ok {
		return nil
	}
	return fmt.Errorf("issue #%d is claimed: %s. %s", issue, takenRefs([]takenInfo{t}), takeOverHint(t, cfg.claimsViewer))
}

// takeOverHint is the command that hands a taken issue to this account's
// polako. Assigned by hand to you alone, adding the label is enough.
func takeOverHint(t takenInfo, viewer string) string {
	n := strconv.Itoa(t.number)
	if t.byHand && len(t.assignees) == 1 && strings.EqualFold(t.assignees[0], viewer) {
		return fmt.Sprintf("You're working it by hand — `gh issue edit %s --add-label %s` hands it to your polako", n, claimsLabel)
	}
	// Every other assignee, as status's hand-over line does: one assigned
	// before you would otherwise still hold the claim after it.
	var remove []string
	for _, a := range t.assignees {
		if !strings.EqualFold(a, viewer) {
			remove = append(remove, a)
		}
	}
	cmd := fmt.Sprintf("gh issue edit %s --remove-assignee %s --add-assignee @me", n, strings.Join(remove, ","))
	if t.byHand {
		cmd += " --add-label " + claimsLabel
	}
	return "To take it over, ask them first, then `" + cmd + "`"
}
