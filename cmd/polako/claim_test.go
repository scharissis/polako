package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// claimsDrainConfigAt is claimsDrainConfig keeping the fake state's path.
func claimsDrainConfigAt(t *testing.T, st *ghState) (config, string) {
	t.Helper()
	cfg, path := drainConfig(t, "stream", st)
	cfg.claims, cfg.claimsViewer = true, "bob"
	return cfg, path
}

// An unassigned issue: bob claims it with one write, and reads it back.
func TestClaimIssueClaimsAFreeIssue(t *testing.T) {
	t.Parallel()
	cfg, path := claimsDrainConfigAt(t, bobClaimsState(map[string]*fakeIssue{"12": {Open: true}}))
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)

	if err := claimIssue(context.Background(), cfg, 12); err != nil {
		t.Fatalf("claimIssue = %v, want nil", err)
	}
	is := finalGhState(t, path).Issues["12"]
	if !slices.Equal(is.Assignees, []string{"bob"}) || !slices.Contains(is.Labels, claimsLabel) {
		t.Errorf("issue #12 = assignees %v, labels %v; want bob and %s", is.Assignees, is.Labels, claimsLabel)
	}
	if got := ghCalls(t, calls, "issue edit 12 --add-assignee @me --add-label "+claimsLabel); got != 1 {
		t.Errorf("claim writes = %d, want 1", got)
	}
	if got := ghCalls(t, calls, "issue edit 12 --remove-assignee"); got != 0 {
		t.Errorf("a won claim unassigned itself")
	}
}

// Already bob's: nothing written.
func TestClaimIssueIsANoOpWhenYouHoldIt(t *testing.T) {
	t.Parallel()
	cfg := claimsDrainConfig(t, bobClaimsState(map[string]*fakeIssue{
		"12": {Open: true, Labels: []string{claimsLabel}, Assignees: []string{"bob"}},
	}))
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)

	if err := claimIssue(context.Background(), cfg, 12); err != nil {
		t.Fatalf("claimIssue = %v, want nil", err)
	}
	if got := ghCalls(t, calls, "issue edit"); got != 0 {
		t.Errorf("issue edits = %d, want none for a claim bob already holds", got)
	}
}

// Claims off: not one gh call.
func TestClaimIssueClaimsOffCallsNothing(t *testing.T) {
	t.Parallel()
	cfg, _ := drainConfig(t, "stream", &ghState{Issues: map[string]*fakeIssue{"12": {Open: true}}})
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)
	if err := claimIssue(context.Background(), cfg, 12); err != nil {
		t.Fatalf("claimIssue = %v, want nil", err)
	}
	if _, err := os.Stat(calls); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("claims off made gh calls (log stat: %v)", err)
	}
}

// A read-back that shows bob assigned but not yet the label is GitHub
// catching up, not a loss: hold, and keep the assignment.
func TestClaimIssueHoldsAnUnsettledReadBack(t *testing.T) {
	t.Parallel()
	cfg, path := claimsDrainConfigAt(t, bobClaimsState(map[string]*fakeIssue{"12": {Open: true, LabelLag: true}}))
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)

	if err := claimIssue(context.Background(), cfg, 12); !errors.Is(err, errClaimWriteHeld) {
		t.Fatalf("claimIssue = %v, want errClaimWriteHeld", err)
	}
	if got := ghCalls(t, calls, "issue edit 12 --remove-assignee"); got != 0 {
		t.Error("an unsettled claim was conceded")
	}
	if is := finalGhState(t, path).Issues["12"]; !slices.Equal(is.Assignees, []string{"bob"}) {
		t.Errorf("#12 assignees = %v, want bob kept", is.Assignees)
	}
}

// Both racers assigned, but the events don't say who came first yet: hold
// rather than concede, or both shifts would.
func TestClaimIssueHoldsWhenEventsLag(t *testing.T) {
	t.Parallel()
	cfg, _ := claimsDrainConfigAt(t, bobClaimsState(map[string]*fakeIssue{
		"12": {Open: true, RaceAssignee: "alice", EventsLag: true},
	}))
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)

	if err := claimIssue(context.Background(), cfg, 12); !errors.Is(err, errClaimWriteHeld) {
		t.Fatalf("claimIssue = %v, want errClaimWriteHeld", err)
	}
	if got := ghCalls(t, calls, "issue edit 12 --remove-assignee"); got != 0 {
		t.Error("conceded with no holder known")
	}
}

