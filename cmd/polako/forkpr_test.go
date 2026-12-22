package main

// A PR from a fork whose branch happens to be called issue-N. Anyone can open
// one on a public repo, so nothing may take it for the PR polako opened
// (issue #1101).

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// forkPR is mallory's PR, number 66, in the given state.
func forkPR(state string) *fakePR {
	return &fakePR{Number: 66, State: state, Mergeable: "MERGEABLE", Author: "mallory", CrossRepo: true,
		MergedAt: "2026-08-20T23:00:00Z", ClosedAt: "2026-08-20T23:00:00Z"}
}

// drainOrGiveUp is a drain with a deadline: a shift that takes a fork's PR for
// its own waits on it for good.
func drainOrGiveUp(t *testing.T, cfg config) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
}

// With only a fork's PR on issue-1, the shift runs the skill on #1 and ends on
// the PR that run left, and -dry-run and status both say it would.
func TestAForksPRIsNotTheIssues(t *testing.T) {
	t.Parallel()
	red := forkPR("OPEN")
	red.Checks, red.Head = []string{"FAILURE"}, "bad"
	conflicting := forkPR("OPEN")
	conflicting.Mergeable = "CONFLICTING"
	for name, fork := range map[string]*fakePR{
		"open": forkPR("OPEN"), "open and red": red, "open and conflicting": conflicting,
		"closed": forkPR("CLOSED"), "merged": forkPR("MERGED"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			state := func() *ghState {
				return &ghState{Issues: map[string]*fakeIssue{"1": {Open: true}},
					PRs: map[string]*fakePR{"mallory:issue-1": fork}}
			}

			buf := captureLog(t)
			dcfg, _ := drainConfig(t, "stream", state())
			var out strings.Builder
			if err := dryRun(context.Background(), dcfg, &out); err != nil {
				t.Fatalf("dryRun: %v", err)
			}
			if want := "Issue #1 would be worked next"; !strings.Contains(buf.String(), want) {
				t.Errorf("-dry-run doesn't say %q\ngot:\n%s", want, buf.String())
			}

			scfg, _ := statusConfigFor(t, state())
			snap, err := readStatus(context.Background(), scfg, statusNow)
			if err != nil {
				t.Fatalf("readStatus: %v", err)
			}
			if got := nextLine(snap); got != "#1" {
				t.Errorf("status's next = %q, want #1 with no PR to wait on", got)
			}

			cfg, path := drainConfig(t, "implementmerged", state())
			records := t.TempDir()
			cfg.rec = newRecorder(records)
			drainOrGiveUp(t, cfg)
			st := finalGhState(t, path)
			if st.Issues["1"].Open || slices.Contains(st.Issues["1"].Labels, needsHumanLabel) {
				t.Errorf("#1 = %+v, want it closed by its own PR's merge, not parked", st.Issues["1"])
			}
			recs := terminalRecords(t, records, cfg.repo)
			if len(recs) != 1 || recs[0].Outcome != issueMerged || recs[0].PR != 42 {
				t.Errorf("terminal records = %+v, want one merge of polako's own PR #42", recs)
			}
		})
	}
}

