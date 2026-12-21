package main

// Drain tests for containers: never worked, closed once every child is, and
// the retire issue filed when one finishes a design.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The gate, end to end: a shift leaves a proposal and a container exactly as it
// found them, works what is left, and says on its way past what it is ignoring
// — once, not once per issue, so the line is a startup notice rather than noise
// down the length of a long shift.
func TestDrainWorksNeitherProposalsNorContainers(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"1": {Open: true, Labels: []string{proposedLabel}},
			"2": {Open: true, SubIssues: 2},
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
	// Untouched means untouched: still open, no park, no comment on the thread,
	// and the labels they were filed with.
	for n, labels := range map[string][]string{"1": {proposedLabel}, "2": nil} {
		is := st.Issues[n]
		if !is.Open || is.Comments != 0 || !slices.Equal(is.Labels, labels) {
			t.Errorf("issue %s = %+v, want it open and unlabelled beyond %v", n, is, labels)
		}
	}
	if st.Issues["3"].Open {
		t.Error("issue 3 should have been closed once its merged PR was seen")
	}
	out := buf.String()
	want := "Ignoring 1 proposed issue(s) awaiting curation — remove the proposed label to queue them"
	if got := strings.Count(out, want); got != 1 {
		t.Errorf("the ignored proposals should be named exactly once, got %d\n%s", got, out)
	}
	if !strings.Contains(out, "backlog cleared") {
		t.Errorf("a backlog of nothing but proposals and containers is cleared\ngot:\n%s", out)
	}
}

// The point of the whole issue: a finished container — every child closed —
// gets one comment on its own thread saying why, naming the count rather than
// the children (containerInfo carries no child numbers, and fetching them
// would cost an extra call this drain does not make), and is then closed.
func TestDrainClosesAFinishedContainer(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"113": {Open: true, SubIssues: 6, SubIssuesCompleted: 6},
		},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	is := finalGhState(t, path).Issues["113"]
	body := is.Bodies[1]
	if !strings.Contains(body, "6 sub-issues") {
		t.Errorf("comment body = %q, want it to name the count", body)
	}
	if strings.Contains(body, "#") {
		t.Errorf("comment body = %q, want no child issue numbers — listing them costs an extra call", body)
	}
	if !strings.Contains(body, finishedContainerMarker) {
		t.Errorf("comment body = %q, want the idempotency marker", body)
	}
	if is.Open {
		t.Error("the finished, unheld container should have been closed")
	}
	if !strings.Contains(buf.String(), "Epic #113: all 6 sub-issues closed — commented and closed it") {
		t.Errorf("log is missing the epic-finished line\ngot:\n%s", buf.String())
	}
}

// A shift that finds the marker already on the thread — a prior shift commented
// and then failed to close — must not comment a second time, only close.
func TestDrainDoesNotCommentTwiceOnAFinishedContainer(t *testing.T) {
	t.Parallel()
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"113": {
				Open: true, SubIssues: 6, SubIssuesCompleted: 6,
				Comments: 1,
				Bodies:   map[int]string{1: "All 6 sub-issues are closed.\n\n" + finishedContainerMarker},
			},
			// A second, ordinary issue so the loop passes over the container more
			// than once before the backlog clears.
			"2": {Open: true},
		},
		PRs: map[string]*fakePR{"issue-2": {Number: 9, State: "MERGED"}},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	is := finalGhState(t, path).Issues["113"]
	if is.Open {
		t.Error("the already-commented container should still have been closed")
	}
	if len(is.Bodies) != 1 || is.Bodies[1] != "All 6 sub-issues are closed.\n\n"+finishedContainerMarker {
		t.Errorf("bodies on #113 = %v, want the pre-existing comment and no new one", is.Bodies)
	}
}

// The marker is matched as a substring, not the whole comment, so rewording
// the prose around it — which the wording of finishedContainerComment is free
// to do later — never causes a second comment.
func TestDrainRecognisesTheMarkerAfterTheProseIsReworded(t *testing.T) {
	t.Parallel()
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"113": {
				Open: true, SubIssues: 6, SubIssuesCompleted: 6,
				Comments: 1,
				Bodies:   map[int]string{1: "Totally different wording now. " + finishedContainerMarker + " More words."},
			},
		},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	is := finalGhState(t, path).Issues["113"]
	if len(is.Bodies) != 1 {
		t.Errorf("bodies on #113 = %v, want the reworded one left alone", is.Bodies)
	}
	if is.Open {
		t.Error("the container should still have been closed")
	}
}

