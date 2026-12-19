package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// writeDesign puts docs/designs/<name> in a test checkout: the sweep only
// retires a document that exists there.
func writeDesign(t *testing.T, dir, name string) {
	t.Helper()
	file := filepath.Join(dir, "docs", "designs", filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("# design\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The plain route: no epic, every proposed issue closed. The shift files a
// ready retire issue at its start and works it.
func TestDrainFilesARetireIssueForAPlainDesign(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"10": {Body: planFooterLine("docs/designs/foo.md")},
			"11": {Body: planFooterLine("docs/designs/foo.md")},
		},
		PRs: map[string]*fakePR{"issue-12": {Number: 9, State: "MERGED"}},
	})
	writeDesign(t, cfg.dir, "foo.md")

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	retired := finalGhState(t, path).Issues["12"]
	if retired == nil {
		t.Fatalf("no retire issue was filed\n%s", buf.String())
	}
	if len(retired.Labels) != 0 {
		t.Errorf("labels = %v, want none: ready, and no -label", retired.Labels)
	}
	for _, want := range []string{
		"Every issue proposed from docs/designs/foo.md is closed. Move the document",
		"`git mv docs/designs/foo.md docs/designs/done/foo.md`",
		retireMarker,
		planFooterPrefix + "docs/designs/foo.md",
	} {
		if !strings.Contains(retired.Body, want) {
			t.Errorf("body is missing %q\ngot: %q", want, retired.Body)
		}
	}
	if want := "Retire  #12: docs/designs/foo.md — every issue it proposed is closed"; !strings.Contains(buf.String(), want) {
		t.Errorf("summary is missing %q\ngot:\n%s", want, buf.String())
	}
}

// With -label, the retire issue carries it, so the gated queue picks it up.
// Without, it carries nothing. Never `proposed` either way.
func TestRetireIssueCarriesTheShiftsGateLabel(t *testing.T) {
	t.Parallel()
	for _, label := range []string{"", "polako-ready"} {
		t.Run("label="+label, func(t *testing.T) {
			t.Parallel()
			cfg, path := drainConfig(t, "stream", &ghState{
				Issues: map[string]*fakeIssue{"10": {Labels: []string{"polako-ready"}, Body: planFooterLine("docs/designs/foo.md")}},
				Labels: []string{"polako-ready", proposedLabel},
			})
			cfg.label = label
			writeDesign(t, cfg.dir, "foo.md")

			got, err := retireFinishedDocs(context.Background(), cfg, nil, nil, map[string]bool{})
			if err != nil || len(got) != 1 {
				t.Fatalf("retireFinishedDocs = %v, %v, want one filed", got, err)
			}
			labels := finalGhState(t, path).Issues["11"].Labels
			if slices.Contains(labels, proposedLabel) {
				t.Errorf("labels = %v, want no %q", labels, proposedLabel)
			}
			if label == "" && len(labels) != 0 || label != "" && !slices.Equal(labels, []string{label}) {
				t.Errorf("labels = %v, want exactly the gate label %q", labels, label)
			}
		})
	}
}

// A retire issue closed without a merge is a human saying no. It stops any
// refiling for that document, the same as an open one.
func TestRetireSkipsADocWithAClosedRetireIssue(t *testing.T) {
	t.Parallel()
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"10": {Body: planFooterLine("docs/designs/foo.md")},
			"11": {Body: retireIssueBody("docs/designs/foo.md", 0)},
		},
	})
	writeDesign(t, cfg.dir, "foo.md")

	got, err := retireFinishedDocs(context.Background(), cfg, nil, nil, map[string]bool{})
	if err != nil {
		t.Fatalf("retireFinishedDocs: %v", err)
	}
	if len(got) != 0 || len(finalGhState(t, path).Issues) != 2 {
		t.Errorf("filed %v, want nothing: a closed retire issue already exists", got)
	}
}