// `gh pr checkout` on a fork's PR leaves a local issue-1 holding the fork's
// commits. A run would build on them, so the shift parks #1 instead, and
// never pushes them to origin.
func TestTheShiftWontBuildOnACheckedOutForkPR(t *testing.T) {
	t.Parallel()
	for name, conf := range map[string][2]string{
		"tracking the PR's ref": {"origin", "refs/pull/66/head"},
		"tracking the fork":     {"https://github.com/mallory/repo.git", "refs/heads/issue-1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			buf := captureLog(t)
			_, checkout := upstream(t)
			squashShaped(t, checkout, "issue-1", "mallory's change")
			gitAt(t, checkout, "config", "branch.issue-1.remote", conf[0])
			gitAt(t, checkout, "config", "branch.issue-1.merge", conf[1])
			cfg, path := drainConfig(t, "implementmerged", &ghState{Issues: map[string]*fakeIssue{"1": {Open: true}},
				PRs: map[string]*fakePR{"mallory:issue-1": forkPR("OPEN")}})
			cfg.dir = checkout
			if err := dryRun(context.Background(), cfg, io.Discard); err != nil {
				t.Fatalf("dryRun: %v", err)
			}
			if want := "Issue #1 would be parked"; !strings.Contains(buf.String(), want) {
				t.Errorf("-dry-run doesn't say %q\ngot:\n%s", want, buf.String())
			}
			drainOrGiveUp(t, cfg)
			st := finalGhState(t, path)
			if !st.Issues["1"].Open || !slices.Contains(st.Issues["1"].Labels, needsHumanLabel) {
				t.Errorf("#1 = %+v, want it parked", st.Issues["1"])
			}
			if _, ran := st.PRs["issue-1"]; ran {
				t.Error("a run opened a PR on top of the fork's commits")
			}
			if did := stepBack(context.Background(), cfg, 1); !strings.Contains(did, "someone else's PR") {
				t.Errorf("stepBack = %q, want the branch left alone", did)
			}
			if got := gitAt(t, checkout, "ls-remote", "--heads", "origin", "issue-1"); got != "" {
				t.Errorf("origin has issue-1 (%s), want the fork's commits kept off it", got)
			}
		})
	}
}

// A fix run on polako's own PR works in the local issue-1 too, so a fork's one
// parks the issue before the run.
func TestNoFixRunOnACheckedOutForkBranch(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	_, checkout := upstream(t)
	squashShaped(t, checkout, "issue-1", "mallory's change")
	gitAt(t, checkout, "config", "branch.issue-1.merge", "refs/pull/66/head")
	cfg, path := drainConfig(t, "fixci", &ghState{Issues: map[string]*fakeIssue{"1": {Open: true}},
		PRs: map[string]*fakePR{"mallory:issue-1": forkPR("OPEN"),
			"issue-1": {Number: 9, State: "OPEN", Head: "h1", Checks: []string{"FAILURE"}}}})
	cfg.dir = checkout
	drainOrGiveUp(t, cfg)
	if st := finalGhState(t, path); !slices.Contains(st.Issues["1"].Labels, needsHumanLabel) {
		t.Errorf("#1 = %+v, want it parked", st.Issues["1"])
	}
	if strings.Contains(buf.String(), fixRunNote) {
		t.Errorf("a fix run went out:\n%s", buf.String())
	}
}

// A branch polako made tracks origin or nothing, so it isn't a stranger's.
func TestPolakosOwnBranchIsNotForeign(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	cfg := config{dir: checkout}
	squashShaped(t, checkout, "issue-1", "ours")
	if foreignBranch(context.Background(), cfg, "issue-1") {
		t.Error("a branch tracking nothing reads as foreign")
	}
	for _, remote := range []string{"origin", "."} {
		gitAt(t, checkout, "config", "branch.issue-1.remote", remote)
		gitAt(t, checkout, "config", "branch.issue-1.merge", "refs/heads/main")
		if foreignBranch(context.Background(), cfg, "issue-1") {
			t.Errorf("a branch tracking %s reads as foreign", remote)
		}
	}
}

