package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// A PR broken for over an hour with nothing pushed is flagged; one broken for
// twenty minutes, one with a newer commit, and one whose issue `work` won't
// take (parked, proposed) are not. Each reason counts from its own date.
func TestUnattendedPRs(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	pr := func(n int, v prView) statusPR { return statusPR{number: n, issue: n, detailed: true, view: v} }

	cases := []struct {
		name   string
		pr     statusPR
		queue  string        // where the PR's issue sits: "" for ready
		want   string        // reason, "" for not flagged
		broken time.Duration // when flagged
	}{
		{"red 2h", pr(1, prView{checks: checksFailing, failedAt: ago(2 * time.Hour), branchAt: ago(3 * time.Hour)}),
			"", brokenChecks, 2 * time.Hour},
		{"red 20m", pr(2, prView{checks: checksFailing, failedAt: ago(20 * time.Minute), branchAt: ago(3 * time.Hour)}),
			"", "", 0},
		{"red, no check date, counts from the commit",
			pr(3, prView{checks: checksFailing, branchAt: ago(3 * time.Hour)}), "", brokenChecks, 3 * time.Hour},
		{"newer commit", pr(4, prView{checks: checksFailing,
			failedAt: ago(3 * time.Hour), branchAt: ago(2 * time.Hour)}), "", "", 0},
		{"parked", pr(5, prView{checks: checksFailing, failedAt: ago(2 * time.Hour)}), "parked", "", 0},
		{"proposed", pr(12, prView{checks: checksFailing, failedAt: ago(2 * time.Hour)}), "proposed", "", 0},
		{"awaiting an answer", pr(13, prView{checks: checksFailing, failedAt: ago(2 * time.Hour)}),
			"blocked", brokenChecks, 2 * time.Hour},
		{"conflict 3h", pr(6, prView{mergeable: "CONFLICTING", branchAt: ago(3 * time.Hour)}),
			"", brokenConflict, 3 * time.Hour},
		{"review 2h", pr(7, prView{changesRequested: true, reviewedAt: ago(2 * time.Hour), branchAt: ago(5 * time.Hour)}),
			"", brokenReview, 2 * time.Hour},
		{"review answered", pr(8, prView{changesRequested: true, reviewedAt: ago(5 * time.Hour), branchAt: ago(2 * time.Hour)}),
			"", "", 0},
		{"/polako comment 2h", pr(14, prView{mergeable: "MERGEABLE", checks: checksPassing,
			commands: []prCommand{{id: 1, at: ago(2 * time.Hour)}}, branchAt: ago(5 * time.Hour)}),
			"", brokenComment, 2 * time.Hour},
		{"green", pr(9, prView{mergeable: "MERGEABLE", checks: checksPassing, branchAt: ago(9 * time.Hour)}), "", "", 0},
		{"not read", statusPR{number: 10, issue: 10, view: prView{checks: checksFailing, failedAt: ago(9 * time.Hour)}},
			"", "", 0},
		{"no date at all", pr(11, prView{mergeable: "CONFLICTING"}), "", "", 0},
	}
	for _, c := range cases {
		var q issueQueues
		switch c.queue {
		case "":
			q.ready = []int{c.pr.issue}
		case "blocked":
			q.blocked = []int{c.pr.issue}
		case "parked":
			q.parked = []int{c.pr.issue}
		case "proposed":
			q.proposed = []int{c.pr.issue}
		}
		got := unattendedPRs([]statusPR{c.pr}, q, now)
		switch {
		case c.want == "" && len(got) != 0:
			t.Errorf("%s: flagged %+v, want nothing", c.name, got)
		case c.want != "" && len(got) != 1:
			t.Errorf("%s: got %+v, want one %s", c.name, got, c.want)
		case c.want != "" && (got[0].reason != c.want || got[0].broken != c.broken):
			t.Errorf("%s: got %s for %v, want %s for %v", c.name, got[0].reason, got[0].broken, c.want, c.broken)
		}
	}
}

