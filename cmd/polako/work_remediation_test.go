package main

// Drain tests for an open PR that needs a fix run: merge conflicts, red CI
// and requested changes.

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// --- merge conflicts on an open PR ---

// The point of issue #381: a conflict remediation that exited cleanly without
// pushing used to be logged "remediation pushed — GitHub will recompute
// mergeability" and reset the failure counter to zero — the conflicts case
// had no cross-poll comparison the way checks and review do, so a run that
// never actually resolved the conflict could loop forever without ever
// parking or spending budget. runRemediation now reads the PR back once the
// run exits and treats an unmoved head as the failed attempt it is, the same
// as a Go error from execClaude.
func TestDrainParksWhenConflictRemediationChangesNothing(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		// "stream" leaves the pretend repository alone: the run ends cleanly
		// having pushed nothing, which is the case worth pinning.
		PRs: map[string]*fakePR{"issue-1": {
			Number: 9, State: "OPEN", Mergeable: "CONFLICTING",
			Head: "abc123", Checks: []string{"SUCCESS"},
		}},
		Labels: []string{needsHumanLabel},
	})

	// Bounded, because the regression this guards is an unbounded wait: before
	// the fix, a conflict remediation that pushed nothing never parked at all.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("one unresolved conflict must not end the drain: %v", err)
	}

	st := finalGhState(t, path)
	if got := st.Issues["1"].Labels; !slices.Contains(got, needsHumanLabel) {
		t.Errorf("issue 1 labels = %v, want it parked once remediation left the conflict unresolved", got)
	}
	if !st.Issues["1"].Open {
		t.Error("parking must leave the issue open for a human")
	}

	out := buf.String()
	if got := strings.Count(out, "sending a fix run"); got != 1 {
		t.Errorf("dispatched %d remediation runs, want 1 before giving up\ngot:\n%s", got, out)
	}
	if strings.Contains(out, "Pushed a fix") {
		t.Errorf("a run that pushed nothing must not be logged as having pushed\ngot:\n%s", out)
	}
	if want := "conflict remediation for PR #9 failed 1 times"; !strings.Contains(out, want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, out)
	}
	// The park points the reader at the remediation run's own PR comment
	// rather than promising more than the reason text itself can say.
	if want := "The remediation run's comment on PR #9 may say why"; !strings.Contains(out, want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, out)
	}
	// And the resume hint sends the operator to that run's own session, not
	// (only) the implement run's — issue #388.
	if want := "fix run that gave up"; !strings.Contains(out, want) {
		t.Errorf("log is missing the remediation resume hint\ngot:\n%s", out)
	}
}

// --- red CI on an open PR ---

// The point of issue #5: a failing check used to be invisible to the
// supervisor, logged as "still open" every poll until a human noticed. It has
// to dispatch one remediation run — one, not one per poll — and the PR goes on
// to merge once that run has pushed.
func TestDrainRemediatesAFailingCheck(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "fixci", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		// The PR already exists, so restart safety sends the drain straight to
		// supervising it: the only claude run here is the remediation.
		PRs: map[string]*fakePR{"issue-1": {
			Number: 9, State: "OPEN", Mergeable: "MERGEABLE",
			Head: "abc123", Checks: []string{"SUCCESS", "FAILURE"},
			// One more than the two polls that would otherwise see it: the
			// remediation gate itself now reads the PR once right after the
			// run to confirm the push landed, so that reads counts too.
			MergeOnRead: 4,
		}},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	st := finalGhState(t, path)
	if st.Issues["1"].Open {
		t.Error("issue 1 should have been closed once the fixed PR merged")
	}
	if got := st.Issues["1"].Labels; slices.Contains(got, needsHumanLabel) {
		t.Errorf("issue 1 labels = %v, want a repaired build not to park the issue", got)
	}

	out := buf.String()
	// The name has to come from the node that failed, not from the rollup: a
	// remediation told to fix "check-1" would go looking at the green one.
	if want := "Checks failed on PR #9: check-2"; !strings.Contains(out, want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, out)
	}
	if got := strings.Count(out, "sending a fix run"); got != 1 {
		t.Errorf("dispatched %d remediation runs, want exactly 1 for one observed failure\ngot:\n%s", got, out)
	}
	if want := "checks passing"; !strings.Contains(out, want) {
		t.Errorf("the poll after the fix should report %q\ngot:\n%s", want, out)
	}
}

