package main

// `status` is a read-only derivation of what a drain sees, so it is held to two
// things: it says what the drain would do, and it does none of it. Both are
// tested against the same fake `gh` the drain loop runs on.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// statusNow is the clock every case here is written against, so a "quiet for"
// span is a literal rather than something that drifts with the calendar.
var statusNow = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

// statusConfigFor builds the config the readers take, pointed at a fake gh and
// at a pretend repository. ghRepo is set the way runStatus sets it, so every
// call goes through the --repo and {owner}/{repo} rewriting as well.
func statusConfigFor(t *testing.T, st *ghState) (config, string) {
	t.Helper()
	drainCfg, path := drainConfig(t, "stream", st)
	return config{
		dir:          drainCfg.dir,
		env:          slices.Clone(drainCfg.env), // fake gh/claude handshake, for the child
		ui:           testUI(t),
		ghBin:        drainCfg.ghBin,
		claudeBin:    drainCfg.claudeBin,
		repo:         drainCfg.repo,
		ghRepo:       drainCfg.repo,
		branchPrefix: "issue-",
		ghRetryWait:  time.Millisecond,
		usageTimeout: 5 * time.Second,
		queue:        new(queueMemo),
	}, path
}

// A whole backlog in one snapshot: what is workable, what is waiting on the
// operator, what is parked, which issue a drain would pick up, and what state
// the open PR is in.
func TestStatusReportsWhereTheBacklogStands(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{
			"3":  {Open: true},
			"5":  {Open: true},
			"7":  {Open: true, Labels: []string{awaitingAnswerLabel}, Comments: 2, CommentedAt: statusNow.Add(-26 * time.Hour).Format(time.RFC3339)},
			"9":  {Open: true, Labels: []string{needsHumanLabel}},
			"11": {Open: false},
			"13": {Open: true, BlockedBy: []int{3}},
		},
		PRs: map[string]*fakePR{
			"issue-3": {Number: 40, State: "OPEN", Mergeable: "MERGEABLE", Checks: []string{"SUCCESS"}},
			// On an issue branch, but for an issue nobody has open: finished
			// business, and not part of where the backlog stands.
			"issue-11": {Number: 41, State: "OPEN", Mergeable: "MERGEABLE"},
			// Not an issue branch at all — somebody's own work in the same repo.
			"hotfix": {Number: 42, State: "OPEN", Mergeable: "MERGEABLE"},
		},
	})

	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	if want := []int{3, 5}; !slices.Equal(snap.queues.ready, want) {
		t.Errorf("ready = %v, want %v", snap.queues.ready, want)
	}
	if want := []int{7}; !slices.Equal(snap.queues.blocked, want) {
		t.Errorf("blocked = %v, want %v", snap.queues.blocked, want)
	}
	if want := []int{9}; !slices.Equal(snap.queues.parked, want) {
		t.Errorf("parked = %v, want %v", snap.queues.parked, want)
	}
	if want := []heldBackInfo{{number: 13, blockers: []int{3}}}; !heldBackEqual(snap.queues.heldBack, want) {
		t.Errorf("heldBack = %+v, want %+v", snap.queues.heldBack, want)
	}
	if snap.next != 3 {
		t.Errorf("next = %d, want the lowest ready issue #3", snap.next)
	}
	if len(snap.prs) != 1 || snap.prs[0].number != 40 {
		t.Fatalf("prs = %+v, want only PR #40 on issue-3", snap.prs)
	}

	var out strings.Builder
	renderStatus(&out, report{}, cfg, snap)
	printed := out.String()
	for _, want := range []string{
		"example/repo",
		"Ready         2 issues — #3, #5",
		"Held back     1 issue — #13 (behind #3)",
		"Awaiting you  1 issue — #7 (quiet 26h)",
		"Parked        1 issue — #9\n",
		"Next          #3 — its branch already has PR #40",
		"#40  issue-3  #3     mergeable  passing  clear",
		"Needs you\n  - Reply on #7\n  - Review and merge PR #40\n" +
			"  - Decide what to do about #9 (drop needs-human to requeue)",
	} {
		if !strings.Contains(printed, want) {
			t.Errorf("report is missing %q\ngot:\n%s", want, printed)
		}
	}
	// No PR, comment or closed issue's text reaches the terminal: open
	// issues' titles are the one text it shows (none in this fixture).
	for _, unwanted := range []string{"#41", "#42", "hotfix", "issue-11"} {
		if strings.Contains(printed, unwanted) {
			t.Errorf("report names %q, which is not part of where the backlog stands\ngot:\n%s",
				unwanted, printed)
		}
	}

	// The whole report, byte for byte, with report{} — the zero value, and
	// what every pipe gets: no call site decided to colour anything, so
	// today's plain bytes must be untouched by the renderer that now sits in
	// front of them. Captured from this exact scenario, not re-derived from
	// the new renderer — the same rule stats.go's TestStatsReport already
	// follows for its own report.
	want := `example/repo
  Ready         2 issues — #3, #5
  Held back     1 issue — #13 (behind #3)
  Awaiting you  1 issue — #7 (quiet 26h)
  Parked        1 issue — #9
  Next          #3 — its branch already has PR #40, so it would wait on that rather than run the skill again

Open PRs on issue branches
  PR   Branch   Issue  Mergeable  Checks   Review  URL
  #40  issue-3  #3     mergeable  passing  clear   https://example.invalid/pr/40

Health switch  Off — it's a polako-health label on GitHub, which ` + "`polako setup -apply`" + ` can add

Needs you
  - Reply on #7
  - Review and merge PR #40
  - Decide what to do about #9 (drop needs-human to requeue)
`
	if printed != want {
		t.Errorf("report differs\n--- got ---\n%s\n--- want ---\n%s", printed, want)
	}
}

// The same backlog as TestStatusReportsWhereTheBacklogStands, this time
// through `-json`. Same snapshot, same facts — the assertions below are the
// text test's own assertions translated field by field, so the two reports
// cannot silently disagree about the same backlog.
func TestStatusJSONMatchesTheTextReport(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{
			"3":  {Open: true},
			"5":  {Open: true},
			"7":  {Open: true, Labels: []string{awaitingAnswerLabel}, Comments: 2, CommentedAt: statusNow.Add(-26 * time.Hour).Format(time.RFC3339)},
			"9":  {Open: true, Labels: []string{needsHumanLabel}},
			"11": {Open: false},
			"13": {Open: true, BlockedBy: []int{3}},
		},
		PRs: map[string]*fakePR{
			"issue-3":  {Number: 40, State: "OPEN", Mergeable: "MERGEABLE", Checks: []string{"SUCCESS"}},
			"issue-11": {Number: 41, State: "OPEN", Mergeable: "MERGEABLE"},
			"hotfix":   {Number: 42, State: "OPEN", Mergeable: "MERGEABLE"},
		},
	})

	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}

	var out strings.Builder
	if err := renderStatusJSON(&out, cfg, snap); err != nil {
		t.Fatalf("renderStatusJSON: %v", err)
	}
	var doc statusDoc
	if err := json.Unmarshal([]byte(out.String()), &doc); err != nil {
		t.Fatalf("output did not parse as JSON: %v\n%s", err, out.String())
	}

	if doc.Repo != "example/repo" {
		t.Errorf("repo = %q, want %q", doc.Repo, "example/repo")
	}
	want := statusDocQueue{
		Ready:      []int{3, 5},
		HeldBack:   []statusDocHeldBack{{Issue: 13, Blockers: []int{3}}},
		Blocked:    []statusDocBlocked{{Issue: 7, QuietSeconds: ptrInt64(26 * 3600)}},
		Parked:     []statusDocParked{{Issue: 9, Entries: []string{}}},
		Proposed:   []int{},
		Containers: []statusDocContainer{},
	}
	if !slices.Equal(doc.Queue.Ready, want.Ready) ||
		!slices.EqualFunc(doc.Queue.HeldBack, want.HeldBack, func(a, b statusDocHeldBack) bool {
			return a.Issue == b.Issue && slices.Equal(a.Blockers, b.Blockers)
		}) ||
		!slices.EqualFunc(doc.Queue.Parked, want.Parked, func(a, b statusDocParked) bool {
			return a.Issue == b.Issue && slices.Equal(a.Entries, b.Entries)
		}) ||
		!slices.Equal(doc.Queue.Proposed, want.Proposed) ||
		!slices.Equal(doc.Queue.Containers, want.Containers) ||
		!slices.EqualFunc(doc.Queue.Blocked, want.Blocked, func(a, b statusDocBlocked) bool {
			return a.Issue == b.Issue && a.QuietSeconds != nil && b.QuietSeconds != nil && *a.QuietSeconds == *b.QuietSeconds
		}) {
		t.Errorf("queue = %+v, want %+v", doc.Queue, want)
	}
	if doc.Next.Issue != 3 || !strings.Contains(doc.Next.Reason, "its branch already has PR #40") {
		t.Errorf("next = %+v, want issue 3 and the restart-safety reason", doc.Next)
	}
	if len(doc.PRs) != 1 {
		t.Fatalf("prs = %+v, want only PR #40 on issue-3", doc.PRs)
	}
	if pr := doc.PRs[0]; pr.Number != 40 || pr.Branch != "issue-3" || pr.Issue != 3 ||
		pr.Mergeable != "mergeable" || pr.Checks != "passing" || pr.Review != "clear" {
		t.Errorf("pr = %+v, want #40 on issue-3, mergeable/passing/clear", pr)
	}
	if want := "needs you: reply on #7; review and merge PR #40; " +
		"decide what to do about #9 (drop needs-human to requeue)"; "needs you: "+strings.Join(doc.NeedsYou, "; ") != want {
		t.Errorf("needs_you = %v, want it to join into %q", doc.NeedsYou, want)
	}
	if doc.Dependabot == nil || len(doc.Dependabot) != 0 {
		t.Errorf("dependabot = %v, want [] on a repo with no Dependabot PR", doc.Dependabot)
	}
	// The two PRs on issue-11 and the hotfix branch never reach the report at
	// all — same exclusion the text renderer applies.
	for _, unwanted := range []int{41, 42} {
		for _, pr := range doc.PRs {
			if pr.Number == unwanted {
				t.Errorf("JSON named PR #%d, which is not part of where the backlog stands", unwanted)
			}
		}
	}
}

