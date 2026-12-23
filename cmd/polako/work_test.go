package main

// The drain loop end to end. Subjects with a run of their own tests live in
// work_<subject>_test.go beside this one; the fake gh is in work_fakes_test.go.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// --- the drain loop, end to end ---

func drainConfig(t *testing.T, mode string, st *ghState) (config, string) {
	t.Helper()
	if st.Repo == "" {
		st.Repo = "example/repo"
	}
	path := filepath.Join(t.TempDir(), "gh-state.json")
	if err := writeGhState(path, st); err != nil {
		t.Fatalf("writing fake gh state: %v", err)
	}
	return config{
		env: append(fakeEnv(fakeGhEnv, path, fakeClaudeEnv, mode), blankModelEnv()...),
		ui:  testUI(t),
		// Not a checkout at all, which is deliberate: worktree cleanup is
		// best-effort, and so is the probe that says what a parked run left
		// behind — every git call here fails, so every park in these tests
		// pins the wording a failed probe degrades to.
		dir:            t.TempDir(),
		claudeBin:      fakeCLI(t),
		ghBin:          fakeCLI(t),
		repo:           st.Repo, // preflight fills this in; drain tests call drain directly
		skill:          defaultSkill,
		branchPrefix:   "issue-",
		permissionMode: "acceptEdits",
		tools:          "Read",
		visualEvidence: true,
		poll:           10 * time.Millisecond,
		stall:          10 * time.Second,
		ghRetryWait:    time.Millisecond,
		resumeCeiling:  defaultResumeCeiling,
		// parseFlags gives every shift one of these, and the drain lists the
		// backlog once per issue: without it a test would watch the gate say the
		// same two things on every pass round the loop.
		queue:    new(queueMemo),
		lostJobs: map[string]bool{},
	}, path
}

// terminalRecords is the terminal issue records one drain wrote — the rows a
// later report ranks, read back here and nowhere in the binary.
func terminalRecords(t *testing.T, dir, repo string) []issueRecord {
	t.Helper()
	var recs []issueRecord
	for _, line := range readRecords(t, dir, repo) {
		var rec issueRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("record is not JSON: %v\n%s", err, line)
		}
		if rec.Kind == "issue" {
			recs = append(recs, rec)
		}
	}
	return recs
}

func finalGhState(t *testing.T, path string) *ghState {
	t.Helper()
	st, err := readGhState(path)
	if err != nil {
		t.Fatalf("reading fake gh state: %v", err)
	}
	return st
}

// The point of the whole issue: issue 1 cannot be finished, and the drain has
// to park it and go on to issue 2 rather than ending the session on it.
func TestDrainParksADeadIssueAndKeepsGoing(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"1": {Open: true},
			"2": {Open: true},
		},
		// Issue 2's PR is already merged, so it advances without a claude run;
		// issue 1 has none, and the fake CLI opens none.
		PRs: map[string]*fakePR{"issue-2": {Number: 9, State: "MERGED"}},
	})
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("one dead issue must not end the drain: %v", err)
	}

	// Both ends of the same drain: the park says why in an identifier the
	// report can rank, and the merge carries no such field to be ranked by.
	for _, rec := range terminalRecords(t, records, cfg.repo) {
		want := ""
		if rec.Outcome == issueNeedsHuman {
			want = parkNothing
		}
		if rec.ParkReason != want {
			t.Errorf("issue #%d ended %s with park_reason %q, want %q",
				rec.Issue, rec.Outcome, rec.ParkReason, want)
		}
	}

	st := finalGhState(t, path)
	if got := st.Issues["1"]; !slices.Contains(got.Labels, needsHumanLabel) {
		t.Errorf("issue 1 labels = %v, want %s", got.Labels, needsHumanLabel)
	}
	if got := st.Issues["1"].Comments; got != 1 {
		t.Errorf("issue 1 comments = %d, want 1 saying why it parked", got)
	}
	if st.Issues["2"].Open {
		t.Error("issue 2 should have been closed after its PR merged")
	}
	// The label did not exist on the repository, so the park had to create it.
	if !slices.Contains(st.Labels, needsHumanLabel) {
		t.Errorf("repo labels = %v, want the park to have created %s", st.Labels, needsHumanLabel)
	}

	out := buf.String()
	for _, want := range []string{
		"Parked #1 for a human: the run completed without opening a PR",
		// A park is when somebody wants to read what the run actually did, so
		// the id that reopens it goes beside the reason — in the log, never in
		// the reason itself, which is posted to the issue thread.
		"`claude --resume sess-xyz` reopens #1's last run",
		"=== Issue #2 ===",
		// The run cost something, so the summary prices the drain and each
		// issue in it — including the issue this drain only waited on, whose
		// honest share of the bill is nothing.
		"Shift over: 1 issue resolved, 1 parked, $0.50 spent",
		"#2 — merged ($0.00)",
		"#1 — parked: the run completed without opening a PR",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
}