// The policy seam (#362): -remediation-model / -remediation-effort steer a
// remediation run without touching the implement run beside it. The implement
// run's argv carries no --model/--effort and its record inherits; the rebase
// run's argv carries both and its record names them as the remediation cell.
func TestDrainRemediationFlagsSteerOnlyTheRemediationRun(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, path := drainConfig(t, "implementthenrebase", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})
	getArgs := watchClaudeArgs(t, &cfg)
	cfg.remediationModel, cfg.remediationEffort = "sonnet", "medium"
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if finalGhState(t, path).Issues["1"].Open {
		t.Error("issue 1 should have merged once the rebase cleared the conflict")
	}

	argv := getArgs()
	if len(argv) != 2 {
		t.Fatalf("claude ran %d times, want 2 (implement, then rebase):\n%s", len(argv), strings.Join(argv, "\n"))
	}
	implement, rebase := argv[0], argv[1]
	if strings.Contains(implement, "--effort") || strings.Contains(implement, "--model") {
		t.Errorf("the implement run must carry neither --effort nor --model: %s", implement)
	}
	for _, want := range []string{"--effort medium", "--model sonnet"} {
		if !strings.Contains(rebase, want) {
			t.Errorf("the rebase run's argv is missing %q: %s", want, rebase)
		}
	}

	var implementRec, rebaseRec runRecord
	for _, line := range readRecords(t, records, cfg.repo) {
		var rec runRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("record is not JSON: %v\n%s", err, line)
		}
		switch rec.Reason {
		case reasonImplement:
			implementRec = rec
		case reasonRemediate:
			rebaseRec = rec
		}
	}
	if implementRec.EffortSource != sourceInherit || implementRec.RequestedModel != "" {
		t.Errorf("implement record = effort_source %q / requested_model %q, want inherit / empty",
			implementRec.EffortSource, implementRec.RequestedModel)
	}
	if rebaseRec.EffortSource != sourceRemediation || rebaseRec.RequestedModel != "sonnet" ||
		rebaseRec.RequestedEffort != "medium" {
		t.Errorf("rebase record = effort_source %q / requested_model %q / requested_effort %q, "+
			"want remediation / sonnet / medium",
			rebaseRec.EffortSource, rebaseRec.RequestedModel, rebaseRec.RequestedEffort)
	}
}

