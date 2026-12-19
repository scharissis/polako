package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Issue #736: an empty backlog names the commands that fill it, in work's
// last line and status's next row — a plan run when the checkout has a doc,
// design or health when it has none.

const noDocHint = "fill it with `polako design -brief \"<idea>\"` or `polako health`"

func TestDrainOnAnEmptyBacklogSaysHowToFillIt(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		files []string
		want  string
	}{
		{"no doc", nil, noDocHint},
		{"designs README alone", []string{designsReadmePath}, noDocHint},
		{"vision", []string{visionMdPath}, "fill it with `polako plan -design docs/VISION.md`"},
		{"draft design", []string{"docs/designs/widgets.md"}, "fill it with `polako plan -design docs/designs/widgets.md`"},
		{"draft beats vision", []string{visionMdPath, "docs/designs/widgets.md"}, "fill it with `polako plan -design docs/designs/widgets.md`"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			buf := captureLog(t)
			cfg, _ := drainConfig(t, "stream", &ghState{
				Issues: map[string]*fakeIssue{"1": {Open: false}},
			})
			for _, f := range c.files {
				writeTestFile(t, cfg.dir, f)
			}
			told := notifyLog(t, &cfg)
			if err := drain(context.Background(), cfg); err != nil {
				t.Fatalf("drain: %v", err)
			}
			out := buf.String()
			if want := "no open issues — backlog cleared; " + c.want; !strings.Contains(out, want) {
				t.Errorf("log is missing %q\ngot:\n%s", want, out)
			}
			// The notification's reason stays what it was.
			if got := strings.Join(told(), "\n"); !strings.Contains(got, "no open issues left to work") ||
				strings.Contains(got, "fill it") {
				t.Errorf("notifications = %q, want the cleared reason unchanged", got)
			}
		})
	}
}

// A design whose tickets all closed is done, not a draft, even before it
// moves to done/: planning it again would file them twice.
func TestDrainFillHintSkipsADoneDesign(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"1": {Open: false, Body: planFooterFor("docs/designs/widgets.md", "abc1234")},
			// Closed unmerged, so the shift files no new one and the queue
			// stays empty.
			"2": {Open: false, Body: retireIssueBody("docs/designs/widgets.md", 0)},
		},
	})
	writeTestFile(t, cfg.dir, "docs/designs/widgets.md")
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if out := buf.String(); !strings.Contains(out, "backlog cleared; "+noDocHint) {
		t.Errorf("widgets.md is done, so the hint names design and health\ngot:\n%s", out)
	}
}

// A truncated plans search can't tell a draft from a doc whose issues it
// missed, so it names none.
func TestDraftDocsTrustsNoTruncatedSearch(t *testing.T) {
	t.Parallel()
	plans := planDocsSnapshot{docs: []planDocStatus{{path: "docs/designs/widgets.md", state: planDraft}}}
	if got := draftDocs(plans); len(got) != 1 {
		t.Errorf("draftDocs = %v, want widgets.md", got)
	}
	plans.truncated = true
	if got := draftDocs(plans); len(got) != 0 {
		t.Errorf("draftDocs on a truncated search = %v, want none", got)
	}
}

// Every open issue held is not an empty backlog: no fill hint.
func TestDrainWithOnlyHeldIssuesGivesNoFillHint(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true, Labels: []string{proposedLabel}}},
	})
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if out := buf.String(); strings.Contains(out, "fill it") {
		t.Errorf("a proposed issue is still open, so no fill hint\ngot:\n%s", out)
	}
}