// A PR closed without merging parks its issue without a claude run: restart
// safety covers any PR on issue-N, closed ones included. GitHub can't delete
// that PR, so the park comment's own "remove the label" would only park the
// issue again — the reason has to name the two ways out that work.
func TestDrainParksAClosedUnmergedPRAndNamesTheWayOut(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		PRs:    map[string]*fakePR{"issue-1": {Number: 9, State: "CLOSED"}},
		Labels: []string{needsHumanLabel},
	})
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("a closed PR must park its issue, not end the drain: %v", err)
	}

	for _, line := range readRecords(t, records, cfg.repo) {
		if strings.Contains(line, `"kind":"run"`) {
			t.Errorf("a closed PR must not start a run:\n%s", line)
		}
	}
	if recs := terminalRecords(t, records, cfg.repo); len(recs) != 1 || recs[0].Outcome != issueClosed {
		t.Errorf("terminal records = %+v, want one %s", recs, issueClosed)
	}

	st := finalGhState(t, path)
	is := st.Issues["1"]
	if !slices.Contains(is.Labels, needsHumanLabel) {
		t.Errorf("issue 1 labels = %v, want %s", is.Labels, needsHumanLabel)
	}
	body := is.Bodies[is.Comments]
	for _, want := range []string{
		"PR #9 was closed without merging",
		"Reopen it to carry on, or file a fresh issue and close this one to start over.",
		parkCategoryFooter(parkPRClosed),
	} {
		if !strings.Contains(body, want) {
			t.Errorf("park comment is missing %q\ngot:\n%s", want, body)
		}
	}
	if want := "Parked #1 for a human: PR #9 was closed without merging"; !strings.Contains(buf.String(), want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, buf.String())
	}
}

// An origin that cannot be fetched stops the shift before a run is paid for:
// the run would work from a base of unknown age and could not push. Stopped, not
// parked — issue 2 would meet the same dead remote, and a park apiece would
// label the whole backlog needs-human for a fault that is none of theirs.
func TestDrainStopsWhenOriginCannotBeFetched(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"1": {Open: true},
			"2": {Open: true},
		},
	})
	_, cfg.dir = upstream(t)
	unreachableOrigin(t, cfg.dir)
	told := notifyLog(t, &cfg)

	err := drain(context.Background(), cfg)
	if err == nil || !strings.Contains(err.Error(), "could not fetch origin") {
		t.Fatalf("err = %v, want the drain stopped on the failed fetch", err)
	}

	// The "stream" fake opens no PR, so a run that had started would have
	// parked issue 1 — label, comment and all.
	st := finalGhState(t, path)
	for n, is := range st.Issues {
		if len(is.Labels) != 0 || is.Comments != 0 {
			t.Errorf("issue %s has labels %v and %d comments, want it untouched", n, is.Labels, is.Comments)
		}
	}
	if out := buf.String(); strings.Contains(out, "=== Issue #2 ===") {
		t.Errorf("the drain went on to issue 2 against the same dead remote:\n%s", out)
	}
	if got := strings.Join(told(), "\n"); !strings.Contains(got, notifyStopped) {
		t.Errorf("notifications = %q, want one %s: somebody has to unlock the agent", got, notifyStopped)
	}
}

// Issue #389: a shift that parks its only issue must not report the backlog
// as cleared. The issue is still open — only parked — and "cleared" is the
// success line, so an operator reading just that would think the work was
// done.
func TestDrainDoesNotCallAParkedBacklogCleared(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("one parked issue must not end the drain in error: %v", err)
	}

	if got := finalGhState(t, path).Issues["1"].Labels; !slices.Contains(got, needsHumanLabel) {
		t.Errorf("issue 1 labels = %v, want %s", got, needsHumanLabel)
	}

	out := buf.String()
	if strings.Contains(out, "backlog cleared") {
		t.Errorf("issue 1 is still open, only parked — this is not cleared\ngot:\n%s", out)
	}
	if want := "Nothing left to work — 1 parked issue, waiting on a human"; !strings.Contains(out, want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, out)
	}
}

// The other half of #389: a backlog that truly has nothing open left still
// says "cleared" — the split must not eat the case it was already right
// about.
func TestDrainStillCallsAGenuinelyEmptyBacklogCleared(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		PRs:    map[string]*fakePR{"issue-1": {Number: 9, State: "MERGED"}},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	out := buf.String()
	if !strings.Contains(out, "No open issues — backlog cleared") {
		t.Errorf("a merged, closed issue leaves nothing open — this is cleared\ngot:\n%s", out)
	}
	if strings.Contains(out, "Nothing left to work") {
		t.Errorf("nothing was parked, so the stuck wording must not appear\ngot:\n%s", out)
	}
}

