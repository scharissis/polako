package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// bobClaimsState is a pretend repository with claims turned on, run as bob.
func bobClaimsState(issues map[string]*fakeIssue) *ghState {
	return &ghState{
		ViewerLogin:       "bob",
		Labels:            []string{claimsLabel},
		LabelDescriptions: map[string]string{claimsLabel: claimsLabelDescription},
		Issues:            issues,
	}
}

// claimsDrainConfig is drainConfig with claims on, the way preflight leaves
// it for bob.
func claimsDrainConfig(t *testing.T, st *ghState) config {
	t.Helper()
	cfg, _ := drainConfig(t, "stream", st)
	cfg.claims, cfg.claimsViewer = true, "bob"
	return cfg
}

func pickOnce(t *testing.T, cfg config) int {
	t.Helper()
	issue, done, err := newShift(cfg).pick(context.Background())
	if err != nil || done {
		t.Fatalf("pick = %d, done %v, err %v", issue, done, err)
	}
	return issue
}

// The ticket's own drain cases, as bob.
func TestPickSkipsIssuesClaimedBySomeoneElse(t *testing.T) {
	t.Parallel()
	claimed := []string{claimsLabel}
	cases := map[string]struct {
		issues map[string]*fakeIssue
		want   int
	}{
		"#12 claimed by alice": {map[string]*fakeIssue{
			"12": {Open: true, Labels: claimed, Assignees: []string{"alice"}},
			"14": {Open: true},
		}, 14},
		"#12 claimed by bob comes before an unassigned #10": {map[string]*fakeIssue{
			"10": {Open: true},
			"12": {Open: true, Labels: claimed, Assignees: []string{"bob"}},
		}, 12},
		"#12 assigned to bob without the label is worked by hand": {map[string]*fakeIssue{
			"12": {Open: true, Assignees: []string{"bob"}},
			"14": {Open: true},
		}, 14},
		"alice assigned before bob": {map[string]*fakeIssue{
			"12": {Open: true, Labels: claimed, Assignees: []string{"alice", "bob"}},
			"14": {Open: true},
		}, 14},
		// The listing serves assignees sorted, so bob comes first there: only
		// the events say zed was assigned first.
		"zed assigned before bob, listed after": {map[string]*fakeIssue{
			"12": {Open: true, Labels: claimed, Assignees: []string{"zed", "bob"}},
			"14": {Open: true},
		}, 14},
		"bob assigned before alice": {map[string]*fakeIssue{
			"10": {Open: true},
			"12": {Open: true, Labels: claimed, Assignees: []string{"bob", "alice"}},
		}, 12},
		"the label alone, nobody assigned, is unclaimed": {map[string]*fakeIssue{
			"12": {Open: true, Labels: claimed},
			"14": {Open: true},
		}, 12},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := pickOnce(t, claimsDrainConfig(t, bobClaimsState(c.issues))); got != c.want {
				t.Errorf("picked #%d, want #%d", got, c.want)
			}
		})
	}
}

// The hand-over removes every assignee: one assigned before you would
// otherwise hold the claim after it.
func TestUnattendedHandOverRemovesEveryAssignee(t *testing.T) {
	t.Parallel()
	u := unattendedPR{number: 61, issue: 12, reason: brokenChecks, broken: 3 * time.Hour,
		holder: "alice", assignees: []string{"alice", "carol"}}
	want := "gh issue edit 12 --remove-assignee alice,carol --add-assignee @me"
	if got := unattendedClause(u, 0).cmds; !slices.Contains(got, want) {
		t.Errorf("clause = %q, want it to contain %q", got, want)
	}
}

// -strict-order holds the queue behind a flagged issue, and a claim of your
// own doesn't jump it.
func TestStrictOrderKeepsItsPlaceOverMine(t *testing.T) {
	t.Parallel()
	cfg := claimsDrainConfig(t, bobClaimsState(map[string]*fakeIssue{
		"5": {Open: true, Labels: []string{awaitingAnswerLabel}},
		"9": {Open: true, Labels: []string{claimsLabel}, Assignees: []string{"bob"}},
	}))
	cfg.strictOrder = true
	if got := pickOnce(t, cfg); got != 5 {
		t.Errorf("picked #%d, want #5 — the flagged issue holds its place", got)
	}
}

