package main

import (
	"bytes"
	"context"
	"io"
	"slices"
	"strings"
	"testing"
)

// retireTestConfig is a plan config on a checkout holding docs/designs/foo.md.
func retireTestConfig(t *testing.T, st *ghState) (config, string) {
	t.Helper()
	cfg, path, checkout := planTestConfig(t, st)
	writeDesign(t, checkout, "foo.md")
	return cfg, path
}

// gated is a repo whose marked gate label is ready.
func gated(st *ghState) *ghState {
	st.Labels = append(st.Labels, "ready")
	st.LabelDescriptions = map[string]string{"ready": gateLabelDescription}
	return st
}

// -retire files the sweep's body, labelled with the marked gate label and
// nothing else, and says the next shift moves it. A second call refuses.
func TestPlanRetireFilesWithTheGateLabel(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, path := retireTestConfig(t, gated(&ghState{Issues: map[string]*fakeIssue{
		"10": {StateReason: "NOT_PLANNED", Body: planFooterLine("docs/designs/foo.md")},
	}}))

	var out bytes.Buffer
	if err := planRetire(context.Background(), cfg, "docs/designs/foo.md", &out); err != nil {
		t.Fatalf("planRetire: %v", err)
	}
	is := finalGhState(t, path).Issues["11"]
	if is == nil {
		t.Fatalf("no issue filed\n%s", out.String())
	}
	if !slices.Equal(is.Labels, []string{"ready"}) {
		t.Errorf("labels = %v, want exactly [ready] — never proposed", is.Labels)
	}
	if is.Title != retireIssueTitle("docs/designs/foo.md") {
		t.Errorf("title = %q", is.Title)
	}
	for _, want := range []string{
		"`git mv docs/designs/foo.md docs/designs/done/foo.md`",
		retireMarker,
		planFooterPrefix + "docs/designs/foo.md — filed by polako plan;",
	} {
		if !strings.Contains(is.Body, want) {
			t.Errorf("body is missing %q:\n%s", want, is.Body)
		}
	}
	if !isRetireIssue(is.Body) {
		t.Error("the sweep wouldn't know this body as a retire issue")
	}
	if !strings.Contains(out.String(), "/issues/11\n") || !strings.HasSuffix(out.String(), "the next polako work shift moves it\n") {
		t.Errorf("output:\n%s", out.String())
	}

	err := planRetire(context.Background(), cfg, "docs/designs/foo.md", io.Discard)
	if err == nil || !strings.Contains(err.Error(), "#11 already asks to retire docs/designs/foo.md") {
		t.Errorf("second planRetire = %v, want a refusal naming #11", err)
	}
	if n := len(finalGhState(t, path).Issues); n != 2 {
		t.Errorf("issues = %d, want the second call to file nothing", n)
	}
}

// No marked gate label files it unlabelled and says to add one; two refuse,
// naming both.
func TestPlanRetireGateLabel(t *testing.T) {
	t.Parallel()
	t.Run("none", func(t *testing.T) {
		t.Parallel()
		captureLog(t)
		cfg, path := retireTestConfig(t, &ghState{})
		var out bytes.Buffer
		if err := planRetire(context.Background(), cfg, "docs/designs/foo.md", &out); err != nil {
			t.Fatalf("planRetire: %v", err)
		}
		if is := finalGhState(t, path).Issues["1"]; is == nil || len(is.Labels) != 0 {
			t.Errorf("issue = %+v, want #1 with no labels", is)
		}
		if !strings.Contains(out.String(), "add your gate label to queue it") {
			t.Errorf("output is missing the add-a-label line:\n%s", out.String())
		}
	})
	t.Run("two", func(t *testing.T) {
		t.Parallel()
		captureLog(t)
		cfg, path := retireTestConfig(t, &ghState{
			Labels:            []string{"ready", "go"},
			LabelDescriptions: map[string]string{"ready": gateLabelDescription, "go": gateLabelDescription},
		})
		err := planRetire(context.Background(), cfg, "docs/designs/foo.md", io.Discard)
		if err == nil || !strings.Contains(err.Error(), "(go, ready)") {
			t.Errorf("planRetire = %v, want a refusal naming go and ready", err)
		}
		if n := len(finalGhState(t, path).Issues); n != 0 {
			t.Errorf("issues = %d, want none", n)
		}
	})
}