// A claim write that errors after assigning but before labelling would leave
// #12 reading as bob's by-hand issue, skipped by every shift for good. It is
// undone before the hold.
func TestClaimIssueUndoesAHalfLandedWrite(t *testing.T) {
	t.Parallel()
	st := bobClaimsState(map[string]*fakeIssue{"12": {Open: true, LabelLag: true}})
	st.FailWith = map[string]*fakeFailure{"issue edit": {Times: 1, Stderr: "HTTP 502", Apply: true}}
	cfg, path := claimsDrainConfigAt(t, st)

	if err := claimIssue(context.Background(), cfg, 12); !errors.Is(err, errClaimWriteHeld) {
		t.Fatalf("claimIssue = %v, want errClaimWriteHeld", err)
	}
	if is := finalGhState(t, path).Issues["12"]; len(is.Assignees) != 0 {
		t.Errorf("#12 assignees = %v, want the half claim undone", is.Assignees)
	}
}

// Alice already holds it by the time bob reads: no write at all.
func TestClaimIssueLeavesATakenIssueAlone(t *testing.T) {
	t.Parallel()
	for name, is := range map[string]*fakeIssue{
		"alice's polako": {Open: true, Labels: []string{claimsLabel}, Assignees: []string{"alice"}},
		"carol by hand":  {Open: true, Assignees: []string{"carol"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg := claimsDrainConfig(t, bobClaimsState(map[string]*fakeIssue{"12": is}))
			calls := filepath.Join(t.TempDir(), "gh-calls.log")
			setFakeEnv(&cfg, fakeGhLogEnv, calls)
			if err := claimIssue(context.Background(), cfg, 12); !errors.Is(err, errClaimLost) {
				t.Fatalf("claimIssue = %v, want errClaimLost", err)
			}
			if got := ghCalls(t, calls, "issue edit"); got != 0 {
				t.Errorf("issue edits = %d, want none on a taken issue", got)
			}
		})
	}
}

// The race: two shifts both see #1 free, alice's assignment lands first. Bob
// removes only himself, leaves the label, and works #2 at once — no park, no
// claude run on #1.
func TestDrainLosesAClaimRaceAndMovesOn(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	st := bobClaimsState(map[string]*fakeIssue{
		"1": {Open: true, RaceAssignee: "alice"},
		"2": {Open: true},
	})
	st.PRs = map[string]*fakePR{"issue-2": {Number: 9, State: "MERGED"}}
	cfg, path := claimsDrainConfigAt(t, st)
	args := watchClaudeArgs(t, &cfg)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain = %v", err)
	}
	st = finalGhState(t, path)
	one := st.Issues["1"]
	if !slices.Equal(one.Assignees, []string{"alice"}) {
		t.Errorf("#1 assignees = %v, want alice alone — bob removes only himself", one.Assignees)
	}
	if !slices.Contains(one.Labels, claimsLabel) || slices.Contains(one.Labels, needsHumanLabel) {
		t.Errorf("#1 labels = %v, want %s kept and no park", one.Labels, claimsLabel)
	}
	if !one.Open || st.Issues["2"].Open {
		t.Errorf("#1 open %v, #2 open %v; want #1 left open and #2 merged", one.Open, st.Issues["2"].Open)
	}
	if got := args(); len(got) != 0 {
		t.Errorf("claude ran %d times, want none: %v", len(got), got)
	}
	out := buf.String()
	for _, want := range []string{
		"issue #1: #1 (alice, bob) was assigned first — it's theirs, picking another issue",
		"issue #2: claimed as bob",
		"summary: 1 issue merged, 0 issues parked",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
}

// A claim write that fails starts no run; it is tried again after a -poll.
func TestDrainRetriesAFailedClaim(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	st := bobClaimsState(map[string]*fakeIssue{"1": {Open: true}})
	st.FailReads = map[string]int{"issue edit": 1}
	cfg, _ := claimsDrainConfigAt(t, st)
	cfg.once = true
	args := watchClaudeArgs(t, &cfg)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain = %v", err)
	}
	if got := args(); len(got) != 1 {
		t.Errorf("claude ran %d times, want once — after the retried claim", len(got))
	}
	out := buf.String()
	for _, want := range []string{"(1 of 3 before the shift stops)", "issue #1: claimed as bob"} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
	if strings.Index(out, "claimed as bob") < strings.Index(out, "1 of 3") {
		t.Error("claimed before the hold")
	}
}

