package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// logGhCalls keeps every gh call cfg makes, for ghCalls to count.
func logGhCalls(t *testing.T, cfg *config) string {
	t.Helper()
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	if err := os.WriteFile(calls, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	setFakeEnv(cfg, fakeGhLogEnv, calls)
	return calls
}

// PR #1067: every check that ran was green, and the CodeQL check main's
// ruleset requires never started. GitHub held the merge while the footer
// said "checks passing".
func TestDrainNamesARequiredCheckThatNeverStarted(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name             string
		ruleset, classic []string
	}{
		{name: "a ruleset", ruleset: []string{"test", "CodeQL"}},
		{name: "a classic rule", classic: []string{"test", "CodeQL"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			buf := captureLog(t)
			cfg, _ := drainConfig(t, "ok", &ghState{
				RulesetChecks: tc.ruleset, ClassicChecks: tc.classic,
				Issues: map[string]*fakeIssue{"1": {Open: true}},
				PRs: map[string]*fakePR{"issue-1": {Number: 9, State: "OPEN", Mergeable: "MERGEABLE",
					Head: "abc123", Checks: []string{"test:SUCCESS", "smoke:SKIPPED"}, MergeOnRead: 6}},
			})
			if err := drain(context.Background(), cfg); err != nil {
				t.Fatalf("drain: %v", err)
			}
			out := buf.String()
			if strings.Contains(out, "checks passing") {
				t.Errorf("called the checks passing with CodeQL missing\ngot:\n%s", out)
			}
			if want := "PR #9 still open: required check CodeQL hasn't reported, no conflicts"; !strings.Contains(out, want) {
				t.Errorf("log is missing %q\ngot:\n%s", want, out)
			}
		})
	}
}

// A check that's only slow to start needs nobody; one still absent after
// missingGrace with nothing moving does. The wait says so once per head,
// with what to do about it.
func TestMissingWaitSpeaksOncePerHead(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg := config{ui: testUI(t)}
	var m missingWait
	moved := time.Date(2026, 12, 22, 6, 28, 0, 0, time.UTC)
	pr := prView{head: "a", checks: checksMissing, missing: []string{"CodeQL"}, checksMovedAt: moved}
	m.see(cfg, 9, "issue-1", pr, moved.Add(missingGrace-time.Second))
	if buf.String() != "" {
		t.Fatalf("spoke before the grace passed: %s", buf.String())
	}
	late := moved.Add(missingGrace)
	m.see(cfg, 9, "issue-1", pr, late)
	m.see(cfg, 9, "issue-1", pr, late)
	want := "GitHub won't merge PR #9 yet: required check CodeQL hasn't reported, and no check is running. " +
		"Try pushing a commit to issue-1; if that doesn't start it, look at how the check is set up"
	if got := strings.Count(buf.String(), want); got != 1 {
		t.Errorf("said it %d times, want once\ngot:\n%s", got, buf.String())
	}
	pr.head = "b"
	m.see(cfg, 9, "issue-1", pr, late)
	if got := strings.Count(buf.String(), want); got != 2 {
		t.Errorf("a new head still missing it should be said again; said %d times, want 2", got)
	}
}

// Rules that keep failing to read cost the wait its verdict and nothing
// else: a branch that's behind still gets its update, and the merge is seen.
func TestDrainCarriesOnWhenTheRulesWontRead(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "ok", &ghState{
		FailReads: map[string]int{"api rules": 1000},
		Issues:    map[string]*fakeIssue{"1": {Open: true}},
		PRs: map[string]*fakePR{"issue-1": {Number: 9, State: "OPEN", Mergeable: "MERGEABLE", MergeState: "BEHIND",
			Head: "abc123", Checks: []string{"SUCCESS"}, MergeOnRead: 5}},
	})
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if got := finalGhState(t, path).PRs["issue-1"].MergeState; got != "CLEAN" {
		t.Errorf("merge state = %q: the branch update never happened", got)
	}
	out := buf.String()
	if want := "PR #9 still open: checks not read, no conflicts"; !strings.Contains(out, want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, out)
	}
	if strings.Contains(out, "checks passing") || strings.Contains(out, "Transient: checking PR #9") {
		t.Errorf("called unread checks passing, or failed the whole poll\ngot:\n%s", out)
	}
}