func ptrInt64(n int64) *int64 { return &n }

// Issue #968: open Dependabot PRs get their own block, one row each with its
// checks, since no issue branch covers them. A fork PR and a closed one stay
// out, and a repo with none prints no block at all (the byte-for-byte report
// in TestStatusReportsWhereTheBacklogStands has none).
func TestStatusListsOpenDependabotPRs(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{"3": {Open: true}},
		PRs: map[string]*fakePR{
			"dependabot/github_actions/actions-1": {Number: 50, State: "OPEN", Author: dependabotAuthor,
				Title: "Bump the actions group with 2 updates", Checks: []string{"SUCCESS"}},
			"dependabot/npm/left-pad-2": {Number: 51, State: "OPEN", Author: dependabotAuthor,
				Title: "Bump left-pad from 1 to 2", Checks: []string{"test:FAILURE", "vet:SUCCESS"}},
			"dependabot/npm/right-pad-3": {Number: 52, State: "OPEN", Author: dependabotAuthor,
				Title: "Bump right-pad from 2 to 3", Checks: []string{"PENDING"}},
			"dependabot/fork":   {Number: 53, State: "OPEN", Author: dependabotAuthor, CrossRepo: true},
			"dependabot/merged": {Number: 49, State: "MERGED", Author: dependabotAuthor},
		},
	})
	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	var out strings.Builder
	renderStatus(&out, report{}, cfg, snap)
	want := `
Open Dependabot PRs
  PR   Title                                  Checks          URL
  #50  Bump the actions group with 2 updates  passing         https://example.invalid/pr/50
  #51  Bump left-pad from 1 to 2              failing (test)  https://example.invalid/pr/51
  #52  Bump right-pad from 2 to 3             pending         https://example.invalid/pr/52
`
	if !strings.Contains(out.String(), want) {
		t.Errorf("report is missing the Dependabot block %q\ngot:\n%s", want, out.String())
	}
	for _, unwanted := range []string{"#49", "#53"} {
		if strings.Contains(out.String(), unwanted) {
			t.Errorf("report names %s, a closed or fork PR\ngot:\n%s", unwanted, out.String())
		}
	}

	var js strings.Builder
	if err := renderStatusJSON(&js, cfg, snap); err != nil {
		t.Fatalf("renderStatusJSON: %v", err)
	}
	var doc statusDoc
	if err := json.Unmarshal([]byte(js.String()), &doc); err != nil {
		t.Fatalf("output did not parse as JSON: %v", err)
	}
	wantDocs := []statusDocDependabot{
		{Number: 50, Title: "Bump the actions group with 2 updates", Branch: "dependabot/github_actions/actions-1",
			URL: "https://example.invalid/pr/50", Checks: "passing"},
		{Number: 51, Title: "Bump left-pad from 1 to 2", Branch: "dependabot/npm/left-pad-2",
			URL: "https://example.invalid/pr/51", Checks: "failing (test)"},
		{Number: 52, Title: "Bump right-pad from 2 to 3", Branch: "dependabot/npm/right-pad-3",
			URL: "https://example.invalid/pr/52", Checks: "pending"},
	}
	if !slices.Equal(doc.Dependabot, wantDocs) {
		t.Errorf("dependabot = %+v, want %+v", doc.Dependabot, wantDocs)
	}
}

// Issue #511: every open issue GitHub reports has to land in exactly one
// queue bucket — ready, held back, awaiting you, parked, proposed or
// containers — and every non-empty bucket has to have its own row in the
// rendered report. The second half is the regression this guards against:
// heldBack existed and was already counted by q.open() before this issue,
// but the rows never rendered it, so a held-back issue was computed and
// then silently dropped on the way to the terminal.
func TestQueueRowsNameEveryOpenIssueExactlyOnce(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{
			"101": {Open: true},                                        // ready
			"102": {Open: true, BlockedBy: []int{101}},                 // held back
			"103": {Open: true, Labels: []string{awaitingAnswerLabel}}, // awaiting you
			"104": {Open: true, Labels: []string{needsHumanLabel}},     // parked
			"105": {Open: true, Labels: []string{proposedLabel}},       // proposed
			"106": {Open: true, SubIssues: 2, SubIssuesCompleted: 1},   // container
			"107": {Open: true, Labels: []string{designLabel}},         // design
		},
	})
	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	q := snap.queues

	buckets := map[int]int{}
	for _, n := range q.ready {
		buckets[n]++
	}
	for _, h := range q.heldBack {
		buckets[h.number]++
	}
	for _, n := range q.blocked {
		buckets[n]++
	}
	for _, n := range q.parked {
		buckets[n]++
	}
	for _, n := range q.proposed {
		buckets[n]++
	}
	for _, d := range q.design {
		buckets[d.number]++
	}
	for _, c := range q.containers {
		buckets[c.number]++
	}
	for _, n := range q.open() {
		if buckets[n] != 1 {
			t.Errorf("#%d is in %d queue buckets, want exactly 1", n, buckets[n])
		}
	}

	rows := queueRows(snap)
	hasRow := func(label string) bool {
		for _, r := range rows {
			if r.label == label {
				return true
			}
		}
		return false
	}
	for label, nonEmpty := range map[string]bool{
		"ready":        len(q.ready) > 0,
		"held back":    len(q.heldBack) > 0,
		"awaiting you": len(q.blocked) > 0,
		"parked":       len(q.parked) > 0,
		"proposed":     len(q.proposed) > 0,
		"design":       len(q.design) > 0,
		"containers":   len(q.containers) > 0,
	} {
		if nonEmpty && !hasRow(label) {
			t.Errorf("bucket %q is non-empty but queueRows has no %q row\nrows: %+v", label, label, rows)
		}
	}
}

// Issue #435: a parked issue whose own park comment named entries gets its
// own needs-you clause naming them and pointing at `polako unpark`; one with
// no park comment at all keeps today's batched clause. Same fixture shape
// TestUnparkListsEveryParkedIssue (unpark_test.go) drives its own listing
// through — the read this reuses.
func TestStatusNamesTheGrantAParkedIssueIsWaitingOn(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{
			"16": {Open: true, Labels: []string{needsHumanLabel}, Comments: 1,
				Bodies: map[int]string{1: parkCommentBody(16, "the run was refused `Bash(echo:*)`", "", []string{"Bash(echo:*)"}, parkPermission)}},
			"22": {Open: true, Labels: []string{needsHumanLabel}},
		},
	})

	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	got := needsYou(snap)
	if want := "Grant Bash(echo:*) or fix the skill, then clear the park:\n      polako unpark -apply 16"; !strings.Contains(got, want) {
		t.Errorf("needsYou = %q, want it to contain %q", got, want)
	}
	if want := "Decide what to do about #22 (drop needs-human to requeue)"; !strings.Contains(got, want) {
		t.Errorf("needsYou = %q, want #22 (no park comment) to keep today's line %q", got, want)
	}
	// #16 never falls into the batched clause once it has its own.
	if strings.Contains(got, "Decide what to do about #16") {
		t.Errorf("needsYou = %q, #16 should not also be in the batched clause", got)
	}

	var out strings.Builder
	if err := renderStatusJSON(&out, cfg, snap); err != nil {
		t.Fatalf("renderStatusJSON: %v", err)
	}
	var doc statusDoc
	if err := json.Unmarshal([]byte(out.String()), &doc); err != nil {
		t.Fatalf("output did not parse as JSON: %v\n%s", err, out.String())
	}
	want := []statusDocParked{
		{Issue: 16, Entries: []string{"Bash(echo:*)"}, Category: parkPermission},
		{Issue: 22, Entries: []string{}},
	}
	if !slices.EqualFunc(doc.Queue.Parked, want, func(a, b statusDocParked) bool {
		return a.Issue == b.Issue && slices.Equal(a.Entries, b.Entries) && a.Category == b.Category
	}) {
		t.Errorf("queue.parked = %+v, want %+v", doc.Queue.Parked, want)
	}
}

