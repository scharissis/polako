package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// answerUpdateBranch is supervisePR's update of a BEHIND PR:
// `api -X PUT repos/{owner}/{repo}/pulls/N/update-branch -f
// expected_head_sha=SHA`. GitHub answers 202 and merges the base in; here
// that turns the PR CLEAN. A stale sha or RefuseUpdate gets GitHub's 422.
func answerUpdateBranch(st *ghState, args []string) (out string, changed bool, code int) {
	var path, sha string
	for i, a := range args {
		if strings.HasSuffix(a, "/update-branch") {
			path = a
		}
		if a == "-f" && i+1 < len(args) {
			sha, _ = strings.CutPrefix(args[i+1], "expected_head_sha=")
		}
	}
	if !slices.Contains(args, "PUT") {
		fmt.Fprintf(os.Stderr, "fake gh: update-branch wants -X PUT\n")
		return "", false, 1
	}
	_, rest, _ := strings.Cut(path, "/pulls/")
	num, _, _ := strings.Cut(rest, "/")
	for _, pr := range st.PRs {
		if strconv.Itoa(pr.Number) != num {
			continue
		}
		if pr.FlakyUpdate > 0 {
			pr.FlakyUpdate--
			fmt.Fprintf(os.Stderr, "gh: Bad Gateway (HTTP 502)\n")
			return "", true, 1
		}
		if pr.RefuseUpdate || sha != pr.Head {
			fmt.Fprintf(os.Stderr, "gh: expected head sha didn't match current head ref. (HTTP 422)\n")
			return "", false, 1
		}
		pr.MergeState = "CLEAN"
		return `{"message":"Updating pull request branch."}`, true, 0
	}
	fmt.Fprintf(os.Stderr, "gh: Not Found (HTTP 404)\n")
	return "", false, 1
}

// superviseBehind waits out one PR in the given merge state until it merges
// on the third poll, and hands back every update-branch call gh saw and the
// shift log.
func superviseBehind(t *testing.T, pr *fakePR) ([]string, string) {
	t.Helper()
	log := captureLog(t)
	pr.Number, pr.State, pr.Mergeable, pr.Head = 9, "OPEN", "MERGEABLE", "abc123"
	pr.Checks, pr.MergeOnRead = []string{"SUCCESS"}, 3
	cfg, _ := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		PRs:    map[string]*fakePR{"issue-1": pr},
	})
	ghLog := filepath.Join(t.TempDir(), "gh.log")
	setFakeEnv(&cfg, fakeGhLogEnv, ghLog)
	tally := issueTally{runs: 1}

	state, err := supervisePR(context.Background(), cfg, 1, 9, &issueState{}, &tally, runChoice{})
	if err != nil || state != "MERGED" {
		t.Fatalf("supervisePR = %q, %v; want the PR waited out to MERGED", state, err)
	}
	if tally.runs != 1 {
		t.Errorf("tally.runs = %d, want no run dispatched", tally.runs)
	}
	b, _ := os.ReadFile(ghLog)
	var updates []string
	for _, line := range strings.Split(string(b), "\n") {
		if strings.Contains(line, "update-branch") {
			updates = append(updates, line)
		}
	}
	return updates, log.String()
}

// A repo that requires up-to-date branches leaves a PR BEHIND after every
// merge. GitHub's own "Update branch" fixes that with no run, pinned to the
// head polako saw.
func TestSupervisePRUpdatesABehindBranch(t *testing.T) {
	t.Parallel()
	updates, _ := superviseBehind(t, &fakePR{MergeState: "BEHIND"})
	want := "api -X PUT repos/{owner}/{repo}/pulls/9/update-branch -f expected_head_sha=abc123"
	if len(updates) != 1 || updates[0] != want {
		t.Errorf("update-branch calls = %q, want exactly [%q]", updates, want)
	}
}

// Every other merge state is left alone, and so is a BEHIND PR still waiting
// on a required review: updating it would rerun CI after every merge for a
// PR nobody can merge yet.
func TestSupervisePRLeavesOtherMergeStatesAlone(t *testing.T) {
	t.Parallel()
	for _, pr := range []fakePR{
		{MergeState: "CLEAN"},
		{MergeState: "BLOCKED"},
		{MergeState: "UNKNOWN"},
		{MergeState: "BEHIND", ReviewDecision: "REVIEW_REQUIRED"},
		{MergeState: "BEHIND", ReviewDecision: "CHANGES_REQUESTED"},
	} {
		t.Run(pr.MergeState+"/"+pr.ReviewDecision, func(t *testing.T) {
			t.Parallel()
			if updates, _ := superviseBehind(t, &pr); len(updates) != 0 {
				t.Errorf("update-branch calls = %q, want none", updates)
			}
		})
	}
}

// Approved and behind is the case open question 2 was about: update it.
func TestSupervisePRUpdatesAnApprovedBehindBranch(t *testing.T) {
	t.Parallel()
	updates, _ := superviseBehind(t, &fakePR{MergeState: "BEHIND", ReviewDecision: "APPROVED"})
	if len(updates) != 1 {
		t.Errorf("update-branch calls = %q, want exactly one", updates)
	}
}

// A refused update is logged and the wait goes on — and isn't retried every
// poll against the same head.
func TestSupervisePRWaitsOnARefusedUpdate(t *testing.T) {
	t.Parallel()
	updates, log := superviseBehind(t, &fakePR{MergeState: "BEHIND", RefuseUpdate: true})
	if len(updates) != 1 {
		t.Errorf("update-branch calls = %q, want one per head, not one per poll", updates)
	}
	if !strings.Contains(log, "Updating PR #9's branch failed") {
		t.Errorf("log = %q, want the refusal reported", log)
	}
}

// A blip isn't a refusal: the next poll tries the same head again, and the
// update lands.
func TestSupervisePRRetriesAnUpdateThatHitABlip(t *testing.T) {
	t.Parallel()
	updates, _ := superviseBehind(t, &fakePR{MergeState: "BEHIND", FlakyUpdate: 1})
	if len(updates) != 2 {
		t.Errorf("update-branch calls = %q, want the 502 retried once", updates)
	}
}