// A comment that fails to post is a warning, not a park and not fatal —
// nothing in the drain depends on it landing, and the next shift tries again.
// The close does not happen either: the comment is the record of why, and a
// close with no explanation is the thing this avoids.
func TestDrainWarnsWhenItCannotCommentOnAFinishedContainer(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"113": {Open: true, SubIssues: 6, SubIssuesCompleted: 6},
		},
		FailReads: map[string]int{"issue comment": 1},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("a comment that fails to post must not end the drain: %v", err)
	}

	if !finalGhState(t, path).Issues["113"].Open {
		t.Error("the container must not be closed when the comment saying why never posted")
	}
	out := buf.String()
	if !strings.Contains(out, "Could not comment on finished epic #113") {
		t.Errorf("log is missing the warning\ngot:\n%s", out)
	}
	if !strings.Contains(out, "backlog cleared") {
		t.Errorf("the shift must carry on after the warning\ngot:\n%s", out)
	}
}

// A close that fails is a warning, the shift carries on, and the next shift
// retries the close alone — the comment saying why is already on the thread,
// so it is not posted a second time.
func TestDrainRetriesAFailedContainerCloseNextShift(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"113": {Open: true, SubIssues: 6, SubIssuesCompleted: 6},
		},
		// The first shift's close fails; the second shift's succeeds.
		FailReads: map[string]int{"issue close": 1},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("first shift: %v", err)
	}
	is := finalGhState(t, path).Issues["113"]
	if !is.Open {
		t.Fatal("the container should still be open after the close failed")
	}
	if !strings.Contains(is.Bodies[1], finishedContainerMarker) {
		t.Errorf("the comment saying why should have posted before the failed close, got %v", is.Bodies)
	}
	if !strings.Contains(buf.String(), "Could not close finished epic #113") {
		t.Errorf("first shift is missing the close warning\ngot:\n%s", buf.String())
	}

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("second shift: %v", err)
	}
	is = finalGhState(t, path).Issues["113"]
	if is.Open {
		t.Error("the second shift should have retried and landed the close")
	}
	if len(is.Bodies) != 1 {
		t.Errorf("bodies on #113 = %v, want no second comment on the retry", is.Bodies)
	}
}

// GitHub's issue list lags a close by seconds, so a container this shift just
// closed can still show up open and finished on the very next pass. The
// shift-local memo is what stops that stale row closing it, notifying or
// summarising it a second time.
func TestCloseFinishedContainersIgnoresAStaleListing(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, _ := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"113": {Open: true, SubIssues: 6, SubIssuesCompleted: 6},
		},
	})
	told := notifyLog(t, &cfg)
	commented, closedThisShift := map[int]bool{}, map[int]bool{}
	stale := []containerInfo{{number: 113, total: 6, completed: 6}}

	first, err := closeFinishedContainers(context.Background(), cfg, stale, commented, closedThisShift)
	if err != nil || len(first) != 1 {
		t.Fatalf("first call = %v, %v, want it to close #113", first, err)
	}
	// The same listing again, as if the close has not propagated yet.
	second, err := closeFinishedContainers(context.Background(), cfg, stale, commented, closedThisShift)
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	if len(second) != 0 {
		t.Errorf("second call closed %v, want nothing — the memo should skip it", second)
	}
	epicDone := 0
	for _, line := range told() {
		if strings.Contains(line, notifyPrefix+"EVENT=epic-done") {
			epicDone++
		}
	}
	if epicDone != 1 {
		t.Errorf("epic-done fired %d times across the two calls, want exactly 1", epicDone)
	}
}

// A container with exactly one child is grammar, not an edge case: the log
// line and the comment body must both say "1 sub-issue", not "1 sub-issues".
func TestDrainNamesASingleSubIssueCorrectly(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"113": {Open: true, SubIssues: 1, SubIssuesCompleted: 1},
		},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	if body := finalGhState(t, path).Issues["113"].Bodies[1]; !strings.Contains(body, "1 sub-issue ") {
		t.Errorf("comment body = %q, want singular %q", body, "1 sub-issue")
	}
	if out := buf.String(); !strings.Contains(out, "Epic #113: all 1 sub-issue closed") {
		t.Errorf("log is missing the singular epic-finished line\ngot:\n%s", out)
	}
}

