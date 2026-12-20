package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// dependabotRepo is a pretend repo with one green Dependabot PR, the pass's
// switch on or off.
func dependabotRepo(on bool, pr *fakePR) *ghState {
	st := &ghState{PRs: map[string]*fakePR{"dependabot/github_actions/x": pr}}
	if on {
		// No `proposed`: a red PR's issue has to declare it first.
		st.Labels = []string{dependabotLabel}
		st.LabelDescriptions = map[string]string{dependabotLabel: dependabotLabelDescription}
	}
	return st
}

func greenDependabotPR() *fakePR {
	return &fakePR{Number: 20, State: "OPEN", Author: dependabotAuthor, Title: "Bump x from 1.0 to 1.1",
		Head: "aaa", Checks: []string{"SUCCESS"}, CommittedAt: "2026-12-01T00:00:00Z"}
}

func dependabotDrain(t *testing.T, st *ghState, flag bool) (cfg config, calls string) {
	t.Helper()
	cfg, _ = drainConfig(t, "stream", st)
	cfg.dependabot = flag
	calls = filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)
	return cfg, calls
}

// Switch on: one rebase ask per head, across a restart, and the exit summary
// names the green PR. Never update-branch, which would orphan it.
func TestDependabotPassAsksOncePerHeadAcrossARestart(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, calls := dependabotDrain(t, dependabotRepo(true, greenDependabotPR()), true)
	for range 2 {
		if err := drain(context.Background(), cfg); err != nil {
			t.Fatalf("drain: %v", err)
		}
	}
	if got := ghCalls(t, calls, "pr comment 20 --body "+dependabotRebase); got != 1 {
		t.Errorf("rebase asks = %d, want 1 across two shifts", got)
	}
	if got := ghCalls(t, calls, "api -X PUT"); got != 0 {
		t.Errorf("the pass called update-branch %d times; it must never", got)
	}
	out := buf.String()
	if want := "Dependabot PR #20 Bump x from 1.0 to 1.1 — ready to merge"; strings.Count(out, want) != 2 {
		t.Errorf("each shift's summary should name the green PR once (%q)\ngot:\n%s", want, out)
	}
	if !strings.Contains(out, "No open issues — backlog cleared") {
		t.Errorf("the pass must not replace the empty-queue report\ngot:\n%s", out)
	}
}

// An ask covers its head until the base moves: a merge to main after it is
// one more ask, so the PR's checks run against today's main.
func TestDependabotPassAsksAgainOnceTheBaseMoves(t *testing.T) {
	t.Parallel()
	captureLog(t)
	st := dependabotRepo(true, greenDependabotPR())
	st.BaseCommittedAt = "2026-12-01T12:00:00Z"
	cfg, path := drainConfig(t, "stream", st)
	cfg.dependabot = true
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)
	for range 2 {
		if err := drain(context.Background(), cfg); err != nil {
			t.Fatalf("drain: %v", err)
		}
	}
	if got := ghCalls(t, calls, "pr comment 20"); got != 1 {
		t.Fatalf("asks before the base moved = %d, want 1", got)
	}
	moved := finalGhState(t, path)
	moved.BaseCommittedAt = time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	if err := writeGhState(path, moved); err != nil {
		t.Fatal(err)
	}
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if got := ghCalls(t, calls, "pr comment 20"); got != 2 {
		t.Errorf("asks after the base moved = %d, want 2", got)
	}
}

// -dependabot=false: not even the switch is read.
func TestDependabotPassOffByFlagMakesNoCall(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, calls := dependabotDrain(t, dependabotRepo(true, greenDependabotPR()), false)
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	for _, call := range []string{"pr list --author", "api repos/{owner}/{repo}/labels/" + dependabotLabel, "pr view 20", "pr comment"} {
		if got := ghCalls(t, calls, call); got != 0 {
			t.Errorf("%q called %d times with -dependabot=false", call, got)
		}
	}
}