// With claims off nothing changes: an assigned issue is worked like any
// other, and the listing doesn't ask for assignees.
func TestClaimsOffIgnoresAssignees(t *testing.T) {
	t.Parallel()
	cfg, _ := drainConfig(t, "stream", &ghState{Issues: map[string]*fakeIssue{
		"12": {Open: true, Labels: []string{claimsLabel}, Assignees: []string{"alice"}},
		"14": {Open: true},
	}})
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)
	if got := pickOnce(t, cfg); got != 12 {
		t.Errorf("picked #%d, want #12", got)
	}
	argv, err := os.ReadFile(calls)
	if err != nil {
		t.Fatalf("reading the gh call log: %v", err)
	}
	if strings.Contains(string(argv), "assignees") || strings.Contains(string(argv), "/events") {
		t.Errorf("claims off read assignees:\n%s", argv)
	}
}

// Events are read only for a claimed issue with several assignees.
func TestClaimsReadEventsOnlyForSeveralAssignees(t *testing.T) {
	t.Parallel()
	cfg := claimsDrainConfig(t, bobClaimsState(map[string]*fakeIssue{
		"11": {Open: true, Assignees: []string{"alice", "bob"}},
		"12": {Open: true, Labels: []string{claimsLabel}, Assignees: []string{"alice"}},
		"13": {Open: true, Labels: []string{claimsLabel}, Assignees: []string{"alice", "bob"}},
	}))
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)
	if _, err := openQueues(context.Background(), cfg); err != nil {
		t.Fatalf("openQueues: %v", err)
	}
	argv, err := os.ReadFile(calls)
	if err != nil {
		t.Fatalf("reading the gh call log: %v", err)
	}
	if got := strings.Count(string(argv), "/events"); got != 1 {
		t.Errorf("events read %d times, want once (#13 only):\n%s", got, argv)
	}
	if !strings.Contains(string(argv), "issues/13/events") {
		t.Errorf("events not read for #13:\n%s", argv)
	}
}

// taken sits after design and before awaiting-answer: an idle shift never
// reruns a teammate's question, and a design request stays a design request.
func TestTakenPrecedence(t *testing.T) {
	t.Parallel()
	claims := claimView{on: true, viewer: "bob"}
	alice := []ghLogin{{Login: "alice"}}
	q := sortIssueQueues([]ghIssue{
		{Number: 1, Labels: labelsFrom(claimsLabel, awaitingAnswerLabel), Assignees: alice},
		{Number: 2, Labels: labelsFrom(claimsLabel, designLabel), Assignees: alice},
		{Number: 3, Labels: labelsFrom(claimsLabel, needsHumanLabel), Assignees: alice},
		{Number: 4, Labels: labelsFrom(awaitingAnswerLabel)},
		{Number: 5, Labels: labelsFrom(claimsLabel, awaitingAnswerLabel), Assignees: []ghLogin{{Login: "Bob"}}},
	}, claims)
	if len(q.taken) != 1 || q.taken[0].number != 1 || !q.taken[0].awaiting || q.taken[0].holder != "alice" {
		t.Errorf("taken = %+v, want #1 held by alice, awaiting", q.taken)
	}
	if want := []int{4, 5}; !slices.Equal(q.blocked, want) {
		t.Errorf("blocked = %v, want %v — a teammate's question isn't yours to rerun", q.blocked, want)
	}
	if len(q.design) != 1 || q.design[0].number != 2 {
		t.Errorf("design = %+v, want #2", q.design)
	}
	if want := []int{3}; !slices.Equal(q.parked, want) {
		t.Errorf("parked = %v, want %v", q.parked, want)
	}
	if want := []int{5}; !slices.Equal(q.mine, want) {
		t.Errorf("mine = %v, want %v — login matched case-insensitively", q.mine, want)
	}
	if !slices.Contains(q.open(), 1) {
		t.Errorf("open() = %v, want it to include the taken #1", q.open())
	}
}

func TestClaimHolderFollowsUnassigns(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		events  string
		current []string
		want    string
	}{
		"first assigned": {`[{"id":1,"event":"assigned","assignee":{"login":"alice"}},` +
			`{"id":2,"event":"assigned","assignee":{"login":"bob"}}]`, []string{"bob", "alice"}, "alice"},
		"ids, not page order": {`[{"id":9,"event":"assigned","assignee":{"login":"alice"}},` +
			`{"id":2,"event":"assigned","assignee":{"login":"bob"}}]`, []string{"alice", "bob"}, "bob"},
		"removed and added back queues behind": {`[{"id":1,"event":"assigned","assignee":{"login":"alice"}},` +
			`{"id":2,"event":"assigned","assignee":{"login":"bob"}},` +
			`{"id":3,"event":"unassigned","assignee":{"login":"alice"}},` +
			`{"id":4,"event":"assigned","assignee":{"login":"alice"}}]`, []string{"alice", "bob"}, "bob"},
		"two pages": {`[{"id":1,"event":"assigned","assignee":{"login":"carol"}}]` + "\n" +
			`[{"id":2,"event":"assigned","assignee":{"login":"bob"}}]`, []string{"bob", "carol"}, "carol"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := holderFromEvents([]byte(c.events), 12, c.current)
			if err != nil || got != c.want {
				t.Errorf("holder = %q, %v; want %q", got, err, c.want)
			}
		})
	}
}

