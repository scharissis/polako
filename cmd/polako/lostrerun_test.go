package main

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeRun is one Actions workflow run: its attempt number and status, what
// `api .../actions/runs/<id>` answers. An accepted re-run adds an attempt,
// which ends at once with no machine again, or turns the run's checks green
// when Starts is set.
type fakeRun struct {
	Attempt int    `json:"attempt"`
	Status  string `json:"status"` // "completed" when empty
	Starts  bool   `json:"starts"`
}

// answerActionsRun is rerunLost's two calls: the read, and the POST to
// rerun-failed-jobs, which GitHub refuses while the run is going.
func answerActionsRun(st *ghState, args []string) (out string, changed bool, code int) {
	path := args[slices.IndexFunc(args, func(a string) bool { return strings.Contains(a, "/actions/runs/") })]
	_, rest, _ := strings.Cut(path, "/actions/runs/")
	id, verb, _ := strings.Cut(rest, "/")
	run := st.Runs[id]
	if run == nil {
		fmt.Fprintln(os.Stderr, "gh: Not Found (HTTP 404)")
		return "", false, 1
	}
	status := run.Status
	if status == "" {
		status = "completed"
	}
	if !slices.Contains(args, "POST") {
		return fmt.Sprintf(`{"id":%s,"status":%q,"run_attempt":%d}`, id, status, run.Attempt), false, 0
	}
	if verb != "rerun-failed-jobs" {
		fmt.Fprintf(os.Stderr, "fake gh: unhandled POST %q\n", path)
		return "", false, 1
	}
	if status != "completed" {
		fmt.Fprintln(os.Stderr, "gh: This workflow is already running (HTTP 403)")
		return "", false, 1
	}
	run.Attempt++
	if run.Starts {
		for _, pr := range st.PRs {
			for i, c := range pr.Checks {
				if name, _, ok := strings.Cut(c, ":"); ok && strings.Contains(c, "@"+id+"/") {
					pr.Checks[i] = name + ":SUCCESS"
				}
			}
		}
	}
	return "{}", true, 0
}

const (
	rerunCall  = "api -X POST repos/{owner}/{repo}/actions/runs/"
	notAllowed = "gh: Resource not accessible by personal access token (HTTP 403)"
)

// lostState is one open PR whose mac check never got a machine, merged on
// the sixth poll.
func lostState(runs map[string]*fakeRun, checks ...string) *ghState {
	if len(checks) == 0 {
		checks = []string{"lint:SUCCESS", "mac:CANCELLED@123/70"}
	}
	return &ghState{
		Runs: runs,
		Jobs: map[string]string{"70": lostJob(70, "cancelled"), "71": lostJob(71, "failure"),
			"72": lostJob(72, "cancelled"), "80": ranJob(80, "cancelled")},
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		PRs: map[string]*fakePR{"issue-1": {Number: 12, State: "OPEN", Mergeable: "MERGEABLE",
			Head: "abc123", Checks: checks, MergeOnRead: 6}},
	}
}

// drainLost waits that PR out and hands back the log and the gh calls made.
func drainLost(t *testing.T, st *ghState) (out, calls string) {
	t.Helper()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "fixci", st)
	calls = logGhCalls(t, &cfg)
	args := watchClaudeArgs(t, &cfg)
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if got := args(); len(got) != 0 {
		t.Errorf("sent %d runs at a job that never started", len(got))
	}
	return buf.String(), calls
}

func wantOnce(t *testing.T, out, want string) {
	t.Helper()
	if n := strings.Count(out, want); n != 1 {
		t.Errorf("log says %q %d times, want once\ngot:\n%s", want, n, out)
	}
}

func TestDrainRerunsAJobThatNeverStarted(t *testing.T) {
	t.Parallel()
	out, calls := drainLost(t, lostState(map[string]*fakeRun{"123": {Attempt: 1, Starts: true}}))
	if n := ghCalls(t, calls, rerunCall+"123/rerun-failed-jobs"); n != 1 {
		t.Errorf("asked for the re-run %d times, want once", n)
	}
	wantOnce(t, out, "GitHub never started mac on PR #12 — asking it to run it again (1 of 3)")
	wantOnce(t, out, "PR #12 still open: GitHub never started mac — a re-run is on its way, no conflicts")
	if !strings.Contains(out, "PR #12 still open: checks passing") {
		t.Errorf("never saw the re-run go green\ngot:\n%s", out)
	}
	if strings.Contains(out, "gh run rerun") {
		t.Errorf("told a person to re-run what polako had\ngot:\n%s", out)
	}
}