// Issue #535: a parked issue whose park comment named a category other than
// permission_refused gets its own needs-you clause too, not just the
// permission case above — and a hand-labelled issue (no park comment of
// polako's own) still keeps today's batched clause. Same fixture shape
// TestStatusNamesTheGrantAParkedIssueIsWaitingOn drives.
func TestStatusNamesTheParkCategoryClause(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{
			"13": {Open: true, Labels: []string{needsHumanLabel}, Comments: 1,
				Bodies: map[int]string{1: parkCommentBody(13, "it hit -max-issue-time", "", nil, parkBudget)}},
			"22": {Open: true, Labels: []string{needsHumanLabel}},
		},
	})

	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	got := needsYou(snap)
	if want := fmt.Sprintf("#13 %s:\n      polako unpark -apply 13", parkNeedsYouClause[parkBudget]); !strings.Contains(got, want) {
		t.Errorf("needsYou = %q, want it to contain %q", got, want)
	}
	if want := "Decide what to do about #22 (drop needs-human to requeue)"; !strings.Contains(got, want) {
		t.Errorf("needsYou = %q, want #22 (no park comment) to keep today's line %q", got, want)
	}
	// #13 never falls into the batched clause once it has its own.
	if strings.Contains(got, "Decide what to do about #13") {
		t.Errorf("needsYou = %q, #13 should not also be in the batched clause", got)
	}

	var out strings.Builder
	if err := renderStatusJSON(&out, cfg, snap); err != nil {
		t.Fatalf("renderStatusJSON: %v", err)
	}
	var doc statusDoc
	if err := json.Unmarshal([]byte(out.String()), &doc); err != nil {
		t.Fatalf("output did not parse as JSON: %v\n%s", err, out.String())
	}
	want := []statusDocParked{
		{Issue: 13, Entries: []string{}, Category: parkBudget},
		{Issue: 22, Entries: []string{}},
	}
	if !slices.EqualFunc(doc.Queue.Parked, want, func(a, b statusDocParked) bool {
		return a.Issue == b.Issue && slices.Equal(a.Entries, b.Entries) && a.Category == b.Category
	}) {
		t.Errorf("queue.parked = %+v, want %+v", doc.Queue.Parked, want)
	}
}

// Issue #546: a design request gets its own row and one needs-you clause
// each, worded by whether a design run is waiting on a reply, and -json
// carries the same split.
func TestStatusListsDesignRequests(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{
			"8": {Open: true, Labels: []string{designLabel, awaitingAnswerLabel}},
			"9": {Open: true, Labels: []string{designLabel}},
		},
	})
	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	var row string
	for _, r := range queueRows(snap) {
		if r.label == "design" {
			row = r.value
		}
	}
	if want := "2 issues — #8, #9"; row != want {
		t.Errorf("design row = %q, want %q", row, want)
	}
	got := needsYou(snap)
	for _, want := range []string{
		"Reply on #8 — the next polako work shift picks it up, or resume it now:\n      polako design -issue 8\n",
		"Write #9's design doc:\n      polako design -issue 9",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("needsYou = %q, want it to contain %q", got, want)
		}
	}
	if len(snap.queues.blocked) != 0 {
		t.Errorf("blocked = %v, want #8 only in design, not also given the plain reply clause", snap.queues.blocked)
	}
	if want := "nothing — every open issue is a design request"; nextLine(snap) != want {
		t.Errorf("next = %q, want %q", nextLine(snap), want)
	}

	var out strings.Builder
	if err := renderStatusJSON(&out, cfg, snap); err != nil {
		t.Fatalf("renderStatusJSON: %v", err)
	}
	var doc statusDoc
	if err := json.Unmarshal([]byte(out.String()), &doc); err != nil {
		t.Fatalf("output did not parse as JSON: %v\n%s", err, out.String())
	}
	if want := []statusDocDesign{{Issue: 8, AwaitingAnswer: true}, {Issue: 9}}; !slices.Equal(doc.Queue.Design, want) {
		t.Errorf("queue.design = %+v, want %+v", doc.Queue.Design, want)
	}
}

// A category missing from parkNeedsYouClause is a bug the same way a
// category missing from parkNextStepTable is (TestParkNextStepCoversEvery
// Category, unpark_nextstep_test.go): the needs-you line would silently
// fall back to the batched clause for it.
func TestParkNeedsYouClauseCoversEveryCategory(t *testing.T) {
	t.Parallel()
	for _, category := range parkReasonOrder {
		if _, ok := parkNeedsYouClause[category]; !ok {
			t.Errorf("parkNeedsYouClause has no entry for %q", category)
		}
	}
}

// An empty backlog still comes back with every array field as `[]`, never
// `null` — a script doing `.queue.ready[]` must not have to special-case the
// quiet case.
func TestStatusJSONKeepsArraysEmptyNotNull(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{Issues: map[string]*fakeIssue{"1": {Open: false}}})

	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	var out strings.Builder
	if err := renderStatusJSON(&out, cfg, snap); err != nil {
		t.Fatalf("renderStatusJSON: %v", err)
	}
	for _, unwanted := range []string{
		`"ready":null`, `"parked":null`, `"proposed":null`, `"design":null`, `"containers":null`,
		`"blocked":null`, `"prs":null`, `"undetailed_prs":null`, `"needs_you":null`, `"notes":null`,
	} {
		if strings.Contains(out.String(), unwanted) {
			t.Errorf("output has %q, want an empty array instead\n%s", unwanted, out.String())
		}
	}
	for _, want := range []string{
		`"ready": []`, `"blocked": []`, `"design": []`, `"prs": []`, `"needs_you": []`, `"notes": []`, `"outside_gate": []`, `"ungated_proposed": []`,
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output is missing %q\n%s", want, out.String())
		}
	}
}

// A thread whose newest comment could not be dated is a real state — the same
// one the text report shows without a "(quiet ...)" suffix — and it must not
// collapse into quiet_seconds: 0, which would claim the thread just spoke.
func TestStatusJSONLeavesQuietSecondsAbsentWhenUnreadable(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{
			"4": {Open: true, Labels: []string{awaitingAnswerLabel}, Comments: 1, CommentedAt: "not a date"},
		},
	})
	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	var out strings.Builder
	if err := renderStatusJSON(&out, cfg, snap); err != nil {
		t.Fatalf("renderStatusJSON: %v", err)
	}
	var doc statusDoc
	if err := json.Unmarshal([]byte(out.String()), &doc); err != nil {
		t.Fatalf("output did not parse as JSON: %v\n%s", err, out.String())
	}
	if len(doc.Queue.Blocked) != 1 || doc.Queue.Blocked[0].Issue != 4 {
		t.Fatalf("blocked = %+v, want issue 4", doc.Queue.Blocked)
	}
	if doc.Queue.Blocked[0].QuietSeconds != nil {
		t.Errorf("quiet_seconds = %v, want absent for an unreadable span", *doc.Queue.Blocked[0].QuietSeconds)
	}
	if strings.Contains(out.String(), "quiet_seconds") {
		t.Errorf("output names quiet_seconds for an issue whose span could not be read\n%s", out.String())
	}
}

// The same snapshot again, this time through a report whose styler is on —
// the palette applied where it matters (the repo line, the table title, the
// column headers, a parked row, a failing check, the needs-you line) and left
// alone everywhere else (a plain "mergeable" cell, "clear" review), with the
// columns still aligned once the ANSI is stripped back out.
func TestRenderStatusAppliesThePaletteOnAColourTTY(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{
			"3": {Open: true},
			"5": {Open: true},
			"7": {Open: true, Labels: []string{awaitingAnswerLabel}, Comments: 2, CommentedAt: statusNow.Add(-26 * time.Hour).Format(time.RFC3339)},
			"9": {Open: true, Labels: []string{needsHumanLabel}},
		},
		PRs: map[string]*fakePR{
			"issue-3": {Number: 40, State: "OPEN", Mergeable: "MERGEABLE", Checks: []string{"FAILURE"}},
		},
	})
	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}

	var out strings.Builder
	renderStatus(&out, report{style: styler{on: true}}, cfg, snap)
	printed := out.String()

	for _, want := range []string{
		"\x1b[1mexample/repo\x1b[0m\n",               // the repo line, bold
		"\x1b[1mOpen PRs on issue branches\x1b[0m\n", // the table title, bold
		"\x1b[2mMergeable\x1b[0m",                    // a column header, dim
		"\x1b[33mParked      \x1b[0m  1 issue",       // the parked row's label, yellow
		"\x1b[33mfailing (check-1)\x1b[0m",           // the failing check, yellow
		"\x1b[1mNeeds you\x1b[0m\n  - Reply on #7\n" +
			"  - Decide what to do about #9 (drop needs-human to requeue)\n", // the closing block, header bold
	} {
		if !strings.Contains(printed, want) {
			t.Errorf("coloured report is missing %q\ngot:\n%q", want, printed)
		}
	}
	for _, plain := range []string{"mergeable", "clear"} {
		if strings.Contains(printed, "\x1b[33m"+plain) {
			t.Errorf("%q has no attention marker and must not be highlighted\ngot:\n%q", plain, printed)
		}
	}

	// Strip every ANSI wrap and the plain report comes back byte for byte:
	// the palette is decoration painted over the same bytes, and the plain
	// renderer's own render of this scenario is the reference.
	var plain strings.Builder
	renderStatus(&plain, report{}, cfg, snap)
	if got, want := stripANSI(printed), plain.String(); got != want {
		t.Errorf("colour changed what the report says\n--- stripped ---\n%s\n--- plain ---\n%s", got, want)
	}
}

