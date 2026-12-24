package main

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

const healthFooterText = healthFooterPrefix + "repo @ 1a2b3c4 — edit freely; remove the `proposed` label to queue it.\n"

// healthBody is an issue body as review-health files it, with no marker for "".
func healthBody(finding string) string {
	if finding != "" {
		finding = "<!-- polako:finding=" + finding + " -->\n"
	}
	return "## Summary\n\nx\n\n" + finding + healthFooterText
}

// answerHealthSearch is readHealthLedger's search: every issue holding the
// quoted phrase, newest first, a page at a time. The cursor is how many came
// before.
func answerHealthSearch(st *ghState, args []string) (out string, changed bool, code int) {
	vars := map[string]string{}
	for i, a := range args {
		if a == "-f" && i+1 < len(args) {
			k, v, _ := strings.Cut(args[i+1], "=")
			vars[k] = v
		}
	}
	phrase := searchPhrases(vars["q"])[0]
	var numbers []int
	for k, is := range st.Issues {
		if n, err := strconv.Atoi(k); err == nil && strings.Contains(is.Body, phrase) {
			numbers = append(numbers, n)
		}
	}
	slices.Sort(numbers)
	slices.Reverse(numbers)
	first, _ := strconv.Atoi(regexp.MustCompile(`first: (\d+), after`).FindStringSubmatch(vars["query"])[1])
	from, _ := strconv.Atoi(vars["after"])
	to := min(from+first, len(numbers))
	nodes := []map[string]any{}
	for _, n := range numbers[from:to] {
		is := st.Issues[strconv.Itoa(n)]
		state, assoc, reason := "CLOSED", is.Association, any(is.StateReason)
		if is.Open {
			state, reason = "OPEN", nil
		} else if is.StateReason == "" {
			reason = "COMPLETED"
		}
		if assoc == "" {
			assoc = "OWNER"
		}
		labels, prs, events := []map[string]any{}, []map[string]any{}, []map[string]any{}
		for _, l := range is.Labels {
			labels = append(labels, map[string]any{"name": l})
		}
		for _, pr := range is.ClosingPRs {
			repo, prState, _ := strings.Cut(pr, " ")
			prs = append(prs, map[string]any{"merged": prState == "merged", "repository": map[string]any{"nameWithOwner": repo}})
		}
		if !is.Open {
			var closer any
			switch is.Closer {
			case "Commit":
				closer = map[string]any{"__typename": "Commit"}
			case "PullRequest":
				closer = map[string]any{"__typename": "PullRequest", "merged": true}
			}
			events = append(events, map[string]any{"closer": closer})
			if is.Reclosed {
				events = append(events, map[string]any{"closer": nil})
			}
			last, _ := strconv.Atoi(regexp.MustCompile(`timelineItems\(last: (\d+)`).FindStringSubmatch(vars["query"])[1])
			events = events[max(0, len(events)-last):]
		}
		var closedAt any
		if is.ClosedAt != "" {
			closedAt = is.ClosedAt
		}
		nodes = append(nodes, map[string]any{"number": n, "title": is.Title, "state": state, "closedAt": closedAt, "stateReason": reason, "authorAssociation": assoc,
			"body": is.Body, "labels": map[string]any{"nodes": labels}, "subIssuesSummary": map[string]any{"total": is.SubIssues},
			"closedByPullRequestsReferences": map[string]any{"nodes": prs}, "timelineItems": map[string]any{"nodes": events}})
	}
	b, _ := json.Marshal(map[string]any{"data": map[string]any{"search": map[string]any{
		"pageInfo": map[string]any{"hasNextPage": to < len(numbers), "endCursor": strconv.Itoa(to)}, "nodes": nodes}}})
	return string(b), false, 0
}

func ledgerFor(t *testing.T, issues map[string]*fakeIssue) healthLedger {
	t.Helper()
	cfg, _ := statusConfigFor(t, &ghState{Issues: issues})
	led, err := readHealthLedger(context.Background(), cfg)
	if err != nil {
		t.Fatalf("readHealthLedger: %v", err)
	}
	return led
}

