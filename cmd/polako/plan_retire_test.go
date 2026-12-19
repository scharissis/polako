package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// retireTestConfig is a plan config whose origin has docs/designs/foo.md and
// whose mirror doesn't yet: planRetire's own sync has to bring it in. work is
// the clone that pushes to origin.
func retireTestConfig(t *testing.T, st *ghState) (cfg config, statePath, work string) {
	t.Helper()
	cfg, statePath, checkout := planTestConfig(t, st)
	work = filepath.Join(filepath.Dir(checkout), "work") // upstream's layout
	pushDesign(t, work, "foo.md")
	return cfg, statePath, work
}

// pushDesign commits docs/designs/<name> in work and pushes it to origin.
func pushDesign(t *testing.T, work, name string) {
	t.Helper()
	gitAt(t, work, "pull", "-q", "--ff-only")
	writeDesign(t, work, name)
	gitAt(t, work, "add", ".")
	gitAt(t, work, "commit", "-q", "-m", "design "+name)
	gitAt(t, work, "push", "-q", "origin", "main")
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
	cfg, path, _ := retireTestConfig(t, gated(&ghState{Issues: map[string]*fakeIssue{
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
		cfg, path, _ := retireTestConfig(t, &ghState{})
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
		cfg, path, _ := retireTestConfig(t, &ghState{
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
	cfg, path, _ := retireTestConfig(t, gated(&ghState{}))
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

// Each refusal on GitHub's or origin's side says why, and files nothing. A
// stranger's retire issue doesn't block; a trusted closed one does.
func TestPlanRetireRefusals(t *testing.T) {
	t.Parallel()
	footer := planFooterLine("docs/designs/foo.md")
	for _, tc := range []struct {
		name   string
		doc    string
		issues map[string]*fakeIssue
		done   bool // origin also has done/foo.md
		local  bool // -dir has the doc, origin doesn't
		want   string
	}{
		{name: "not on origin", doc: "docs/designs/gone.md",
			want: "docs/designs/gone.md isn't on origin/main"},
		{name: "only in -dir", doc: "docs/designs/local.md", local: true,
			want: "docs/designs/local.md isn't on origin/main"},
		{name: "done twin", doc: "docs/designs/foo.md", done: true,
			want: "docs/designs/done/ already has foo.md"},
		{name: "open link issue", doc: "docs/designs/foo.md",
			issues: map[string]*fakeIssue{"6": {Open: true, Body: "Build what docs/designs/foo.md says."}},
			want:   "still has open issues naming it (#6)"},
		{name: "open refresh request", doc: "docs/designs/foo.md",
			issues: map[string]*fakeIssue{"7": {Open: true, Labels: []string{designLabel}, Body: refreshMarker("docs/designs/foo.md")}},
			want:   "#7 asks to refresh docs/designs/foo.md"},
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
			cfg, path, work := retireTestConfig(t, &ghState{Issues: tc.issues})
			if tc.done {
				pushDesign(t, work, "done/foo.md")
			}
			if tc.local {
				writeDesign(t, cfg.dir, "local.md")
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

// A rerun seconds after a create can't trust search to show it yet, so the
// newest issues are read plainly too: no --search on that call, and it finds
// the doc's retire issue and nothing else.
func TestRecentRetireIssuesReadsWithoutSearch(t *testing.T) {
	t.Parallel()
	cfg, _, _ := planTestConfig(t, &ghState{Issues: map[string]*fakeIssue{
		"3": {Open: true, Body: retireIssueBodyBy("docs/designs/foo.md", 0, "plan")},
		"4": {Open: true, Body: retireIssueBody("docs/designs/bar.md", 0)},
		"5": {Open: true, Body: planFooterLine("docs/designs/foo.md")},
	}})
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)
	got, err := recentRetireIssues(context.Background(), cfg, "docs/designs/foo.md")
	if err != nil || !slices.Equal(got, []int{3}) {
		t.Errorf("recentRetireIssues = %v, %v, want [3]", got, err)
	}
	log, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(log), "--search") {
		t.Errorf("gh calls = %q, want no search", log)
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
