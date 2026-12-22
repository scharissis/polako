package main

// The queue's half of claims (docs/designs/done/shared-backlog.md, ticket 4): with
// claims on, an issue someone else holds is taken, and never worked. An issue
// assigned with the `polako` label belongs to its claim holder's polako; one
// assigned without it is being worked by hand, by whoever it is assigned to —
// you included, so assigning yourself is how you keep your own polako off an
// issue. The issues you hold come first, so a restarted shift finishes its own
// issue before starting another, and assigning is how a lead routes one.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// claimView is what the queue sort needs to know about claims. The zero value
// is claims off: nothing is taken, nothing is mine.
type claimView struct {
	on     bool
	viewer string
	// holders is the claim holder of each labelled issue with two or more
	// assignees, read off its events (claimHolder). An issue missing here
	// whose events wouldn't read has no known holder, and is taken.
	holders map[int]string
}

// takenInfo is one issue someone else holds.
type takenInfo struct {
	number int
	// holder is the account whose polako holds it, or "" when byHand or when
	// the holder couldn't be read.
	holder    string
	assignees []string
	// byHand is an issue assigned without the `polako` label: a person is
	// working it, and no polako touches it.
	byHand bool
	// awaiting is awaiting-answer on top: anyone can reply, so status still
	// says so.
	awaiting bool
}

// holder is the issue's claim holder: its only assignee, or the one GitHub
// assigned first. "" for an unassigned issue, or one whose events didn't read.
func (c claimView) holder(is ghIssue) string {
	switch len(is.Assignees) {
	case 0:
		return ""
	case 1:
		return is.Assignees[0].Login
	}
	return c.holders[is.Number]
}

// taken reports whether is belongs to someone else.
func (c claimView) taken(is ghIssue) (takenInfo, bool) {
	if !c.on || len(is.Assignees) == 0 {
		return takenInfo{}, false
	}
	t := takenInfo{number: is.Number, awaiting: is.hasLabel(awaitingAnswerLabel)}
	for _, a := range is.Assignees {
		t.assignees = append(t.assignees, a.Login)
	}
	if !is.hasLabel(claimsLabel) {
		t.byHand = true
		return t, true
	}
	t.holder = c.holder(is)
	if t.holder != "" && strings.EqualFold(t.holder, c.viewer) {
		return takenInfo{}, false
	}
	// Holder first, so a reader sees who has it before who else is on it.
	if i := slices.Index(t.assignees, t.holder); i > 0 {
		t.assignees = append(append([]string{t.holder}, t.assignees[:i]...), t.assignees[i+1:]...)
	}
	return t, true
}

// mine reports whether this account holds is's claim.
func (c claimView) mine(is ghIssue) bool {
	if !c.on || c.viewer == "" || !is.hasLabel(claimsLabel) {
		return false
	}
	return strings.EqualFold(c.holder(is), c.viewer)
}

// resolveClaims builds the claimView a listing sorts under. With claims off
// it is the zero view and costs nothing. With claims on, only a labelled
// issue with two or more assignees costs a read — its events — so adding a
// second person to an issue never strands it with nobody holding it.
func resolveClaims(ctx context.Context, cfg config, issues []ghIssue) (claimView, error) {
	if !cfg.claims {
		return claimView{}, nil
	}
	v := claimView{on: true, viewer: cfg.claimsViewer}
	for _, is := range issues {
		if len(is.Assignees) < 2 || !is.hasLabel(claimsLabel) {
			continue
		}
		current := make([]string, len(is.Assignees))
		for i, a := range is.Assignees {
			current[i] = a.Login
		}
		holder, err := claimHolder(ctx, cfg, is.Number, current)
		if err != nil {
			if ctx.Err() != nil {
				return claimView{}, ctx.Err()
			}
			// Left unresolved, the issue reads as taken: skipping an issue
			// this pass costs less than two shifts working it.
			cfg.narrate(sevWarning, "Could not read who claimed #%d first (%v) — leaving it alone this pass",
				is.Number, err)
			continue
		}
		if v.holders == nil {
			v.holders = map[int]string{}
		}
		v.holders[is.Number] = holder
	}
	return v, nil
}

