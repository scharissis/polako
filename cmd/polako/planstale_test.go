package main

import (
	"context"
	"io"
	"strings"
	"testing"
)

const staleLine = "plan: docs/designs/stale.md is stale: 1 file it proposes exists now (cmd/built.go). " +
	"The run reads the code fresh, but the design's decisions don't. " +
	"To refresh it first: polako design -refresh docs/designs/stale.md"

// commitDrafts adds two drafts measured at checkout's HEAD in one commit:
// stale.md proposes a file that commit also builds, fresh.md one nobody has.
func commitDrafts(t *testing.T, checkout string) {
	t.Helper()
	base := gitAt(t, checkout, "rev-parse", "HEAD")
	measured := "# Draft\n\nMeasured on this worktree at `" + base[:7] + "`, 2026-12-19.\n\n"
	writeDriftFile(t, checkout, "cmd/built.go", "package cmd\n\nfunc built() {}\n")
	writeDriftFile(t, checkout, "docs/designs/stale.md", measured+"- add `cmd/built.go`\n")
	writeDriftFile(t, checkout, "docs/designs/fresh.md", measured+"- add `cmd/notyet.go`\n")
	gitAt(t, checkout, "add", ".")
	gitAt(t, checkout, "commit", "-q", "-m", "drafts")
}

// A stale draft gets one warning line and the run still goes: it files the
// fake skill's three issues.
func TestPlanWarnsOnAStaleDraftAndStillRuns(t *testing.T) {
	t.Parallel()
	cfg, statePath := planRunConfig(t, &ghState{Labels: []string{proposedLabel}}, "plan")
	commitDrafts(t, cfg.dir)
	buf := captureLog(t)

	opt := planOptions{intakeOptions: intakeOptions{maxIssues: 10}, design: "docs/designs/stale.md"}
	cfg.maxIssues = opt.maxIssues
	milestone, _, err := planPreflight(context.Background(), &cfg, &opt, false)
	if err != nil {
		t.Fatalf("planPreflight refused a stale draft: %v", err)
	}
	if got := strings.Count(buf.String(), staleLine); got != 1 {
		t.Fatalf("want the stale line once, got %d:\n%s", got, buf.String())
	}
	if err := planRun(context.Background(), cfg, opt, milestone, io.Discard); err != nil {
		t.Fatalf("planRun: %v", err)
	}
	st, err := readGhState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	mine := 0
	for _, is := range st.Issues {
		if is.Mine {
			mine++
		}
	}
	if mine != 3 {
		t.Errorf("the run after the warning created %d issues, want 3", mine)
	}
}

// -dry-run warns too; a fresh draft, VISION.md, a doc outside docs/designs/
// and a design with tickets already filed say nothing — those tickets built
// the files it proposes.
func TestPlanStaleWarningOnlyForADriftedDraft(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, doc   string
		filed, warn bool
	}{
		{"stale", "docs/designs/stale.md", false, true},
		{"dot-slash", "./docs/designs/stale.md", false, true},
		{"filed", "docs/designs/stale.md", true, false},
		{"fresh", "docs/designs/fresh.md", false, false},
		{"vision", "docs/VISION.md", false, false},
		{"outside", "notes/stale.md", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			st := &ghState{}
			if tc.filed {
				st.Issues = map[string]*fakeIssue{"5": {Open: true, Body: "Proposed by polako plan from " +
					"docs/designs/stale.md @ abc1234 — edit freely; remove the `proposed` label to queue it.\n"}}
			}
			cfg, _, checkout := planTestConfig(t, st)
			commitDrafts(t, checkout)
			writeDesignFile(t, checkout, "docs/VISION.md")
			// The same stale text outside docs/designs/ is never judged.
			writeDriftFile(t, checkout, "notes/stale.md", "Measured at `0000000`.\n\n- `cmd/built.go`\n")
			buf := captureLog(t)

			opt := planOptions{intakeOptions: intakeOptions{maxIssues: 10, dryRun: true}, design: tc.doc}
			if _, _, err := planPreflight(context.Background(), &cfg, &opt, false); err != nil {
				t.Fatalf("planPreflight: %v", err)
			}
			if got := strings.Contains(buf.String(), "is stale"); got != tc.warn {
				t.Errorf("warned = %v, want %v:\n%s", got, tc.warn, buf.String())
			}
			if tc.warn && !strings.Contains(buf.String(), staleLine) {
				t.Errorf("want %q in:\n%s", staleLine, buf.String())
			}
		})
	}
}