// Three failed claims in a row stop the shift, with nothing parked and no run.
func TestDrainStopsAfterThreeFailedClaims(t *testing.T) {
	t.Parallel()
	st := bobClaimsState(map[string]*fakeIssue{"1": {Open: true}})
	st.FailReads = map[string]int{"issue edit": claimHoldLimit}
	cfg, path := claimsDrainConfigAt(t, st)
	args := watchClaudeArgs(t, &cfg)

	err := drain(context.Background(), cfg)
	if !errors.Is(err, errClaimWriteHeld) || !strings.Contains(err.Error(), "3 pickups in a row") {
		t.Fatalf("drain = %v, want the claim hold to stop the shift", err)
	}
	is := finalGhState(t, path).Issues["1"]
	if len(is.Assignees) != 0 || slices.Contains(is.Labels, needsHumanLabel) {
		t.Errorf("#1 = assignees %v, labels %v; want untouched", is.Assignees, is.Labels)
	}
	if got := args(); len(got) != 0 {
		t.Errorf("claude ran on an unclaimed issue: %v", got)
	}
}

// A claim that keeps failing holds back a new run, not the wait on a PR
// that's already open.
func TestDrainFailedClaimStillWaitsOnAnOpenPR(t *testing.T) {
	t.Parallel()
	st := bobClaimsState(map[string]*fakeIssue{"1": {Open: true}})
	st.PRs = map[string]*fakePR{"issue-1": {Number: 9, State: "MERGED"}}
	st.FailReads = map[string]int{"issue edit": claimHoldLimit}
	cfg, path := claimsDrainConfigAt(t, st)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain = %v, want the PR waited on to merge", err)
	}
	if finalGhState(t, path).Issues["1"].Open {
		t.Error("#1 still open — its PR should have been waited on")
	}
}

// design refuses an issue someone else holds, naming the take-over command.
func TestDesignRefusesAnIssueClaimedBySomeoneElse(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		is   *fakeIssue
		want string
	}{
		"alice's polako": {&fakeIssue{Open: true, Labels: []string{claimsLabel, designLabel}, Assignees: []string{"alice"}},
			"`gh issue edit 3 --remove-assignee alice --add-assignee @me`"},
		"bob by hand": {&fakeIssue{Open: true, Labels: []string{designLabel}, Assignees: []string{"bob"}},
			"`gh issue edit 3 --add-label " + claimsLabel + "`"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg := claimsDrainConfig(t, bobClaimsState(map[string]*fakeIssue{"3": c.is}))
			err := designClaimRefusal(context.Background(), cfg, 3)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("designClaimRefusal = %v, want it to name %s", err, c.want)
			}
		})
	}
	cfg := claimsDrainConfig(t, bobClaimsState(map[string]*fakeIssue{"3": {Open: true}}))
	if err := designClaimRefusal(context.Background(), cfg, 3); err != nil {
		t.Errorf("designClaimRefusal on a free issue = %v, want nil", err)
	}
}

// With claims on, -brief files its issue already claimed, and the run's own
// claim then finds it held and writes nothing.
func TestDesignBriefFilesItsIssueClaimed(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	st := bobClaimsState(nil)
	st.Labels = append(st.Labels, designLabel)
	cfg, path := designTestConfig(t, "design", st)
	cfg.dir = checkout
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)

	if err := runDesign(context.Background(), cfg, designOptions{brief: "a claims brief"}, io.Discard); err != nil {
		t.Fatalf("runDesign -brief: %v", err)
	}
	is := finalGhState(t, path).Issues["1"]
	if is == nil {
		t.Fatal("no issue filed")
	}
	if !slices.Equal(is.Assignees, []string{"bob"}) || !slices.Contains(is.Labels, claimsLabel) ||
		!slices.Contains(is.Labels, designLabel) {
		t.Errorf("filed issue = assignees %v, labels %v; want bob, %s and %s",
			is.Assignees, is.Labels, designLabel, claimsLabel)
	}
	if got := ghCalls(t, calls, "issue edit 1 --add-assignee"); got != 0 {
		t.Errorf("the run re-claimed an issue it filed claimed (%d writes)", got)
	}
}
