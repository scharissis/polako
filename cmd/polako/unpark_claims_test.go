package main

// With claims on, a park comment from the issue's claim holder is trusted the
// way the operator's own is (issue #806). Anyone else's still isn't.

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// alicesPark is #12, parked by alice's shift: assigned to assignees in the
// order GitHub assigned them, labelled polako, with a park comment by author.
func alicesPark(author string, assignees ...string) map[string]*fakeIssue {
	return map[string]*fakeIssue{
		"12": {Open: true, Labels: []string{needsHumanLabel, claimsLabel}, Assignees: assignees, Comments: 1,
			Bodies:        map[int]string{1: parkCommentBody(12, "the run hit -max-issue-time", "", nil, parkBudget)},
			CommentLogins: map[int]string{1: author}},
	}
}

func readOnePark(t *testing.T, st *ghState) parkListItem {
	t.Helper()
	items, err := readParkedIssues(context.Background(), unparkCfg(t, st), 12, false)
	if err != nil {
		t.Fatalf("readParkedIssues: %v", err)
	}
	return findParkListItem(t, items, 12)
}

func TestUnparkTrustsTheClaimHoldersParkComment(t *testing.T) {
	t.Parallel()
	it := readOnePark(t, bobClaimsState(alicesPark("alice", "alice")))
	if it.category != parkBudget || !strings.Contains(it.reason, "max-issue-time") {
		t.Errorf("category %q, reason %q; want alice's park read like bob's own", it.category, it.reason)
	}
	if it.claimedBy != "alice" {
		t.Errorf("claimedBy = %q, want alice", it.claimedBy)
	}
	want := "claimed by alice — alice's shift picks it up once needs-human is off, or reassign it"
	if got := parkNextShift(it); !strings.HasPrefix(got, want) {
		t.Errorf("parkNextShift = %q, want it to start %q", got, want)
	}
}

// The claim line keeps what the holder's shift will then do: a closed PR
// parks theirs again, the same as ours.
func TestParkNextShiftClaimedKeepsTheWorkLine(t *testing.T) {
	t.Parallel()
	it := parkListItem{issue: 12, claimedBy: "alice",
		work: parkWork{read: true, prNumber: 5, prState: "CLOSED"}}
	got := parkNextShift(it)
	if !strings.HasSuffix(got, "; then it parks again — PR #5 is still closed") {
		t.Errorf("parkNextShift = %q, want the closed-PR line kept", got)
	}
	it.work = parkWork{}
	if got := parkNextShift(it); strings.Contains(got, "then it") {
		t.Errorf("parkNextShift = %q, want no work line when work wasn't read", got)
	}
}

// No shift works a design request, so a teammate's one names the verb.
func TestParkNextShiftClaimedDesignNamesTheVerb(t *testing.T) {
	t.Parallel()
	it := parkListItem{issue: 12, claimedBy: "alice", design: true}
	want := "claimed by alice — alice runs polako design -issue 12 once needs-human is off, or reassign it"
	if got := parkNextShift(it); got != want {
		t.Errorf("parkNextShift = %q, want %q", got, want)
	}
}

// With several assignees the holder is whoever GitHub assigned first; the
// second assignee's comment is not the holder's.
func TestUnparkTrustsOnlyTheFirstAssignee(t *testing.T) {
	t.Parallel()
	it := readOnePark(t, bobClaimsState(alicesPark("carol", "alice", "carol")))
	if it.category != "" {
		t.Errorf("category = %q, want none — carol doesn't hold the claim", it.category)
	}
	if it.claimedBy != "alice" {
		t.Errorf("claimedBy = %q, want alice", it.claimedBy)
	}
}

// Events that don't say who came first leave the holder unknown: the queue
// treats that as taken, so unpark mustn't read it as ours.
func TestUnparkUnknownHolderIsNotOurs(t *testing.T) {
	t.Parallel()
	issues := alicesPark("alice", "alice", "carol")
	issues["12"].EventsLag = true
	it := readOnePark(t, bobClaimsState(issues))
	if it.category != "" || it.claimedBy != "" {
		t.Errorf("category %q, claimedBy %q; want neither with no known holder", it.category, it.claimedBy)
	}
	if got := parkNextShift(it); !strings.HasPrefix(got, "claimed by one of alice, carol") {
		t.Errorf("parkNextShift = %q, want it to say the claim is someone else's", got)
	}
}