// stripANSI removes every "\x1b[...m" escape this package's styler ever
// writes, so a coloured report can be compared against its plain shape.
func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '\x1b' {
			if j := strings.IndexByte(s[i:], 'm'); j >= 0 {
				i += j + 1
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// `status` answers "what would a drain work here?", so it has to exclude
// exactly what a drain excludes — which is why it derives the queue through the
// drain's own call rather than a second copy of it.
func TestStatusInheritsTheCurationGate(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{
			"1": {Open: true, Labels: []string{proposedLabel}},
			"2": {Open: true, SubIssues: 3, SubIssuesCompleted: 1},
			"3": {Open: true},
		},
		// #1 was worked before somebody labelled it: excluded from the queue is
		// not excluded from the report, because that PR still wants merging.
		PRs: map[string]*fakePR{
			"issue-1": {Number: 40, State: "OPEN", Mergeable: "MERGEABLE", Checks: []string{"SUCCESS"}},
		},
	})

	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	if want := []int{3}; !slices.Equal(snap.queues.ready, want) {
		t.Errorf("ready = %v, want %v", snap.queues.ready, want)
	}
	if want := []int{1}; !slices.Equal(snap.queues.proposed, want) {
		t.Errorf("proposed = %v, want %v", snap.queues.proposed, want)
	}
	if want := []containerInfo{{number: 2, total: 3, completed: 1}}; !slices.Equal(snap.queues.containers, want) {
		t.Errorf("containers = %v, want %v", snap.queues.containers, want)
	}
	if len(snap.queues.blocked)+len(snap.queues.parked) != 0 {
		t.Errorf("blocked/parked = %v/%v, want a container in neither",
			snap.queues.blocked, snap.queues.parked)
	}
	if snap.next != 3 {
		t.Errorf("next = %d, want the lowest issue a drain would actually pick up", snap.next)
	}

	var out strings.Builder
	renderStatus(&out, report{}, cfg, snap)
	printed := out.String()
	// What is held back is named, not merely absent: an operator reading a
	// snapshot that showed neither would have no way to find the batch at all.
	for _, want := range []string{
		"Ready       1 issue — #3",
		"Proposed    1 issue — #1\n",
		"Containers  1 issue — #2 (1/3 closed)",
		"#40  issue-1  #1     mergeable  passing  clear",
		"Curate #1 (drop proposed to queue them)",
	} {
		if !strings.Contains(printed, want) {
			t.Errorf("report is missing %q\ngot:\n%s", want, printed)
		}
	}
}

// The containers row tells three states apart, in both the text report and the
// JSON document: a live epic still in progress, a finished one the next shift
// will close on its own, and a finished one a human has held open.
func TestStatusReportsFinishedAndLiveContainers(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{
			"113": {Open: true, SubIssues: 6, SubIssuesCompleted: 6},
			"147": {Open: true, SubIssues: 5, SubIssuesCompleted: 1},
			"150": {Open: true, SubIssues: 4, SubIssuesCompleted: 4, Labels: []string{needsHumanLabel}},
		},
	})

	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	want := []containerInfo{
		{number: 113, total: 6, completed: 6},
		{number: 147, total: 5, completed: 1},
		{number: 150, total: 4, completed: 4, held: true},
	}
	if !slices.Equal(snap.queues.containers, want) {
		t.Fatalf("containers = %+v, want %+v", snap.queues.containers, want)
	}

	var out strings.Builder
	renderStatus(&out, report{}, cfg, snap)
	printed := out.String()
	if want := "Containers  3 issues — #113 (6/6 closed — the next shift closes it), " +
		"#147 (1/5 closed), #150 (4/4 closed — yours to close)"; !strings.Contains(printed, want) {
		t.Errorf("report is missing %q\ngot:\n%s", want, printed)
	}
	if want := "Close #150 (every sub-issue closed; held open by needs-human or proposed)"; !strings.Contains(printed, want) {
		t.Errorf("needs-you line is missing %q\ngot:\n%s", want, printed)
	}

	var jsonOut strings.Builder
	if err := renderStatusJSON(&jsonOut, cfg, snap); err != nil {
		t.Fatalf("renderStatusJSON: %v", err)
	}
	var doc statusDoc
	if err := json.Unmarshal([]byte(jsonOut.String()), &doc); err != nil {
		t.Fatalf("output did not parse as JSON: %v\n%s", err, jsonOut.String())
	}
	wantDoc := []statusDocContainer{
		{Issue: 113, Total: 6, Completed: 6, Finished: true},
		{Issue: 147, Total: 5, Completed: 1, Finished: false},
		{Issue: 150, Total: 4, Completed: 4, Finished: true, Held: true},
	}
	if !slices.Equal(doc.Queue.Containers, wantDoc) {
		t.Errorf("queue.containers = %+v, want %+v", doc.Queue.Containers, wantDoc)
	}
}

// A backlog of nothing but proposals and containers is not a cleared one, and
// the two are released differently — so the report names which is holding it
// rather than sending an operator to drop a label nothing carries.
func TestStatusDoesNotCallAGatedBacklogCleared(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{
			"1": {Open: true, Labels: []string{proposedLabel}},
			"2": {Open: true, SubIssues: 3},
		},
	})

	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	var out strings.Builder
	renderStatus(&out, report{}, cfg, snap)
	printed := out.String()
	if strings.Contains(printed, "backlog cleared") {
		t.Errorf("two open issues is not a cleared backlog:\n%s", printed)
	}
	if want := "Next        Nothing — every open issue is awaiting curation or a tracking container"; !strings.Contains(printed, want) {
		t.Errorf("report is missing %q\ngot:\n%s", want, printed)
	}
}

// Issue #389: the same split on the drain's own exit — a parked issue is
// still an open one, so a backlog holding only that is not a cleared one
// either. This is already true structurally (queueRows only says "cleared"
// when q.open() is empty, and parked issues are counted in it), so this is a
// regression guard rather than a fix.
func TestStatusDoesNotCallAParkedBacklogCleared(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{
			"1": {Open: true, Labels: []string{needsHumanLabel}},
		},
	})

	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	var out strings.Builder
	renderStatus(&out, report{}, cfg, snap)
	printed := out.String()
	if strings.Contains(printed, "backlog cleared") {
		t.Errorf("one parked issue is still open, not a cleared backlog:\n%s", printed)
	}
	if want := "Next    Nothing — every open issue is parked"; !strings.Contains(printed, want) {
		t.Errorf("report is missing %q\ngot:\n%s", want, printed)
	}
}

// The one promise that makes it safe to run against a repository somebody else
// is draining: every call is a read, and nothing on GitHub moves.
func TestStatusMakesOnlyReadCalls(t *testing.T) {
	t.Parallel()
	cfg, path := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{
			"1": {Open: true},
			"2": {Open: true, Labels: []string{awaitingAnswerLabel}, Comments: 1},
			"3": {Open: true, Labels: []string{needsHumanLabel}},
		},
		PRs: map[string]*fakePR{"issue-1": {Number: 8, State: "OPEN", Mergeable: "MERGEABLE"}},
	})
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading fake gh state: %v", err)
	}

	// resolveStatusScope's own marker lookup — exercised here too, since a
	// bare status (no -label, no POLAKO_LABEL) always makes it, and it must
	// hold to the same read-only rule as every other call this test proves.
	cfg, labelSource, notes := resolveStatusScope(context.Background(), cfg, false, false)
	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	snap.notes, snap.labelSource = notes, labelSource
	renderStatus(&strings.Builder{}, report{}, cfg, snap)

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading fake gh state: %v", err)
	}
	if string(after) != string(before) {
		t.Errorf("status changed the repository:\nbefore %s\nafter  %s", before, after)
	}

	// Stronger than the state comparison, which a refused write would also
	// pass: this is the list of subcommands that were reached for at all.
	// issue view is readParkListItem's label read (issue #553), reached only
	// because #3 above is parked.
	reads := []string{"issue list", "issue view", "pr list", "pr view", "repo view"}
	f, err := os.Open(calls)
	if err != nil {
		t.Fatalf("reading the gh call log: %v", err)
	}
	defer f.Close()
	seen := 0
	for sc := bufio.NewScanner(f); sc.Scan(); {
		line := sc.Text()
		seen++
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == "api" {
			isComments := strings.HasPrefix(fields[1], "repos/") && strings.HasSuffix(fields[1], "/comments?per_page=100")
			// The published-version read the update notice makes — same
			// path publishedVersion itself reads, gh api's -H flag trailing
			// after it.
			isMarketplace := fields[1] == updateMarketplacePath
			// ghViewerLogin (plumbing.go), reused for the parked issue's own
			// park-comment read — reached only because #3 above is parked.
			isViewer := fields[1] == "user"
			// markedGateLabel's own call, made because this cfg has no
			// -label: the one new read this feature adds to status.
			isLabels := strings.HasSuffix(fields[1], "/labels?per_page=100") && slices.Contains(fields, "--paginate")
			// The two switch lookups, by name: statusClaims's and the health row's.
			isSwitch := strings.HasSuffix(fields[1], "/labels/"+claimsLabel) || strings.HasSuffix(fields[1], "/labels/"+healthLabel)
			// readHealthLedger's search. A GraphQL write opens with "mutation".
			isLedger := strings.HasPrefix(line, "api graphql -f query=query(") && strings.Contains(line, "CLOSED_EVENT")
			// requiredChecks' two, made because #3's PR is green.
			isRequired := strings.HasSuffix(fields[1], "/rules/branches/main?per_page=100") || strings.HasSuffix(fields[1], "/branches/main")
			writes := slices.Contains(fields, "-X") || slices.Contains(fields, "--method") || slices.Contains(fields, "-f")
			if !isComments && !isMarketplace && !isViewer && !isLabels && !isSwitch && !isLedger && !isRequired || isRequired && writes {
				t.Errorf("status called `gh %s`, which is not the comments, marketplace, viewer-login, labels, "+
					"switch-label, health-ledger or required-checks read", line)
			}
			continue
		}
		if len(fields) < 2 || !slices.Contains(reads, fields[0]+" "+fields[1]) {
			t.Errorf("status called `gh %s`, which is not one of the reads %v", line, reads)
		}
	}
	if seen == 0 {
		t.Fatal("no gh calls were logged — the fake is not being exercised")
	}
}

