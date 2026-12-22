package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// A shift stopped while #2's PR waited on its merge, then #1 was labelled
// ready. The next shift waits on #2's PR before it starts #1.
func TestDrainWaitsOnAnOpenPRBeforeALowerIssue(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"1": {Open: true, Labels: []string{"ready"}},
			"2": {Open: true, Labels: []string{"ready"}},
		},
		PRs: map[string]*fakePR{"issue-2": {Number: 9, State: "OPEN", Mergeable: "MERGEABLE", MergeOnRead: 2}},
	})
	cfg.label = "ready"

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	if finalGhState(t, path).Issues["2"].Open {
		t.Error("#2 is still open after its PR merged")
	}
	out := buf.String()
	merged, started := strings.Index(out, "PR #9 merged"), strings.Index(out, "=== Issue #1 ===")
	if merged < 0 || started < 0 || started < merged {
		t.Errorf("want PR #9 merged before #1 starts\ngot:\n%s", out)
	}
}

// Which issue comes first, asked of all three that answer it: the shift,
// `work -dry-run` and `status`. #1 is ready in every case.
func TestAnOpenPRGoesFirst(t *testing.T) {
	t.Parallel()
	open := func(n int) *fakePR { return &fakePR{Number: n, State: "OPEN", Mergeable: "MERGEABLE"} }
	by := func(who string, n int) *fakePR {
		return &fakePR{Number: n, State: "OPEN", Mergeable: "MERGEABLE", Author: who}
	}
	mine := func() *fakeIssue {
		return &fakeIssue{Open: true, Labels: []string{claimsLabel}, Assignees: []string{"bob"}}
	}
	cases := map[string]struct {
		issues map[string]*fakeIssue // beside #1
		prs    map[string]*fakePR
		strict bool
		claims bool
		want   int
	}{
		"a ready issue with an open PR": {
			issues: map[string]*fakeIssue{"2": {Open: true}, "3": {Open: true}},
			prs:    map[string]*fakePR{"issue-3": open(9)}, want: 3},
		"the lower of two": {
			issues: map[string]*fakeIssue{"2": {Open: true}, "3": {Open: true}},
			prs:    map[string]*fakePR{"issue-3": open(8), "issue-2": open(9)}, want: 2},
		"an issue still marked awaiting-answer": {
			issues: map[string]*fakeIssue{"2": {Open: true, Labels: []string{awaitingAnswerLabel}}},
			prs:    map[string]*fakePR{"issue-2": open(9)}, want: 2},
		"under -strict-order": {
			issues: map[string]*fakeIssue{"2": {Open: true}},
			prs:    map[string]*fakePR{"issue-2": open(9)}, strict: true, want: 2},
		"not a merged or a closed PR": {
			issues: map[string]*fakeIssue{"2": {Open: true}, "3": {Open: true}},
			prs: map[string]*fakePR{"issue-2": {Number: 8, State: "CLOSED"},
				"issue-3": {Number: 9, State: "MERGED"}}, want: 1},
		"not a fork's PR": {
			issues: map[string]*fakeIssue{"2": {Open: true}},
			prs: map[string]*fakePR{"issue-2": {Number: 9, State: "OPEN", Mergeable: "MERGEABLE",
				Author: "mallory", CrossRepo: true}}, want: 1},
		"not a parked issue's": {
			issues: map[string]*fakeIssue{"2": {Open: true, Labels: []string{needsHumanLabel}}},
			prs:    map[string]*fakePR{"issue-2": open(9)}, want: 1},
		"not a held-back issue's": {
			issues: map[string]*fakeIssue{"2": {Open: true, BlockedBy: []int{1}}},
			prs:    map[string]*fakePR{"issue-2": open(9)}, want: 1},
		"not a design request's": {
			issues: map[string]*fakeIssue{"2": {Open: true, Labels: []string{designLabel}}},
			prs:    map[string]*fakePR{"issue-2": open(9)}, want: 1},
		"your claim with a PR before your lower one": {
			issues: map[string]*fakeIssue{"2": mine(), "3": mine()},
			prs:    map[string]*fakePR{"issue-3": open(9)}, claims: true, want: 3},
		"your claim before an unassigned issue's PR": {
			issues: map[string]*fakeIssue{"2": mine(), "3": {Open: true}},
			prs:    map[string]*fakePR{"issue-3": open(9)}, claims: true, want: 2},
		"your PR from before claims were on": {
			issues: map[string]*fakeIssue{"2": {Open: true}},
			prs:    map[string]*fakePR{"issue-2": open(9)}, claims: true, want: 2},
		"not a teammate's from before claims were on": {
			issues: map[string]*fakeIssue{"2": {Open: true}},
			prs:    map[string]*fakePR{"issue-2": by("alice", 9)}, claims: true, want: 1},
		"a teammate's, handed to you": {
			issues: map[string]*fakeIssue{"2": mine(), "3": mine()},
			prs:    map[string]*fakePR{"issue-3": by("alice", 9)}, claims: true, want: 3},
		"a teammate's, handed to you, under -strict-order": {
			issues: map[string]*fakeIssue{"2": {Open: true}, "3": mine()},
			prs:    map[string]*fakePR{"issue-3": by("alice", 9)}, strict: true, claims: true, want: 3},
		"not a teammate's claim": {
			issues: map[string]*fakeIssue{"2": {Open: true, Labels: []string{claimsLabel}, Assignees: []string{"alice"}}},
			prs:    map[string]*fakePR{"issue-2": open(9)}, claims: true, want: 1},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			buf := captureLog(t)
			c.issues["1"] = &fakeIssue{Open: true}
			state := func() *ghState {
				if c.claims {
					st := bobClaimsState(c.issues)
					st.PRs = c.prs
					return st
				}
				return &ghState{Issues: c.issues, PRs: c.prs}
			}
			cfg, _ := drainConfig(t, "stream", state())
			cfg.strictOrder, cfg.claims = c.strict, c.claims
			if c.claims {
				cfg.claimsViewer = "bob"
			}
			if got := pickOnce(t, cfg); got != c.want {
				t.Errorf("the shift picks #%d, want #%d", got, c.want)
			}

			var out strings.Builder
			if err := dryRun(context.Background(), cfg, &out); err != nil {
				t.Fatalf("dryRun: %v", err)
			}
			said := fmt.Sprintf("Issue #%d would be worked next", c.want)
			if c.prs[fmt.Sprintf("issue-%d", c.want)] != nil {
				said = fmt.Sprintf("Issue #%d already has PR #", c.want)
			}
			if !strings.Contains(buf.String(), said) {
				t.Errorf("-dry-run doesn't say %q\ngot:\n%s", said, buf.String())
			}

			scfg, _ := statusConfigFor(t, state())
			scfg.strictOrder = c.strict
			snap, err := readStatus(context.Background(), scfg, statusNow)
			if err != nil {
				t.Fatalf("readStatus: %v", err)
			}
			if snap.next != c.want {
				t.Errorf("status says next is #%d, want #%d", snap.next, c.want)
			}
		})
	}
}

// -skip is how an operator says not to wait on a PR.
func TestSkipPassesOverAnOpenPR(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, _ := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}, "2": {Open: true}},
		PRs:    map[string]*fakePR{"issue-2": {Number: 9, State: "OPEN", Mergeable: "MERGEABLE"}},
	})
	cfg.skip = map[int]bool{2: true}
	if got := pickOnce(t, cfg); got != 1 {
		t.Errorf("picked #%d, want #1", got)
	}
}

// A shift that can't tell whether a PR is open stops, rather than start a
// second issue beside one.
func TestDrainStopsWhenOpenPRsWontRead(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "stream", &ghState{
		Issues:    map[string]*fakeIssue{"1": {Open: true}},
		FailReads: map[string]int{"pr list": ghReads},
	})
	if err := drain(context.Background(), cfg); err == nil {
		t.Fatal("the shift carried on without knowing which PRs are open")
	}
	if strings.Contains(buf.String(), "=== Issue") {
		t.Errorf("an issue was picked up anyway:\n%s", buf.String())
	}
}