// GitHub's own attempt number is the count, so a shift restarted part-way
// asks only for what's left of the three.
func TestDrainStopsRerunningAtTheLimitAcrossARestart(t *testing.T) {
	t.Parallel()
	for attempt, want := range map[int]int{1: 3, 3: 1, 4: 0, 9: 0} {
		t.Run(fmt.Sprintf("attempt %d", attempt), func(t *testing.T) {
			t.Parallel()
			out, calls := drainLost(t, lostState(map[string]*fakeRun{"123": {Attempt: attempt}}))
			if n := ghCalls(t, calls, rerunCall); n != want {
				t.Errorf("asked %d times, want %d", n, want)
			}
			wantOnce(t, out, fmt.Sprintf("GitHub never started mac on PR #12, and that run is on attempt %d — not asking again. "+
				"`gh run view 123 --web` shows why; once that's sorted, run it again: `gh run rerun 123 --failed`", max(attempt, 4)))
		})
	}
}

// A workflow or a person may ask first. The run's own status says so, or,
// asked in between, GitHub's refusal does.
func TestDrainWaitsOnARunAlreadyGoingAgain(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		run   fakeRun
		fail  *fakeFailure
		posts int
	}{
		"seen going":         {run: fakeRun{Attempt: 2, Status: "queued"}},
		"past the limit":     {run: fakeRun{Attempt: 7, Status: "in_progress"}},
		"refused as running": {run: fakeRun{Attempt: 1}, fail: &fakeFailure{Times: 9, Stderr: "gh: This workflow is already running (HTTP 403)"}, posts: 5},
		// The write lands but the answer is a refusal in other words.
		"refused, yet moved": {run: fakeRun{Attempt: 1, Starts: true}, fail: &fakeFailure{Times: 1, Apply: true, Stderr: "gh: Nope (HTTP 403)"}, posts: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := lostState(map[string]*fakeRun{"123": &tc.run})
			if tc.fail != nil {
				st.FailWith = map[string]*fakeFailure{"api rerun": tc.fail}
			}
			out, calls := drainLost(t, st)
			if n := ghCalls(t, calls, rerunCall); n != tc.posts {
				t.Errorf("asked %d times, want %d", n, tc.posts)
			}
			if !strings.Contains(out, "a re-run is on its way") || strings.Contains(out, "gh run rerun") || strings.Contains(out, "won't let") {
				t.Errorf("want the wait kept, and nobody told to act\ngot:\n%s", out)
			}
		})
	}
}

func TestDrainSaysOnceWhenItMayNotRerun(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		call  string
		posts int
	}{"the write": {"api rerun", 1}, "even the read": {"api run", 0}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := lostState(map[string]*fakeRun{"123": {Attempt: 1}})
			st.FailWith = map[string]*fakeFailure{tc.call: {Times: 99, Stderr: notAllowed}}
			out, calls := drainLost(t, st)
			if n := ghCalls(t, calls, rerunCall); n != tc.posts {
				t.Errorf("asked %d times, want %d", n, tc.posts)
			}
			wantOnce(t, out, "GitHub won't let polako re-run mac on PR #12 (")
			wantOnce(t, out, "— run it again from an account that can: `gh run rerun 123 --failed`")
		})
	}
}

// A run that's too old, or gone, is refused whoever asks: another account
// won't help, a new commit does.
func TestDrainSuggestsACommitForARunNobodyCanRerun(t *testing.T) {
	t.Parallel()
	const advice = "— try `gh run rerun 123 --failed`, and if GitHub turns that down too, push a new commit"
	t.Run("too old", func(t *testing.T) {
		t.Parallel()
		st := lostState(map[string]*fakeRun{"123": {Attempt: 1}})
		st.FailWith = map[string]*fakeFailure{"api rerun": {Times: 99,
			Stderr: "gh: Unable to retry this workflow run because it was created over a month ago (HTTP 403)"}}
		out, _ := drainLost(t, st)
		wantOnce(t, out, advice)
	})
	t.Run("gone", func(t *testing.T) {
		t.Parallel()
		out, _ := drainLost(t, lostState(nil))
		wantOnce(t, out, advice)
	})
}