func TestUnparkIgnoresAParkCommentFromSomeoneNotHoldingTheClaim(t *testing.T) {
	t.Parallel()
	it := readOnePark(t, bobClaimsState(alicesPark("mallory", "alice")))
	if it.category != "" || strings.Contains(it.reason, "max-issue-time") {
		t.Errorf("category %q, reason %q; want it read as manual", it.category, it.reason)
	}
}

// Assigned without the polako label is someone working it by hand: no claim,
// so their comment isn't trusted and nothing says "claimed by".
func TestUnparkByHandIsNoClaim(t *testing.T) {
	t.Parallel()
	issues := alicesPark("alice", "alice")
	issues["12"].Labels = []string{needsHumanLabel}
	it := readOnePark(t, bobClaimsState(issues))
	if it.category != "" || it.claimedBy != "" {
		t.Errorf("category %q, claimedBy %q; want neither", it.category, it.claimedBy)
	}
}

func TestUnparkClaimsOffTrustsOnlyTheViewer(t *testing.T) {
	t.Parallel()
	st := bobClaimsState(alicesPark("alice", "alice"))
	st.LabelDescriptions = nil // a plain polako label: claims off
	it := readOnePark(t, st)
	if it.category != "" || it.claimedBy != "" {
		t.Errorf("category %q, claimedBy %q; want neither with claims off", it.category, it.claimedBy)
	}
	if strings.HasPrefix(parkNextShift(it), "claimed by") {
		t.Errorf("parkNextShift = %q, want no claim line with claims off", parkNextShift(it))
	}
}

// status reuses unpark's read, so alice's park gets its own needs-you clause
// there too, and mallory's doesn't.
func TestStatusTrustsTheClaimHoldersParkComment(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		author string
		want   bool
	}{{"alice", true}, {"mallory", false}} {
		cfg, _ := statusConfigFor(t, bobClaimsState(alicesPark(c.author, "alice")))
		snap, err := readStatus(context.Background(), cfg, statusNow)
		if err != nil {
			t.Fatalf("readStatus: %v", err)
		}
		got := needsYou(snap)
		clause := fmt.Sprintf("#12 %s:\n      polako unpark -apply 12", parkNeedsYouClause[parkBudget])
		if strings.Contains(got, clause) != c.want {
			t.Errorf("park by %s: needsYou = %q, want clause %q: %v", c.author, got, clause, c.want)
		}
	}
}

// A teammate's refused entries are theirs to grant: they stay off our rerun
// line, and the next step asks the holder.
func TestUnparkApplyLeavesATeammatesGrantsOffOurRerunLine(t *testing.T) {
	t.Parallel()
	issues := alicesPark("alice", "alice")
	issues["12"].Bodies[1] = parkCommentBody(12, "the run was refused `Bash(make:*)`", "", []string{"Bash(make:*)"}, parkPermission)
	st := bobClaimsState(issues)
	cfg := unparkCfg(t, st)
	items, err := readParkedIssues(context.Background(), cfg, 12, false)
	if err != nil {
		t.Fatalf("readParkedIssues: %v", err)
	}
	it := findParkListItem(t, items, 12)
	if want := "ask alice to grant them and rerun with -add-tools"; parkNextStep(it) != want {
		t.Errorf("parkNextStep = %q, want %q", parkNextStep(it), want)
	}
	if want := "ask alice to grant Bash(make:*)"; it.grantClause() != want {
		t.Errorf("grantClause = %q, want %q", it.grantClause(), want)
	}
	var out strings.Builder
	union := applyUnpark(context.Background(), nil, true, &out, report{}, cfg, items)
	if len(union) != 0 {
		t.Errorf("rerun union = %v, want alice's entries left off", union)
	}
}

// The holder's own issue reads as today: bob's park, bob's shift.
func TestUnparkOwnClaimSaysNothingNew(t *testing.T) {
	t.Parallel()
	it := readOnePark(t, bobClaimsState(alicesPark("bob", "bob")))
	if it.category != parkBudget || it.claimedBy != "" {
		t.Errorf("category %q, claimedBy %q; want bob's own park, unclaimed by others", it.category, it.claimedBy)
	}
}