// issueEvent is the part of one issue event claimHolder reads.
type issueEvent struct {
	ID        int64   `json:"id"`
	Event     string  `json:"event"`
	Assignee  ghLogin `json:"assignee"`
	Label     ghLabel `json:"label"`
	CreatedAt string  `json:"created_at"`
}

// claimHolder is which of current GitHub assigned first, read off the
// issue's events. Ordered by event id, not by date: ids only ever increase,
// so two assignments in the same second still come back in the order GitHub
// applied them. An unassign drops an earlier assignment, so someone removed
// and added back queues behind whoever stayed on. "" when no event names any
// current assignee.
func claimHolder(ctx context.Context, cfg config, issue int, current []string) (string, error) {
	out, err := readIssueEvents(ctx, cfg, issue)
	if err != nil {
		return "", err
	}
	return holderFromEvents(out, issue, current)
}

// readIssueEvents is the issue's whole events list, as `--paginate` prints it.
func readIssueEvents(ctx context.Context, cfg config, issue int) ([]byte, error) {
	path := fmt.Sprintf("repos/{owner}/{repo}/issues/%d/events?per_page=100", issue)
	return retryRead(ctx, cfg, fmt.Sprintf("reading #%d's events", issue), func() ([]byte, error) {
		return gh(ctx, cfg, "api", path, "--paginate")
	})
}

// decodeEvents parses a `--paginate` events payload, oldest first by id.
func decodeEvents(out []byte, issue int) ([]issueEvent, error) {
	var events []issueEvent
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var page []issueEvent
		if err := dec.Decode(&page); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("parsing #%d's events: %w", issue, err)
		}
		events = append(events, page...)
	}
	slices.SortFunc(events, func(a, b issueEvent) int { return cmp.Compare(a.ID, b.ID) })
	return events, nil
}

// holderFromEvents is claimHolder on an already-read `--paginate` payload.
func holderFromEvents(out []byte, issue int, current []string) (string, error) {
	events, err := decodeEvents(out, issue)
	if err != nil {
		return "", err
	}
	assignedAt := map[string]int64{}
	for _, e := range events {
		login := strings.ToLower(e.Assignee.Login)
		switch e.Event {
		case "assigned":
			assignedAt[login] = e.ID
		case "unassigned":
			delete(assignedAt, login)
		}
	}
	holder, first := "", int64(0)
	for _, who := range current {
		if id, ok := assignedAt[strings.ToLower(who)]; ok && (holder == "" || id < first) {
			holder, first = who, id
		}
	}
	return holder, nil
}

// mineFirst is the claims pickNext puts ahead of the queue: none under
// -strict-order, where one behind a flagged issue would jump it.
func (q issueQueues) mineFirst(cfg config) []int {
	if cfg.strictOrder {
		return nil
	}
	return q.mine
}

// pickNext is the drain's pick, the lowest issue in the first of these that
// has one: the issues this account holds, one with an open PR (openPR,
// openpr.go) before the rest of the queue, then everyone's, the same way.
// With claims off mine is empty.
func pickNext(queue, openPR, mine []int, skip map[int]bool) int {
	held := func(ns []int) []int {
		return slices.DeleteFunc(slices.Clone(ns), func(n int) bool { return !slices.Contains(mine, n) })
	}
	for _, from := range [][]int{held(openPR), held(queue), openPR, queue} {
		if n := pickLowest(from, skip); n != 0 {
			return n
		}
	}
	return 0
}

// takenByHand reports whether issue is taken and worked by hand.
func takenByHand(taken []takenInfo, issue int) bool {
	return slices.ContainsFunc(taken, func(t takenInfo) bool { return t.number == issue && t.byHand })
}

// takenRefs renders taken issues for a log line or a status row:
// "#12 (alice), #13 (bob, carol), #14 (dave, by hand)".
func takenRefs(taken []takenInfo) string {
	refs := make([]string, len(taken))
	for i, t := range taken {
		refs[i] = fmt.Sprintf("#%d (%s)", t.number, takenNote(t))
	}
	return strings.Join(refs, ", ")
}

// takenNote is who holds a taken issue: "bob, carol" or "dave, by hand".
func takenNote(t takenInfo) string {
	who := strings.Join(t.assignees, ", ")
	if t.byHand {
		who += ", by hand"
	}
	return who
}