// Issue #210: a run that verifies an issue needs no code change closes it
// directly instead of opening a PR. The supervisor has to read that as
// finished, not as "produced nothing" — no needs-human label, no park
// comment, and the summary calls it out by name rather than folding it into
// "merged".
func TestDrainClosesAnIssueThatNeedsNoCodeChange(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	// Two "issue view" reads happen before dispatchRun's own close check would
	// see anything: the pre-run awaiting-answer check, then the post-run
	// state check this ending hinges on — CloseOnRead: 2 lands the close on
	// the second one, standing in for the skill's own `gh issue close`
	// landing sometime during the run this fake CLI mode never actually runs.
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true, CloseOnRead: 2}},
	})
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	st := finalGhState(t, path)
	if st.Issues["1"].Open {
		t.Error("issue 1 should still be closed")
	}
	if slices.Contains(st.Issues["1"].Labels, needsHumanLabel) {
		t.Errorf("issue 1 labels = %v — closed on verified evidence is not a park, so needs-human"+
			" must never land on it", st.Issues["1"].Labels)
	}

	recs := terminalRecords(t, records, cfg.repo)
	if len(recs) != 1 || recs[0].Outcome != issueClosedNoChange {
		t.Fatalf("terminal records = %+v, want exactly one %q record", recs, issueClosedNoChange)
	}
	if recs[0].ParkReason != "" {
		t.Errorf("park_reason = %q, want empty — this ending is not a park", recs[0].ParkReason)
	}

	out := buf.String()
	for _, want := range []string{
		"Shift over: 1 issue resolved, $0.50 spent",
		"#1 — closed with no change needed",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
}

// Issue #56: a run that implemented the whole change and never committed it
// exits exactly as cleanly as one that decided nothing, and both used to park
// with the same sentence. The difference is half an hour of rebase versus an
// issue that needs re-specifying, and it is sitting on disk — so the park says
// it, in the log, in the summary and on the thread, which all carry the one
// reason string.
// leftBehind points cfg at a real checkout in the state issue #42 parked in: a
// branch with a commit on it and a worktree holding more work that was never
// committed. Real, because git is what answers this and no fake can say it
// truthfully — and it is what both the park message and the resume decision
// turn on.
func leftBehind(t *testing.T, cfg *config) {
	t.Helper()
	_, checkout := upstream(t)
	cfg.dir = checkout
	wt := filepath.Join(t.TempDir(), "checkout-issue-1")
	gitAt(t, checkout, "worktree", "add", wt, "-b", "issue-1")
	commit(t, wt, "half-the-change")
	if err := os.WriteFile(filepath.Join(wt, "the-other-half"), []byte("never committed"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A clean exit with work on disk is resumed now rather than parked, so reaching
// the message this test is about takes running the resumes out first — which is
// what the fake does here, ending every turn without a PR.
func TestDrainParkSaysWhatTheRunLeftBehind(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)
	leftBehind(t, &cfg)
	cfg.repoURL = "https://github.com/example/repo"
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("one dead issue must not end the drain: %v", err)
	}

	// The bound that stopped the resume is what the record files this under.
	// The sentence below deliberately refuses to blame a run that produced
	// plenty, and filing it under produced_nothing anyway would aim the
	// report's ranking at the skill instead of at the ceiling that fired.
	recs := terminalRecords(t, records, cfg.repo)
	if len(recs) != 1 {
		t.Fatalf("wrote %d terminal records, want 1", len(recs))
	}
	if recs[0].Outcome != issueNeedsHuman || recs[0].ParkReason != parkRetries {
		t.Errorf("terminal record = %s / %q, want %s / %q",
			recs[0].Outcome, recs[0].ParkReason, issueNeedsHuman, parkRetries)
	}

	out := buf.String()
	for _, want := range []string{
		"the run completed without opening a PR; it has been resumed 2 times " +
			"after ending a turn without opening a PR and has still not opened one, which needs " +
			"a human; branch issue-1 has 1 commit, pushed to origin " +
			"and its worktree has uncommitted changes in 1 file — the run left work behind, " +
			"so start there rather than from scratch",
		// Where it is goes to the terminal only, beside the resume id and for
		// the same reason. Matched by its tail: git reports the path with
		// symlinks resolved, so on macOS what it prints is not what is spelled
		// here.
		"checkout-issue-1\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
	// The park comment is a second audience for the same fact, and the operator
	// reading the summary a third. Both are fed the reason verbatim, so seeing
	// it in the argv of the comment gh was asked to post proves the round trip
	// — and proves what the thread does *not* get.
	posted, err := os.ReadFile(calls)
	if err != nil {
		t.Fatalf("reading the fake gh call log: %v", err)
	}
	for _, want := range []string{
		"the run left work behind",
		// Issue #912's other half: the commits were only on one disk. The park
		// pushes them, and the thread links them.
		"The work is on [issue-1](https://github.com/example/repo/compare/main...issue-1); the next run builds on it.",
	} {
		if !strings.Contains(string(posted), want) {
			t.Errorf("no gh call carried %q to the thread\ngot:\n%s", want, posted)
		}
	}
	if strings.Contains(string(posted), "checkout-issue-1") {
		t.Errorf("a gh call carried the operator's local worktree path to the thread\ngot:\n%s", posted)
	}
	if remote := gitAt(t, cfg.dir, "ls-remote", "origin", "issue-1"); !strings.Contains(remote, "refs/heads/issue-1") {
		t.Errorf("the park did not push issue-1 to origin: ls-remote = %q", remote)
	}
}

// The other side of it. A branch that is identical to its base, in a worktree
// with nothing uncommitted in it, is a run that really did decide nothing — and
// the sentence that has always meant that has to go on meaning only that.
func TestDrainParkSaysNothingExtraWhenTheRunLeftNothing(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})
	_, checkout := upstream(t)
	cfg.dir = checkout
	wt := filepath.Join(t.TempDir(), "checkout-issue-1")
	gitAt(t, checkout, "worktree", "add", wt, "-b", "issue-1")
	// With the plan the skill writes before it implements anything still sitting
	// there, because that is what this case looks like in production: nothing
	// commits it, deletes it or ignores it, so counting it would make every park
	// claim work was left behind.
	if err := os.WriteFile(filepath.Join(wt, planFile), []byte("## Approach\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("one dead issue must not end the drain: %v", err)
	}

	out := buf.String()
	if want := "#1 — parked: the run completed without opening a PR ($0.50)\n"; !strings.Contains(out, want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, out)
	}
	for _, unwanted := range []string{"left work behind", "branch issue-1 has", "the work it left is in"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("log says %q about a run that left nothing\ngot:\n%s", unwanted, out)
		}
	}
	// And nothing was resumed. A run with nothing on disk is the one clean exit
	// that really did decide nothing, and paying for two more of it is exactly
	// what the branch-state probe is there to prevent.
	if got := strings.Count(out, "Session started"); got != 1 {
		t.Errorf("%d runs dispatched, want 1 — a run that left nothing must not be resumed\ngot:\n%s",
			got, out)
	}
}