// Both on one branch name: the shift waits on polako's own, whichever is
// newer and however many forks used the name, and so say -dry-run and status.
func TestTheShiftWaitsOnItsOwnPRBesideAForks(t *testing.T) {
	t.Parallel()
	crowd := map[string]*fakePR{}
	for i := range 35 { // past gh's default of 30 rows
		crowd[fmt.Sprintf("fork%d:issue-1", i)] = &fakePR{Number: 100 + i, State: "CLOSED", CrossRepo: true}
	}
	for name, forks := range map[string]map[string]*fakePR{
		"an older fork PR": {"mallory:issue-1": {Number: 3, State: "OPEN", Mergeable: "MERGEABLE", Author: "mallory", CrossRepo: true}},
		"a newer fork PR":  {"mallory:issue-1": forkPR("OPEN")},
		"a merged fork PR": {"mallory:issue-1": forkPR("MERGED")},
		"35 fork PRs":      crowd,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			state := func() *ghState {
				prs := map[string]*fakePR{"issue-1": {Number: 9, State: "OPEN", Mergeable: "MERGEABLE", MergeOnRead: 2}}
				maps.Copy(prs, forks)
				return &ghState{Issues: map[string]*fakeIssue{"1": {Open: true}}, PRs: prs}
			}

			buf := captureLog(t)
			cfg, _ := drainConfig(t, "stream", state())
			var out strings.Builder
			if err := dryRun(context.Background(), cfg, &out); err != nil {
				t.Fatalf("dryRun: %v", err)
			}
			if want := "Issue #1 already has PR #9 (OPEN)"; !strings.Contains(buf.String(), want) {
				t.Errorf("-dry-run doesn't say %q\ngot:\n%s", want, buf.String())
			}

			scfg, _ := statusConfigFor(t, state())
			snap, err := readStatus(context.Background(), scfg, statusNow)
			if err != nil {
				t.Fatalf("readStatus: %v", err)
			}
			if want := "#1 — its branch already has PR #9,"; !strings.HasPrefix(nextLine(snap), want) {
				t.Errorf("status's next = %q, want it to start %q", nextLine(snap), want)
			}

			drainOrGiveUp(t, cfg)
			if want := "PR #9 merged"; !strings.Contains(buf.String(), want) {
				t.Errorf("the shift never says %q\ngot:\n%s", want, buf.String())
			}
		})
	}
}

// A fork's broken PR stays in status's table, but no shift will fix it, so it
// goes to a person instead. The issue behind it still counts as work to price.
func TestStatusLeavesAForksBrokenPRToAPerson(t *testing.T) {
	t.Parallel()
	red := forkPR("OPEN")
	red.Checks = []string{"FAILURE"}
	red.CommittedAt = statusNow.Add(-3 * time.Hour).Format(time.RFC3339)
	cfg, _ := statusConfigFor(t, &ghState{Issues: map[string]*fakeIssue{"1": {Open: true}},
		PRs: map[string]*fakePR{"mallory:issue-1": red}})
	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	if len(snap.prs) != 1 || snap.prs[0].number != 66 {
		t.Errorf("prs = %+v, want the fork's #66 still listed", snap.prs)
	}
	if len(snap.unattended) != 0 {
		t.Errorf("unattended = %+v, want none: no shift fixes a fork's PR", snap.unattended)
	}
	want := "Needs you\n  - Review or close PR #66 (from a fork, so no shift will fix it)"
	if got := needsYou(snap); got != want {
		t.Errorf("needsYou = %q, want %q", got, want)
	}
	rd := statusRunData{readyMedian: &issueMedian{cost: 2}}
	if got := rd.readySuffix(snap.queues.ready, snap.prs); got == "" {
		t.Error("the ready row has no price, but a shift would still pay for a run on #1")
	}
}

// A fork's PR that is ready to merge, or waiting for someone to let its checks
// run, says it's a fork's: beside polako's own it would read as polako's work.
func TestStatusMarksAForksPRInItsAsks(t *testing.T) {
	t.Parallel()
	pr := func(n int, fork bool, checks string, look ...string) statusPR {
		return statusPR{number: n, issue: 1, crossRepo: fork, detailed: true, look: look,
			view: prView{checks: checks, mergeable: "MERGEABLE"}}
	}
	got := needsYou(statusSnapshot{prs: []statusPR{pr(9, false, checksPassing), pr(66, true, checksPassing),
		pr(67, true, checksHuman), pr(68, true, checksPassing, "a.go is a fix hotspot")}})
	for _, want := range []string{
		"Review and merge PR #9, #66 (from a fork)",
		"Approve the checks waiting on you on PR #67 (from a fork)",
		"Review and merge PR #68 (from a fork) — look closely: a.go is a fix hotspot",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("needsYou is missing %q\ngot:\n%s", want, got)
		}
	}
}