// Every way an issue health filed can stand, "" for one the ledger leaves out.
func TestHealthLedgerStates(t *testing.T) {
	t.Parallel()
	planned := "Quoting one:\n\n> " + healthFooterText + "\n" + planFooterLine("docs/designs/x.md") + "\n"
	cases := []struct {
		name string
		is   fakeIssue
		want healthState
	}{
		{"open, proposed", fakeIssue{Open: true, Labels: []string{proposedLabel}}, healthWaiting},
		{"open, let through", fakeIssue{Open: true, Labels: []string{"ready"}}, healthApproved},
		{"an open epic takes a slot too", fakeIssue{Open: true, Labels: []string{proposedLabel}, SubIssues: 3}, healthWaiting},
		{"closed by a merged PR", fakeIssue{Closer: "PullRequest"}, healthBuilt},
		{"closed by a commit, no PR (#385)", fakeIssue{Closer: "Commit"}, healthBuilt},
		{"closed by hand after its PR merged", fakeIssue{ClosingPRs: []string{"Example/Repo merged"}}, healthBuilt},
		{"a commit closed it, reopened, closed by hand", fakeIssue{Closer: "Commit", Reclosed: true}, healthBuilt},
		{"a commit closed it, reopened, not planned", fakeIssue{Closer: "Commit", Reclosed: true, StateReason: "NOT_PLANNED"}, healthDeclined},
		{"closed by hand with a comment (#106)", fakeIssue{Comments: 1}, healthDeclined},
		{"a run's own close, nothing changed", fakeIssue{Comments: 1, Mine: true, StateReason: "COMPLETED"}, healthDeclined},
		{"closed as not planned", fakeIssue{StateReason: "NOT_PLANNED"}, healthDeclined},
		{"not planned after a merged PR", fakeIssue{StateReason: "NOT_PLANNED", ClosingPRs: []string{"example/repo merged"}}, healthDeclined},
		{"its PR never merged", fakeIssue{ClosingPRs: []string{"example/repo open"}}, healthDeclined},
		{"a merged PR in somebody else's repo", fakeIssue{ClosingPRs: []string{"mallory/repo merged"}}, healthDeclined},
		{"closed with proposed still on", fakeIssue{Labels: []string{proposedLabel}}, healthDeclined},
		{"a duplicate", fakeIssue{StateReason: "DUPLICATE"}, ""},
		{"a closed epic", fakeIssue{SubIssues: 3}, ""},
		{"an epic closed as not planned", fakeIssue{SubIssues: 3, StateReason: "NOT_PLANNED"}, healthDeclined},
		{"an epic closed with proposed still on", fakeIssue{SubIssues: 3, Labels: []string{proposedLabel}}, healthDeclined},
		{"an outsider's", fakeIssue{Association: "CONTRIBUTOR"}, ""},
		{"a member's", fakeIssue{Association: "MEMBER"}, healthDeclined},
		{"plan's issue quoting health's footer", fakeIssue{Open: true, Body: planned}, ""},
		{"a hand-written issue quoting the footer", fakeIssue{Open: true, Body: "Health broke:\n\n> " + healthFooterText + "\nPlease fix.\n"}, ""},
		{"a hand-written issue ending in the quote", fakeIssue{Open: true, Body: "Health broke:\n\n> " + healthFooterText}, ""},
		{"a hand-written issue with it in a fence", fakeIssue{Open: true, Body: "Sample:\n\n```\n" + healthFooterText + "```\n"}, ""},
		{"the footer after a fence nobody closed", fakeIssue{Open: true, Body: "New text:\n\n```\nx\n\n" + healthFooterText}, healthApproved},
		{"a note added under the footer", fakeIssue{Open: true, Body: healthBody("") + "\nPS: later.\n"}, healthApproved},
		{"health's own, showing plan's footer", fakeIssue{Open: true, Body: planFooterLine("docs/designs/x.md") + "\n\n" + healthFooterText}, healthApproved},
		{"prose that starts like the footer", fakeIssue{Open: true, Body: healthFooterPrefix + "my advice\n"}, ""},
	}
	issues := map[string]*fakeIssue{}
	for i, c := range cases {
		is := c.is
		if is.Body == "" {
			is.Body = healthBody("")
		}
		issues[strconv.Itoa(i+1)] = &is
	}
	got := map[int]healthState{}
	for _, is := range ledgerFor(t, issues).issues {
		got[is.number] = is.state
	}
	for i, c := range cases {
		if got[i+1] != c.want {
			t.Errorf("%s: state %q, want %q", c.name, got[i+1], c.want)
		}
	}
}