// A remediation that finishes without pushing has diagnosed all it is going
// to. runRemediation catches that the moment the run exits — the PR's head
// has not moved — and treats it the same as a Go error, so the issue parks
// rather than looping until someone notices.
func TestDrainParksWhenCIRemediationChangesNothing(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		// "stream" leaves the pretend repository alone: the run ends cleanly
		// having pushed nothing, which is the case worth pinning.
		PRs: map[string]*fakePR{"issue-1": {
			Number: 9, State: "OPEN", Mergeable: "MERGEABLE",
			Head: "abc123", Checks: []string{"FAILURE"},
		}},
		Labels: []string{needsHumanLabel},
	})
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	// Bounded, because the regression this guards is an unbounded wait: without
	// the fix the drain never returns, and a hung suite says less than a failure.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("one unfixable build must not end the drain: %v", err)
	}

	st := finalGhState(t, path)
	if got := st.Issues["1"].Labels; !slices.Contains(got, needsHumanLabel) {
		t.Errorf("issue 1 labels = %v, want it parked once remediation stopped helping", got)
	}
	if !st.Issues["1"].Open {
		t.Error("parking must leave the issue open for a human")
	}

	out := buf.String()
	if got := strings.Count(out, "sending a fix run"); got != 1 {
		t.Errorf("dispatched %d remediation runs, want 1 before giving up\ngot:\n%s", got, out)
	}
	if want := "Fix run 1 of 1 for the checks failed (remediation run finished without pushing a commit)"; !strings.Contains(out, want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, out)
	}
	if want := "CI on PR #9 is still red after 1 remediation runs — needs a human"; !strings.Contains(out, want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, out)
	}
	if want := "The remediation run's comment on PR #9 may say why"; !strings.Contains(out, want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, out)
	}
	if want := "fix run that gave up"; !strings.Contains(out, want) {
		t.Errorf("log is missing the remediation resume hint\ngot:\n%s", out)
	}
	// The park that ends this issue is raised several calls down, inside the PR
	// supervisor, and the record is written by its caller. So this is the path
	// that proves the reason travels: classify it anywhere but on the error and
	// the most actionable ranking in the report reads "unknown".
	recs := terminalRecords(t, records, cfg.repo)
	if len(recs) != 1 {
		t.Fatalf("wrote %d terminal records, want 1", len(recs))
	}
	if recs[0].Outcome != issueNeedsHuman || recs[0].ParkReason != parkChecks {
		t.Errorf("terminal record = %s / %q, want %s / %q",
			recs[0].Outcome, recs[0].ParkReason, issueNeedsHuman, parkChecks)
	}
}

// Half a suite is not a diagnosis: a job still running can only add to the list
// of failures, so a rollup with anything pending in it waits.
func TestDrainWaitsOutChecksStillRunning(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		PRs: map[string]*fakePR{"issue-1": {
			Number: 9, State: "OPEN", Mergeable: "MERGEABLE",
			Head: "abc123", Checks: []string{"FAILURE", "PENDING"},
			MergeOnRead: 2,
		}},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if st := finalGhState(t, path); st.Issues["1"].Open {
		t.Error("issue 1 should have been closed once its PR merged")
	}

	out := buf.String()
	if strings.Contains(out, "sending a fix run") {
		t.Errorf("remediated a suite that had not finished\ngot:\n%s", out)
	}
	if want := "checks pending"; !strings.Contains(out, want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, out)
	}
}

// --- changes requested on an open PR ---

// The point of issue #6: a human asking for changes used to be invisible to the
// supervisor, which went on waiting for a merge nobody was going to perform. It
// has to dispatch one remediation run — one, not one per poll — and the PR goes
// on to merge once that run has pushed.
func TestDrainRemediatesARequestedChange(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "fixreview", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		// The PR already exists, so restart safety sends the drain straight to
		// supervising it: the only claude run here is the remediation. Green and
		// mergeable, so the review is the only thing left to act on.
		PRs: map[string]*fakePR{"issue-1": {
			Number: 9, State: "OPEN", Mergeable: "MERGEABLE",
			Head: "abc123", Checks: []string{"SUCCESS"},
			Reviews:     []fakeReview{{State: reviewChangesRequested, SubmittedAt: "2026-08-20T10:00:00Z"}},
			CommittedAt: "2026-08-19T10:00:00Z", // the review is newer: nobody has answered it
			MergeOnRead: 3,
		}},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	st := finalGhState(t, path)
	if st.Issues["1"].Open {
		t.Error("issue 1 should have been closed once the reworked PR merged")
	}
	if got := st.Issues["1"].Labels; slices.Contains(got, needsHumanLabel) {
		t.Errorf("issue 1 labels = %v, want an answered review not to park the issue", got)
	}

	out := buf.String()
	if want := "Changes requested on PR #9 — sending a fix run"; !strings.Contains(out, want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, out)
	}
	if got := strings.Count(out, "sending a fix run"); got != 1 {
		t.Errorf("dispatched %d remediation runs, want exactly 1 for one review\ngot:\n%s", got, out)
	}
}