// The needs-you clause names the PR, what's broken and for how long, and the
// verb that fixes it.
func TestNeedsYouNamesAnUnattendedPR(t *testing.T) {
	t.Parallel()
	snap := statusSnapshot{
		prs: []statusPR{{number: 61, issue: 14, detailed: true,
			view: prView{checks: checksFailing, failing: []string{"build"}}}},
		unattended: []unattendedPR{{number: 61, issue: 14, reason: brokenChecks, broken: 3*time.Hour + 20*time.Second}},
	}
	snap.next = 14
	want := "needs you\n  - PR #61 has failed checks for 3h, nothing pushed — a shift would fix it:\n      polako work"
	if got := needsYou(snap); got != want {
		t.Errorf("needsYou = %q, want %q", got, want)
	}
	// A shift takes #9 first and waits on it, so it won't reach #61 yet.
	snap.next = 9
	want = "needs you\n  - PR #61 has failed checks for 3h, nothing pushed — a shift gets to it after #9:\n      polako work"
	if got := needsYou(snap); got != want {
		t.Errorf("needsYou = %q, want %q", got, want)
	}
}

// parsePRStatus keeps the newest failing check's finish time; a passing
// check's date, however new, isn't when the PR broke. A StatusContext's only
// date is startedAt.
func TestParsePRStatusReadsWhenChecksFailed(t *testing.T) {
	t.Parallel()
	raw := `{"state":"OPEN","mergeable":"MERGEABLE","statusCheckRollup":[
		{"__typename":"CheckRun","name":"a","status":"COMPLETED","conclusion":"FAILURE","completedAt":"2026-12-16T09:00:00Z"},
		{"__typename":"StatusContext","context":"b","state":"ERROR","startedAt":"2026-12-16T09:30:00Z"},
		{"__typename":"CheckRun","name":"c","status":"COMPLETED","conclusion":"SUCCESS","completedAt":"2026-12-16T11:00:00Z"}
	]}`
	v, err := parsePRStatus([]byte(raw))
	if err != nil {
		t.Fatalf("parsePRStatus: %v", err)
	}
	if want := time.Date(2026, 12, 16, 9, 30, 0, 0, time.UTC); !v.failedAt.Equal(want) {
		t.Errorf("failedAt = %v, want %v", v.failedAt, want)
	}
}

// End to end through the fake gh: twelve open PRs are all read (statusPRs
// is past twelve), the red one with an old commit is flagged, and -json
// carries it under unattended.
func TestStatusFlagsAnUnattendedPR(t *testing.T) {
	t.Parallel()
	issues := map[string]*fakeIssue{}
	prs := map[string]*fakePR{}
	for n := 1; n <= 12; n++ {
		issues[fmt.Sprint(n)] = &fakeIssue{Open: true}
		prs[fmt.Sprintf("issue-%d", n)] = &fakePR{Number: 100 + n, State: "OPEN", Mergeable: "MERGEABLE",
			Checks: []string{"SUCCESS"}, CommittedAt: statusNow.Add(-time.Hour).Format(time.RFC3339)}
	}
	// No check date in the fake's rollup, so this counts from the commit.
	prs["issue-3"].Checks = []string{"FAILURE"}
	prs["issue-3"].CommittedAt = statusNow.Add(-3 * time.Hour).Format(time.RFC3339)
	cfg, _ := statusConfigFor(t, &ghState{Issues: issues, PRs: prs})

	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	if len(snap.undetailed) != 0 {
		t.Errorf("undetailed = %v, want all twelve read", snap.undetailed)
	}
	if want := "PR #103 has failed checks for 3h, nothing pushed — a shift gets to it after #1:\n      polako work"; !strings.Contains(needsYou(snap), want) {
		t.Errorf("needsYou = %q, want it to contain %q", needsYou(snap), want)
	}

	var out strings.Builder
	if err := renderStatusJSON(&out, cfg, snap); err != nil {
		t.Fatalf("renderStatusJSON: %v", err)
	}
	var doc statusDoc
	if err := json.Unmarshal([]byte(out.String()), &doc); err != nil {
		t.Fatalf("output did not parse as JSON: %v\n%s", err, out.String())
	}
	want := []statusDocUnattended{{PR: 103, Issue: 3, Reason: "checks", BrokenSeconds: 3 * 3600}}
	if !slices.Equal(doc.Unattended, want) {
		t.Errorf("unattended = %+v, want %+v", doc.Unattended, want)
	}
}

// An empty list is `[]`, never null, like every array in the document.
func TestStatusJSONUnattendedIsNeverNull(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	if err := renderStatusJSON(&out, config{}, statusSnapshot{}); err != nil {
		t.Fatalf("renderStatusJSON: %v", err)
	}
	if !strings.Contains(out.String(), `"unattended": []`) {
		t.Errorf("want \"unattended\": [], got:\n%s", out.String())
	}
}