// Equal markers are one finding, standing where its open issue does, and
// every waiting issue counts against the cap whether or not it's a repeat.
func TestHealthLedgerCountsFindingsByMarker(t *testing.T) {
	t.Parallel()
	waiting := []string{proposedLabel}
	led := ledgerFor(t, map[string]*fakeIssue{
		"1": {Body: healthBody("shape/split/a.go")}, // declined, then refiled as #2
		"2": {Open: true, Labels: waiting, Body: healthBody("shape/split/a.go")},
		"3": {Open: true, Labels: waiting, Body: healthBody("shape/split/b.go")}, // two machines filed it
		"4": {Open: true, Labels: waiting, Body: healthBody("shape/split/b.go")},
		"5": {Closer: "PullRequest", Body: healthBody("docs/sample/README.md:Install")}, // built, came back, then a no
		"6": {Body: healthBody("docs/sample/README.md:Install")},
		"7": {Open: true, Body: healthBody("docs/sample/README.md:Usage")}, // being worked; a later copy was closed
		"8": {Body: healthBody("docs/sample/README.md:Usage")},
		"9": {Closer: "Commit", Body: healthBody("")}, "10": {Closer: "Commit", Body: healthBody("")},
		"11": {Body: healthBody("newlens/thing/a.go")}, // a newer skill's lens
	})
	if got := led.waiting(); !slices.Equal(got, []int{2, 3, 4}) {
		t.Errorf("waiting = %v, want [2 3 4]", got)
	}
	want := "3 waiting, against a cap of 5 — docs: 1 approved, 1 declined; shape: 2 waiting; unmarked: 2 built, 1 declined"
	if got := strings.Join(healthLedgerLines(led, 200), "\n"); got != want {
		t.Errorf("row = %q\nwant  %q", got, want)
	}
	// A row exactly as wide as the room stays on one line, one column less wraps.
	width := utf8.RuneCountInString(want)
	if a, b := len(healthLedgerLines(led, width)), len(healthLedgerLines(led, width-1)); a != 1 || b != 2 {
		t.Errorf("lines at %d and %d columns = %d and %d, want 1 and 2", width, width-1, a, b)
	}
	for _, line := range healthLedgerLines(led, 60) {
		if utf8.RuneCountInString(line) > 60 {
			t.Errorf("line runs past 60 columns: %q", line)
		}
	}
	b, err := json.Marshal(toStatusDocHealth(&led))
	if err != nil {
		t.Fatal(err)
	}
	wantJSON := `{"waiting":[2,3,4],"cap":5,"lenses":[` +
		`{"lens":"docs","waiting":0,"approved":1,"built":0,"declined":1},` +
		`{"lens":"shape","waiting":2,"approved":0,"built":0,"declined":0},` +
		`{"lens":"unmarked","waiting":0,"approved":0,"built":2,"declined":1}],"truncated":false}`
	if string(b) != wantJSON {
		t.Errorf("-json = %s\nwant    %s", b, wantJSON)
	}
}