// All three remediation prompts tell the run to comment on the PR, and a run
// under -p is refused any tool it was not granted — so each dispatch has to
// carry the comment grant, pinned to the PR it was sent to (issue #385). The
// review run must keep its own pinned read alongside it.
func TestEveryRemediationRunMayCommentOnItsOwnPR(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, mode string
		pr         fakePR
		alsoWants  string
	}{
		{name: "conflict", mode: "stream", pr: fakePR{
			Number: 9, State: "OPEN", Mergeable: "CONFLICTING",
			Head: "abc123", Checks: []string{"SUCCESS"},
		}},
		{name: "checks", mode: "fixci", pr: fakePR{
			Number: 9, State: "OPEN", Mergeable: "MERGEABLE",
			Head: "abc123", Checks: []string{"SUCCESS", "FAILURE"}, MergeOnRead: 4,
		}},
		{name: "review", mode: "fixreview", pr: fakePR{
			Number: 9, State: "OPEN", Mergeable: "MERGEABLE",
			Head: "abc123", Checks: []string{"SUCCESS"},
			Reviews:     []fakeReview{{State: reviewChangesRequested, SubmittedAt: "2026-08-20T10:00:00Z"}},
			CommittedAt: "2026-08-19T10:00:00Z", MergeOnRead: 3,
		}, alsoWants: "pulls/9/comments:*)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			captureLog(t)
			pr := c.pr
			cfg, _ := drainConfig(t, c.mode, &ghState{
				Issues: map[string]*fakeIssue{"1": {Open: true}},
				PRs:    map[string]*fakePR{"issue-1": &pr},
				Labels: []string{needsHumanLabel},
			})
			getArgs := watchClaudeArgs(t, &cfg)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := drain(ctx, cfg); err != nil {
				t.Fatalf("drain: %v", err)
			}

			var remediations int
			for _, argv := range getArgs() {
				if !strings.Contains(argv, "PR #9") {
					continue // a version probe, a usage read — not a remediation
				}
				remediations++
				for _, want := range []string{
					"Bash(gh pr comment 9 --body-file:*)",  // the grant
					"`gh pr comment 9 --body-file <file>`", // the prompt spelling it
					c.alsoWants,
				} {
					if !strings.Contains(argv, want) {
						t.Errorf("remediation argv is missing %q:\n%s", want, argv)
					}
				}
				if strings.Contains(argv, "Bash(gh pr comment:*)") {
					t.Errorf("remediation argv grants gh pr comment unpinned:\n%s", argv)
				}
			}
			if remediations == 0 {
				t.Fatal("no remediation run was dispatched, so nothing was checked")
			}
		})
	}
}

// A review a run cannot answer is not worth re-reading. A remediation that
// exits cleanly without pushing is caught right there — runRemediation reads
// the PR back and finds the head unmoved — and is treated the same as a Go
// error: the budget is spent and, with none left, the issue parks for a
// human instead of consuming a run per poll.
func TestDrainParksWhenReviewRemediationChangesNothing(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		// "stream" leaves the pretend repository alone: the run ends cleanly
		// having pushed nothing, which is the case worth pinning.
		PRs: map[string]*fakePR{"issue-1": {
			Number: 9, State: "OPEN", Mergeable: "MERGEABLE",
			Head: "abc123", Checks: []string{"SUCCESS"},
			Reviews:     []fakeReview{{State: reviewChangesRequested, SubmittedAt: "2026-08-20T10:00:00Z"}},
			CommittedAt: "2026-08-19T10:00:00Z",
		}},
		Labels: []string{needsHumanLabel},
	})

	// Bounded, because the regression this guards is an unbounded wait: without
	// the fix the drain never returns, and a hung suite says less than a failure.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("one unanswerable review must not end the drain: %v", err)
	}

	st := finalGhState(t, path)
	if got := st.Issues["1"].Labels; !slices.Contains(got, needsHumanLabel) {
		t.Errorf("issue 1 labels = %v, want it parked once remediation stopped helping", got)
	}
	if !st.Issues["1"].Open {
		t.Error("parking must leave the issue open for a human")
	}

	out := buf.String()
	if got := strings.Count(out, "sending a fix run"); got != 1 {
		t.Errorf("dispatched %d remediation runs, want 1 before giving up\ngot:\n%s", got, out)
	}
	if want := "Fix run 1 of 1 for the review failed (remediation run finished without pushing a commit)"; !strings.Contains(out, want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, out)
	}
	if want := "changes requested on PR #9 are still outstanding after 1 remediation runs — needs a human"; !strings.Contains(out, want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, out)
	}
	if want := "The remediation run's comment on PR #9 may say why"; !strings.Contains(out, want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, out)
	}
	if want := "fix run that gave up"; !strings.Contains(out, want) {
		t.Errorf("log is missing the remediation resume hint\ngot:\n%s", out)
	}
}