func TestWithRequired(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		st            ghState
		base, verdict string
		reported      []string
		want          string
		missing       []string
		fails         bool
		calls         int
	}{
		{name: "all reported", st: ghState{RulesetChecks: []string{"a"}, ClassicChecks: []string{"b"}},
			base: "main", verdict: checksPassing, reported: []string{"a", "b"}, want: checksPassing, calls: 2},
		{name: "both places count, each check once", st: ghState{RulesetChecks: []string{"a", "b"}, ClassicChecks: []string{"b"}},
			base: "main", verdict: checksPassing, reported: []string{"c"}, want: checksMissing, missing: []string{"a", "b"}, calls: 2},
		{name: "nothing reported stays none", st: ghState{RulesetChecks: []string{"a"}},
			base: "main", verdict: checksNone, want: checksNone, missing: []string{"a"}, calls: 2},
		{name: "a pending verdict isn't green, so no reads", st: ghState{RulesetChecks: []string{"a"}},
			base: "main", verdict: checksPending, want: checksPending},
		{name: "a failing one neither", st: ghState{RulesetChecks: []string{"a"}},
			base: "main", verdict: checksFailing, want: checksFailing},
		{name: "a plan without rules", st: ghState{FailWith: map[string]*fakeFailure{
			"api rules":  {Times: 1, Stderr: "gh: Upgrade to GitHub Pro or make this repository public to enable this feature. (HTTP 403)"},
			"api branch": {Times: 1, Stderr: "gh: Not Found (HTTP 404)"}}},
			base: "main", verdict: checksPassing, want: checksPassing, calls: 2},
		{name: "a blip is an error, not a green", st: ghState{FailReads: map[string]int{"api rules": 1}},
			base: "main", verdict: checksPassing, fails: true, calls: 1},
		{name: "so is a spent rate limit", st: ghState{FailWith: map[string]*fakeFailure{
			"api rules": {Times: 1, Stderr: "gh: API rate limit exceeded for user (HTTP 403)"}}},
			base: "main", verdict: checksPassing, fails: true, calls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg, _ := drainConfig(t, "ok", &tc.st)
			calls := logGhCalls(t, &cfg)
			got, missing, err := withRequired(context.Background(), cfg, tc.base, tc.verdict, tc.reported, nil)
			if tc.fails != (err != nil) {
				t.Fatalf("err = %v, want an error: %v", err, tc.fails)
			}
			if n := ghCalls(t, calls, "api"); n != tc.calls {
				t.Errorf("made %d calls, want %d", n, tc.calls)
			}
			if err == nil && (got != tc.want || !slices.Equal(missing, tc.missing)) {
				t.Errorf("got %q %q, want %q %q", got, missing, tc.want, tc.missing)
			}
		})
	}
}

func TestMissingWords(t *testing.T) {
	t.Parallel()
	for want, missing := range map[string][]string{
		"required check a hasn't reported":                    {"a"},
		"required checks a and b haven't reported":            {"a", "b"},
		"required checks a, b and c haven't reported":         {"a", "b", "c"},
		"required checks a, b, c and 2 more haven't reported": {"a", "b", "c", "d", "e"},
	} {
		if got := missingWords(missing); got != want {
			t.Errorf("missingWords(%q) = %q, want %q", missing, got, want)
		}
	}
}

// status said "passing" and asked for a merge GitHub was refusing, on issue
// PRs and Dependabot's alike.
func TestStatusNamesMissingRequiredChecks(t *testing.T) {
	t.Parallel()
	dep := greenDependabotPR()
	cfg, _ := statusConfigFor(t, &ghState{
		RulesetChecks: []string{"check-1", "CodeQL"},
		Issues:        map[string]*fakeIssue{"1": {Open: true}, "2": {Open: true}},
		PRs: map[string]*fakePR{
			"issue-1":      {Number: 9, State: "OPEN", Mergeable: "MERGEABLE", Head: "a", Checks: []string{"SUCCESS"}},
			"issue-2":      {Number: 10, State: "OPEN", Mergeable: "MERGEABLE", Head: "b", Checks: []string{"SUCCESS", "CodeQL:SUCCESS"}},
			"dependabot/x": dep,
		},
	})
	calls := logGhCalls(t, &cfg)
	snap, err := readStatus(context.Background(), cfg, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.prs) != 2 || checksCell(snap.prs[0]) != "missing (CodeQL)" || checksCell(snap.prs[1]) != checksPassing {
		t.Errorf("PR rows = %+v, want missing (CodeQL), then passing", snap.prs)
	}
	if len(snap.dependabot) != 1 || !strings.HasPrefix(snap.dependabot[0].checksCell(), "missing (") {
		t.Errorf("Dependabot rows = %+v, want one missing CodeQL", snap.dependabot)
	}
	out := needsYou(snap)
	if want := "Get CodeQL to run on PR #9: it's required and hasn't reported; a new commit may start it"; !strings.Contains(out, want) {
		t.Errorf("needs you is missing %q\ngot:\n%s", want, out)
	}
	if strings.Contains(out, "eview and merge PR #9") {
		t.Errorf("asked for a merge GitHub is refusing\ngot:\n%s", out)
	}
	// Once for both issue PRs, which share a base, and once for Dependabot's.
	if n := ghCalls(t, calls, "api repos/"+cfg.repo+"/rules/branches/main"); n != 2 {
		t.Errorf("read the rules %d times, want 2", n)
	}
}

