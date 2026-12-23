package main

// Tests for what the exit summary counts: the issue in flight when a shift
// stopped, its cost in the total, and the fix runs and waits behind the rows.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// stopOnceLogged is a context cancelled, the way Ctrl+C cancels a shift's,
// once a fake CLI's call log holds want.
func stopOnceLogged(t *testing.T, logPath, want string) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	go func() {
		for ctx.Err() == nil {
			if b, _ := os.ReadFile(logPath); strings.Contains(string(b), want) {
				cancel()
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	return ctx
}

// summaryOf is the log from the Shift over line on.
func summaryOf(t *testing.T, log string) string {
	t.Helper()
	i := strings.Index(log, "Shift over: ")
	if i < 0 {
		t.Fatalf("no exit summary in the log:\n%s", log)
	}
	return log[i:]
}

// stopAtGhCall runs start until a gh call holding want, then stops it.
func stopAtGhCall(t *testing.T, cfg config, want string, start func(context.Context, config) error) {
	t.Helper()
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)
	if err := start(stopOnceLogged(t, calls, want), cfg); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want the cancellation", err)
	}
}

func wantInSummary(t *testing.T, log string, wants ...string) {
	t.Helper()
	got := summaryOf(t, log)
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("summary is missing %q\ngot:\n%s", want, got)
		}
	}
}

// Ctrl+C on an open PR: the issue is named with its PR and priced, and the
// total is the whole shift's, not the finished issues' alone.
func TestDrainStoppedOnAnOpenPRCountsItsIssue(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "implementopen", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}, "2": {Open: true, Title: "Cache the lookup"}},
		PRs:    map[string]*fakePR{"issue-1": {Number: 9, State: "MERGED"}},
	})
	stopAtGhCall(t, cfg, "pr view 42 --json state", drain)
	wantInSummary(t, buf.String(), "1 issue resolved, $0.50 spent", "#1 — merged ($0.00)",
		"#2 Cache the lookup — PR #42 is open ($0.50)")
}

// The same for `polako design`, which shares the summary.
func TestDesignStoppedOnAnOpenPRCountsItsIssue(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := designTestConfig(t, "implementopen", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true, Labels: []string{designLabel}}},
	})
	cfg.skill = defaultSkill // the one the fake's session lists
	stopAtGhCall(t, cfg, "pr view 42 --json state", func(ctx context.Context, cfg config) error {
		return designRun(ctx, cfg, 1)
	})
	wantInSummary(t, buf.String(), "Shift over: $0.50 spent", "#1 — PR #42 is open ($0.50)")
}

// Ctrl+C mid-run, before a PR: the run never reported a cost, and the summary
// says so rather than leaving the issue out.
func TestDrainStoppedMidRunNamesTheIssue(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "hang", &ghState{Issues: map[string]*fakeIssue{"1": {Open: true}}})
	args := filepath.Join(t.TempDir(), "claude-args.log")
	setFakeEnv(&cfg, fakeArgsLogEnv, args)
	if err := drain(stopOnceLogged(t, args, "implement-issue"), cfg); !errors.Is(err, context.Canceled) {
		t.Fatalf("drain = %v, want the cancellation", err)
	}
	wantInSummary(t, buf.String(), "Shift over: cost unknown (1 run reported none), ", "#1 — interrupted before a PR")
}

// Stopped under -strict-order while it waits for a reply, the issue is
// waiting on an answer, not interrupted.
func TestDrainStoppedAwaitingAReplySaysSo(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "asks", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		Labels: []string{awaitingAnswerLabel},
	})
	cfg.strictOrder, cfg.poll = true, time.Hour // the reply never gets read
	stopAtGhCall(t, cfg, "issues/1/comments", drain)
	wantInSummary(t, buf.String(), "#1 — waiting on your answer ($0.50)", "Reply on #1")
}

// A question is on the thread before the comments are read, so a read that
// fails still leaves the issue waiting on an answer.
func TestDrainFailingToReadTheThreadStillSaysAwaiting(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "asks", &ghState{
		Issues:    map[string]*fakeIssue{"1": {Open: true}},
		Labels:    []string{awaitingAnswerLabel},
		FailReads: map[string]int{"api comments": 99},
	})
	if err := drain(context.Background(), cfg); err == nil {
		t.Fatal("drain succeeded, want the failed read")
	}
	wantInSummary(t, buf.String(), "#1 — waiting on your answer ($0.50)", "Reply on #1")
}