// A review somebody has already pushed an answer to is waiting on the reviewer,
// not on this process. Dispatching a run at it would rewrite code in response to
// comments that have already been addressed, so the poll only says what is
// holding the PR up.
func TestDrainWaitsOutAnAnsweredReview(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		PRs: map[string]*fakePR{"issue-1": {
			Number: 9, State: "OPEN", Mergeable: "MERGEABLE",
			Head: "abc123", Checks: []string{"SUCCESS"},
			Reviews:     []fakeReview{{State: reviewChangesRequested, SubmittedAt: "2026-08-19T10:00:00Z"}},
			CommittedAt: "2026-08-20T10:00:00Z", // the branch moved after the review
			MergeOnRead: 2,
		}},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if st := finalGhState(t, path); st.Issues["1"].Open {
		t.Error("issue 1 should have been closed once its PR merged")
	}

	out := buf.String()
	if strings.Contains(out, "sending a fix run") {
		t.Errorf("remediated a review that had already been answered\ngot:\n%s", out)
	}
	if want := "changes requested and answered — waiting on a re-review"; !strings.Contains(out, want) {
		t.Errorf("log is missing %q, so the poll never says what holds the PR up\ngot:\n%s", want, out)
	}
}

// On a public repo anyone can request changes. A stranger's review must not
// spend a run or say what gets pushed, so the drain reports it, dispatches
// nothing, and goes on waiting for the merge a person will do.
func TestDrainLeavesAStrangersReviewAlone(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		PRs: map[string]*fakePR{"issue-1": {
			Number: 9, State: "OPEN", Mergeable: "MERGEABLE",
			Head: "abc123", Checks: []string{"SUCCESS"},
			// Newer than the branch, so it would be outstanding from anyone
			// trusted — the only thing keeping a run away is who wrote it.
			Reviews: []fakeReview{{Author: "mallory", Association: "NONE",
				State: reviewChangesRequested, SubmittedAt: "2026-08-20T10:00:00Z"}},
			CommittedAt: "2026-08-19T10:00:00Z",
			MergeOnRead: 2,
		}},
	})
	getArgs := watchClaudeArgs(t, &cfg)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	st := finalGhState(t, path)
	if st.Issues["1"].Open {
		t.Error("issue 1 should have been closed once its PR merged")
	}
	if got := st.Issues["1"].Labels; slices.Contains(got, needsHumanLabel) {
		t.Errorf("issue 1 labels = %v, want a stranger's review not to park it", got)
	}

	out := buf.String()
	if strings.Contains(out, "sending a fix run") {
		t.Errorf("remediated a stranger's review\ngot:\n%s", out)
	}
	for _, argv := range getArgs() {
		if strings.Contains(argv, "PR #9") {
			t.Errorf("a run was dispatched at PR #9:\n%s", argv)
		}
	}
	if want := "checks passing, no conflicts, " + outsiderNote; !strings.Contains(out, want) {
		t.Errorf("log is missing %q, so the poll never says why the review sits there\ngot:\n%s", want, out)
	}
}