// Seconds after a push a required check hasn't registered yet, and a commit
// then would only restart the rest. Status holds its ask until the checks
// have been still for missingGrace, and never asks for the merge meanwhile.
func TestStatusWaitsBeforeCallingACheckDropped(t *testing.T) {
	t.Parallel()
	pushed := time.Date(2026, 12, 22, 6, 26, 0, 0, time.UTC)
	for _, tc := range []struct {
		after time.Duration
		ask   bool
	}{{time.Minute, false}, {missingGrace, true}} {
		cfg, _ := statusConfigFor(t, &ghState{
			RulesetChecks: []string{"CodeQL"},
			Issues:        map[string]*fakeIssue{"1": {Open: true}},
			PRs: map[string]*fakePR{"issue-1": {Number: 9, State: "OPEN", Mergeable: "MERGEABLE", Head: "a",
				Checks: []string{"SUCCESS"}, CommittedAt: pushed.Format(time.RFC3339)}},
		})
		snap, err := readStatus(context.Background(), cfg, pushed.Add(tc.after))
		if err != nil {
			t.Fatal(err)
		}
		if got := checksCell(snap.prs[0]); got != "missing (CodeQL)" {
			t.Errorf("after %s: checks cell = %q", tc.after, got)
		}
		if out := needsYou(snap); strings.Contains(out, "Get CodeQL to run") != tc.ask || strings.Contains(out, "merge PR") {
			t.Errorf("after %s: want the ask %v and no merge, got:\n%s", tc.after, tc.ask, out)
		}
	}
}

func TestChecksMovedAt(t *testing.T) {
	t.Parallel()
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	commit := at("2026-12-22T06:00:00Z")
	got := checksMovedAt(commit, []checkNode{{StartedAt: "2026-12-22T06:26:41Z", CompletedAt: "2026-12-22T06:28:19Z"},
		{CompletedAt: "not a date"}, {StartedAt: "2026-12-22T05:00:00Z"}})
	if want := at("2026-12-22T06:28:19Z"); !got.Equal(want) {
		t.Errorf("checksMovedAt = %s, want %s", got, want)
	}
	if got := checksMovedAt(commit, nil); !got.Equal(commit) {
		t.Errorf("with no checks = %s, want the commit's %s", got, commit)
	}
}

// Rules that won't read cost a PR its verdict, never its row: the merge
// state already read still shows, and so does Dependabot's block.
func TestStatusKeepsARowWhoseRulesWontRead(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		FailReads: map[string]int{"api rules": 1000},
		Issues:    map[string]*fakeIssue{"1": {Open: true}},
		PRs: map[string]*fakePR{
			"issue-1":      {Number: 9, State: "OPEN", Mergeable: "MERGEABLE", Head: "a", Checks: []string{"SUCCESS"}},
			"dependabot/x": greenDependabotPR(),
		},
	})
	snap, err := readStatus(context.Background(), cfg, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.prs) != 1 || mergeableCell(snap.prs[0]) != "mergeable" || checksCell(snap.prs[0]) != unknownCell {
		t.Errorf("PR rows = %+v, want one mergeable with its checks not read", snap.prs)
	}
	if len(snap.dependabot) != 1 || snap.dependabot[0].checksCell() != unknownCell {
		t.Errorf("Dependabot rows = %+v, want one with its checks not read", snap.dependabot)
	}
	if out := needsYou(snap); strings.Contains(out, "merge PR #9") {
		t.Errorf("asked for a merge it couldn't judge\ngot:\n%s", out)
	}
}

// Auto-merge can merge at the call for a token allowed past the rule, so a
// PR missing a required check must never reach it.
func TestDependabotLeavesAMissingRequiredCheck(t *testing.T) {
	t.Parallel()
	for _, auto := range []bool{true, false} {
		t.Run(fmt.Sprintf("auto %v", auto), func(t *testing.T) {
			t.Parallel()
			buf := captureLog(t)
			st := autoDependabotRepo(greenDependabotPR(), auto)
			st.RulesetChecks = []string{"CodeQL"}
			cfg, calls := dependabotDrain(t, st, true)
			if err := drain(context.Background(), cfg); err != nil {
				t.Fatalf("drain: %v", err)
			}
			if got := ghCalls(t, calls, "pr merge"); got != 0 {
				t.Errorf("pr merge called %d times with a required check missing", got)
			}
			out := buf.String()
			if want := "Dependabot PR #20: required check CodeQL hasn't reported — left for a human"; !strings.Contains(out, want) {
				t.Errorf("log is missing %q\ngot:\n%s", want, out)
			}
			if strings.Contains(out, "ready to merge") {
				t.Errorf("called it ready\ngot:\n%s", out)
			}
		})
	}
}