func TestDryRunListsTakenIssues(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg := claimsDrainConfig(t, bobClaimsState(map[string]*fakeIssue{
		"12": {Open: true, Labels: []string{claimsLabel}, Assignees: []string{"alice"}},
		"13": {Open: true, Assignees: []string{"carol"}},
		"14": {Open: true},
	}))
	cfg.dryRun = true
	var out strings.Builder
	if err := dryRun(context.Background(), cfg, &out); err != nil {
		t.Fatalf("dryRun: %v", err)
	}
	if want := "Skipping, claimed by someone else: #12 (alice), #13 (carol, by hand)"; !strings.Contains(buf.String(), want) {
		t.Errorf("log lacks %q:\n%s", want, buf.String())
	}
	if !strings.Contains(buf.String(), "Issue #14 would be worked next") {
		t.Errorf("dry run didn't pick #14:\n%s", buf.String())
	}
}

func TestStatusShowsTakenIssues(t *testing.T) {
	t.Parallel()
	st := bobClaimsState(map[string]*fakeIssue{
		"12": {Open: true, Labels: []string{claimsLabel}, Assignees: []string{"alice"}},
		"13": {Open: true, Labels: []string{awaitingAnswerLabel}, Assignees: []string{"carol"}},
		"14": {Open: true},
		"15": {Open: true, Labels: []string{claimsLabel}, Assignees: []string{"bob"}},
	})
	// alice's PR has been red for two hours, nothing pushed since; carol's,
	// on an issue she works by hand, is red too.
	st.PRs = map[string]*fakePR{
		"issue-12": {
			Number: 61, State: "OPEN", Mergeable: "MERGEABLE", Head: "abc", Author: "alice",
			Checks: []string{"FAILURE"}, CommittedAt: statusNow.Add(-2 * time.Hour).Format(time.RFC3339),
		},
		"issue-13": {Number: 62, State: "OPEN", Mergeable: "MERGEABLE", Head: "def", Author: "carol",
			Checks: []string{"FAILURE"}},
	}
	cfg, _ := statusConfigFor(t, st)
	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	var out strings.Builder
	renderStatus(&out, report{}, cfg, snap)
	text := out.String()
	for _, want := range []string{
		"Taken", "2 issues — #12 (alice), #13 (carol, by hand)",
		"Reply on #13",
		"PR #61 (alice's #12) has failed checks for 2h",
		"hand it to your shift:\n      gh issue edit 12 --remove-assignee alice --add-assignee @me",
		"Fix PR #62 (worked by hand, so no polako will)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("status lacks %q:\n%s", want, text)
		}
	}
	if snap.next != 15 {
		t.Errorf("next = #%d, want #15 — bob's own claim first", snap.next)
	}

	var js strings.Builder
	if err := renderStatusJSON(&js, cfg, snap); err != nil {
		t.Fatalf("renderStatusJSON: %v", err)
	}
	var doc struct {
		Queue struct {
			Taken []struct {
				Issue     int      `json:"issue"`
				Holder    string   `json:"holder"`
				Assignees []string `json:"assignees"`
				ByHand    bool     `json:"by_hand"`
			} `json:"taken"`
		} `json:"queue"`
		Unattended []struct {
			Holder string `json:"holder"`
		} `json:"unattended"`
	}
	if err := json.Unmarshal([]byte(js.String()), &doc); err != nil {
		t.Fatalf("parsing -json: %v", err)
	}
	if len(doc.Queue.Taken) != 2 || doc.Queue.Taken[0].Holder != "alice" || !doc.Queue.Taken[1].ByHand {
		t.Errorf("queue.taken = %+v", doc.Queue.Taken)
	}
	if len(doc.Unattended) != 1 || doc.Unattended[0].Holder != "alice" {
		t.Errorf("unattended = %+v, want alice's PR", doc.Unattended)
	}
}