// -dry-run prints the title, the label and the body, and files nothing.
func TestPlanRetireDryRun(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, path := retireTestConfig(t, gated(&ghState{}))
	cfg.dryRun = true
	var out bytes.Buffer
	if err := planRetire(context.Background(), cfg, "docs/designs/foo.md", &out); err != nil {
		t.Fatalf("planRetire: %v", err)
	}
	if n := len(finalGhState(t, path).Issues); n != 0 {
		t.Errorf("issues = %d, want nothing filed on a dry run", n)
	}
	for _, want := range []string{
		"nothing filed on a dry run",
		retireIssueTitle("docs/designs/foo.md"),
		"labelled ready",
		retireIssueBodyBy("docs/designs/foo.md", 0, "plan"),
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("dry run output is missing %q:\n%s", want, out.String())
		}
	}
}

// Each refusal on GitHub's or the checkout's side says why, and files nothing.
// A stranger's retire issue doesn't block; a trusted closed one does.
func TestPlanRetireRefusals(t *testing.T) {
	t.Parallel()
	footer := planFooterLine("docs/designs/foo.md")
	for _, tc := range []struct {
		name   string
		doc    string
		issues map[string]*fakeIssue
		done   bool
		want   string
	}{
		{name: "not in the checkout", doc: "docs/designs/gone.md",
			want: "docs/designs/gone.md isn't in the checkout"},
		{name: "done twin", doc: "docs/designs/foo.md", done: true,
			want: "docs/designs/done/ already has foo.md"},
		{name: "open retire issue", doc: "docs/designs/foo.md",
			issues: map[string]*fakeIssue{"4": {Open: true, Body: retireIssueBody("docs/designs/foo.md", 0)}},
			want:   "#4 already asks to retire"},
		{name: "closed retire issue", doc: "docs/designs/foo.md",
			issues: map[string]*fakeIssue{"4": {Body: retireIssueBody("docs/designs/foo.md", 0)}},
			want:   "#4 already asks to retire"},
		{name: "open footer issue", doc: "docs/designs/foo.md",
			issues: map[string]*fakeIssue{"4": {Body: footer}, "5": {Open: true, Body: footer}},
			want:   "still has open issues naming it (#5)"},
		{name: "stranger's retire issue", doc: "docs/designs/foo.md",
			issues: map[string]*fakeIssue{"4": {Association: "NONE", Body: retireIssueBody("docs/designs/foo.md", 0)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			captureLog(t)
			cfg, path := retireTestConfig(t, &ghState{Issues: tc.issues})
			if tc.done {
				writeDesign(t, cfg.dir, "done/foo.md")
			}
			err := planRetire(context.Background(), cfg, tc.doc, io.Discard)
			filed := len(finalGhState(t, path).Issues) - len(tc.issues)
			if tc.want == "" {
				if err != nil || filed != 1 {
					t.Errorf("planRetire = %v, filed %d — want one filed", err, filed)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("planRetire = %v, want %q", err, tc.want)
			}
			if filed != 0 {
				t.Errorf("filed %d, want nothing", filed)
			}
		})
	}
}

// The path's shape is checked in planConfig, before anything runs, and
// -retire goes alone.
func TestPlanConfigRetire(t *testing.T) {
	t.Parallel()
	sane := intakeOptions{maxIssues: 10}
	for p, want := range map[string]string{
		"docs/designs/done/old.md": "is already in docs/designs/done/",
		"docs/designs/README.md":   "is the designs index",
		"docs/other/x.md":          "directly under docs/designs/",
		"docs/designs/a b.md":      "directly under docs/designs/",
		"docs/designs/x.txt":       "directly under docs/designs/",
	} {
		if _, err := planConfig(&planOptions{intakeOptions: sane, retire: p}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("-retire %q = %v, want %q", p, err, want)
		}
	}
	opt := planOptions{intakeOptions: sane, retire: "./docs/designs/x.md"}
	if _, err := planConfig(&opt); err != nil || opt.retire != "docs/designs/x.md" {
		t.Errorf("-retire ./docs/designs/x.md: err %v, retire %q", err, opt.retire)
	}
	for _, o := range []planOptions{
		{intakeOptions: sane, retire: "docs/designs/x.md", design: "docs/designs/x.md"},
		{intakeOptions: sane, retire: "docs/designs/x.md", brief: "an idea"},
	} {
		if _, err := planConfig(&o); err == nil || !strings.Contains(err.Error(), "pass it alone") {
			t.Errorf("planConfig(%+v) = %v, want -retire refused beside another source", o, err)
		}
	}
	if !envExempt["retire"] {
		t.Error("POLAKO_RETIRE would file a retire issue on every plan run — -retire must be in envExempt")
	}
}