// issue #400: shots in the evidence scratch dir are not left work either, the
// same way PLAN.md above isn't — a dead run's shots must not pad the park
// message's file count.
func TestDrainParkSaysNothingExtraWhenTheRunLeftOnlyEvidence(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})
	_, checkout := upstream(t)
	cfg.dir = checkout
	wt := filepath.Join(t.TempDir(), "checkout-issue-1")
	gitAt(t, checkout, "worktree", "add", wt, "-b", "issue-1")
	if err := os.WriteFile(filepath.Join(wt, planFile), []byte("## Approach\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wt, evidenceDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, evidenceDir, "shot.png"), []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("one dead issue must not end the drain: %v", err)
	}

	out := buf.String()
	if want := "#1 — parked: the run completed without opening a PR ($0.50)\n"; !strings.Contains(out, want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, out)
	}
	for _, unwanted := range []string{"left work behind", "branch issue-1 has", "the work it left is in"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("log says %q about a run that left only evidence shots\ngot:\n%s", unwanted, out)
		}
	}
}

// Between two shifts a human merges PRs by hand, and every one leaves a
// worktree and branch no merge-moment cleanup will ever revisit. The next
// shift reclaims them before it picks up an issue.
func TestDrainReclaimsALeftoverWorktreeAtShiftStart(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	_, checkout := upstream(t)
	mergeIssueBranch(t, checkout, "issue-1", "feature-1")
	wt := filepath.Join(t.TempDir(), "issue-1-worktree")
	gitAt(t, checkout, "worktree", "add", wt, "issue-1")
	// The skill never commits this, so a real worktree always carries one.
	if err := os.WriteFile(filepath.Join(wt, "PLAN.md"), []byte("## Approach\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, _ := drainConfig(t, "stream", &ghState{Issues: map[string]*fakeIssue{"1": {Open: false}}})
	cfg.dir = checkout

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Errorf("the worktree a hand-merge left behind is still there: %s", wt)
	}
	if got := gitAt(t, checkout, "branch", "--list", "issue-1"); got != "" {
		t.Errorf("branch issue-1 still exists: %q", got)
	}
	out := buf.String()
	if !strings.Contains(out, "Reclaimed 1 finished issue: issue-1 (worktree removed, local branch deleted)") {
		t.Errorf("no reclaim line in the log:\n%s", out)
	}
}

// A parked issue's worktree is a human's to look at — an issue put down five
// minutes ago is exactly the case. needs-human outranks even a merged PR: if a
// human finished a parked issue by hand, clearing the label is still theirs.
func TestDrainLeavesAParkedIssuesWorktreeAlone(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	mergeIssueBranch(t, checkout, "issue-1", "feature-1")
	wt := filepath.Join(t.TempDir(), "issue-1-worktree")
	gitAt(t, checkout, "worktree", "add", wt, "issue-1")

	cfg, _ := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true, Labels: []string{needsHumanLabel}}},
		PRs:    map[string]*fakePR{"issue-1": {Number: 9, State: "MERGED"}},
	})
	cfg.dir = checkout

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	if _, err := os.Stat(wt); err != nil {
		t.Errorf("a parked issue's worktree was disturbed: %v", err)
	}
	if got := gitAt(t, checkout, "branch", "--list", "issue-1"); got == "" {
		t.Error("a parked issue's branch was deleted")
	}
}

