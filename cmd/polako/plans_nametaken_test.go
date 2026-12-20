package main

import (
	"context"
	"strings"
	"testing"
)

// issue #869: a new docs/designs/<x>.md whose name done/ already has
// inherits every old footer, since both are docs/designs/<x>.md to a footer.
// It reads `name taken`, gets a rename ask, is never a draft and never fills
// the backlog hint. The done twin is unaffected.
func TestPlanDocsFlagsADesignReusingADoneName(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{
			"1": {Open: false, Body: planFooterFor("docs/plans/status.md", "1a2b3c4")},
			// A deleted status-3.md's footer: that name isn't free either.
			"2": {Open: false, Body: planFooterFor("docs/designs/status-3.md", "2b3c4d5")},
		},
	})
	writeDesign(t, cfg.dir, "status.md")
	writeDesign(t, cfg.dir, "done/status.md")
	// status-2.md is taken in done/ and status-3.md by a footer, so the
	// rename goes to status-4.md.
	writeDesign(t, cfg.dir, "done/status-2.md")
	writeDesign(t, cfg.dir, "fresh.md")
	writeDesign(t, cfg.dir, "done/fresh.md")

	snap, err := readPlanDocs(context.Background(), cfg)
	if err != nil {
		t.Fatalf("readPlanDocs: %v", err)
	}
	got := map[string]planDocStatus{}
	for _, d := range snap.docs {
		got[d.path] = d
	}
	clash := got["docs/designs/status.md"]
	if !clash.nameTaken || clash.state != planDone {
		t.Errorf("status.md = %+v, want nameTaken and its derived state, done", clash)
	}
	if twin := got["docs/designs/done/status.md"]; twin.nameTaken || twin.state != planDone || len(twin.closed) != 1 {
		t.Errorf("done/status.md = %+v, want plain done with #1, unaffected", twin)
	}
	// fresh.md has no footers at all: it would be a draft without the clash.
	if d := got["docs/designs/fresh.md"]; !d.nameTaken || d.state != planDraft {
		t.Errorf("fresh.md = %+v, want nameTaken over a draft state", d)
	}
	if drafts := draftDocs(snap); len(drafts) != 0 {
		t.Errorf("drafts = %v, want none: a clash is never a draft", drafts)
	}
	if hint := fillBacklogHint(cfg.dir, snap); strings.Contains(hint, "docs/designs/") {
		t.Errorf("fill hint = %q, want no design doc named", hint)
	}

	var out strings.Builder
	printPlanDocs(&out, report{}, snap)
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.Contains(line, "docs/designs/status.md") && !strings.Contains(line, "name taken") {
			t.Errorf("row = %q, want `name taken` for its state", line)
		}
	}

	n := needsYou(statusSnapshot{plans: snap})
	for _, want := range []string{
		"Rename this design: done/ already has its name, so their issues can't be told apart",
		"git mv docs/designs/status.md docs/designs/status-4.md",
		"git mv docs/designs/fresh.md docs/designs/fresh-2.md",
	} {
		if !strings.Contains(n, want) {
			t.Errorf("needsYou missing %q\ngot:\n%s", want, n)
		}
	}
	if strings.Contains(n, "Move docs/designs/status.md") || strings.Contains(n, "polako plan -design") {
		t.Errorf("needsYou = %q, want no move or plan ask for a clash", n)
	}

	doc := statusDocFrom(cfg, statusSnapshot{plans: snap})
	for _, d := range doc.Plans.Docs {
		switch d.Path {
		case "docs/designs/status.md":
			if !d.NameTaken || d.State != "done" {
				t.Errorf("json status.md = %+v, want name_taken and state done", d)
			}
		case "docs/designs/done/status.md":
			if d.NameTaken {
				t.Errorf("json done/status.md = %+v, want no name_taken", d)
			}
		}
	}
}

// A work shift never files a retire issue for a clash: its git mv would fail,
// or with -f overwrite the finished doc.
func TestRetireSkipsADesignReusingADoneName(t *testing.T) {
	t.Parallel()
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"10": {Body: planFooterLine("docs/designs/status.md")},
		},
	})
	writeDesign(t, cfg.dir, "status.md")
	writeDesign(t, cfg.dir, "done/status.md")

	got, err := retireFinishedDocs(context.Background(), cfg, nil, nil, map[string]bool{})
	if err != nil {
		t.Fatalf("retireFinishedDocs: %v", err)
	}
	if len(got) != 0 || len(finalGhState(t, path).Issues) != 1 {
		t.Errorf("filed %v, want nothing for a doc whose name done/ has", got)
	}
}
