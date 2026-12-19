package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// issue #868: finished docs fold into one count line, so the rows that need
// someone don't get lost under a growing pile of done ones.

func printedPlanDocs(snap planDocsSnapshot) string {
	var out strings.Builder
	printPlanDocs(&out, report{}, snap)
	return out.String()
}

func TestPlanDocsFoldDoneDocsIntoACount(t *testing.T) {
	t.Parallel()
	snap := planDocsSnapshot{checkout: true, docs: []planDocStatus{
		{path: "docs/designs/auto-merge.md", state: planDraft},
		{path: "docs/designs/done/a.md", state: planDone},
		{path: "docs/designs/done/b.md", state: planDone},
	}}
	want := "\ndesign docs\n" +
		"  doc                         state\n" +
		"  docs/designs/auto-merge.md  draft\n" +
		"  (2 done, in docs/designs/done/)\n"
	if got := printedPlanDocs(snap); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A done doc still at the top level owes a move, so it keeps its row.
func TestPlanDocsDoneDocNotYetMovedStaysARow(t *testing.T) {
	t.Parallel()
	got := printedPlanDocs(planDocsSnapshot{checkout: true, docs: []planDocStatus{
		{path: "docs/designs/shipped.md", state: planDone},
		{path: "docs/designs/done/a.md", state: planDone},
	}})
	if !strings.Contains(got, "docs/designs/shipped.md  done") {
		t.Errorf("unmoved done doc lost its row:\n%s", got)
	}
	if !strings.Contains(got, "(1 done, in docs/designs/done/)") {
		t.Errorf("missing count for the moved one:\n%s", got)
	}
}

// With no checkout there is no done/ folder to read, so done rows fold by state.
func TestPlanDocsFoldByStateWithNoCheckout(t *testing.T) {
	t.Parallel()
	got := printedPlanDocs(planDocsSnapshot{docs: []planDocStatus{
		{path: "docs/designs/live.md", state: planActive},
		{path: "docs/designs/old.md", state: planDone},
	}})
	if strings.Contains(got, "old.md") {
		t.Errorf("done doc kept a row with no checkout:\n%s", got)
	}
	if !strings.Contains(got, "  (1 done)\n") || strings.Contains(got, "in docs/designs/done/") {
		t.Errorf("want a bare (1 done) line:\n%s", got)
	}
}

// With no checkout, needs-you can't tell whether a done doc was moved, so it
// doesn't ask for a move the table just folded away.
func TestPlanDocClausesNoMoveWithNoCheckout(t *testing.T) {
	t.Parallel()
	got := needsYouFlat(planDocClauses(planDocsSnapshot{docs: []planDocStatus{
		{path: "docs/designs/old.md", state: planDone},
	}}))
	if len(got) != 0 {
		t.Errorf("clauses = %q, want none with no checkout", got)
	}
}

func TestPlanDocsContainerColumnsOnlyWithAContainer(t *testing.T) {
	t.Parallel()
	plain := printedPlanDocs(planDocsSnapshot{checkout: true, docs: []planDocStatus{
		{path: "docs/designs/a.md", state: planActive},
		// A done row's container must not bring the columns back once folded.
		{path: "docs/designs/done/b.md", state: planDone, containers: []containerInfo{{number: 9, total: 1, completed: 1, closed: true}}},
	}})
	if strings.Contains(plain, "containers") || strings.Contains(plain, "open children") {
		t.Errorf("columns shown with no container among the rows:\n%s", plain)
	}

	with := printedPlanDocs(planDocsSnapshot{checkout: true, docs: []planDocStatus{
		{path: "docs/designs/a.md", state: planActive, containers: []containerInfo{{number: 7, total: 3, completed: 1}}, openChildren: 2},
		{path: "docs/designs/b.md", state: planDraft},
	}})
	for _, want := range []string{"containers", "open children", "#7", "docs/designs/b.md  draft   —"} {
		if !strings.Contains(with, want) {
			t.Errorf("missing %q with a container row:\n%s", want, with)
		}
	}
}

// A doc moved to done/ early, with an epic's children still open, keeps its
// row so the open work stays visible.
func TestPlanDocsDoneDocWithOpenChildrenStaysARow(t *testing.T) {
	t.Parallel()
	got := printedPlanDocs(planDocsSnapshot{checkout: true, docs: []planDocStatus{
		{path: "docs/designs/done/epic.md", state: planDone, containers: []containerInfo{{number: 50, total: 4, completed: 1}}, openChildren: 3},
	}})
	if !strings.Contains(got, "docs/designs/done/epic.md") || !strings.Contains(got, "#50") {
		t.Errorf("done/ doc with open children lost its row:\n%s", got)
	}
	if strings.Contains(got, "done, in") {
		t.Errorf("counted a doc that still has open children:\n%s", got)
	}
}

func TestPlanDocsNothingInProgress(t *testing.T) {
	t.Parallel()
	got := printedPlanDocs(planDocsSnapshot{checkout: true, docs: []planDocStatus{
		{path: "docs/designs/done/a.md", state: planDone},
	}})
	if want := "\ndesign docs\n  (1 done, in docs/designs/done/)\n"; got != want {
		t.Errorf("got:\n%q\nwant:\n%q", got, want)
	}
}

// -json still carries every doc, done ones included.
func TestPlanDocsJSONKeepsDoneDocs(t *testing.T) {
	t.Parallel()
	snap := statusSnapshot{plans: planDocsSnapshot{checkout: true, docs: []planDocStatus{
		{path: "docs/designs/a.md", state: planDraft},
		{path: "docs/designs/done/b.md", state: planDone},
	}}}
	var out strings.Builder
	if err := renderStatusJSON(&out, config{}, snap); err != nil {
		t.Fatalf("renderStatusJSON: %v", err)
	}
	var doc statusDoc
	if err := json.Unmarshal([]byte(out.String()), &doc); err != nil {
		t.Fatalf("bad JSON: %v\n%s", err, out.String())
	}
	if len(doc.Plans.Docs) != 2 || doc.Plans.Docs[1].Path != "docs/designs/done/b.md" {
		t.Errorf("Plans.Docs = %+v, want both docs", doc.Plans.Docs)
	}
}