// The just-merged issue's own worktree failing to reclaim — uncommitted work
// the merge did not take — is the operator's to deal with now, so it is said
// out loud rather than left at detail level like an old leftover branch.
func TestDrainWarnsWhenTheMergedWorktreeHoldsUncommittedWork(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	_, checkout := upstream(t)
	mergeIssueBranch(t, checkout, "issue-1", "feature-1")
	wt := filepath.Join(t.TempDir(), "issue-1-worktree")
	gitAt(t, checkout, "worktree", "add", wt, "issue-1")
	if err := os.WriteFile(filepath.Join(wt, "half-a-change.go"), []byte("package x"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		PRs:    map[string]*fakePR{"issue-1": {Number: 9, State: "MERGED"}},
	})
	cfg.dir = checkout

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if st := finalGhState(t, path); st.Issues["1"].Open {
		t.Error("issue 1 should have been closed after its merged PR")
	}
	if _, err := os.Stat(wt); err != nil {
		t.Errorf("the worktree with uncommitted work must be left in place: %v", err)
	}
	if out := buf.String(); !strings.Contains(out, "could not be reclaimed") || !strings.Contains(out, "uncommitted file") {
		t.Errorf("the merged worktree's uncommitted work was not surfaced:\n%s", out)
	}
	// The warning names the directory and the exact command that clears it —
	// neither is derivable from the branch name (worktree paths carry a random
	// suffix). The path is asserted in the form the code prints it — git's own,
	// which on Windows uses forward slashes where filepath.Join would not.
	wantPath := worktreeFor(gitAt(t, checkout, "worktree", "list", "--porcelain"), "issue-1")
	if wantPath == "" {
		t.Fatal("git no longer lists the worktree for issue-1")
	}
	if out := buf.String(); !strings.Contains(out, wantPath) || !strings.Contains(out, "git worktree remove --force") {
		t.Errorf("the warning did not name the worktree path and the fix command:\n%s", out)
	}
}

// A sweep that cannot even run — pointed at a directory that is not a checkout
// — is narrated and stepped over. Nothing here is fatal: a tidy-up must not
// take a backlog down.
func TestDrainSurvivesASweepThatCannotRun(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		PRs:    map[string]*fakePR{"issue-1": {Number: 9, State: "MERGED"}},
	})
	// cfg.dir is a bare temp dir, so the sweep's `git for-each-ref` fails at
	// both call sites — shift start and the merge arm.

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("a sweep that cannot run must not end the shift: %v", err)
	}
	if st := finalGhState(t, path); st.Issues["1"].Open {
		t.Error("issue 1 should have been closed after its merged PR")
	}
	if !strings.Contains(buf.String(), "Could not sweep finished worktrees") {
		t.Errorf("the sweep failure was not narrated:\n%s", buf.String())
	}
}

// A parked issue must not come back round: the label is what takes it out of
// the queue, and the loop has to terminate rather than retry it forever.
func TestDrainStopsSelectingAParkedIssue(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		Labels: []string{needsHumanLabel},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if st := finalGhState(t, path); !st.Issues["1"].Open {
		t.Error("parking must leave the issue open for a human, not close it")
	}
}

// Refused credentials are not one issue's problem — every later issue would
// hit the same wall — so they still end the drain, and the issue is left alone
// rather than blamed for it. Issue 1 merges first, so this also pins the other
// half: what got done before the fatal error is still accounted for.
func TestDrainStillStopsOnAFatalError(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "authfail", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}, "2": {Open: true}},
		PRs:    map[string]*fakePR{"issue-1": {Number: 8, State: "MERGED"}},
	})

	err := drain(context.Background(), cfg)
	if !errors.Is(err, errAuth) {
		t.Fatalf("drain error = %v, want it to carry %v", err, errAuth)
	}
	st := finalGhState(t, path)
	if got := st.Issues["2"]; slices.Contains(got.Labels, needsHumanLabel) {
		t.Errorf("issue 2 labels = %v, want no park for a credentials failure", got.Labels)
	}
	if got := st.Issues["2"].Comments; got != 0 {
		t.Errorf("issue 2 comments = %d, want none", got)
	}
	if want := "#1 — merged"; !strings.Contains(buf.String(), want) {
		t.Errorf("a fatal exit must still account for what finished: missing %q\ngot:\n%s",
			want, buf.String())
	}
}

// A shift that ends on a fatal error still names an epic it closed on an
// earlier pass — the accumulator survives into finish, which every exit runs
// through, errors included.
func TestDrainNamesAnEpicItClosedEvenWhenItEndsOnAFatalError(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "authfail", &ghState{
		Issues: map[string]*fakeIssue{
			"1": {Open: true},
			// A container, never picked up as work — issue 3 is what the second
			// pass dispatches, and what the fake CLI's "authfail" mode fails on.
			"2": {Open: true, SubIssues: 3, SubIssuesCompleted: 3},
			"3": {Open: true},
		},
		PRs: map[string]*fakePR{"issue-1": {Number: 8, State: "MERGED"}},
	})

	err := drain(context.Background(), cfg)
	if !errors.Is(err, errAuth) {
		t.Fatalf("drain error = %v, want it to carry %v", err, errAuth)
	}
	if want := "Epic    #2: all 3 sub-issues closed — closed it"; !strings.Contains(buf.String(), want) {
		t.Errorf("a fatal exit must still name the epic it closed: missing %q\ngot:\n%s",
			want, buf.String())
	}
}