// The marker check is a network read, and re-running it on every pass of the
// drain's loop for a container whose answer this shift already knows would
// be a call spent for nothing. A shift-local memo, mirroring the loop's own
// skip map, is what keeps it to one read and one comment for the whole shift.
func TestDrainReadsAFinishedContainerOnceInAShift(t *testing.T) {
	t.Parallel()
	cfg, _ := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"113": {Open: true, SubIssues: 6, SubIssuesCompleted: 6},
			// Two ordinary issues, both closed by an already-merged PR, so the
			// drain's loop passes over the container's queue entry more than once
			// without ever running a claude session.
			"2": {Open: true},
			"3": {Open: true},
		},
		PRs: map[string]*fakePR{
			"issue-2": {Number: 8, State: "MERGED"},
			"issue-3": {Number: 9, State: "MERGED"},
		},
	})
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	argv, err := os.ReadFile(calls)
	if err != nil {
		t.Fatalf("reading the gh call log: %v", err)
	}
	if got := strings.Count(string(argv), "issues/113/comments"); got != 1 {
		t.Errorf("#113's thread was read %d times across the shift, want exactly 1\n%s", got, argv)
	}
	if got := strings.Count(string(argv), "issue comment 113"); got != 1 {
		t.Errorf("#113 was commented %d times, want exactly 1\n%s", got, argv)
	}
	if got := strings.Count(string(argv), "issue close 113"); got != 1 {
		t.Errorf("#113 was closed %d times, want exactly 1 (it leaves the listing after)\n%s", got, argv)
	}
}

// needs-human on a container means hands off: a finished one carrying it is not
// commented and not closed, and the exit summary names it as the operator's to
// close.
func TestDrainLeavesAHeldFinishedContainerAlone(t *testing.T) {
	t.Parallel()
	for _, label := range []string{needsHumanLabel, proposedLabel} {
		t.Run(label, func(t *testing.T) {
			buf := captureLog(t)
			cfg, path := drainConfig(t, "stream", &ghState{
				Issues: map[string]*fakeIssue{
					"113": {Open: true, SubIssues: 4, SubIssuesCompleted: 4, Labels: []string{label}},
				},
				Labels: []string{needsHumanLabel, proposedLabel},
			})
			told := notifyLog(t, &cfg)

			if err := drain(context.Background(), cfg); err != nil {
				t.Fatalf("drain: %v", err)
			}

			is := finalGhState(t, path).Issues["113"]
			if !is.Open || len(is.Bodies) != 0 {
				t.Errorf("held container #113 = open %v, bodies %v, want it untouched", is.Open, is.Bodies)
			}
			if want := "Epic    #113: all 4 sub-issues closed — close it when the design is satisfied"; !strings.Contains(buf.String(), want) {
				t.Errorf("summary should still name the held epic: missing %q\ngot:\n%s", want, buf.String())
			}
			for _, line := range told() {
				if strings.Contains(line, notifyPrefix+"EVENT=epic-done") {
					t.Errorf("a held container must not fire epic-done\ngot: %s", line)
				}
			}
		})
	}
}

// planFooterLine renders the same footer polako plan stamps on every
// proposal it files (footer.go's own contract), for a test fixture's body.
func planFooterLine(doc string) string {
	return planFooterPrefix + doc + " @ abc1234 — edit freely; remove the `proposed` label to queue it."
}

// A container whose body carries a plan footer, closing with no other open
// issue naming that document, gets a retire issue filed for it — the epic
// route of "Retire on close" (docs/designs/done/plan-conventions.md). Filed
// ready, so the same shift works it: its PR here is already merged.
func TestDrainFilesARetireIssueWhenAContainerCloses(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"113": {Open: true, SubIssues: 6, SubIssuesCompleted: 6, Body: planFooterLine("docs/designs/foo.md")},
		},
		PRs:    map[string]*fakePR{"issue-114": {Number: 9, State: "MERGED"}},
		Labels: []string{proposedLabel},
	})
	writeDesign(t, cfg.dir, "foo.md")
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	st := finalGhState(t, path)
	if st.Issues["113"].Open {
		t.Error("the finished container should have closed")
	}
	retired := st.Issues["114"]
	if retired == nil {
		t.Fatalf("no retire issue was filed; issues = %v", st.Issues)
	}
	if len(retired.Labels) != 0 {
		t.Errorf("retire issue labels = %v, want none: filed ready, and this shift has no -label", retired.Labels)
	}
	if !strings.Contains(retired.Body, "#113 was the last") {
		t.Errorf("retire issue body = %q, want it to name the epic that closed", retired.Body)
	}
	if !strings.Contains(retired.Body, planFooterPrefix+"docs/designs/foo.md") {
		t.Errorf("retire issue body = %q, want it to carry the same footer", retired.Body)
	}
	if !strings.Contains(retired.Body, "`git mv docs/designs/foo.md docs/designs/done/foo.md`") {
		t.Errorf("retire issue body = %q, want it to ask for the move to done/", retired.Body)
	}
	argv, err := os.ReadFile(calls)
	if err != nil {
		t.Fatalf("reading the gh call log: %v", err)
	}
	if !strings.Contains(string(argv), "docs: move docs/designs/foo.md to done/ — every issue it proposed is closed") {
		t.Errorf("no call carried the expected title\ngot:\n%s", argv)
	}
	if !strings.Contains(string(argv), "issue-114") {
		t.Errorf("the shift never looked for the retire issue's PR — it should work it\ngot:\n%s", argv)
	}
	want := "Retire  #114: docs/designs/foo.md — every issue it proposed is closed"
	if !strings.Contains(buf.String(), want) {
		t.Errorf("summary is missing %q\ngot:\n%s", want, buf.String())
	}
}