func TestStatusOnAnEmptyBacklogSaysHowToFillIt(t *testing.T) {
	t.Parallel()
	t.Run("no doc", func(t *testing.T) {
		t.Parallel()
		cfg, _ := statusConfigFor(t, &ghState{Issues: map[string]*fakeIssue{"1": {Open: false}}})
		out := renderedStatus(t, cfg)
		if want := "next   nothing — no open issue at all; " + noDocHint; !strings.Contains(out, want) {
			t.Errorf("report is missing %q\ngot:\n%s", want, out)
		}
		if strings.Contains(out, "needs you") {
			t.Errorf("no draft doc, so nothing needs you:\n%s", out)
		}
	})
	t.Run("draft design", func(t *testing.T) {
		t.Parallel()
		cfg, _ := statusConfigFor(t, &ghState{Issues: map[string]*fakeIssue{"1": {Open: false}}})
		writeTestFile(t, cfg.dir, designsReadmePath)
		writeTestFile(t, cfg.dir, "docs/designs/widgets.md")
		out := renderedStatus(t, cfg)
		for _, want := range []string{
			"next   nothing — no open issue at all; fill it with `polako plan -design docs/designs/widgets.md`",
			"propose tickets from this draft:\n      polako plan -design docs/designs/widgets.md",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("report is missing %q\ngot:\n%s", want, out)
			}
		}
		if strings.Contains(out, "plan -design "+designsReadmePath) {
			t.Errorf("the designs README is not a plan:\n%s", out)
		}
	})
}

// A held backlog keeps naming its hold, with no fill hint.
func TestStatusWithOnlyHeldIssuesGivesNoFillHint(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true, Labels: []string{proposedLabel}}},
	})
	if out := renderedStatus(t, cfg); strings.Contains(out, "fill it") {
		t.Errorf("a proposed issue is still open, so no fill hint\ngot:\n%s", out)
	}
}

func renderedStatus(t *testing.T, cfg config) string {
	t.Helper()
	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	var out strings.Builder
	renderStatus(&out, report{}, cfg, snap)
	return out.String()
}

// The draft a person means is the one they just merged: newest first, with
// an unknown time keeping folder order at the back.
func TestDraftDocsNewestFirst(t *testing.T) {
	t.Parallel()
	plans := planDocsSnapshot{docs: []planDocStatus{
		{path: "docs/designs/reconcile.md", state: planDraft, committed: 100},
		{path: "docs/designs/unknown.md", state: planDraft},
		{path: "docs/designs/dependabot.md", state: planDraft, committed: 300},
		{path: "docs/designs/shipped.md", state: planDone, committed: 400},
	}}
	got := draftDocs(plans)
	want := []string{"docs/designs/dependabot.md", "docs/designs/reconcile.md", "docs/designs/unknown.md"}
	if !slices.Equal(got, want) {
		t.Errorf("draftDocs = %v, want %v", got, want)
	}
}

// docCommitTimes reads each doc's latest change off one git log.
func TestDocCommitTimesReadsTheLog(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	gitAt := func(date string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date,
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	gitAt("", "init", "-q")
	writeTestFile(t, dir, "docs/designs/old.md")
	writeTestFile(t, dir, "docs/designs/new.md")
	gitAt("2026-01-01T00:00:00Z", "add", ".")
	gitAt("2026-01-01T00:00:00Z", "commit", "-q", "-m", "both")
	if err := os.WriteFile(filepath.Join(dir, "docs", "designs", "new.md"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitAt("2026-02-01T00:00:00Z", "commit", "-q", "-am", "new changes")

	times := docCommitTimes(context.Background(), config{dir: dir})
	if times["docs/designs/new.md"] <= times["docs/designs/old.md"] || times["docs/designs/old.md"] == 0 {
		t.Errorf("times = %v, want new.md later than a non-zero old.md", times)
	}

	// A doc written on a branch in March and merged in June is dated June:
	// that's when it reached the default branch.
	gitAt("", "checkout", "-q", "-b", "design")
	writeTestFile(t, dir, "docs/designs/merged.md")
	gitAt("2026-03-01T00:00:00Z", "add", ".")
	gitAt("2026-03-01T00:00:00Z", "commit", "-q", "-m", "design")
	gitAt("", "checkout", "-q", "-")
	gitAt("2026-06-01T00:00:00Z", "merge", "-q", "--no-ff", "-m", "merge design", "design")
	times = docCommitTimes(context.Background(), config{dir: dir})
	if want := int64(1780272000); times["docs/designs/merged.md"] != want {
		t.Errorf("merged.md = %d, want the merge's time %d", times["docs/designs/merged.md"], want)
	}
}
