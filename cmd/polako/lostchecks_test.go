package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// lostJob is a job GitHub gave up on before any machine took it; ranJob one
// that got a machine and ran steps.
func lostJob(id int, conclusion string) string {
	return fmt.Sprintf(`{"id":%d,"status":"completed","conclusion":%q,"runner_id":0,"runner_name":"","steps":[]}`, id, conclusion)
}

func ranJob(id int, conclusion string) string {
	return fmt.Sprintf(`{"id":%d,"status":"completed","conclusion":%q,"runner_id":7,"runner_name":"GitHub Actions 7",`+
		`"steps":[{"name":"Set up job","number":1,"conclusion":"success"}]}`, id, conclusion)
}

// lostDrain waits on one open PR with the given checks, under a fake CLI that
// would push a fix if it were ever sent one.
func lostDrain(t *testing.T, checks []string, jobs map[string]string) (cfg config, calls string, args func() []string) {
	t.Helper()
	cfg, _ = drainConfig(t, "fixci", &ghState{
		Jobs:   jobs,
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		PRs: map[string]*fakePR{"issue-1": {Number: 12, State: "OPEN", Mergeable: "MERGEABLE",
			Head: "abc123", Checks: checks, MergeOnRead: 5}},
	})
	return cfg, logGhCalls(t, &cfg), watchClaudeArgs(t, &cfg)
}

// GitHub ends a job no machine took as CANCELLED, or as FAILURE under a
// billing limit. Neither waits on a person's approval or says the branch is
// broken: no fix run, and the wait line says how to run it again.
func TestDrainNamesAJobThatNeverStarted(t *testing.T) {
	t.Parallel()
	for _, conclusion := range []string{"CANCELLED", "FAILURE"} {
		t.Run(conclusion, func(t *testing.T) {
			t.Parallel()
			buf := captureLog(t)
			cfg, calls, args := lostDrain(t, []string{"lint:SUCCESS", "test (macos-latest):" + conclusion + "@123/70"},
				map[string]string{"70": lostJob(70, strings.ToLower(conclusion))})
			if err := drain(context.Background(), cfg); err != nil {
				t.Fatalf("drain: %v", err)
			}
			out := buf.String()
			if want := "PR #12 still open: GitHub never started test (macos-latest) — run it again: `gh run rerun 123 --failed`, no conflicts"; !strings.Contains(out, want) {
				t.Errorf("log is missing %q\ngot:\n%s", want, out)
			}
			if strings.Contains(out, "waiting on a person") {
				t.Errorf("said a person has to approve it\ngot:\n%s", out)
			}
			if got := args(); len(got) != 0 {
				t.Errorf("sent %d runs at a job that never started", len(got))
			}
			if n := ghCalls(t, calls, "api repos/{owner}/{repo}/actions/jobs/70"); n != 1 {
				t.Errorf("read the finished job %d times, want once", n)
			}
		})
	}
}

// A real failure beside a lost job still gets its fix run, told about the
// real one alone.
func TestDrainFixesOnlyTheRealFailureBesideALostJob(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _, args := lostDrain(t, []string{"lint:FAILURE@123/71", "mac:FAILURE@123/70"},
		map[string]string{"70": lostJob(70, "failure"), "71": ranJob(71, "failure")})
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if want := "Checks failed on PR #12: lint — "; !strings.Contains(buf.String(), want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, buf.String())
	}
	if got := strings.Join(args(), "\n"); !strings.Contains(got, "are failing: lint. ") {
		t.Errorf("the fix run wasn't told about lint alone\ngot:\n%s", got)
	}
}

// A job that got a machine keeps today's words, and so does one that can't
// be read: gone, refused, or down for every try.
func TestDrainKeepsItsWordsForAJobThatRanOrWontRead(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		check string
		st    ghState
		want  string
	}{
		"cancelled part-way": {check: "mac:CANCELLED@123/70", st: ghState{Jobs: map[string]string{"70": ranJob(70, "cancelled")}},
			want: "a check is waiting on a person"},
		"gone":       {check: "mac:CANCELLED@123/70", want: "a check is waiting on a person"},
		"no job URL": {check: "mac:CANCELLED", want: "a check is waiting on a person"},
		"down": {check: "mac:CANCELLED@123/70", st: ghState{FailReads: map[string]int{"api job": 1000},
			Jobs: map[string]string{"70": lostJob(70, "cancelled")}}, want: "a check is waiting on a person"},
		"a failure that ran": {check: "mac:FAILURE@123/70", st: ghState{Jobs: map[string]string{"70": ranJob(70, "failure")}},
			want: "Checks failed on PR #12: mac"},
		"a failure gone": {check: "mac:FAILURE@123/70", want: "Checks failed on PR #12: mac"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			buf := captureLog(t)
			st := tc.st
			st.Issues = map[string]*fakeIssue{"1": {Open: true}}
			st.PRs = map[string]*fakePR{"issue-1": {Number: 12, State: "OPEN", Mergeable: "MERGEABLE",
				Head: "abc123", Checks: []string{tc.check}, MergeOnRead: 5}}
			cfg, _ := drainConfig(t, "fixci", &st)
			if err := drain(context.Background(), cfg); err != nil {
				t.Fatalf("drain: %v", err)
			}
			if out := buf.String(); !strings.Contains(out, tc.want) || strings.Contains(out, "never started") {
				t.Errorf("want %q and no \"never started\"\ngot:\n%s", tc.want, out)
			}
		})
	}
}