// A blip or a spent rate limit answers nothing: the next poll asks again.
func TestDrainRetriesARerunThatHitABlip(t *testing.T) {
	t.Parallel()
	for name, stderr := range map[string]string{
		"502": "gh: Bad Gateway (HTTP 502)", "rate limit": "gh: API rate limit exceeded for user ID 1. (HTTP 403)",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := lostState(map[string]*fakeRun{"123": {Attempt: 1, Starts: true}})
			st.FailWith = map[string]*fakeFailure{"api rerun": {Times: 1, Stderr: stderr}}
			out, calls := drainLost(t, st)
			if n := ghCalls(t, calls, rerunCall); n != 2 {
				t.Errorf("asked %d times, want 2", n)
			}
			if !strings.Contains(out, "Transient: re-running mac on PR #12 failed") || !strings.Contains(out, "checks passing") {
				t.Errorf("want the blip named and the re-run landed\ngot:\n%s", out)
			}
		})
	}
}

// One workflow run is asked for once however many of its jobs were lost, and
// a refused one doesn't hold up another.
func TestDrainRerunsEachWorkflowRunOnItsOwn(t *testing.T) {
	t.Parallel()
	out, calls := drainLost(t, lostState(map[string]*fakeRun{"123": {Attempt: 1, Starts: true}, "124": {Attempt: 4}},
		"mac:CANCELLED@123/70", "win:FAILURE@123/71", "docs:CANCELLED@124/72"))
	if n := ghCalls(t, calls, rerunCall); n != 1 {
		t.Errorf("asked %d times, want once for run 123", n)
	}
	wantOnce(t, out, "asking it to run them again (1 of 3)")
	wantOnce(t, out, "GitHub never started mac and win — a re-run is on its way; GitHub never started docs — run it again: `gh run rerun 124 --failed`")
}

// A re-run takes every job that didn't pass, so a job someone cancelled
// part-way, or a check owed an approval, keeps the call a person's.
func TestDrainLeavesALostJobBesideAnotherBadCheck(t *testing.T) {
	t.Parallel()
	for _, beside := range []string{"win:CANCELLED@123/80", "deploy:ACTION_REQUIRED"} {
		t.Run(beside, func(t *testing.T) {
			t.Parallel()
			out, calls := drainLost(t, lostState(map[string]*fakeRun{"123": {Attempt: 1}}, "mac:CANCELLED@123/70", beside))
			if n := ghCalls(t, calls, "api -X POST"); n != 0 {
				t.Errorf("asked %d times, want none", n)
			}
			if want := "GitHub never started mac — run it again: `gh run rerun 123 --failed`"; !strings.Contains(out, want) {
				t.Errorf("log is missing %q\ngot:\n%s", want, out)
			}
		})
	}
}

// A job someone cancelled, a deployment a reviewer turned down and a run a
// newer one pushed out of its queue all end with no machine and no steps too.
// Only GitHub's note on the job tells them from one no machine took.
func TestDrainLeavesAJobStoppedOnPurpose(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		note  string
		posts int
	}{
		"cancelled by hand": {"The run was canceled by @octocat.", 0},
		"pushed out":        {"Canceling since a higher priority waiting request for 'e2e' exists", 0},
		"reviewer said no":  {"The deployment was rejected or didn't satisfy other protection rules.", 0},
		"branch rule":       {`Branch "issue-1" is not allowed to deploy to prod due to environment protection rules.`, 0},
		"no machine":        {"The job was not acquired by Runner of type hosted even after multiple attempts", 1},
		"billing":           {"The job was not started because recent account payments have failed or your spending limit needs to be increased.", 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := lostState(map[string]*fakeRun{"123": {Attempt: 1, Starts: true}})
			st.JobNotes = map[string]string{"70": tc.note}
			out, calls := drainLost(t, st)
			if n := ghCalls(t, calls, rerunCall); n != tc.posts {
				t.Errorf("asked %d times, want %d", n, tc.posts)
			}
			if tc.posts == 0 {
				wantOnce(t, out, "mac on PR #12 was cancelled or refused before it started, so polako won't re-run it. "+
					"`gh run view 123 --web` shows why; if it should run, run it again: `gh run rerun 123 --failed`")
			}
		})
	}
}