// A shift that finds the last child of an epic already merged closes the epic
// itself and says so on its way out, sourced from the listing the loop already
// made rather than an extra `gh` call.
func TestDrainNamesAnEpicThatFinishesMidShift(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"1": {Open: true, SubIssues: 2, SubIssuesCompleted: 2},
			// Its PR is already merged, so the shift closes it without a claude
			// run and then finds nothing else workable.
			"2": {Open: true},
		},
		PRs: map[string]*fakePR{"issue-2": {Number: 9, State: "MERGED"}},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if finalGhState(t, path).Issues["1"].Open {
		t.Error("the finished, unheld epic should have been closed")
	}
	out := buf.String()
	if want := "Epic    #1: all 2 sub-issues closed — closed it"; !strings.Contains(out, want) {
		t.Errorf("summary is missing %q\ngot:\n%s", want, out)
	}
	if want := "#2 — merged"; !strings.Contains(out, want) {
		t.Errorf("summary is missing %q\ngot:\n%s", want, out)
	}
}

// A container outside `-label`'s scope is never in the listing this reads
// from — the same rule a held-back blocker follows — so a finished one there
// is never this shift's business to report.
func TestDrainDoesNotNameAFinishedEpicOutsideLabelScope(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			// Finished, but carries none of the label the shift is scoped to.
			"1": {Open: true, SubIssues: 2, SubIssuesCompleted: 2},
			"2": {Open: true, Labels: []string{"bug"}},
		},
		PRs: map[string]*fakePR{"issue-2": {Number: 9, State: "MERGED"}},
	})
	cfg.label = "bug"

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	out := buf.String()
	if strings.Contains(out, "epic") {
		t.Errorf("issue 1's epic is outside -label's scope and should go unmentioned\ngot:\n%s", out)
	}
	if want := "#2 — merged"; !strings.Contains(out, want) {
		t.Errorf("summary is missing %q\ngot:\n%s", want, out)
	}
}

func TestDrainHonoursOnceAfterAPark(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}, "2": {Open: true}},
		PRs:    map[string]*fakePR{"issue-2": {Number: 9, State: "MERGED"}},
	})
	cfg.once = true

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if st := finalGhState(t, path); !st.Issues["2"].Open {
		t.Error("-once must stop after the parked issue, leaving issue 2 untouched")
	}
}

// A held-back issue does not hold the queue: the drain works the issue behind
// it instead and never touches the held-back issue itself — no comment, no
// label, no PR. The terminal names it once, when it is all that's left, and
// as stuck rather than cleared: #2 waits on a human approving #1. The shift
// log keeps one line per pass.
func TestDrainSkipsAHeldBackIssueAndWorksTheNextOne(t *testing.T) {
	t.Parallel()
	var term, file bytes.Buffer
	captureUI(t, &ui{terminal: &term, file: &file})
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			// The blocker: stays open and unworked for the whole shift, since
			// proposed keeps it out of every queue a drain reads.
			"1": {Open: true, Labels: []string{proposedLabel}},
			"2": {Open: true, BlockedBy: []int{1}},
			// Its PR is already merged, so the shift advances past it without a
			// claude run and then finds nothing else workable.
			"3": {Open: true},
		},
		PRs: map[string]*fakePR{"issue-3": {Number: 9, State: "MERGED"}},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	st := finalGhState(t, path)
	is := st.Issues["2"]
	if !is.Open || is.Comments != 0 || len(is.Labels) != 0 {
		t.Errorf("issue 2 = %+v, want it untouched — held back the whole shift", is)
	}
	if !st.Issues["1"].Open {
		t.Error("issue 1 (the blocker) should never have been worked either — it is only proposed")
	}
	if st.Issues["3"].Open {
		t.Error("issue 3 should have been closed once its merged PR was seen")
	}

	perPass := "Held back: #2 (behind #1)"
	end := "Nothing left to work — held back: #2 (behind #1)"
	// Two passes: the one that works issue 3, and the one that finds
	// nothing left.
	if got := strings.Count(file.String(), perPass); got != 2 {
		t.Errorf("shift log count of %q = %d, want 2, one per pass\ngot:\n%s", perPass, got, file.String())
	}
	out := term.String()
	if got := strings.Count(out, "#2 (behind #1)"); got != 1 {
		t.Errorf("terminal names the held-back issue %d times, want once, at the end\ngot:\n%s", got, out)
	}
	if !strings.Contains(out, end) {
		t.Errorf("terminal is missing %q\ngot:\n%s", end, out)
	}
	if strings.Contains(out, "backlog cleared") {
		t.Errorf("#2 is still open, behind a proposal — this is not cleared\ngot:\n%s", out)
	}
}