// status said "approve the checks waiting on you" with nothing to approve.
func TestStatusNamesAJobThatNeverStarted(t *testing.T) {
	t.Parallel()
	dep := greenDependabotPR()
	dep.Checks = []string{"mac:FAILURE@124/72"}
	cfg, _ := statusConfigFor(t, &ghState{
		Jobs:   map[string]string{"70": lostJob(70, "cancelled"), "71": lostJob(71, "cancelled"), "72": lostJob(72, "failure")},
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		PRs: map[string]*fakePR{
			"issue-1": {Number: 12, State: "OPEN", Mergeable: "MERGEABLE", Head: "a",
				Checks: []string{"SUCCESS", "test (macos-latest):CANCELLED@123/70", "lint:CANCELLED@125/71"}},
			"dependabot/x": dep,
		},
	})
	snap, err := readStatus(context.Background(), cfg, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got := checksCell(snap.prs[0]); got != "never started (test (macos-latest), lint)" {
		t.Errorf("checks cell = %q", got)
	}
	if got := snap.dependabot[0].checksCell(); got != "never started (mac)" {
		t.Errorf("Dependabot checks cell = %q", got)
	}
	out := needsYou(snap)
	want := "  - GitHub never started test (macos-latest) and lint on PR #12. Run them again:\n" +
		"      gh run rerun 123 --failed\n      gh run rerun 125 --failed\n" +
		"  - GitHub never started mac on PR #20. Run it again:\n      gh run rerun 124 --failed"
	if !strings.Contains(out, want) {
		t.Errorf("needs you is missing %q\ngot:\n%s", want, out)
	}
	if strings.Contains(out, "pprove the checks") || strings.Contains(out, "merge PR") {
		t.Errorf("asked for an approval or a merge\ngot:\n%s", out)
	}
}

// Only a job GitHub answers for with no runner and no steps never started.
func TestJobNeverStarted(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		job  string
		want bool
	}{
		"zero runner":   {lostJob(70, "failure"), true},
		"null runner":   {`{"id":70,"runner_id":null,"runner_name":null,"steps":[]}`, true},
		"no steps yet":  {`{"id":70,"runner_id":7,"runner_name":"box","steps":[]}`, false},
		"steps ran":     {`{"id":70,"runner_id":0,"runner_name":"","steps":[{"name":"Set up job"}]}`, false},
		"not a job":     {`{}`, false},
		"not even JSON": {`<html>`, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			captureLog(t)
			cfg, _ := drainConfig(t, "ok", &ghState{Jobs: map[string]string{"70": tc.job}})
			if got, _ := jobNeverStarted(context.Background(), cfg, "70"); got != tc.want {
				t.Errorf("jobNeverStarted = %v, want %v", got, tc.want)
			}
		})
	}
}

// Pending still outranks a lost job and costs no read. So does a job waiting
// on an approval: GitHub won't rerun a run that hasn't finished, so the
// approval comes first. A finished check owed one doesn't hold the rerun up.
func TestLostJobsBesideOtherVerdicts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		beside checkNode
		want   string
		reads  int
	}{
		{checkNode{Name: "slow", Status: "IN_PROGRESS"}, checksPending, 0},
		{checkNode{Name: "deploy", Status: checkWaiting}, checksHuman, 1},
		{checkNode{Name: "deploy", Status: "COMPLETED", Conclusion: "ACTION_REQUIRED"}, checksLost, 1},
		{checkNode{Name: "lint", Status: "COMPLETED", Conclusion: "FAILURE"}, checksFailing, 1},
		{checkNode{Name: "lint", Status: "COMPLETED", Conclusion: "SUCCESS"}, checksLost, 1},
	} {
		cfg, _ := drainConfig(t, "ok", &ghState{Jobs: map[string]string{"70": lostJob(70, "cancelled")}})
		calls := logGhCalls(t, &cfg)
		nodes := []checkNode{{Name: "mac", Status: "COMPLETED", Conclusion: "CANCELLED",
			DetailsURL: "https://ghe.example.com/o/r/actions/runs/123/job/70?pr=12"}, tc.beside}
		if _, err := markLost(context.Background(), cfg, nodes); err != nil {
			t.Fatal(err)
		}
		if got, _ := classifyChecks(nodes); got != tc.want {
			t.Errorf("beside %s: verdict = %q, want %q", tc.beside.Name, got, tc.want)
		}
		if n := ghCalls(t, calls, "api"); n != tc.reads {
			t.Errorf("beside %s: %d reads, want %d", tc.beside.Name, n, tc.reads)
		}
	}
}