// With no issue open, the last close says where a finding stands, whichever
// issue is newer.
func TestHealthLedgerTakesTheLastClose(t *testing.T) {
	t.Parallel()
	const first, second = "2026-12-01T10:00:00Z", "2026-12-02T10:00:00Z"
	led := ledgerFor(t, map[string]*fakeIssue{
		// #2 was a copy closed by hand while #1 was being built.
		"1": {Closer: "PullRequest", ClosedAt: second, Body: healthBody("shape/split/a.go")},
		"2": {ClosedAt: first, Body: healthBody("shape/split/a.go")},
		// Built, then it came back and was turned down.
		"3": {Closer: "PullRequest", ClosedAt: first, Body: healthBody("shape/split/b.go")},
		"4": {ClosedAt: second, Body: healthBody("shape/split/b.go")},
	})
	got := map[int]healthState{}
	for _, is := range led.findings() {
		got[is.number] = is.state
	}
	if len(got) != 2 || got[1] != healthBuilt || got[4] != healthDeclined {
		t.Errorf("findings = %v, want #1 built and #4 declined", got)
	}
}

func TestHealthLedgerReadsEveryPageAndSaysWhenCutShort(t *testing.T) {
	t.Parallel()
	for n, wantCut := range map[int]bool{healthLedgerPage: false, healthLedgerPage + 1: false, healthLedgerLimit: false, healthLedgerLimit + 1: true} {
		t.Run(strconv.Itoa(n), func(t *testing.T) {
			t.Parallel()
			issues := map[string]*fakeIssue{}
			for i := 1; i <= n; i++ {
				issues[strconv.Itoa(i)] = &fakeIssue{Closer: "Commit", Body: healthBody("")}
			}
			led := ledgerFor(t, issues)
			if want := min(n, healthLedgerLimit); len(led.issues) != want || led.issues[0].number != n {
				t.Errorf("read %d issues, newest #%d; want %d, newest #%d", len(led.issues), led.issues[0].number, want, n)
			}
			row := strings.Join(healthLedgerLines(led, 200), "\n")
			said := strings.Contains(row, fmt.Sprintf("only the newest %d issues were read", healthLedgerLimit))
			if led.truncated != wantCut || said != wantCut || toStatusDocHealth(&led).Truncated != wantCut {
				t.Errorf("truncated = %v, row says so = %v, want %v\n%s", led.truncated, said, wantCut, row)
			}
		})
	}
}

// A repo health never filed on has an empty ledger and no row, and a ledger
// that won't read takes the row with it, not the report.
func TestStatusHealthRow(t *testing.T) {
	t.Parallel()
	filed := map[string]*fakeIssue{"1": {Closer: "PullRequest", Body: healthBody("shape/split/a.go")}}
	for name, c := range map[string]struct {
		st       ghState
		wantRow  string
		wantJSON bool
	}{
		"filed": {ghState{Issues: filed}, "\nHealth         0 waiting, against a cap of 5 — shape: 1 built\nHealth switch  ", true},
		"none":  {ghState{Issues: map[string]*fakeIssue{"1": {Open: true}}}, "", true},
		"unread": {ghState{Issues: filed, FailReads: map[string]int{"api health-ledger": 100}},
			"", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg, _ := statusConfigFor(t, &c.st)
			snap, err := readStatus(context.Background(), cfg, statusNow)
			if err != nil {
				t.Fatalf("readStatus: %v", err)
			}
			var out strings.Builder
			renderStatus(&out, report{}, cfg, snap)
			if c.wantRow == "" && strings.Contains(out.String(), "\nHealth  ") || !strings.Contains(out.String(), c.wantRow) {
				t.Errorf("want row %q, got:\n%s", c.wantRow, out.String())
			}
			doc := statusDocFrom(cfg, snap).Health
			if (doc != nil) != c.wantJSON {
				t.Errorf("-json health = %+v, want one: %v", doc, c.wantJSON)
			}
			if name == "none" && doc != nil && (doc.Waiting == nil || doc.Lenses == nil || len(doc.Lenses) != 0) {
				t.Errorf("-json health = %+v, want empty lists", doc)
			}
		})
	}
}
