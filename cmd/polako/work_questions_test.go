package main

// Drain tests for questions on the thread: waiting on an answer, folding it
// in, and not mistaking other comments for one.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// The whole question round, end to end, under -strict-order: a run that asks
// something flags the issue, the drain waits on that flag in place, and the
// re-run that finds the answer clears it and ships. The claude invocation is
// checked too — the run can only raise the flag if the allowlist it was handed
// permits it, pinned to this issue and no other.
func TestDrainWaitsForAnAnswerThenFoldsItIn(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "asks", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		Labels: []string{awaitingAnswerLabel},
	})
	cfg.strictOrder = true

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	st := finalGhState(t, path)
	if got := st.Issues["1"].Labels; slices.Contains(got, awaitingAnswerLabel) {
		t.Errorf("issue 1 labels = %v, want %s cleared once the answer landed", got, awaitingAnswerLabel)
	}
	if got := st.Issues["1"].Labels; slices.Contains(got, needsHumanLabel) {
		t.Errorf("issue 1 labels = %v, want a question round not to park the issue", got)
	}
	if st.Issues["1"].Open {
		t.Error("issue 1 should have been closed after its PR merged")
	}

	out := buf.String()
	for _, want := range []string{
		"Your turn: answer the question on #1 — this shift waits for your reply",
		"Somebody replied on #1 — re-running to fold the answers in",
		"Bash(gh issue edit 1 --add-label:*)",
		"#1 — merged",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
}

// The flag is durable, so "it is up after the run" is not the same as "this run
// raised it". A re-run dispatched to fold an answer in, dying before it can
// clear the flag, leaves the asking run's flag standing — and waiting on that
// one waits for the reply that already arrived, which is to say forever. The
// crash has to be treated as a crash: resume it, and park when the resumes run
// out, the same as any other run that dies with nothing to show.
func TestDrainDoesNotWaitTwiceOnOneQuestion(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "askscrash", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		Labels: []string{awaitingAnswerLabel},
	})
	cfg.retries = 1

	// Bounded, because the regression this guards is an unbounded wait: without
	// the fix the drain never returns, and a hung suite says less than a failure.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	st := finalGhState(t, path)
	if got := st.Issues["1"].Labels; !slices.Contains(got, needsHumanLabel) {
		t.Errorf("issue 1 labels = %v, want it parked once the resumes ran out", got)
	}
	if got := st.Issues["1"].Labels; slices.Contains(got, awaitingAnswerLabel) {
		t.Errorf("issue 1 labels = %v, want the park to clear %s — what it waits on "+
			"now is a decision, not a reply", got, awaitingAnswerLabel)
	}

	out := buf.String()
	for _, want := range []string{
		"Somebody replied on #1 — re-running to fold the answers in",
		"Resuming session sess-xyz",
		"claude crashed and 1 resume attempts failed",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
	// One question, one hand-off. A second would be the bug.
	if got := strings.Count(out, "moving on until you reply"); got != 1 {
		t.Errorf("put the issue down %d times, want exactly 1\ngot:\n%s", got, out)
	}
}

// The point of parking a blocked issue: issue 1 stops to ask something, and the
// drain has to work issue 2 rather than sitting on the thread. Issue 1 is
// picked back up once nothing else is left and the reply has landed, so both
// still ship — and only ever one at a time.
func TestDrainWorksALaterIssueWhileOneAwaitsAnAnswer(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "asks", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}, "2": {Open: true}},
		// Issue 2's PR is already merged, so it advances without a claude run
		// — the fake CLI only knows how to work whichever issue it is handed.
		PRs:    map[string]*fakePR{"issue-2": {Number: 9, State: "MERGED"}},
		Labels: []string{awaitingAnswerLabel},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	st := finalGhState(t, path)
	for _, n := range []string{"1", "2"} {
		if st.Issues[n].Open {
			t.Errorf("issue %s should have been closed after its PR merged", n)
		}
		if got := st.Issues[n].Labels; slices.Contains(got, needsHumanLabel) {
			t.Errorf("issue %s labels = %v, want a question round not to park anything", n, got)
		}
	}
	if got := st.Issues["1"].Labels; slices.Contains(got, awaitingAnswerLabel) {
		t.Errorf("issue 1 labels = %v, want %s cleared once the answer landed", got, awaitingAnswerLabel)
	}

	out := buf.String()
	// Issue 2 has to be reached *after* issue 1 is put down: reaching it first
	// would prove nothing, and never reaching it is the bug this fixes.
	putDown := strings.Index(out, "Waiting on your answer on #1 — moving on until you reply")
	second := strings.Index(out, "=== Issue #2 ===")
	if putDown < 0 || second < 0 || second < putDown {
		t.Errorf("want issue 2 worked after issue 1 was put down (put down at %d, issue 2 at %d)\ngot:\n%s",
			putDown, second, out)
	}
	for _, want := range []string{
		"Your turn: nothing else to work until you reply on #1",
		"Somebody replied on #1 — re-running to fold the answers in",
		"#1 — merged",
		"#2 — merged",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
}