// With nothing ready, a drain runs the lowest issue waiting on an answer, to
// find out whether the reply is already on the thread. Saying "next: nothing"
// there would send an operator looking for a drain that had stopped.
func TestStatusNamesTheAnswerItWouldChase(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{
			"4": {Open: true, Labels: []string{awaitingAnswerLabel}, Comments: 1},
			"6": {Open: true, Labels: []string{needsHumanLabel}},
		},
	})

	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	if snap.next != 4 {
		t.Fatalf("next = %d, want #4", snap.next)
	}
	var out strings.Builder
	renderStatus(&out, report{}, cfg, snap)
	for _, want := range []string{
		"Ready         No issue is workable right now",
		"Next          #4 — nothing else is workable",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("report is missing %q\ngot:\n%s", want, out.String())
		}
	}
}

// -strict-order is the one flag that changes which issue is next without
// changing what is in the queues: a flagged issue keeps its place, and the
// ready issues behind it wait. A report that ignored it would name an issue
// the drain it describes is not going to touch.
func TestStatusHonoursStrictOrder(t *testing.T) {
	t.Parallel()
	state := func() *ghState {
		return &ghState{Issues: map[string]*fakeIssue{
			"4": {Open: true, Labels: []string{awaitingAnswerLabel}, Comments: 1},
			"8": {Open: true},
		}}
	}
	cfg, _ := statusConfigFor(t, state())
	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	if snap.next != 8 {
		t.Errorf("next = %d, want #8: by default a drain works past the issue awaiting an answer", snap.next)
	}

	strict, _ := statusConfigFor(t, state())
	strict.strictOrder = true
	snap, err = readStatus(context.Background(), strict, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	if snap.next != 4 {
		t.Fatalf("next = %d, want #4: -strict-order waits in place on it", snap.next)
	}
	var out strings.Builder
	renderStatus(&out, report{}, strict, snap)
	for _, want := range []string{
		"example/repo — -strict-order", // said out loud: the flag can come from the environment
		"Next          #4 — -strict-order holds the queue behind it",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("report is missing %q\ngot:\n%s", want, out.String())
		}
	}
}

// An empty backlog is a real answer, and the one an operator most wants said
// plainly rather than inferred from three absent sections.
func TestStatusSaysWhenTheBacklogIsDrained(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{Issues: map[string]*fakeIssue{"1": {Open: false}}})

	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	var out strings.Builder
	renderStatus(&out, report{}, cfg, snap)
	if want := "Nothing open — a shift starting now would find the backlog cleared"; !strings.Contains(out.String(), want) {
		t.Errorf("report is missing %q\ngot:\n%s", want, out.String())
	}
	if strings.Contains(out.String(), "Needs you") {
		t.Errorf("a drained backlog needs nobody:\n%s", out.String())
	}
}

// Past the cap the PRs are still reported, by number, and the report says so.
// A silently shorter table would read as a repository with fewer open PRs than
// it has.
func TestStatusSaysWhichPRsItLeftUndetailed(t *testing.T) {
	t.Parallel()
	issues := map[string]*fakeIssue{}
	prs := map[string]*fakePR{}
	for n := 1; n <= statusPRs+2; n++ {
		issues[fmt.Sprint(n)] = &fakeIssue{Open: true}
		prs[fmt.Sprintf("issue-%d", n)] = &fakePR{Number: 100 + n, State: "OPEN", Mergeable: "MERGEABLE"}
	}
	cfg, _ := statusConfigFor(t, &ghState{Issues: issues, PRs: prs})

	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	if want := []int{100 + statusPRs + 1, 100 + statusPRs + 2}; !slices.Equal(snap.undetailed, want) {
		t.Errorf("undetailed = %v, want %v", snap.undetailed, want)
	}
	var out strings.Builder
	renderStatus(&out, report{}, cfg, snap)
	for _, want := range []string{
		fmt.Sprintf("(2 PRs past the first %d, listed without state: #%d, #%d)",
			statusPRs, 100+statusPRs+1, 100+statusPRs+2),
		unknownCell,
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("report is missing %q\ngot:\n%s", want, out.String())
		}
	}
}

// The same cap, this time through -json: undetailed_prs names the PRs past
// the cap by number, and each of those PRs still gets a row in prs — with
// "not read" in the fields nobody queried, the same distinction unknownCell
// preserves in the text table.
func TestStatusJSONSaysWhichPRsItLeftUndetailed(t *testing.T) {
	t.Parallel()
	issues := map[string]*fakeIssue{}
	prs := map[string]*fakePR{}
	for n := 1; n <= statusPRs+2; n++ {
		issues[fmt.Sprint(n)] = &fakeIssue{Open: true}
		prs[fmt.Sprintf("issue-%d", n)] = &fakePR{Number: 100 + n, State: "OPEN", Mergeable: "MERGEABLE"}
	}
	cfg, _ := statusConfigFor(t, &ghState{Issues: issues, PRs: prs})

	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	var out strings.Builder
	if err := renderStatusJSON(&out, cfg, snap); err != nil {
		t.Fatalf("renderStatusJSON: %v", err)
	}
	var doc statusDoc
	if err := json.Unmarshal([]byte(out.String()), &doc); err != nil {
		t.Fatalf("output did not parse as JSON: %v\n%s", err, out.String())
	}

	wantUndetailed := []int{100 + statusPRs + 1, 100 + statusPRs + 2}
	if !slices.Equal(doc.UndetailedPRs, wantUndetailed) {
		t.Errorf("undetailed_prs = %v, want %v", doc.UndetailedPRs, wantUndetailed)
	}
	if len(doc.PRs) != statusPRs+2 {
		t.Fatalf("prs = %d entries, want %d", len(doc.PRs), statusPRs+2)
	}
	for _, n := range wantUndetailed {
		i := slices.IndexFunc(doc.PRs, func(p statusDocPR) bool { return p.Number == n })
		if i < 0 {
			t.Fatalf("prs is missing #%d entirely", n)
		}
		if pr := doc.PRs[i]; pr.Mergeable != unknownCell || pr.Checks != unknownCell || pr.Review != unknownCell {
			t.Errorf("PR #%d = %+v, want mergeable/checks/review all %q", n, pr, unknownCell)
		}
	}
	// A PR inside the cap was queried and does not carry the "not read" cells.
	if i := slices.IndexFunc(doc.PRs, func(p statusDocPR) bool { return p.Number == 101 }); i < 0 ||
		doc.PRs[i].Mergeable == unknownCell {
		t.Errorf("PR #101 should have been detailed, got %+v", doc.PRs[i])
	}
}

// --- the pieces, on their own ---

// -repo is what lets the command run from a directory that is no checkout, and
// gh spells "this repository" two ways: a flag on every subcommand here, and
// nothing at all on `gh api`, whose path placeholders have to be filled in.
func TestGhArgsNamesTheRepository(t *testing.T) {
	t.Parallel()
	list := []string{"issue", "list", "--state", "open"}
	if got := ghArgs("", list); !slices.Equal(got, list) {
		t.Errorf("with no repo, args = %v, want them untouched", got)
	}
	if got, want := ghArgs("o/n", list),
		[]string{"issue", "list", "--state", "open", "--repo", "o/n"}; !slices.Equal(got, want) {
		t.Errorf("args = %v, want %v", got, want)
	}
	if !slices.Equal(list, []string{"issue", "list", "--state", "open"}) {
		t.Errorf("ghArgs wrote through to its caller's slice: %v", list)
	}

	api := []string{"api", "repos/{owner}/{repo}/issues/9/comments?per_page=100", "--paginate"}
	want := []string{"api", "repos/o/n/issues/9/comments?per_page=100", "--paginate"}
	if got := ghArgs("o/n", api); !slices.Equal(got, want) {
		t.Errorf("api args = %v, want %v", got, want)
	}

	// `gh repo view` is the one other exception: real gh rejects --repo on it
	// outright ("unknown flag: --repo") — the repository is a bare
	// positional argument instead. Caught only by running the built binary
	// against a real repository (status's own repoVisibility, the first
	// call site to reach this with a repo already resolved); the fake gh
	// this suite otherwise tests against never rejected the extra flag the
	// way real gh does.
	view := []string{"repo", "view", "--json", "visibility", "--jq", ".visibility"}
	wantView := []string{"repo", "view", "o/n", "--json", "visibility", "--jq", ".visibility"}
	if got := ghArgs("o/n", view); !slices.Equal(got, wantView) {
		t.Errorf("repo view args = %v, want %v", got, wantView)
	}
}

// Shared by tidyConfig, statusConfig and setupConfig — each lets -repo name
// the repository outright instead of resolving it from -dir, and all three
// go through this one check now.
func TestParseRepoFlag(t *testing.T) {
	t.Parallel()
	if repo, err := parseRepoFlag(""); repo != "" || err != nil {
		t.Errorf("parseRepoFlag(\"\") = (%q, %v), want (\"\", nil) — unset is the caller's business", repo, err)
	}
	if repo, err := parseRepoFlag(" octocat/hello-world "); repo != "octocat/hello-world" || err != nil {
		t.Errorf("parseRepoFlag(padded) = (%q, %v), want the trimmed slug and no error", repo, err)
	}
	for _, bad := range []string{"octocat", "octocat/", "/hello-world", "octocat/hello/world"} {
		if _, err := parseRepoFlag(bad); err == nil {
			t.Errorf("parseRepoFlag(%q) accepted a slug that is not owner/name", bad)
		}
	}
}