// Tickets a human closed as not planned didn't ship: the design isn't done.
// One completed among them is enough.
func TestRetireSkipsADesignWhoseTicketsWereNotPlanned(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		reasons []string
		want    int
	}{
		{"all not planned", []string{"NOT_PLANNED", "DUPLICATE"}, 0},
		{"one completed", []string{"NOT_PLANNED", "COMPLETED"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			issues := map[string]*fakeIssue{}
			for i, r := range tc.reasons {
				issues[string(rune('1'+i))] = &fakeIssue{StateReason: r, Body: planFooterLine("docs/designs/foo.md")}
			}
			cfg, _ := drainConfig(t, "stream", &ghState{Issues: issues})
			writeDesign(t, cfg.dir, "foo.md")

			got, err := retireFinishedDocs(context.Background(), cfg, nil, nil, map[string]bool{})
			if err != nil || len(got) != tc.want {
				t.Errorf("retireFinishedDocs = %v, %v, want %d filed", got, err, tc.want)
			}
		})
	}
}

// With -label, a shift retires only designs whose tickets carried it, so a
// second shift on a disjoint label doesn't file the same retire issue.
func TestRetireStaysInsideTheShiftsLabel(t *testing.T) {
	t.Parallel()
	cfg, _ := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"10": {Labels: []string{"a"}, Body: planFooterLine("docs/designs/mine.md")},
			"11": {Labels: []string{"b"}, Body: planFooterLine("docs/designs/theirs.md")},
		},
		Labels: []string{"a", "b"},
	})
	cfg.label = "a"
	writeDesign(t, cfg.dir, "mine.md")
	writeDesign(t, cfg.dir, "theirs.md")

	got, err := retireFinishedDocs(context.Background(), cfg, nil, nil, map[string]bool{})
	if err != nil || len(got) != 1 || got[0].doc != "docs/designs/mine.md" {
		t.Errorf("retireFinishedDocs = %v, %v, want mine.md alone", got, err)
	}
}

// Past planDocsLimit footer issues the repo-wide search drops some. The sweep
// asks again per doc: a finished one is still retired, and one whose open
// issue the big search missed is not.
func TestRetireRechecksEachDocWhenTheSearchIsTruncated(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		openToo  bool
		wantFile int
	}{
		{"finished", false, 1},
		{"open issue hidden", true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			issues := map[string]*fakeIssue{}
			for n := 1; n <= planDocsLimit+1; n++ {
				issues[strconv.Itoa(n)] = &fakeIssue{Open: true, Body: planFooterLine("docs/designs/other.md")}
			}
			issues["500"] = &fakeIssue{Body: planFooterLine("docs/designs/foo.md")}
			if tc.openToo {
				issues["501"] = &fakeIssue{Open: true, Body: planFooterLine("docs/designs/foo.md")}
			}
			cfg, _ := drainConfig(t, "stream", &ghState{Issues: issues})
			writeDesign(t, cfg.dir, "foo.md")
			writeDesign(t, cfg.dir, "other.md")

			got, err := retireFinishedDocs(context.Background(), cfg, nil, nil, map[string]bool{})
			if err != nil || len(got) != tc.wantFile {
				t.Errorf("retireFinishedDocs = %v, %v, want %d filed", got, err, tc.wantFile)
			}
		})
	}
}

// Anyone can paste the retire marker. A stranger's copy doesn't stop the
// real one.
func TestRetireIgnoresAStrangersRetireIssue(t *testing.T) {
	t.Parallel()
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"10": {Body: planFooterLine("docs/designs/foo.md")},
			"11": {Association: "NONE", Body: retireIssueBody("docs/designs/foo.md", 0)},
		},
	})
	writeDesign(t, cfg.dir, "foo.md")

	got, err := retireFinishedDocs(context.Background(), cfg, nil, nil, map[string]bool{})
	if err != nil || len(got) != 1 || finalGhState(t, path).Issues["12"] == nil {
		t.Errorf("retireFinishedDocs = %v, %v, want #12 filed despite the stranger's #11", got, err)
	}
}