// Restart safety: the comment baseline a wait compares against dies with the
// process, and nothing on GitHub says whether the reply already landed. So an
// issue found already flagged is re-run rather than waited on — the skill
// re-reads the thread, and stops again without re-asking if there is nothing
// new. Waiting instead would sit forever on an answer given while this drain
// was not running.
func TestDrainRetriesAnIssueFlaggedBeforeItStarted(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "asks", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true, Labels: []string{awaitingAnswerLabel}, Comments: 2}},
		Labels: []string{awaitingAnswerLabel},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	if st := finalGhState(t, path); st.Issues["1"].Open {
		t.Error("issue 1 should have been closed after the answer was folded in and its PR merged")
	}
	out := buf.String()
	if want := "was already labelled \"awaiting-answer\" when this shift reached it"; !strings.Contains(out, want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, out)
	}
	if strings.Contains(out, "Nothing else to work") {
		t.Errorf("a flag this drain did not raise must be re-run, not waited on\ngot:\n%s", out)
	}
}

// Working an issue is the end of waiting on it. An exit that is neither a merge
// nor a park — refused credentials here — must not sign off by sending the
// operator to a thread they have already replied on.
func TestDrainStopsCallingAnIssueWaitingOnceItIsPickedBackUp(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "asksthenauth", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		Labels: []string{awaitingAnswerLabel},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); !errors.Is(err, errAuth) {
		t.Fatalf("drain error = %v, want it to carry %v", err, errAuth)
	}

	out := buf.String()
	if !strings.Contains(out, "Somebody replied on #1") {
		t.Fatalf("the answer never landed, so this proves nothing\ngot:\n%s", out)
	}
	if strings.Contains(out, "waiting on your answer") || strings.Contains(out, "Reply on #1") {
		t.Errorf("issue 1 was picked back up, so it is not waiting on a reply any more\ngot:\n%s", out)
	}
}

// A drained backlog means nothing is waiting either. An issue this drain put
// down and a human then closed themselves is gone from the queue, and naming it
// in the summary would send somebody to a thread with nothing left to do on it.
func TestDrainForgetsAQuestionAHumanClosedInstead(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "asks", &ghState{
		// Issue 1 asks something, and is closed by hand on the third listing —
		// by which time the drain has moved on to issue 2 and finished it.
		Issues: map[string]*fakeIssue{"1": {Open: true, CloseOnList: 3}, "2": {Open: true}},
		PRs:    map[string]*fakePR{"issue-2": {Number: 9, State: "MERGED"}},
		Labels: []string{awaitingAnswerLabel},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	out := buf.String()
	for _, want := range []string{
		"moving on until you reply", // it really was put down
		"=== Issue #2 ===",          // and the queue behind it really was worked
		"No open issues — backlog cleared",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("log is missing %q, so this proves nothing\ngot:\n%s", want, out)
		}
	}
	if strings.Contains(out, "waiting on your answer") || strings.Contains(out, "Reply on #1") {
		t.Errorf("issue 1 is closed, so nothing is waiting on a reply\ngot:\n%s", out)
	}
}

// -once is "one issue, then give me my terminal back", and an issue waiting on
// a person is as done with as this process can make it. It must not spend the
// night polling a thread, and it must say what it left behind.
func TestDrainOnceExitsOnAQuestion(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "asks", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}, "2": {Open: true}},
		Labels: []string{awaitingAnswerLabel},
	})
	cfg.once = true

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	st := finalGhState(t, path)
	if got := st.Issues["1"].Labels; !slices.Contains(got, awaitingAnswerLabel) {
		t.Errorf("issue 1 labels = %v, want the question left flagged for a human", got)
	}
	if got := st.Issues["1"].Labels; slices.Contains(got, needsHumanLabel) {
		t.Errorf("issue 1 labels = %v, want a question not to park the issue", got)
	}
	if got := st.Issues["2"].Comments; got != 0 {
		t.Errorf("issue 2 comments = %d, want -once to have stopped before reaching it", got)
	}

	out := buf.String()
	for _, want := range []string{
		"Shift over: $0.50 spent",
		// An issue put down for an answer keeps its tally, so the summary can
		// still say what the round of questions cost.
		"#1 — waiting on your answer ($0.50)",
		"Your turn",
		"Reply on #1",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
}