// The other end of the naming contract: the supervisor finds a PR by the branch
// the skill named, and this finds the issue by the same rule.
func TestIssueForBranch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		branch, prefix string
		want           int
	}{
		{"issue-12", "issue-", 12},
		{"claude/issue-12", "issue-", 0}, // a prefix, not a substring
		{"issue-", "issue-", 0},
		{"issue-0", "issue-", 0},
		{"issue-12a", "issue-", 0},
		{"main", "issue-", 0},
		{"bd/7", "bd/", 7}, // -branch-prefix keeps working
		{"anything", "", 0},
	} {
		got, ok := issueForBranch(tc.branch, tc.prefix)
		if (tc.want != 0) != ok || got != tc.want {
			t.Errorf("issueForBranch(%q, %q) = %d, %v; want %d", tc.branch, tc.prefix, got, ok, tc.want)
		}
	}
}

func TestBranchPRsKeepsOnlyOpenIssuesInQueueOrder(t *testing.T) {
	t.Parallel()
	raw := []byte(`[{"number":7,"headRefName":"issue-9","url":"u9"},
		{"number":5,"headRefName":"issue-2","url":"u2"},
		{"number":4,"headRefName":"issue-88","url":"u88"},
		{"number":3,"headRefName":"release","url":"ur"}]`)
	q := issueQueues{ready: []int{2}, blocked: []int{9}, parked: []int{4}}

	prs, err := branchPRs(raw, "issue-", q)
	if err != nil {
		t.Fatalf("branchPRs: %v", err)
	}
	// #88 has no open issue and `release` is nobody's issue branch; the rest
	// come back lowest issue first, the order the queue is read in.
	if len(prs) != 2 || prs[0].issue != 2 || prs[1].issue != 9 {
		t.Fatalf("prs = %+v, want the PRs for issues 2 then 9", prs)
	}
	if prs[0].number != 5 || prs[0].branch != "issue-2" || prs[0].url != "u2" {
		t.Errorf("first PR = %+v, want #5 on issue-2", prs[0])
	}
}

func TestQuietForReadsTheNewestComment(t *testing.T) {
	t.Parallel()
	stamp := func(d time.Duration) issueComment {
		var c issueComment
		c.CreatedAt = statusNow.Add(d).Format(time.RFC3339)
		return c
	}
	if _, ok := quietFor(nil, statusNow); ok {
		t.Error("an empty thread has no span to report")
	}
	if _, ok := quietFor([]issueComment{{CreatedAt: "not a date"}}, statusNow); ok {
		t.Error("a date that will not parse must leave the span absent, not zero")
	}
	got, ok := quietFor([]issueComment{stamp(-72 * time.Hour), stamp(-3 * time.Hour)}, statusNow)
	if !ok || got != 3*time.Hour {
		t.Errorf("quietFor = %v, %v; want 3h from the newest comment", got, ok)
	}
	// Clocks disagree; a comment from the future is not a negative age.
	if got, ok := quietFor([]issueComment{stamp(time.Hour)}, statusNow); !ok || got != 0 {
		t.Errorf("quietFor = %v, %v; want a fresh thread", got, ok)
	}
}

// Every review state a PR can be in gets its own words, including the one
// prView.reviewNote deliberately leaves blank.
func TestReviewCell(t *testing.T) {
	t.Parallel()
	earlier := statusNow.Add(-time.Hour)
	for _, tc := range []struct {
		name string
		pr   statusPR
		want string
	}{
		{"unread", statusPR{}, unknownCell},
		{"clear", statusPR{detailed: true}, "clear"},
		{"outstanding", statusPR{detailed: true, view: prView{
			changesRequested: true, reviewedAt: statusNow, branchAt: earlier}}, "changes requested"},
		{"undated", statusPR{detailed: true, view: prView{changesRequested: true}}, "changes requested"},
		{"answered", statusPR{detailed: true, view: prView{
			changesRequested: true, reviewedAt: earlier, branchAt: statusNow}}, "answered, awaiting re-review"},
		// Shown, so nobody wonders why a red review sits there untouched, but
		// never as "changes requested", which reads as a run on its way.
		{"outsider only", statusPR{detailed: true, view: prView{outsiderRequest: true}}, outsiderNote},
		// A trusted request says what it always said; the outsider's adds nothing.
		{"outsider beside a trusted request", statusPR{detailed: true, view: prView{
			changesRequested: true, outsiderRequest: true, reviewedAt: statusNow, branchAt: earlier}},
			"changes requested"},
	} {
		if got := reviewCell(tc.pr); got != tc.want {
			t.Errorf("%s: reviewCell = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// A red build is a fact about named checks; "failing" alone sends an operator
// to the PR to find out which.
func TestChecksCellNamesWhatFailed(t *testing.T) {
	t.Parallel()
	pr := statusPR{detailed: true, view: prView{checks: checksFailing, failing: []string{"build", "lint"}}}
	if want := "failing (build, lint)"; checksCell(pr) != want {
		t.Errorf("checksCell = %q, want %q", checksCell(pr), want)
	}
	if got := checksCell(statusPR{detailed: true, view: prView{checks: checksPassing}}); got != checksPassing {
		t.Errorf("checksCell = %q, want %q", got, checksPassing)
	}
}

// A PR a drain would remediate itself is not yours yet, and one whose checks
// are still running is nobody's. An outsider's request for changes is yours:
// no drain will act on it, so the PR is waiting on your review and merge.
func TestNeedsYouOnlyNamesWhatAPersonMustMove(t *testing.T) {
	t.Parallel()
	detailed := func(n int, v prView) statusPR { return statusPR{number: n, detailed: true, view: v} }
	snap := statusSnapshot{prs: []statusPR{
		detailed(1, prView{mergeable: "MERGEABLE", checks: checksPassing}),
		detailed(2, prView{mergeable: "CONFLICTING", checks: checksPassing}),
		detailed(3, prView{mergeable: "MERGEABLE", checks: checksFailing, failing: []string{"build"}}),
		detailed(4, prView{mergeable: "MERGEABLE", checks: checksPending}),
		detailed(5, prView{mergeable: "MERGEABLE", checks: checksHuman}),
		detailed(6, prView{mergeable: "MERGEABLE", checks: checksPassing, outsiderRequest: true}),
	}}
	got := needsYou(snap)
	if want := "Needs you\n  - Review and merge PR #1, #6\n  - Approve the checks waiting on you on PR #5"; got != want {
		t.Errorf("needsYou = %q, want %q", got, want)
	}
	if needsYou(statusSnapshot{}) != "" {
		t.Errorf("needsYou = %q on an idle backlog, want nothing", needsYou(statusSnapshot{}))
	}
}

// Restart safety outranks the awaiting-answer wording, because processIssue
// puts it first: a flagged issue whose branch already carries a PR is
// supervised, never re-run. Saying otherwise sends an operator looking for a
// Claude run that will not happen.
func TestStatusNextRespectsRestartSafetyOnAFlaggedIssue(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{
			"4": {Open: true, Labels: []string{awaitingAnswerLabel}, Comments: 1},
		},
		PRs: map[string]*fakePR{"issue-4": {Number: 20, State: "OPEN", Mergeable: "MERGEABLE"}},
	})

	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	if snap.next != 4 {
		t.Fatalf("next = %d, want #4", snap.next)
	}
	if got, want := nextLine(snap), "#4 — its branch already has PR #20"; !strings.Contains(got, want) {
		t.Errorf("nextLine = %q, want it to start %q", got, want)
	}
}

// status never refuses — it reads only — so a -label the repository has
// never defined gets the same message `work`'s preflight would refuse with,
// downgraded to a note, and status carries on regardless. The note is
// returned, not narrated: it belongs on stdout under the header, not on
// stderr above it.
func TestStatusLabelNoteWarnsOnAMissingLabel(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{})
	cfg.label = "typo"

	note := statusLabelNote(context.Background(), cfg)

	if !strings.Contains(note, "gh label create typo") {
		t.Errorf("note = %q, want it to note that -label names a label the repository does not have", note)
	}
}

func TestStatusLabelNoteIsSilentWhenTheLabelExists(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{Labels: []string{"ready-for-claude"}})
	cfg.label = "ready-for-claude"

	if note := statusLabelNote(context.Background(), cfg); note != "" {
		t.Errorf("status noted a label the repository has: %q", note)
	}
}

// A lookup that cannot answer at all is best-effort here, the same tolerance
// the usage and plan-doc reads get: it must not be reported as a missing
// label, whatever retryRead's own transient-retry narration says along the way.
func TestStatusLabelNoteIsSilentWhenTheLookupFails(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		FailReads: map[string]int{"api label": ghReads},
	})
	cfg.label = "ready-for-claude"

	if note := statusLabelNote(context.Background(), cfg); note != "" {
		t.Errorf("a failed lookup was reported as a missing label: %q", note)
	}
}