// A retire issue already open for the same document — filed by an earlier
// shift, still `proposed` from before retire issues were filed ready — is
// what the sweep finds. Filing a second one would leave two competing
// "retire this" issues for a human to sort out.
func TestDrainFilesNoSecondRetireIssueForTheSameDocument(t *testing.T) {
	t.Parallel()
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"113": {Open: true, SubIssues: 6, SubIssuesCompleted: 6, Body: planFooterLine("docs/designs/foo.md")},
			// The old body shape, with no marker: known by its opening.
			"50": {Open: true, Labels: []string{proposedLabel}, Body: "Every issue proposed from docs/designs/foo.md " +
				"is closed — #40 was the last. Move the document, unchanged: `git mv docs/designs/foo.md " +
				"docs/designs/done/foo.md`.\n\n" + planFooterLine("docs/designs/foo.md")},
		},
		Labels: []string{proposedLabel},
	})
	writeDesign(t, cfg.dir, "foo.md")

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	st := finalGhState(t, path)
	if st.Issues["113"].Open {
		t.Error("the finished container should still have closed")
	}
	if len(st.Issues) != 2 {
		t.Errorf("issues = %v, want no third issue filed", st.Issues)
	}
}

// Two containers naming the same document, both finishing in the same pass,
// must still file exactly one retire issue between them — closeFinishedContainers
// closes both in the same call, and the second must not rely on a GitHub
// search seeing the first container's create in time (its index lags a write
// by seconds to a minute, per docs/designs/done/plan-conventions.md).
func TestDrainFilesOnlyOneRetireIssueForTwoContainersClosingTogether(t *testing.T) {
	t.Parallel()
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"113": {Open: true, SubIssues: 6, SubIssuesCompleted: 6, Body: planFooterLine("docs/designs/foo.md")},
			"200": {Open: true, SubIssues: 3, SubIssuesCompleted: 3, Body: planFooterLine("docs/designs/foo.md")},
		},
		PRs:    map[string]*fakePR{"issue-201": {Number: 9, State: "MERGED"}},
		Labels: []string{proposedLabel},
	})
	writeDesign(t, cfg.dir, "foo.md")

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	st := finalGhState(t, path)
	if st.Issues["113"].Open || st.Issues["200"].Open {
		t.Error("both finished containers should have closed")
	}
	var retireIssues []string
	for n := range st.Issues {
		if n != "113" && n != "200" {
			retireIssues = append(retireIssues, n)
		}
	}
	if len(retireIssues) != 1 {
		t.Errorf("retire issues filed = %v, want exactly 1", retireIssues)
	}
}

// The hermetic fake's `issue list --search` has no index lag at all, so it
// alone cannot prove the previous test is exercising the fix rather than
// coincidentally passing — the fake would find a moments-ago create either
// way. This tests the actual guard directly: a document already in the
// shift's filed set gets no trust query and no create, whatever the search
// says.
func TestRetireFinishedDocsSkipsADocumentAlreadyRetiredThisShift(t *testing.T) {
	t.Parallel()
	cfg, _ := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"200": {Open: false, Body: planFooterLine("docs/designs/foo.md")},
		},
	})
	writeDesign(t, cfg.dir, "foo.md")
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)

	got, err := retireFinishedDocs(context.Background(), cfg, nil, nil, map[string]bool{"docs/designs/foo.md": true})
	if err != nil {
		t.Fatalf("retireFinishedDocs: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("filed %v, want nothing for a document this shift already retired", got)
	}
	argv, err := os.ReadFile(calls)
	if err != nil {
		t.Fatalf("reading the gh call log: %v", err)
	}
	if strings.Contains(string(argv), "graphql") || strings.Contains(string(argv), "issue create") {
		t.Errorf("the shift's memo should have skipped the trust query and the create\ngot:\n%s", argv)
	}
}