// The design gate, end to end, with and without -strict-order: the fold that
// puts awaiting-answer back in ready must not reach a design request, or the
// drain would sit waiting on #2's thread and then run implement-issue on it.
func TestDrainWorksNoDesignRequest(t *testing.T) {
	t.Parallel()
	for _, strict := range []bool{false, true} {
		t.Run(fmt.Sprintf("strict=%v", strict), func(t *testing.T) {
			t.Parallel()
			buf := captureLog(t)
			cfg, path := drainConfig(t, "stream", &ghState{
				Issues: map[string]*fakeIssue{
					"1": {Open: true, Labels: []string{designLabel}},
					"2": {Open: true, Labels: []string{designLabel, awaitingAnswerLabel}},
					// Its PR is already merged, so the shift closes it without a
					// claude run and then finds nothing else workable.
					"3": {Open: true},
				},
				Labels: []string{awaitingAnswerLabel},
				PRs:    map[string]*fakePR{"issue-3": {Number: 9, State: "MERGED"}},
			})
			cfg.strictOrder = strict

			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := drain(ctx, cfg); err != nil {
				t.Fatalf("drain: %v", err)
			}

			st := finalGhState(t, path)
			for n, labels := range map[string][]string{"1": {designLabel}, "2": {designLabel, awaitingAnswerLabel}} {
				is := st.Issues[n]
				if !is.Open || is.Comments != 0 || !slices.Equal(is.Labels, labels) {
					t.Errorf("issue %s = %+v, want it untouched with labels %v", n, is, labels)
				}
			}
			if st.Issues["3"].Open {
				t.Error("issue 3 should have been closed once its merged PR was seen")
			}
			out := buf.String()
			if strings.Contains(out, "Session started") || strings.Contains(out, "#2 is labelled") {
				t.Errorf("the drain touched a design request\n%s", out)
			}
			// A shift that ends "backlog cleared" has already named what it left.
			want := "2 design request(s) labelled design — this shift resumes only one a design run started"
			if got := strings.Count(out, want); got != 1 {
				t.Errorf("the ignored design requests should be named exactly once, got %d\n%s", got, out)
			}
		})
	}
}

// --- the pieces, on their own ---

// A checks/review/conflict park follows a remediation run, not the implement
// run from earlier — resumeHint has to send the operator to that transcript
// first, or they land on the wrong one (issue #388). remediationSession is
// only ever set once a remediation dispatch actually failed (see its doc
// comment on issueState), so resumeHint prints it whenever it is set, with
// no park category to check.
func TestResumeHintLeadsWithTheRemediationSessionWhenOneIsRecorded(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	st := &issueState{session: "sess-implement", remediationSession: "sess-remediate"}
	resumeHint(config{ui: testUI(t)}, 7, st)

	out := buf.String()
	remediate := strings.Index(out, "fix run that gave up")
	implement := strings.Index(out, "reopens #7's last run")
	if remediate == -1 || implement == -1 {
		t.Fatalf("expected both hints, got:\n%s", out)
	}
	if remediate > implement {
		t.Errorf("remediation session printed after the implement one, want it first:\n%s", out)
	}
	if !strings.Contains(out, "claude --resume sess-remediate") {
		t.Errorf("missing the remediation session id:\n%s", out)
	}
	if !strings.Contains(out, "claude --resume sess-implement") {
		t.Errorf("missing the implement session id:\n%s", out)
	}
}

// No remediation session recorded — either none ever ran for this issue, or
// the last one succeeded (runRemediation clears the field on a clean push) —
// falls back to the implement session alone rather than printing an empty
// resume command.
func TestResumeHintOmitsAnUnsetRemediationSession(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	st := &issueState{session: "sess-implement"}
	resumeHint(config{ui: testUI(t)}, 7, st)

	out := buf.String()
	if strings.Contains(out, "gave up") {
		t.Errorf("must not print a remediation hint with no session to resume:\n%s", out)
	}
	if !strings.Contains(out, "claude --resume sess-implement") {
		t.Errorf("missing the implement session id:\n%s", out)
	}
}