// Issue #508: the -label note prints on stdout, right under the header — not
// on stderr above it, where a `polako status > file` operator would never
// see it and a terminal reader would see it before the thing it explains.
func TestStatusLabelNotePrintsUnderTheHeaderOnStdout(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{Issues: map[string]*fakeIssue{"3": {Open: true}}})
	cfg.label = "typo"
	logged := captureLog(t)

	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	if note := statusLabelNote(context.Background(), cfg); note != "" {
		snap.notes = append(snap.notes, note)
	}

	var out strings.Builder
	renderStatus(&out, report{}, cfg, snap)
	lines := strings.SplitN(out.String(), "\n", 3)
	if len(lines) < 2 || !strings.Contains(lines[1], "gh label create typo") {
		t.Errorf("note did not print on the line right under the header:\n%s", out.String())
	}
	// logged still carries the unrelated best-effort usage-probe failure the
	// fake CLI produces (no fakeUsageEnv set here) — this checks only that
	// the label note itself never reached the narration stream.
	if strings.Contains(logged.String(), "gh label create") {
		t.Errorf("status wrote the label note to its narration stream: %s", logged.String())
	}
}

// --- resolveStatusScope: status scoping itself from setup's own marker ---

// With no -label and no POLAKO_LABEL, status finds the one label carrying
// setup's marker and scopes itself to it — labelSource "github" says so.
func TestResolveStatusScopeFindsTheMarkedLabel(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Labels:            []string{"ready"},
		LabelDescriptions: map[string]string{"ready": gateLabelDescription},
	})

	got, source, notes := resolveStatusScope(context.Background(), cfg, false, false)

	if got.label != "ready" || source != "github" {
		t.Errorf("resolveStatusScope() = (label %q, source %q), want (\"ready\", \"github\")", got.label, source)
	}
	if len(notes) != 0 {
		t.Errorf("notes = %v, want none — a found marker needs no note", notes)
	}
}

// An explicit -label (or POLAKO_LABEL) never triggers the marker lookup at
// all — a scope the operator typed is never overridden by GitHub's own
// discovery, and the flag/env source is reported honestly.
func TestResolveStatusScopeAnExplicitLabelSkipsTheLookup(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Labels:            []string{"ready", "typed"},
		LabelDescriptions: map[string]string{"ready": gateLabelDescription},
	})
	cfg.label = "typed"

	got, source, _ := resolveStatusScope(context.Background(), cfg, true, false)
	if got.label != "typed" || source != "flag" {
		t.Errorf("resolveStatusScope() = (label %q, source %q), want (\"typed\", \"flag\")", got.label, source)
	}

	got, source, _ = resolveStatusScope(context.Background(), cfg, false, true)
	if got.label != "typed" || source != "env" {
		t.Errorf("resolveStatusScope() = (label %q, source %q), want (\"typed\", \"env\")", got.label, source)
	}
}

// An explicitly empty -label (fs.Visit sees it typed, but its value is "")
// names no source: cfg.label stays "" and the marker lookup finds nothing
// to widen to, so this must report as unscoped, not as "flag"/"env" with an
// empty label.
func TestResolveStatusScopeExplicitlyEmptyLabelStaysUnscoped(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{})

	got, source, _ := resolveStatusScope(context.Background(), cfg, true, false)
	if got.label != "" || source != "" {
		t.Errorf("resolveStatusScope() = (label %q, source %q), want both empty on an explicitly empty -label",
			got.label, source)
	}

	got, source, _ = resolveStatusScope(context.Background(), cfg, false, true)
	if got.label != "" || source != "" {
		t.Errorf("resolveStatusScope() = (label %q, source %q), want both empty on an explicitly empty POLAKO_LABEL",
			got.label, source)
	}
}

// More than one label carrying the marker is ambiguous — scoping to a guess
// would be worse than not scoping at all, so status stays unscoped and says
// why. On a public repo too: the no-gate-label note would contradict it.
func TestResolveStatusScopeAmbiguousMarkerStaysUnscoped(t *testing.T) {
	t.Parallel()
	for _, vis := range []string{"", "PUBLIC"} {
		cfg, _ := statusConfigFor(t, &ghState{
			Visibility: vis,
			Labels:     []string{"ready", "ready-2"},
			LabelDescriptions: map[string]string{
				"ready":   gateLabelDescription,
				"ready-2": gateLabelDescription,
			},
		})

		got, source, notes := resolveStatusScope(context.Background(), cfg, false, false)

		if got.label != "" || source != "" {
			t.Errorf("visibility %q: resolveStatusScope() = (label %q, source %q), want both empty on an ambiguous marker", vis, got.label, source)
		}
		if len(notes) != 1 || !strings.Contains(notes[0], "more than one label") {
			t.Errorf("visibility %q: notes = %v, want one note about the ambiguous marker", vis, notes)
		}
	}
}

// No label carries the marker, and the repository is public: status reads
// only, so it carries on unscoped with one short line naming the lasting
// fix — not work's whole refusal.
func TestResolveStatusScopeStillUnscopedOnAPublicRepoNotesTheGate(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{Visibility: "PUBLIC"})

	got, source, notes := resolveStatusScope(context.Background(), cfg, false, false)

	if got.label != "" || source != "" {
		t.Errorf("resolveStatusScope() = (label %q, source %q), want both empty — nothing to scope to", got.label, source)
	}
	if len(notes) != 1 {
		t.Fatalf("notes = %v, want exactly one", notes)
	}
	note := notes[0]
	if strings.Contains(note, "\n") {
		t.Errorf("note = %q, want one line", note)
	}
	if !strings.Contains(note, "`polako setup -apply -label") {
		t.Errorf("note = %q, want it to name `polako setup -apply -label`", note)
	}
	if strings.Contains(note, "would refuse") {
		t.Errorf("note = %q, want status's own wording, not work's refusal", note)
	}
}

// No label carries the marker, and the repository is private: nothing to
// scope to and nothing to warn about either.
func TestResolveStatusScopeStillUnscopedOnAPrivateRepoIsSilent(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{})

	got, source, notes := resolveStatusScope(context.Background(), cfg, false, false)

	if got.label != "" || source != "" {
		t.Errorf("resolveStatusScope() = (label %q, source %q), want both empty", got.label, source)
	}
	if len(notes) != 0 {
		t.Errorf("notes = %v, want none on a private, unscoped repository", notes)
	}
}

// The text header names a github-sourced label as the gate label, read from
// GitHub — distinct from one the operator typed, which gets no such
// parenthetical.
func TestStatusScopeNamesAGitHubSourcedLabel(t *testing.T) {
	t.Parallel()
	cfg := config{label: "ready"}
	if got := statusScope(cfg, "github"); !strings.Contains(got, "issues labelled ready (gate label, read from GitHub)") {
		t.Errorf("statusScope() = %q, want the gate-label parenthetical", got)
	}
	if got := statusScope(cfg, "flag"); strings.Contains(got, "read from GitHub") {
		t.Errorf("statusScope() = %q, an operator-typed -label should not claim to be read from GitHub", got)
	}
}

// -json's scope.source carries the same fact the text header's parenthetical
// does — "github" only when the label was discovered, omitted for one the
// operator typed or left unscoped entirely.
func TestStatusDocScopeCarriesTheSource(t *testing.T) {
	t.Parallel()
	cfg := config{label: "ready"}
	doc := statusDocFrom(cfg, statusSnapshot{labelSource: "github"})
	if doc.Scope.Source != "github" {
		t.Errorf("Scope.Source = %q, want %q", doc.Scope.Source, "github")
	}

	b, err := json.Marshal(doc.Scope)
	if err != nil {
		t.Fatalf("marshalling scope: %v", err)
	}
	if !strings.Contains(string(b), `"source":"github"`) {
		t.Errorf("json = %s, want a source field", b)
	}

	unscoped := statusDocFrom(config{}, statusSnapshot{})
	b, err = json.Marshal(unscoped.Scope)
	if err != nil {
		t.Fatalf("marshalling scope: %v", err)
	}
	if strings.Contains(string(b), "source") {
		t.Errorf("json = %s, want source omitted when unscoped", b)
	}
}

// A bare `status` on a repository whose gate label is marked reports the
// same queue an explicit `-label ready` would, differing only in the
// header's own parenthetical — the acceptance criteria's own example.
func TestBareStatusMatchesAnExplicitLabelOnAMarkedRepo(t *testing.T) {
	t.Parallel()
	st := &ghState{
		Labels:            []string{"ready"},
		LabelDescriptions: map[string]string{"ready": gateLabelDescription},
		Issues: map[string]*fakeIssue{
			"1": {Open: true, Labels: []string{"ready"}},
			"2": {Open: true}, // unlabelled — excluded once scoped, either way
		},
	}
	bareCfg, _ := statusConfigFor(t, st)
	explicitCfg, _ := statusConfigFor(t, st)
	explicitCfg.label = "ready"

	bareCfg, bareSource, bareNotes := resolveStatusScope(context.Background(), bareCfg, false, false)
	bareSnap, err := readStatus(context.Background(), bareCfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus (bare): %v", err)
	}
	bareSnap.notes, bareSnap.labelSource = bareNotes, bareSource

	explicitCfg, explicitSource, explicitNotes := resolveStatusScope(context.Background(), explicitCfg, true, false)
	explicitSnap, err := readStatus(context.Background(), explicitCfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus (explicit): %v", err)
	}
	explicitSnap.notes, explicitSnap.labelSource = explicitNotes, explicitSource

	var bareOut, explicitOut strings.Builder
	renderStatus(&bareOut, report{}, bareCfg, bareSnap)
	renderStatus(&explicitOut, report{}, explicitCfg, explicitSnap)

	bareLines := strings.SplitN(bareOut.String(), "\n", 2)
	explicitLines := strings.SplitN(explicitOut.String(), "\n", 2)
	if len(bareLines) < 2 || len(explicitLines) < 2 {
		t.Fatalf("expected at least a header and a body:\nbare: %s\nexplicit: %s", bareOut.String(), explicitOut.String())
	}
	if bareLines[1] != explicitLines[1] {
		t.Errorf("bodies differ:\nbare:     %s\nexplicit: %s", bareLines[1], explicitLines[1])
	}
	if bareLines[0] == explicitLines[0] {
		t.Errorf("headers should differ — bare should say the label was read from GitHub: %s", bareLines[0])
	}
	if !strings.Contains(bareLines[0], "read from GitHub") {
		t.Errorf("bare header = %q, want the gate-label parenthetical", bareLines[0])
	}
}