// A queued job a newer run of the same workflow replaced never started
// either, but the newer one is what counts: nobody has to run it again.
func TestAReplacedLostJobCountsForNothing(t *testing.T) {
	t.Parallel()
	check := func(workflow, conclusion, job string) checkNode {
		return checkNode{Name: "mac", WorkflowName: workflow, Status: "COMPLETED", Conclusion: conclusion,
			DetailsURL: "https://github.com/o/r/actions/runs/1/job/" + job}
	}
	for name, tc := range map[string]struct {
		nodes []checkNode
		want  string
		runs  int
	}{
		"newer one green":        {[]checkNode{check("CI", "CANCELLED", "99"), check("CI", "SUCCESS", "100")}, checksPassing, 0},
		"newer one lost too":     {[]checkNode{check("CI", "CANCELLED", "99"), check("CI", "CANCELLED", "101")}, checksLost, 1},
		"the green one is older": {[]checkNode{check("CI", "SUCCESS", "98"), check("CI", "CANCELLED", "99")}, checksLost, 1},
		"another workflow's":     {[]checkNode{check("CI", "CANCELLED", "99"), check("Nightly", "SUCCESS", "100")}, checksLost, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg, _ := drainConfig(t, "ok", &ghState{Jobs: map[string]string{
				"99": lostJob(99, "cancelled"), "101": lostJob(101, "cancelled")}})
			if _, err := markLost(context.Background(), cfg, tc.nodes); err != nil {
				t.Fatal(err)
			}
			if got, _ := classifyChecks(tc.nodes); got != tc.want || len(lostChecks(tc.nodes)) != tc.runs {
				t.Errorf("verdict %q with %d lost, want %q with %d", got, len(lostChecks(tc.nodes)), tc.want, tc.runs)
			}
		})
	}
}

// A billing limit stops every job of a run at once: one command covers them,
// and past three names the line counts.
func TestLostWords(t *testing.T) {
	t.Parallel()
	lost := []lostCheck{{name: "a", run: "1"}, {name: "b", run: "1"}, {name: "c", run: "1"}, {name: "d", run: "1"}}
	if got, want := lostWords(lost), "GitHub never started a, b, c and 1 more — run them again: `gh run rerun 1 --failed`"; got != want {
		t.Errorf("lostWords = %q, want %q", got, want)
	}
	lost[1].run = "2"
	if got, want := lostWords(lost[:2]), "GitHub never started a and b — run them again: `gh run rerun 1 --failed` and `gh run rerun 2 --failed`"; got != want {
		t.Errorf("lostWords = %q, want %q", got, want)
	}
}

// A Dependabot bump whose job never started isn't a broken bump: no fix run,
// no issue, no ignore, in either mode.
func TestDependabotLeavesAJobThatNeverStarted(t *testing.T) {
	t.Parallel()
	for _, auto := range []bool{true, false} {
		t.Run(fmt.Sprintf("auto %v", auto), func(t *testing.T) {
			t.Parallel()
			buf := captureLog(t)
			pr := greenDependabotPR()
			pr.Checks = []string{"mac:FAILURE@123/70"}
			st := autoDependabotRepo(pr, auto)
			st.Jobs = map[string]string{"70": lostJob(70, "failure")}
			cfg, path := drainConfig(t, "fixci", st)
			cfg.dependabot = true
			args := watchClaudeArgs(t, &cfg)
			if err := drain(context.Background(), cfg); err != nil {
				t.Fatalf("drain: %v", err)
			}
			if got := fixRuns(args()); got != 0 {
				t.Errorf("fix runs = %d, want none", got)
			}
			if got := len(filedDependabotIssues(t, path)); got != 0 {
				t.Errorf("issues filed = %d, want none", got)
			}
			if got := countComments(t, path, "@dependabot ignore"); got != 0 {
				t.Errorf("ignores = %d, want none", got)
			}
			if want := "Dependabot PR #20: GitHub never started mac — run it again: `gh run rerun 123 --failed`"; !strings.Contains(buf.String(), want) {
				t.Errorf("log is missing %q\ngot:\n%s", want, buf.String())
			}
		})
	}
}