// Notes the token can't read stop nothing; a blip reading them waits a poll,
// since going ahead could overrule somebody.
func TestDrainReadsTheNotesBeforeARerun(t *testing.T) {
	t.Parallel()
	for name, fail := range map[string]fakeFailure{
		"not allowed": {Times: 99, Stderr: notAllowed}, "blip": {Times: 1, Stderr: "gh: Bad Gateway (HTTP 502)"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := lostState(map[string]*fakeRun{"123": {Attempt: 1, Starts: true}})
			st.FailWith = map[string]*fakeFailure{"api job notes": &fail}
			out, calls := drainLost(t, st)
			if n := ghCalls(t, calls, rerunCall); n != 1 {
				t.Errorf("asked %d times, want once", n)
			}
			if said := strings.Contains(out, "Transient: re-running mac"); said != (name == "blip") {
				t.Errorf("transient line said = %v\ngot:\n%s", said, out)
			}
		})
	}
}

// The checks polako read can be an attempt behind the run. It gives them a
// poll to catch up before asking, and only one: a job that stays behind is
// asked for like any other.
func TestDrainLetsTheChecksCatchUpWithANewerAttempt(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ job, run, posts int }{
		"behind": {1, 2, 2}, "level": {2, 2, 2}, "behind at the limit": {3, 4, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := lostState(map[string]*fakeRun{"123": {Attempt: tc.run}})
			st.Jobs["70"] = strings.Replace(st.Jobs["70"], "{", fmt.Sprintf(`{"run_attempt":%d,`, tc.job), 1)
			st.PRs["issue-1"].MergeOnRead = 9
			cfg, _ := drainConfig(t, "ok", st)
			calls := logGhCalls(t, &cfg)
			pr := prView{checks: checksLost, lost: []lostCheck{{name: "mac", run: "123", job: "70"}}}
			memo := rerunMemo{told: map[string]bool{}, ahead: map[string]int{}}
			rerunLost(context.Background(), cfg, 12, &pr, memo)
			first := ghCalls(t, calls, rerunCall)
			if behind := tc.job < tc.run; behind != (first == 0) || behind != (len(pr.again) == 1 && first == 0) {
				t.Errorf("first poll asked %d times with %d on their way", first, len(pr.again))
			}
			if err := drain(context.Background(), cfg); err != nil {
				t.Fatal(err)
			}
			if n := ghCalls(t, calls, rerunCall); n != tc.posts {
				t.Errorf("asked %d times in all, want %d", n, tc.posts)
			}
		})
	}
}

// Reassigned while the shift waits: the re-run is the new owner's to ask for.
func TestSupervisePRStepsBackBeforeARerun(t *testing.T) {
	t.Parallel()
	st := bobClaimsState(map[string]*fakeIssue{"12": bobHolds(2)})
	st.Runs = map[string]*fakeRun{"123": {Attempt: 1}}
	st.Jobs = map[string]string{"70": lostJob(70, "cancelled")}
	st.PRs = map[string]*fakePR{"issue-12": {Number: 9, State: "OPEN", Mergeable: "MERGEABLE",
		Head: "abc123", Checks: []string{"mac:CANCELLED@123/70"}}}
	cfg, _ := claimsDrainConfigAt(t, st)
	calls := logGhCalls(t, &cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain = %v", err)
	}
	if n := ghCalls(t, calls, rerunCall); n != 0 {
		t.Errorf("asked for %d re-runs after the hand-over", n)
	}
}

// An answer with no attempt number leaves nothing to hold the limit to.
func TestReadActionsRunNeedsAStatusAndAnAttempt(t *testing.T) {
	t.Parallel()
	cfg, _ := drainConfig(t, "ok", &ghState{Runs: map[string]*fakeRun{"1": {}, "2": {Attempt: 2}, "3": {Attempt: 1, Status: "waiting"}}})
	for run, want := range map[string]string{"1": "0 false true", "2": "2 false false", "3": "1 true false", "4": "0 false true"} {
		attempt, going, err := readActionsRun(context.Background(), cfg, run)
		if got := fmt.Sprint(attempt, going, err != nil); got != want {
			t.Errorf("run %s = %q, want %q", run, got, want)
		}
	}
}