// Issue #508: status's own queue row already names every proposed issue, so
// sayProposals's "ignoring N proposed issue(s)" must never fire for it — it
// would both land on stderr (invisible to `polako status > file`) and read
// as "won't show these" right above a report that does. statusConfig marks
// this by calling cfg.queue.saidProposed.Store(true) before reading the
// backlog, the same way readParkedIssues (unpark.go) already does for
// `unpark`; this test exercises that same mechanism directly, since
// statusConfig itself needs a real `gh` on PATH to run.
func TestStatusNeverNarratesTheProposedCount(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{
			"3": {Open: true},
			"9": {Open: true, Labels: []string{proposedLabel}},
		},
	})
	cfg.queue.saidProposed.Store(true)
	logged := captureLog(t)

	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	// logged still carries the unrelated best-effort usage-probe failure the
	// fake CLI produces (no fakeUsageEnv set here) — this checks only that
	// the proposed count itself never reached the narration stream.
	if strings.Contains(logged.String(), "proposed issue(s)") {
		t.Errorf("status narrated the proposed count: %s", logged.String())
	}

	var out strings.Builder
	renderStatus(&out, report{}, cfg, snap)
	if want := "Proposed  1 issue — #9\n"; !strings.Contains(out.String(), want) {
		t.Errorf("report is missing the proposed row despite the narration being silenced:\n%s", out.String())
	}
}

func TestRunStatusRejectsAnArgument(t *testing.T) {
	t.Parallel()
	err := runStatus(context.Background(), []string{"12"}, &strings.Builder{}, statusNow, report{})
	if err == nil || !strings.Contains(err.Error(), "status takes flags only") {
		t.Errorf("err = %v, want a complaint about the argument", err)
	}
}

// status prints its Usage row from the usage probe when it answers, and
// -json keeps its plan line.
func TestStatusReportsThePlanLineWhenTheProbeAnswers(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{Issues: map[string]*fakeIssue{"1": {Open: true}}})
	setFakeEnv(&cfg, fakeUsageEnv, "sub")

	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	if snap.usage == nil {
		t.Fatal("snap.usage = nil, want the probed snapshot")
	}
	want := "plan: session 42%, week 52% (resets Sep 2, 6pm) — polako was 29% of the last 24h"

	var out strings.Builder
	renderStatus(&out, report{}, cfg, snap)
	if row := "\nUsage          Session 42%, week 52% (resets Sep 2, 6pm) — polako was 29% of the last 24h\n"; !strings.Contains(out.String(), row) {
		t.Errorf("text report missing %q:\n%s", row, out.String())
	}

	var jsonOut strings.Builder
	if err := renderStatusJSON(&jsonOut, cfg, snap); err != nil {
		t.Fatalf("renderStatusJSON: %v", err)
	}
	var doc statusDoc
	if err := json.Unmarshal([]byte(jsonOut.String()), &doc); err != nil {
		t.Fatalf("output did not parse as JSON: %v\n%s", err, jsonOut.String())
	}
	if doc.Plan == nil || *doc.Plan != want {
		t.Errorf("doc.Plan = %v, want %q", doc.Plan, want)
	}
}

// A probe that cannot answer — the default fixture, an old CLI with no
// /usage — leaves the row out of both renderers entirely: absent, never a
// zero standing in for "could not tell".
func TestStatusOmitsThePlanLineWhenTheProbeCannotAnswer(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{Issues: map[string]*fakeIssue{"1": {Open: true}}})

	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	if snap.usage != nil {
		t.Fatalf("snap.usage = %+v, want nil when the probe never answered", snap.usage)
	}

	var out strings.Builder
	renderStatus(&out, report{}, cfg, snap)
	if strings.Contains(out.String(), "Usage") {
		t.Errorf("text report has a Usage row with no usage snapshot:\n%s", out.String())
	}

	var jsonOut strings.Builder
	if err := renderStatusJSON(&jsonOut, cfg, snap); err != nil {
		t.Fatalf("renderStatusJSON: %v", err)
	}
	if strings.Contains(jsonOut.String(), `"plan"`) {
		t.Errorf("JSON has a plan field with no usage snapshot:\n%s", jsonOut.String())
	}
}

// --- the update notice ---

// statusPluginVersion asks by explicit name (pluginName), not through a
// -skill status doesn't carry — this pins that it still reads the real
// installed version, the way runStatus wires cfg.pluginVersion for both
// renderers.
func TestStatusPluginVersionReadsThisRepoSOwnPlugin(t *testing.T) {
	t.Parallel()
	cfg := fakeClaudeConfig(t, "stream")
	cfg.usageTimeout = 5 * time.Second
	setFakeEnv(&cfg, fakePluginEnv, "0.3.0")

	got, _, _ := statusPluginVersion(context.Background(), cfg)
	if got != "0.3.0" {
		t.Errorf("statusPluginVersion = %q, want the installed plugin's version", got)
	}
}

func TestStatusReportsTheUpdateNoticeWhenAheadOfEitherHalf(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues:       map[string]*fakeIssue{"1": {Open: true}},
		PublishedRef: "polako--v0.24.0",
	})
	cfg.pluginVersion = "0.23.0"

	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	if snap.published != "0.24.0" {
		t.Fatalf("snap.published = %q, want 0.24.0", snap.published)
	}
	// The test binary itself carries no release version (go test -c is
	// never a module- or stamped-tier build), so the comparison needs a
	// literal self to drive it — the same reason updateNoticeLine takes
	// binary as a parameter rather than reading polakoVersion() itself.
	snap.selfVersion = "0.23.0"

	var out strings.Builder
	renderStatus(&out, report{}, cfg, snap)
	if !strings.Contains(out.String(), "update available: polako 0.24.0 is out") {
		t.Errorf("text report missing the update notice:\n%s", out.String())
	}

	var jsonOut strings.Builder
	if err := renderStatusJSON(&jsonOut, cfg, snap); err != nil {
		t.Fatalf("renderStatusJSON: %v", err)
	}
	var doc statusDoc
	if err := json.Unmarshal([]byte(jsonOut.String()), &doc); err != nil {
		t.Fatalf("output did not parse as JSON: %v\n%s", err, jsonOut.String())
	}
	if doc.Published == nil || *doc.Published != "0.24.0" {
		t.Errorf("doc.Published = %v, want 0.24.0", doc.Published)
	}
}

// The read can succeed and still carry nothing to say — the binary and the
// plugin are both current. -json still names the release, unlike the text
// notice, since a caller may want to know the current release either way.
func TestStatusJSONCarriesThePublishedVersionEvenWhenCurrent(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues:       map[string]*fakeIssue{"1": {Open: true}},
		PublishedRef: "polako--v0.23.0",
	})
	cfg.pluginVersion = "0.23.0"

	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	snap.selfVersion = "0.23.0"

	var out strings.Builder
	renderStatus(&out, report{}, cfg, snap)
	if strings.Contains(out.String(), "update available") {
		t.Errorf("text report has a notice with both halves current:\n%s", out.String())
	}

	var jsonOut strings.Builder
	if err := renderStatusJSON(&jsonOut, cfg, snap); err != nil {
		t.Fatalf("renderStatusJSON: %v", err)
	}
	var doc statusDoc
	if err := json.Unmarshal([]byte(jsonOut.String()), &doc); err != nil {
		t.Fatalf("output did not parse as JSON: %v\n%s", err, jsonOut.String())
	}
	if doc.Published == nil || *doc.Published != "0.23.0" {
		t.Errorf("doc.Published = %v, want 0.23.0 even though it is current", doc.Published)
	}
}

// The default fixture: no PublishedRef, the fake's "could not read this"
// shape — the same silence the text notice keeps, absent rather than a
// fake empty string, in -json too.
func TestStatusOmitsThePublishedVersionWhenTheReadFails(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{Issues: map[string]*fakeIssue{"1": {Open: true}}})

	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	if snap.published != "" {
		t.Fatalf("snap.published = %q, want empty on a failed read", snap.published)
	}

	var out strings.Builder
	renderStatus(&out, report{}, cfg, snap)
	if strings.Contains(out.String(), "update available") {
		t.Errorf("text report has a notice with no published version:\n%s", out.String())
	}

	var jsonOut strings.Builder
	if err := renderStatusJSON(&jsonOut, cfg, snap); err != nil {
		t.Fatalf("renderStatusJSON: %v", err)
	}
	if strings.Contains(jsonOut.String(), `"published"`) {
		t.Errorf("JSON has a published field with no readable version:\n%s", jsonOut.String())
	}
}