// The bug this label replaced: "the skill asked a question" was inferred from
// the comment count rising across a run, so CI, a bot or a passer-by commenting
// mid-run left the drain waiting forever on a reply nobody knew was expected.
// Only the label says a question was asked, so a noisy thread now ends the way
// any other run that produced nothing does.
func TestDrainDoesNotReadStrayCommentsAsQuestions(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "noisy", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		Labels: []string{awaitingAnswerLabel},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	st := finalGhState(t, path)
	if got := st.Issues["1"].Comments; got < 1 {
		t.Fatalf("issue 1 comments = %d, want the bot's comment to have landed", got)
	}
	if got := st.Issues["1"].Labels; !slices.Contains(got, needsHumanLabel) {
		t.Errorf("issue 1 labels = %v, want it parked rather than waited on", got)
	}
	if want := "the run completed without opening a PR"; !strings.Contains(buf.String(), want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, buf.String())
	}
}

// Issue #30: a wait ends when somebody answers, not when the thread twitches.
// CI, a stale-bot nudge or a release announcement lands on an issue that is
// still exactly as blocked as it was, and each one used to cost a full Claude
// run to discover that. Under -strict-order, where the drain sits on the thread
// itself.
func TestDrainKeepsWaitingThroughABotComment(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "asksbot", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		Labels: []string{awaitingAnswerLabel},
	})
	cfg.strictOrder = true

	// Bounded: the failure this guards against is a wait that never ends.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	st := finalGhState(t, path)
	if len(st.Issues["1"].Bots) != 1 {
		t.Fatalf("issue 1 bot comments = %v, want the bot to have commented — this proves nothing otherwise",
			st.Issues["1"].Bots)
	}
	if st.Issues["1"].Open {
		t.Error("issue 1 should have been closed after the answer was folded in and its PR merged")
	}

	out := buf.String()
	for _, want := range []string{
		"still awaiting a reply (1 new comment(s), none of them from a person)",
		"Somebody replied on #1 — re-running to fold the answers in",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
	// Two runs: the one that asked, and the one that folded the answer in. A
	// third would be the bot's comment paid for at full price.
	if got := strings.Count(out, "Session started"); got != 2 {
		t.Errorf("dispatched %d claude runs, want 2 — a bot comment must not be one of them\ngot:\n%s",
			got, out)
	}
}

// The same, on the path a default drain actually takes: issue 1 is put down and
// issue 2 worked, and the poll that decides whether to pick issue 1 back up has
// to ignore the bot exactly as the in-place wait does.
func TestDrainDoesNotPickAnIssueBackUpForABotComment(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "asksbot", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}, "2": {Open: true}},
		// Issue 2's PR is already merged, so it advances without a claude run and
		// the drain is left with nothing to work but the blocked issue.
		PRs:    map[string]*fakePR{"issue-2": {Number: 9, State: "MERGED"}},
		Labels: []string{awaitingAnswerLabel},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	st := finalGhState(t, path)
	if len(st.Issues["1"].Bots) != 1 {
		t.Fatalf("issue 1 bot comments = %v, want the bot to have commented — this proves nothing otherwise",
			st.Issues["1"].Bots)
	}
	if got := st.Issues["1"].Labels; slices.Contains(got, awaitingAnswerLabel) {
		t.Errorf("issue 1 labels = %v, want %s cleared once the answer landed", got, awaitingAnswerLabel)
	}

	out := buf.String()
	for _, want := range []string{
		"Issue #1 still awaiting a reply (1 new comment(s), none of them from a person)",
		"Somebody replied on #1 — re-running to fold the answers in",
		"#1 — merged",
		"#2 — merged",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
	// The bot's comment came between the two runs on issue 1; picking it back up
	// for that would show as a third "=== issue #1 ===".
	if got := strings.Count(out, "=== Issue #1 ==="); got != 2 {
		t.Errorf("picked issue 1 up %d times, want 2 — a bot comment must not be one of them\ngot:\n%s",
			got, out)
	}
}