// A fork's merged PR says nothing about the issue's branch, even one whose
// head is the local tip.
func TestTidyIgnoresAForksMergedPR(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	open := squashShaped(t, checkout, "issue-7", "feature-7")
	closed := squashShaped(t, checkout, "issue-8", "feature-8")
	fork := func(n int, head string) *fakePR {
		return &fakePR{Number: n, State: "MERGED", Head: head, CrossRepo: true}
	}
	cfg := tidyCfg(t, &ghState{
		Issues: map[string]*fakeIssue{"7": {Open: true}, "8": {Open: false}},
		PRs:    map[string]*fakePR{"mallory:issue-7": fork(66, open), "mallory:issue-8": fork(67, closed)},
	}, checkout)
	results, err := reclaim(context.Background(), cfg, false)
	if err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	if r := findTidyResult(t, results, 7); r.reclaimed || r.reason != "still open" {
		t.Errorf("#7 = %+v, want it left alone as still open", r)
	}
	if r := findTidyResult(t, results, 8); r.reclaimed || r.why != "closed" {
		t.Errorf("#8 = %+v, want it closed, with its unmerged commit kept", r)
	}
}

// stats settles an issue by polako's own PR: a newer fork PR on the branch
// doesn't hide it, and one alone, or one an older shift recorded as its own,
// settles nothing.
func TestStatsIgnoresAForksPR(t *testing.T) {
	t.Parallel()
	cfg := ghStateCfg(t, &ghState{Repo: "example/one", PRs: map[string]*fakePR{
		"issue-1":         {Number: 10, State: "MERGED", MergedAt: "2026-08-20T15:00:00Z"},
		"mallory:issue-1": {Number: 60, State: "CLOSED", ClosedAt: "2026-08-20T16:00:00Z", CrossRepo: true},
		"mallory:issue-2": {Number: 61, State: "MERGED", MergedAt: "2026-08-20T16:00:00Z", CrossRepo: true},
		"mallory:issue-3": {Number: 62, State: "MERGED", MergedAt: "2026-08-20T16:00:00Z", CrossRepo: true},
	}})
	dir := t.TempDir()
	var body strings.Builder
	for issue, pr := range map[int]int{1: 0, 2: 0, 3: 62} {
		fmt.Fprintf(&body, `{"v":1,"kind":"run","ts":"2026-08-20T09:00:00Z","ended":"2026-08-20T09:30:00Z","repo":"example/one",`+
			`"issue":%d,"pr":%d,"reason":"implement","status":"ok","outcome":"nothing","cost_usd":1.00}`+"\n", issue, pr)
	}
	if err := os.WriteFile(filepath.Join(dir, "example.jsonl"), []byte(body.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runStatsWith(cfg, []string{"-metrics", dir}, &out, io.Discard, fixtureNow, report{}); err != nil {
		t.Fatalf("stats: %v", err)
	}
	for _, want := range []string{"Terminal 1 — merged 1 (100%) (1 from GitHub)", "In flight 2"} {
		if !hasLine(out.String(), want) {
			t.Errorf("missing %q in:\n%s", want, out.String())
		}
	}
}

// plan doesn't call an issue in progress over a fork's branch name. A PR that
// says it closes the issue still counts, wherever it comes from.
func TestReconcileIgnoresAForksBranchName(t *testing.T) {
	t.Parallel()
	in := reconFixture(t, "issues.json")
	i := slices.IndexFunc(in.prs, func(pr reconPR) bool { return pr.Number == 20 }) // the open PR on issue-7
	in.prs[i].CrossRepo, in.prs[i].Closes = true, nil
	if got := rowLine(rowByID(t, reconcile(in), "M5")); got != "M5 queued|#7||" {
		t.Errorf("a fork's PR on issue-7: %s, want #7 still queued", got)
	}
	in.prs[i].Closes = append(in.prs[i].Closes, struct {
		Number int `json:"number"`
	}{7})
	if got := rowLine(rowByID(t, reconcile(in), "M5")); got != "M5 in progress|#7|#20|" {
		t.Errorf("a fork's PR closing #7: %s, want it in progress", got)
	}
	if !strings.Contains(reconPRFields, "isCrossRepository") {
		t.Errorf("reconPRFields = %q, so a fork's PR never reads as one", reconPRFields)
	}
}