// A footer is anyone's to write on a public repo. Issues a stranger opened
// can't make a design look done; one trusted footer among them still can.
func TestRetireIgnoresUntrustedFooters(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		assoc []string
		want  int
	}{
		{"stranger only", []string{"NONE"}, 0},
		{"contributor only", []string{"CONTRIBUTOR"}, 0},
		{"stranger and member", []string{"NONE", "MEMBER"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			issues := map[string]*fakeIssue{}
			for i, a := range tc.assoc {
				issues[string(rune('1'+i))] = &fakeIssue{Association: a, Body: planFooterLine("docs/designs/draft.md")}
			}
			cfg, _ := drainConfig(t, "stream", &ghState{Issues: issues})
			writeDesign(t, cfg.dir, "draft.md")

			got, err := retireFinishedDocs(context.Background(), cfg, nil, nil, map[string]bool{})
			if err != nil {
				t.Fatalf("retireFinishedDocs: %v", err)
			}
			if len(got) != tc.want {
				t.Errorf("filed %v, want %d", got, tc.want)
			}
		})
	}
}

// The issue a shift just merged can still be open in the search for a
// minute. The sweep right after the merge counts it closed anyway.
func TestRetireCountsAJustFinishedIssueClosed(t *testing.T) {
	t.Parallel()
	cfg, _ := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"10": {Body: planFooterLine("docs/designs/foo.md")},
			"11": {Open: true, Body: planFooterLine("docs/designs/foo.md")},
		},
	})
	writeDesign(t, cfg.dir, "foo.md")

	got, err := retireFinishedDocs(context.Background(), cfg, nil, map[int]bool{11: true}, map[string]bool{})
	if err != nil || len(got) != 1 {
		t.Errorf("retireFinishedDocs = %v, %v, want one filed: #11 just merged", got, err)
	}
}

// Two sweeps in one shift — at its start and after a merge — file once.
func TestRetireFilesOncePerShift(t *testing.T) {
	t.Parallel()
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"10": {Body: planFooterLine("docs/designs/foo.md")}},
	})
	writeDesign(t, cfg.dir, "foo.md")
	filed := map[string]bool{}

	for range 2 {
		if _, err := retireFinishedDocs(context.Background(), cfg, nil, nil, filed); err != nil {
			t.Fatalf("retireFinishedDocs: %v", err)
		}
	}
	if n := len(finalGhState(t, path).Issues); n != 2 {
		t.Errorf("issues = %d, want 2: the proposal and one retire issue", n)
	}
}

// A design with an open proposal, a done/ document and the designs README
// are never candidates.
func TestRetireSkipsUnfinishedAndArchivedDocs(t *testing.T) {
	t.Parallel()
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"10": {Open: true, Body: planFooterLine("docs/designs/open.md")},
			"11": {Body: planFooterLine("docs/designs/README.md")},
			"12": {Body: planFooterLine("docs/designs/old.md")},
		},
	})
	writeDesign(t, cfg.dir, "open.md")
	writeDesign(t, cfg.dir, "README.md")
	writeDesign(t, cfg.dir, "done/old.md")

	got, err := retireFinishedDocs(context.Background(), cfg, nil, nil, map[string]bool{})
	if err != nil {
		t.Fatalf("retireFinishedDocs: %v", err)
	}
	if len(got) != 0 || len(finalGhState(t, path).Issues) != 3 {
		t.Errorf("filed %v, want nothing", got)
	}
}

// status stops telling a person to git mv a design once a retire issue
// exists for it: that issue is the queue's to work, or a human closed it.
func TestPlanDocClausesSkipADocWithARetireIssue(t *testing.T) {
	t.Parallel()
	snap := planDocsSnapshot{checkout: true, docs: []planDocStatus{
		{path: "docs/designs/a.md", state: planDone, closed: []int{1}},
		{path: "docs/designs/b.md", state: planDone, closed: []int{2}, retire: []int{3}},
	}}
	got := strings.Join(needsYouFlat(planDocClauses(snap)), "\n")
	if !strings.Contains(got, "git mv docs/designs/a.md") {
		t.Errorf("clauses = %q, want a.md's git mv line", got)
	}
	if strings.Contains(got, "docs/designs/b.md") {
		t.Errorf("clauses = %q, want no line for b.md: it has a retire issue", got)
	}
}