// Switch off: the label is read, and nothing about a PR.
func TestDependabotPassOffBySwitchMakesNoPRCall(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, calls := dependabotDrain(t, dependabotRepo(false, greenDependabotPR()), true)
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if got := ghCalls(t, calls, "api repos/{owner}/{repo}/labels/"+dependabotLabel); got != 1 {
		t.Errorf("switch reads = %d, want 1", got)
	}
	for _, call := range []string{"pr list --author", "pr view 20", "pr comment"} {
		if got := ghCalls(t, calls, call); got != 0 {
			t.Errorf("%q called %d times with the switch off", call, got)
		}
	}
}

// A red PR is named for a human, never ready; a pending one is waited on up
// to the cap and then left.
func TestDependabotPassNamesRedAndLeavesPending(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	red := greenDependabotPR()
	red.Checks = []string{"test:FAILURE"}
	pending := &fakePR{Number: 21, State: "OPEN", Author: dependabotAuthor, Title: "Bump y",
		Head: "bbb", Checks: []string{"PENDING"}, CommittedAt: "2026-12-01T00:00:00Z"}
	st := dependabotRepo(true, red)
	st.PRs["dependabot/npm/y"] = pending
	cfg, calls := dependabotDrain(t, st, true)
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	out := buf.String()
	if strings.Contains(out, "ready to merge") {
		t.Errorf("neither PR is green\ngot:\n%s", out)
	}
	for _, want := range []string{"Dependabot PR #20: checks failing (test) — left for a human",
		"Dependabot PR #21: checks still pending after 12 polls — left for the next shift"} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
	if got := ghCalls(t, calls, "pr view 21"); got != 1+dependabotMaxPolls {
		t.Errorf("reads of the pending PR = %d, want %d", got, 1+dependabotMaxPolls)
	}
}

// Green but conflicting isn't ready: GitHub would refuse the merge.
func TestDependabotPassLeavesAConflictingPR(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	pr := greenDependabotPR()
	pr.Mergeable = "CONFLICTING"
	cfg, _ := dependabotDrain(t, dependabotRepo(true, pr), true)
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	out := buf.String()
	if strings.Contains(out, "ready to merge") || !strings.Contains(out, "Dependabot PR #20: has conflicts") {
		t.Errorf("a conflicting PR should be left for a human, not called ready\ngot:\n%s", out)
	}
}

// Two PRs with checks that never finish share one wait: they're polled
// together, not one full wait after the other.
func TestDependabotPassWaitsOnAllPRsTogether(t *testing.T) {
	t.Parallel()
	captureLog(t)
	a := greenDependabotPR()
	a.Checks = []string{"PENDING"}
	b := &fakePR{Number: 21, State: "OPEN", Author: dependabotAuthor, Title: "Bump y",
		Head: "bbb", Checks: []string{"PENDING"}, CommittedAt: "2026-12-01T00:00:00Z"}
	st := dependabotRepo(true, a)
	st.PRs["dependabot/npm/y"] = b
	cfg, calls := dependabotDrain(t, st, true)
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	raw, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	var reads []string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "pr view ") {
			reads = append(reads, strings.Fields(line)[2])
		}
	}
	want := []string{"20", "21"}
	for range dependabotMaxPolls {
		want = append(want, "20", "21")
	}
	if !slices.Equal(reads, want) {
		t.Errorf("PR reads = %v, want them taken in turns, %d each", reads, 1+dependabotMaxPolls)
	}
}