// A remediation session belongs to whichever kind is still failing —
// runRemediation is where that is enforced: it records the session only on
// a failed dispatch and clears it on a clean push, so a session left behind
// by an earlier, different-kind success never gets shown as "the run that
// gave up" for an unrelated later failure (issue #388).
func TestRunRemediationTracksOnlyASessionThatGaveUp(t *testing.T) {
	t.Parallel()
	cfg, _ := drainConfig(t, "stream", &ghState{
		PRs: map[string]*fakePR{"issue-1": {Number: 9, State: "OPEN", Head: "abc123"}},
	})
	tally := &issueTally{}

	// A clean push — the PR's head moved past beforeHead — clears whatever an
	// earlier, different-kind remediation left behind.
	st := &issueState{remediationSession: "stale-from-an-earlier-kind"}
	if err := runRemediation(context.Background(), cfg, 1, 9, reasonRemediate, runChoice{},
		"prompt", "", "before-a-push", st, tally); err != nil {
		t.Fatalf("runRemediation: %v", err)
	}
	if st.remediationSession != "" {
		t.Errorf("remediationSession = %q, want cleared after a clean push", st.remediationSession)
	}

	// A run that finishes without moving the head (errNoPush) is the "gave
	// up" case, and its own session is what gets recorded.
	st = &issueState{}
	err := runRemediation(context.Background(), cfg, 1, 9, reasonChecks, runChoice{},
		"prompt", "", "abc123", st, tally)
	if !errors.Is(err, errNoPush) {
		t.Fatalf("err = %v, want errNoPush", err)
	}
	if st.remediationSession != "sess-xyz" {
		t.Errorf("remediationSession = %q, want the failed run's session", st.remediationSession)
	}
}

func TestParkedErrorsSurviveWrapping(t *testing.T) {
	t.Parallel()
	err := fmt.Errorf("issue #3: %w", park(parkPRClosed, "PR #%d was closed", 12))
	reason, parked := parkReason(err)
	if !parked {
		t.Fatalf("%v should still park after wrapping", err)
	}
	if want := "PR #12 was closed"; reason != want {
		t.Errorf("reason = %q, want %q", reason, want)
	}
	// The category the record files it under travels the same way: the park
	// that raises it is several wraps away from the record that reports it.
	if got := parkCategoryOf(err); got != parkPRClosed {
		t.Errorf("park category = %q, want %q", got, parkPRClosed)
	}
	if _, parked := parkReason(errAuth); parked {
		t.Error("a credentials failure must stay fatal")
	}
	if _, parked := parkReason(nil); parked {
		t.Error("no error is not a park")
	}
	// The two have to stay apart: a question is not a decision, so reading one
	// as the other would label a perfectly workable issue needs-human.
	if _, deferred := deferReason(park(parkPRClosed, "PR #12 was closed")); deferred {
		t.Error("a park is not a deferral")
	}
	if _, parked := parkReason(&deferredError{}); parked {
		t.Error("a deferral is not a park")
	}
	de, deferred := deferReason(fmt.Errorf("issue #3: %w", &deferredError{baseline: 4}))
	if !deferred {
		t.Fatal("a deferral should survive wrapping")
	}
	if de.baseline != 4 {
		t.Errorf("baseline = %d, want 4", de.baseline)
	}
}

// Waking from sleep is exactly when a gh call fails for a few seconds, because
// the network has not reassociated yet. The paths that wait on something always
// shrugged that off and tried again; the lookups that decide what to work next
// did not, and one of them failing ended the whole backlog.
func TestDrainSurvivesAFlakyGh(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		// Already merged, so the issue advances with no claude run at all and
		// every gh call the drain makes is one of the lookups under test.
		PRs: map[string]*fakePR{"issue-1": {Number: 9, State: "MERGED"}},
		FailReads: map[string]int{
			"issue list":               1, // deciding what to work
			"pr list":                  1, // which issues already have an open PR
			"pr list --head":           1, // restart safety, the first thing an issue is put through
			"issue view labels,parent": 1, // the model:/effort: label read at pickup
			"issue view state":         1, // reading whether the merge closed the issue
		},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("one failed gh call must not end the drain: %v", err)
	}

	if st := finalGhState(t, path); st.Issues["1"].Open {
		t.Error("issue 1 should have been closed after its PR merged")
	}
	out := buf.String()
	for _, want := range []string{
		"Transient: listing open issues failed",
		"Transient: listing open PRs failed",
		"Transient: reading #1's model/effort labels failed",
		"Transient: looking up the PR on branch issue-1 failed",
		"Transient: reading #1's state failed",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
}

// Bounded, though. "A gh that cannot answer" is one of the few conditions that
// is meant to be fatal: every issue behind this one would hit the same wall, so
// parking them one at a time would only bury the cause.
func TestDrainStopsWhenGhKeepsFailing(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, _ := drainConfig(t, "stream", &ghState{
		Issues:    map[string]*fakeIssue{"1": {Open: true}},
		FailReads: map[string]int{"issue list": ghReads},
	})

	if err := drain(context.Background(), cfg); err == nil {
		t.Fatal("a gh that never answers must still stop the drain")
	}
}

// --- picking which issue to work next ---

func TestPickLowestHonoursSkip(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		numbers []int
		skip    map[int]bool
		want    int
	}{
		{"unordered input", []int{9, 3, 17}, nil, 3},
		{"skips the head of the line", []int{9, 3, 17}, map[int]bool{3: true}, 9},
		{"everything skipped", []int{3}, map[int]bool{3: true}, 0},
		{"no issues", nil, nil, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := pickLowest(c.numbers, c.skip); got != c.want {
				t.Errorf("pickLowest(%v, %v) = %d, want %d", c.numbers, c.skip, got, c.want)
			}
		})
	}
}