// Another still-open issue naming the same document — not itself a retire
// issue, just unfinished work the plan proposed — means the document is not
// orphaned yet, so nothing is filed.
func TestDrainFilesNoRetireIssueWhileAnotherOpenIssueNamesTheDoc(t *testing.T) {
	t.Parallel()
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"113": {Open: true, SubIssues: 6, SubIssuesCompleted: 6, Body: planFooterLine("docs/designs/foo.md")},
			// Still open and unapproved — the plan this container tracked
			// also proposed this one, and a human has not queued it yet.
			// Labelled proposed so the drain leaves it alone rather than
			// trying to work it, the same as any other unapproved proposal.
			"50": {Open: true, Labels: []string{proposedLabel}, Body: planFooterLine("docs/designs/foo.md")},
		},
		Labels: []string{proposedLabel},
	})
	writeDesign(t, cfg.dir, "foo.md")

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	st := finalGhState(t, path)
	if st.Issues["113"].Open {
		t.Error("the finished container should still have closed")
	}
	if len(st.Issues) != 2 {
		t.Errorf("issues = %v, want no third issue filed", st.Issues)
	}
}

// issue #554: a container closing with a pre-rename docs/plans/<x>.md footer
// must resolve that alias before searching for other open issues naming the
// same document — otherwise a still-open, still-unapproved proposal filed
// after the rename (docs/designs/<x>.md) goes unseen and a spurious retire
// issue gets filed for a document that is not actually orphaned.
func TestDrainFilesNoRetireIssueWhenAnotherOpenIssueNamesTheDocByItsPreRenamePath(t *testing.T) {
	t.Parallel()
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"113": {Open: true, SubIssues: 6, SubIssuesCompleted: 6, Body: planFooterLine("docs/plans/foo.md")},
			"50":  {Open: true, Labels: []string{proposedLabel}, Body: planFooterLine("docs/designs/foo.md")},
		},
		Labels: []string{proposedLabel},
	})
	writeDesign(t, cfg.dir, "foo.md")

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	st := finalGhState(t, path)
	if st.Issues["113"].Open {
		t.Error("the finished container should still have closed")
	}
	if len(st.Issues) != 2 {
		t.Errorf("issues = %v, want no retire issue filed for a document still named by #50", st.Issues)
	}
}

// A container whose body carries no plan footer at all — a hand-made epic,
// most likely — is invisible to the derivation: nothing names a document, so
// nothing can say one is done.
func TestDrainFilesNoRetireIssueWithoutAPlanFooter(t *testing.T) {
	t.Parallel()
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"113": {Open: true, SubIssues: 6, SubIssuesCompleted: 6},
		},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	st := finalGhState(t, path)
	if st.Issues["113"].Open {
		t.Error("the finished container should still have closed")
	}
	if len(st.Issues) != 1 {
		t.Errorf("issues = %v, want no retire issue filed", st.Issues)
	}
}

// A footer naming a document outside docs/designs/ — the vision, which is
// never done — has no done/ to move to, so nothing is filed for it.
func TestDrainFilesNoRetireIssueForADocOutsideDesigns(t *testing.T) {
	t.Parallel()
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"113": {Open: true, SubIssues: 6, SubIssuesCompleted: 6, Body: planFooterLine("docs/VISION.md")},
		},
		Labels: []string{proposedLabel},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	st := finalGhState(t, path)
	if st.Issues["113"].Open {
		t.Error("the finished container should still have closed")
	}
	if len(st.Issues) != 1 {
		t.Errorf("issues = %v, want no retire issue filed for docs/VISION.md", st.Issues)
	}
}

// Scope is the queue's scope: a finished container outside -label is neither
// commented nor closed — it was never this shift's business.
func TestDrainDoesNotCloseAFinishedContainerOutsideLabelScope(t *testing.T) {
	t.Parallel()
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"1": {Open: true, SubIssues: 2, SubIssuesCompleted: 2},
			"2": {Open: true, Labels: []string{"bug"}},
		},
		PRs: map[string]*fakePR{"issue-2": {Number: 9, State: "MERGED"}},
	})
	cfg.label = "bug"

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	is := finalGhState(t, path).Issues["1"]
	if !is.Open || len(is.Bodies) != 0 {
		t.Errorf("out-of-scope container #1 = open %v, bodies %v, want it untouched", is.Open, is.Bodies)
	}
}