// A second shift in the same checkout skips the pass while the first holds
// its lock.
func TestDependabotPassSkipsWhileAnotherShiftHoldsIt(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, calls := dependabotDrain(t, dependabotRepo(true, greenDependabotPR()), true)
	if out, err := exec.Command("git", "init", "-q", cfg.dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	dir, err := queueLockDir(context.Background(), cfg)
	if err != nil {
		t.Fatalf("queueLockDir: %v", err)
	}
	other, held, err := takeNamedLock(dir, dependabotLockName)
	if err != nil || held {
		t.Fatalf("taking the lock first: held %v, err %v", held, err)
	}
	defer other.Close()

	if err := newShift(cfg).dependabotPass(context.Background()); err != nil {
		t.Fatalf("dependabotPass: %v", err)
	}
	if got := ghCalls(t, calls, "pr list --author"); got != 0 {
		t.Errorf("listed Dependabot PRs %d times while another shift held the pass", got)
	}
	if !strings.Contains(buf.String(), "Another shift in this checkout is running the Dependabot pass") {
		t.Errorf("the skip should say why\ngot:\n%s", buf.String())
	}
	// Its own lock doesn't read as a queue: a shift on any queue still starts.
	if _, err := takeQueueLock(dir, "", "me", true); err != nil {
		t.Errorf("an unfiltered queue read the pass's lock as an overlap: %v", err)
	}
}

// An ask counts only from someone Dependabot takes commands from, and only
// once it's newer than the head.
func TestDependabotViewAsked(t *testing.T) {
	t.Parallel()
	view := func(comments string) dependabotView {
		t.Helper()
		v, err := parseDependabotView([]byte(`{"state":"OPEN","headRefOid":"aaa","statusCheckRollup":[],
			"commits":[{"committedDate":"2026-12-02T00:00:00Z"}],"comments":[` + comments + `]}`))
		if err != nil {
			t.Fatalf("parseDependabotView: %v", err)
		}
		return v
	}
	ask := func(assoc, body, at string) string {
		return `{"authorAssociation":"` + assoc + `","body":"` + body + `","createdAt":"` + at + `"}`
	}
	for _, c := range []struct {
		name, comments string
		want           bool
	}{
		{"none", "", false},
		{"owner after the head", ask("OWNER", "@dependabot rebase", "2026-12-03T00:00:00Z"), true},
		{"before the head", ask("OWNER", "@dependabot rebase", "2026-12-01T00:00:00Z"), false},
		{"outsider", ask("NONE", "@dependabot rebase", "2026-12-03T00:00:00Z"), false},
		{"other words", ask("OWNER", "@dependabot recreate", "2026-12-03T00:00:00Z"), false},
	} {
		if got := view(c.comments).asked(); got != c.want {
			t.Errorf("%s: asked = %v, want %v", c.name, got, c.want)
		}
	}
}

// A head older than the ask isn't taken as the rebase's answer until the ask
// has had its grace: Dependabot may still be about to replace it.
func TestDependabotViewAnswered(t *testing.T) {
	t.Parallel()
	asked := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	head := asked.Add(-time.Hour)
	poll := 5 * time.Minute
	for _, c := range []struct {
		name          string
		headAt, askAt time.Time
		now           time.Time
		want          bool
	}{
		{"no ask", head, time.Time{}, asked, true},
		{"pushed since the ask", asked.Add(time.Minute), asked, asked.Add(time.Minute), true},
		{"ask one poll old", head, asked, asked.Add(poll), false},
		{"ask past its grace", head, asked, asked.Add(dependabotAskGrace * poll), true},
	} {
		v := dependabotView{headAt: c.headAt, askedAt: c.askAt}
		if got := v.answered(poll, c.now); got != c.want {
			t.Errorf("%s: answered = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestDependabotViewSettled(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		checks, head, prev string
		want               bool
	}{
		{checksPassing, "a", "b", true},
		{checksFailing, "a", "a", true},
		{checksHuman, "a", "a", true},
		{checksPending, "a", "a", false},
		{checksNone, "a", "a", true},
		{checksNone, "b", "a", false},
	} {
		if got := (dependabotView{checks: c.checks, head: c.head}).settled(c.prev); got != c.want {
			t.Errorf("settled(%s, head %s, prev %s) = %v, want %v", c.checks, c.head, c.prev, got, c.want)
		}
	}
}

func TestDependabotReadyLines(t *testing.T) {
	t.Parallel()
	lines := dependabotReadyLines([]dependabotPR{{number: 795, title: "Bump the actions group", url: "https://x/pull/795"}})
	if len(lines) != 1 || lines[0].text != "Dependabot PR #795 Bump the actions group — ready to merge: https://x/pull/795" ||
		lines[0].sev != sevTurn {
		t.Errorf("lines = %+v", lines)
	}
}

// autoDependabotRepo is dependabotRepo with both switches marked, and the
// repo's own auto-merge setting.
func autoDependabotRepo(pr *fakePR, allowed bool) *ghState {
	st := dependabotRepo(true, pr)
	st.Labels = append(st.Labels, automergeLabel)
	st.LabelDescriptions[automergeLabel] = automergeLabelDescription
	st.AutoMergeAllowed = allowed
	return st
}

// countComments is how many of PR 20's comments contain sub.
func countComments(t *testing.T, path, sub string) int {
	t.Helper()
	n := 0
	for _, c := range finalGhState(t, path).PRs["dependabot/github_actions/x"].Comments {
		if strings.Contains(c.Body, sub) {
			n++
		}
	}
	return n
}

// Auto mode: a green minor gets one auto-merge call pinned to its head, and
// one note, across two shifts. It isn't named ready: GitHub merges it.
func TestDependabotAutoMergesAGreenMinorOncePerHead(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", autoDependabotRepo(greenDependabotPR(), true))
	cfg.dependabot = true
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)
	for range 2 {
		if err := drain(context.Background(), cfg); err != nil {
			t.Fatalf("drain: %v", err)
		}
	}
	if got := ghCalls(t, calls, "pr merge 20 --auto --squash --match-head-commit aaa"); got != 1 {
		t.Errorf("auto-merge calls = %d, want 1 across two shifts", got)
	}
	if got := countComments(t, path, autoMergeNotePrefix+"aaa"); got != 1 {
		t.Errorf("auto-merge notes = %d, want 1", got)
	}
	out := buf.String()
	if strings.Contains(out, "ready to merge") || !strings.Contains(out, "Dependabot PR #20: checks passing — turned on auto-merge") {
		t.Errorf("an auto-merged PR should say so, not be called ready\ngot:\n%s", out)
	}
}

// A repo with squash merging off still gets auto mode, by another method.
func TestDependabotAutoMergeWithoutSquash(t *testing.T) {
	t.Parallel()
	captureLog(t)
	st := autoDependabotRepo(greenDependabotPR(), true)
	st.NoSquash = true
	cfg, calls := dependabotDrain(t, st, true)
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if got := ghCalls(t, calls, "pr merge 20 --auto --merge --match-head-commit aaa"); got != 1 {
		t.Errorf("merge-commit auto-merge calls = %d, want 1", got)
	}
}

// A PR gh merges at once, with nothing left to wait on, gets no note
// claiming auto-merge is on.
func TestDependabotAutoMergedAtOnceGetsNoNote(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	pr := greenDependabotPR()
	pr.MergeNow = true
	cfg, path := drainConfig(t, "stream", autoDependabotRepo(pr, true))
	cfg.dependabot = true
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if got := countComments(t, path, autoMergeNotePrefix); got != 0 {
		t.Errorf("auto-merge notes = %d on a merged PR, want 0", got)
	}
	if out := buf.String(); !strings.Contains(out, "Dependabot PR #20: checks passing — merged, with nothing left to wait on") {
		t.Errorf("want the merged line\ngot:\n%s", out)
	}
}

// Manual mode never calls merge, whatever the repo allows.
func TestDependabotManualModeNeverMerges(t *testing.T) {
	t.Parallel()
	captureLog(t)
	st := dependabotRepo(true, greenDependabotPR())
	st.AutoMergeAllowed = true
	cfg, calls := dependabotDrain(t, st, true)
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if got := ghCalls(t, calls, "pr merge"); got != 0 {
		t.Errorf("manual mode called pr merge %d times", got)
	}
}

// Auto mode on a repo that doesn't allow auto-merge runs as manual, and says
// why once.
func TestDependabotAutoMergeDisallowedFallsBack(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, calls := dependabotDrain(t, autoDependabotRepo(greenDependabotPR(), false), true)
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if got := ghCalls(t, calls, "pr merge"); got != 0 {
		t.Errorf("pr merge called %d times on a repo that doesn't allow it", got)
	}
	out := buf.String()
	if got := strings.Count(out, "doesn't allow auto-merge — running as manual"); got != 1 {
		t.Errorf("fallback lines = %d, want 1\ngot:\n%s", got, out)
	}
	if !strings.Contains(out, "Dependabot PR #20: checks passing — ready to merge") {
		t.Errorf("the fallback should call the green PR ready\ngot:\n%s", out)
	}
}

// A person who turned auto-merge off on a head polako turned it on for
// isn't overruled: the PR is called ready instead.
func TestDependabotAutoLeavesAHumansOffAlone(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	pr := greenDependabotPR()
	pr.Comments = []fakeComment{{Author: "polako-bot", Body: "note\n\n<!-- " + autoMergeNotePrefix + "aaa -->",
		CreatedAt: "2026-12-02T00:00:00Z"}}
	cfg, calls := dependabotDrain(t, autoDependabotRepo(pr, true), true)
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if got := ghCalls(t, calls, "pr merge"); got != 0 {
		t.Errorf("pr merge called %d times on a head a person turned off", got)
	}
	if out := buf.String(); !strings.Contains(out, "Dependabot PR #20: checks passing — ready to merge") {
		t.Errorf("want the ready line\ngot:\n%s", out)
	}
}

// Auto mode on a single-dependency major asks Dependabot to ignore it, once,
// with no rebase ask. The fake never closes it, so the second shift finds it
// open behind the ask and notes it for a person. A grouped major, or one bumpKind couldn't
// read, gets manual's note and never an ignore: its command would have to
// name the dependency, or would act on a guess.
func TestDependabotAutoMajor(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, title, body string
		ignore            bool
	}{
		{"single", "Bump x from 1.0 to 2.0", "", true},
		{"grouped", "Bump the actions group with 1 update", "Updates `x` from 1.0.0 to 2.0.0\n", false},
		{"sha pin", "Bump x from 1a2b3c4 to 5d6e7f8", "", false},
		{"0.x minor", "Bump x from 0.17.0 to 0.23.0", "", false},
	} {
		buf := captureLog(t)
		pr := greenDependabotPR()
		pr.Title, pr.Body = c.title, c.body
		cfg, path := drainConfig(t, "stream", autoDependabotRepo(pr, true))
		cfg.dependabot = true
		calls := filepath.Join(t.TempDir(), "gh-calls.log")
		setFakeEnv(&cfg, fakeGhLogEnv, calls)
		for range 2 {
			if err := drain(context.Background(), cfg); err != nil {
				t.Fatalf("%s: drain: %v", c.name, err)
			}
		}
		ignores, notes := countComments(t, path, "@dependabot ignore"), countComments(t, path, majorNotePrefix)
		if c.ignore && (ignores != 1 || notes != 1) {
			t.Errorf("%s: ignores = %d, notes = %d, want 1 and 1", c.name, ignores, notes)
		}
		if c.ignore && !strings.Contains(buf.String(), "still open after asking Dependabot to ignore this major") {
			t.Errorf("%s: the second shift should warn\ngot:\n%s", c.name, buf.String())
		}
		if !c.ignore && (ignores != 0 || notes != 1) {
			t.Errorf("%s: ignores = %d, notes = %d, want 0 and 1", c.name, ignores, notes)
		}
		if c.ignore {
			if got := ghCalls(t, calls, "pr comment 20 --body "+dependabotRebase); got != 0 {
				t.Errorf("%s: asked for a rebase on a PR it's closing", c.name)
			}
		}
		if got := ghCalls(t, calls, "pr merge"); got != 0 {
			t.Errorf("%s: pr merge called %d times on a major", c.name, got)
		}
	}
}

// The parser keeps the repo's own Dependabot PRs, in number order, each with
// the same check verdict the issue-branch table would give it.
func TestParseDependabotPRs(t *testing.T) {
	t.Parallel()
	raw := []byte(`[
		{"number":12,"title":"Bump the actions group with 2 updates","headRefName":"dependabot/github_actions/actions-abc",
		 "headRefOid":"aaa","isCrossRepository":false,"url":"u12",
		 "statusCheckRollup":[{"name":"test","status":"COMPLETED","conclusion":"FAILURE"},
		                      {"context":"ci\u001b]8;;http://x\u0007/lint","state":"FAILURE"},
		                      {"name":"vet","status":"COMPLETED","conclusion":"SUCCESS"}]},
		{"number":9,"title":"Bump x from 1.0 to 1.1","headRefName":"dependabot/go_modules/x-1.1",
		 "headRefOid":"bbb","isCrossRepository":false,"url":"u9",
		 "statusCheckRollup":[{"name":"test","status":"COMPLETED","conclusion":"SUCCESS"}]},
		{"number":10,"title":"Bump y\u001b[31m from 2 to 3","headRefName":"dependabot/npm/y-3",
		 "headRefOid":"ccc","isCrossRepository":false,"url":"u10",
		 "statusCheckRollup":[{"name":"test","status":"IN_PROGRESS","conclusion":""}]},
		{"number":11,"title":"Bump z","headRefName":"dependabot/npm/z","headRefOid":"ddd",
		 "isCrossRepository":true,"url":"u11","statusCheckRollup":[]}
	]`)
	prs, err := parseDependabotPRs(raw)
	if err != nil {
		t.Fatalf("parseDependabotPRs: %v", err)
	}
	var numbers []int
	for _, p := range prs {
		numbers = append(numbers, p.number)
	}
	if want := []int{9, 10, 12}; !slices.Equal(numbers, want) {
		t.Fatalf("numbers = %v, want %v (sorted, cross-repo #11 dropped)", numbers, want)
	}
	cells := map[int]string{}
	for _, p := range prs {
		cells[p.number] = p.checksCell()
	}
	for n, want := range map[int]string{9: "passing", 10: "pending", 12: "failing (test, ci/lint)"} {
		if cells[n] != want {
			t.Errorf("#%d checks = %q, want %q", n, cells[n], want)
		}
	}
	if want := "Bump y from 2 to 3"; prs[1].title != want {
		t.Errorf("title = %q, want %q: a control sequence must not reach the terminal", prs[1].title, want)
	}
	if prs[0].branch != "dependabot/go_modules/x-1.1" || prs[0].head != "bbb" || prs[0].url != "u9" {
		t.Errorf("#9 = %+v, want its branch, head and url", prs[0])
	}
}

func TestParseDependabotPRsRejectsGarbage(t *testing.T) {
	t.Parallel()
	if _, err := parseDependabotPRs([]byte("not json")); err == nil {
		t.Fatal("parseDependabotPRs accepted a payload that is not JSON")
	}
}

// listDependabotPRs asks gh for the app's PRs alone: one by the viewer on a
// non-issue branch stays out.
func TestListDependabotPRsAsksForTheAppsPRs(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		PRs: map[string]*fakePR{
			"dependabot/github_actions/x": {Number: 20, State: "OPEN", Author: dependabotAuthor,
				Title: "Bump x from 1 to 2", Checks: []string{"SUCCESS"}},
			"dependabot/closed": {Number: 19, State: "MERGED", Author: dependabotAuthor},
			"hotfix":            {Number: 21, State: "OPEN"},
		},
	})
	prs, err := listDependabotPRs(context.Background(), cfg)
	if err != nil {
		t.Fatalf("listDependabotPRs: %v", err)
	}
	if len(prs) != 1 || prs[0].number != 20 || prs[0].checks != checksPassing || prs[0].title != "Bump x from 1 to 2" {
		t.Fatalf("prs = %+v, want only open #20, passing", prs)
	}
}