func TestStoppedOn(t *testing.T) {
	t.Parallel()
	ran := issueTally{runs: 1, costUSD: 2}
	for name, tc := range map[string]struct {
		st   issueState
		want string // the summary's line, "" for none
	}{
		"nothing done":    {issueState{}, ""},
		"open PR, no run": {issueState{openPR: 9}, "#7 — PR #9 is open"},
		"run, no PR":      {issueState{tally: ran}, "#7 — interrupted before a PR ($2.00)"},
		// The run ran `gh pr create`, but the shift stopped before it saw a PR.
		"maybe a PR": {issueState{tally: ran, furthest: stagePR},
			"#7 — interrupted while opening its PR, so check GitHub for one ($2.00)"},
		"merged, not cleaned":  {issueState{tally: ran, merged: true}, "#7 — merged ($2.00)"},
		"waiting on an answer": {issueState{tally: ran, awaiting: true}, ""},
	} {
		got := summarize(stoppedOn(7, map[int]*issueState{7: &tc.st}), nil, nil, nil, time.Minute)
		if tc.want == "" && got != "" || !strings.HasSuffix(got, tc.want) {
			t.Errorf("%s: summary:\n%s\nwant it to end %q", name, got, tc.want)
		}
	}
}

// A PR that needed a fix run is no first try, whichever kind of run it was.
// The wait on it leaves the fix run out, so the two times never overlap.
func TestDrainCountsAFixRunAgainstFirstTry(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "implementthenrebase", &ghState{Issues: map[string]*fakeIssue{"1": {Open: true}}})
	st := &issueState{}
	start := time.Now()
	if err := processIssue(context.Background(), cfg, 1, st); err != nil {
		t.Fatalf("processIssue: %v", err)
	}
	if took := time.Since(start); st.worked <= 0 || st.prWait <= 0 || st.worked+st.prWait > took {
		t.Errorf("worked %s and waited %s, want both above zero and no more than the %s it took", st.worked, st.prWait, took)
	}
	s := newShift(cfg)
	if err := s.handleOutcome(context.Background(), 1, st, nil); err != nil {
		t.Fatalf("handleOutcome: %v", err)
	}
	_ = s.finish(context.Background(), nil)
	wantInSummary(t, buf.String(), "First try  0 of 1 merged with no fix run")
}

// This shift can't know what an earlier one had to fix, so a PR it only
// waited on isn't in First try.
func TestDrainLeavesAnEarlierShiftsPROutOfFirstTry(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "stream", openPR(func(pr *fakePR) { pr.MergeOnRead = 2 }))
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	wantInSummary(t, buf.String(), "Shift over: 1 issue resolved, ", "#1 — merged")
	if got := summaryOf(t, buf.String()); strings.Contains(got, "First try") {
		t.Errorf("First try counts a PR this shift didn't open\ngot:\n%s", got)
	}
}

// A Dependabot fix run has no issue line, so the summary names its cost apart
// rather than dropping it from the total.
func TestDrainSummaryCountsDependabotFixRuns(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	st := autoDependabotRepo(redMinorPR(), true)
	st.Issues = map[string]*fakeIssue{"1": {Open: true}}
	st.PRs["issue-1"] = &fakePR{Number: 9, State: "MERGED"}
	cfg, _ := drainConfig(t, "fixci", st)
	cfg.dependabot = true
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	wantInSummary(t, buf.String(), "1 issue resolved, $0.50 spent", "Other runs $0.50 on Dependabot fixes", "#1 — merged ($0.00)")
}

// With no issue to list, the fix run's cost is still the shift's bill.
func TestDrainSummaryPricesAShiftOfDependabotFixesAlone(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "fixci", autoDependabotRepo(redMinorPR(), true))
	cfg.dependabot = true
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	wantInSummary(t, buf.String(), "Shift over: $0.50 spent", "Other runs $0.50 on Dependabot fixes")
}

// An issue picked up and let go with no run on it spent nothing, so it alone
// gives the summary nothing to say.
func TestFinishStaysQuietWhenNothingRan(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "stream", &ghState{})
	s := newShift(cfg)
	s.states[7] = &issueState{}
	_ = s.finish(context.Background(), nil)
	if strings.Contains(buf.String(), "Shift over") {
		t.Errorf("a shift with no runs printed a summary:\n%s", buf.String())
	}
}

// Whoever pressed Ctrl+C wants out: the summary comes from memory, with no gh
// call behind it.
func TestFinishAfterCtrlCAsksGitHubNothing(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "stream", &ghState{})
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)
	s := newShift(cfg)
	s.states[7] = &issueState{tally: issueTally{runs: 1, costUSD: 2}, openPR: 9}
	// Not cancelled, so a gh call would go through and be logged.
	if err := s.handleOutcome(context.Background(), 7, s.states[7], context.Canceled); err == nil {
		t.Fatal("handleOutcome swallowed the interrupt")
	}
	_ = s.finish(context.Background(), context.Canceled)
	wantInSummary(t, buf.String(), "#7 — PR #9 is open ($2.00)")
	if b, err := os.ReadFile(calls); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("gh was called after the stop (read err %v):\n%s", err, b)
	}
}
