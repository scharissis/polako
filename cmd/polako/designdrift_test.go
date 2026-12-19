package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeDriftFile(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// driftPointers names one pointer per case the classifier has.
const driftPointers = "- `cmd/moved.go` is renamed: moved, not stale.\n" +
	"- `deleted.go` is deleted: gone.\n" +
	"- `old.go:dropped` loses its function: gone. `old.go:keep` and `old.go:(*T).method` keep theirs.\n" +
	"- `old.go:fresh` was never there: proposed, not judged.\n" +
	"- `proposed.go` appears: new.\n" +
	"- `lookalike.go` is deleted and `twin.go` added, alike but no rename: gone and new.\n" +
	"- `skills/new/SKILL.md` appears beside an older SKILL.md: new, not that one.\n" +
	"- `cmd/target.go` is a rename target: not new.\n" +
	"- `neither.go` is nowhere: ignored.\n" +
	"- `gone2.go:42` is a line: not judged, though gone2.go is deleted.\n" +
	"- `https://example.com/x.go`, `-flag.x` and `docs/designs/other.md` aren't pointers.\n"

// lookalikeHead is boilerplate two different files share, enough for git's
// default 50% rename pairing to call one deleted and one added a rename.
const lookalikeHead = "package cmd\n\nimport \"fmt\"\n\nvar _ = fmt.Sprint\n\n"

// driftRepo is a scratch repo: a base commit, then one that renames,
// deletes, edits and adds files under the docs' pointers. nomeasure.md is
// added at the base with no Measured line; measured.md and moveonly.md come
// with the second commit and name the base on theirs.
func driftRepo(t *testing.T) (dir, base string) {
	t.Helper()
	dir = t.TempDir()
	gitAt(t, dir, "init", "-q")
	writeDriftFile(t, dir, "cmd/moved.go", "package cmd\n\n// moved keeps its whole body across the rename.\nfunc moved() {}\n")
	writeDriftFile(t, dir, "cmd/deleted.go", "package cmd\n\nfunc deleted() {}\n")
	writeDriftFile(t, dir, "cmd/gone2.go", "package cmd\n\nfunc gone2() {}\n")
	writeDriftFile(t, dir, "cmd/old.go", "package cmd\n\ntype T struct{}\n\nfunc (t *T) method() {}\n\nfunc keep() {}\n\nfunc dropped() {}\n")
	writeDriftFile(t, dir, "cmd/src.go", "package cmd\n\n// src becomes target, unchanged.\nfunc src() {}\n")
	writeDriftFile(t, dir, "skills/old/SKILL.md", "# Old skill\n")
	writeDriftFile(t, dir, "cmd/lookalike.go", lookalikeHead+"func lookalike() {}\n")
	writeDriftFile(t, dir, "docs/designs/nomeasure.md", "# No measure\n\n"+driftPointers)
	gitAt(t, dir, "add", ".")
	gitAt(t, dir, "commit", "-q", "-m", "base")
	base = gitAt(t, dir, "rev-parse", "HEAD")

	if err := os.MkdirAll(filepath.Join(dir, "cmd", "elsewhere"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitAt(t, dir, "mv", "cmd/moved.go", "cmd/elsewhere/moved.go")
	gitAt(t, dir, "mv", "cmd/src.go", "cmd/target.go")
	gitAt(t, dir, "rm", "-q", "cmd/deleted.go", "cmd/gone2.go", "cmd/lookalike.go")
	writeDriftFile(t, dir, "cmd/twin.go", lookalikeHead+"func twin() {}\n")
	// dropped's name outlives it in a comment and a call: still gone.
	writeDriftFile(t, dir, "cmd/old.go", "package cmd\n\ntype T struct{}\n\nfunc (t *T) method() {}\n\n"+
		"func keep() {\n\t// dropped used to sit below.\n\tdropped()\n}\n")
	writeDriftFile(t, dir, "cmd/proposed.go", "package cmd\n\nfunc proposed() {}\n")
	writeDriftFile(t, dir, "skills/new/SKILL.md", "# New skill, nothing like the old one\n")
	measured := "Measured on this worktree at `" + base[:7] + "`, 2026-12-19.\n\n"
	writeDriftFile(t, dir, "docs/designs/measured.md", "# Measured\n\n"+measured+driftPointers)
	writeDriftFile(t, dir, "docs/designs/moveonly.md", "# Move only\n\n"+measured+"- `cmd/moved.go`\n")
	gitAt(t, dir, "add", ".")
	gitAt(t, dir, "commit", "-q", "-m", "drift")
	return dir, base
}

func TestDesignDriftClassifiesPointers(t *testing.T) {
	t.Parallel()
	dir, base := driftRepo(t)
	cfg := config{dir: dir}
	head, err := readGitTree(context.Background(), cfg, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	// A doc with no Measured line falls back to the commit that added it,
	// which here is the same base.
	for _, doc := range []string{"docs/designs/measured.md", "docs/designs/nomeasure.md"} {
		t.Run(doc, func(t *testing.T) {
			text, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(doc)))
			if err != nil {
				t.Fatal(err)
			}
			d, ok := readDesignDrift(context.Background(), cfg, doc, string(text), head)
			if !ok {
				t.Fatal("readDesignDrift: not ok")
			}
			if d.baseline != base {
				t.Errorf("baseline = %s, want %s", d.baseline, base)
			}
			if want := []string{"cmd/moved.go"}; !slices.Equal(d.moved, want) {
				t.Errorf("moved = %q, want %q", d.moved, want)
			}
			if want := []string{"deleted.go", "old.go:dropped", "lookalike.go"}; !slices.Equal(d.gone, want) {
				t.Errorf("gone = %q, want %q", d.gone, want)
			}
			if want := []string{"proposed.go", "twin.go", "skills/new/SKILL.md"}; !slices.Equal(d.new, want) {
				t.Errorf("new = %q, want %q", d.new, want)
			}
		})
	}
}

// Through status: the drifted draft is stale with both reasons after
// #871's, the moved-only one isn't, and -json carries drift on both.
func TestDriftedDraftIsStale(t *testing.T) {
	t.Parallel()
	dir, base := driftRepo(t)
	plans := planDocsSnapshot{checkout: true, docs: []planDocStatus{
		{path: "docs/designs/measured.md", state: planDraft, staleReasons: []string{"untouched for 26d"}},
		{path: "docs/designs/moveonly.md", state: planDraft},
	}}
	markDriftedDrafts(context.Background(), config{dir: dir}, &plans)

	want := []string{"untouched for 26d", "3 things it points at are gone (deleted.go, old.go:dropped and 1 more)",
		"3 files it proposes exist now (proposed.go, twin.go and 1 more)"}
	if got := plans.docs[0].staleReasons; !slices.Equal(got, want) {
		t.Errorf("measured.md staleReasons = %q, want %q", got, want)
	}
	if got := plans.docs[1].staleReasons; got != nil {
		t.Errorf("moveonly.md staleReasons = %q, want none: a move alone isn't stale", got)
	}
	asks := planDocClauses(plans)
	if len(asks) != 2 || !strings.HasPrefix(asks[0].say, "docs/designs/measured.md is stale: untouched for 26d; 3 things") {
		t.Errorf("asks = %+v, want measured.md's stale ask then the grouped one", asks)
	}

	var out strings.Builder
	printPlanDocs(&out, report{}, plans)
	if !strings.Contains(out.String(), "draft, stale") {
		t.Errorf("table lacks \"draft, stale\":\n%s", out.String())
	}

	docs := statusDocFrom(config{}, statusSnapshot{plans: plans}).Plans.Docs
	if d := docs[1].Drift; d == nil || d.Baseline != base || !slices.Equal(d.Moved, []string{"cmd/moved.go"}) || len(d.Gone)+len(d.New) != 0 {
		t.Errorf("moveonly.md drift = %+v, want moved only, from %s", d, base)
	}
	if d := docs[0].Drift; d == nil || len(d.Gone) != 3 || len(d.New) != 3 {
		t.Errorf("measured.md drift = %+v, want 3 gone and 3 new", d)
	}
}

// The table says stale only where needs you asks about it: not the designs
// README, and not while a truncated search names no draft at all.
func TestStaleLabelOnlyWithAnAsk(t *testing.T) {
	t.Parallel()
	reasons := []string{"untouched for 30d"}
	for _, tc := range []struct {
		name      string
		truncated bool
		want      []string
	}{
		{"complete", false, []string{"docs/designs/x.md       draft, stale\n", "docs/designs/README.md  draft\n"}},
		{"truncated", true, []string{"docs/designs/x.md       draft\n", "docs/designs/README.md  draft\n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			plans := planDocsSnapshot{checkout: true, truncated: tc.truncated, docs: []planDocStatus{
				{path: designsReadmePath, state: planDraft, staleReasons: reasons},
				{path: "docs/designs/x.md", state: planDraft, staleReasons: reasons},
			}}
			var out strings.Builder
			printPlanDocs(&out, report{}, plans)
			for _, w := range tc.want {
				if !strings.Contains(out.String(), w) {
					t.Errorf("table lacks %q:\n%s", w, out.String())
				}
			}
		})
	}
}

func TestSomeNames(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]string{
		1: "a",
		2: "a and b",
		5: "a, b and 3 more",
	} {
		if got := someNames([]string{"a", "b", "c", "d", "e"}[:n]); got != want {
			t.Errorf("someNames(%d) = %q, want %q", n, got, want)
		}
	}
}

// design-plan writes the Measured line measuredBaseline reads back: the
// template's placeholder, filled in, parses to the sha.
func TestDesignSkillMeasuredLineParses(t *testing.T) {
	t.Parallel()
	const template = "Measured on this worktree at `<sha7>`, <date>."
	if !strings.Contains(designSkill(t), template) {
		t.Fatalf("skills/design-plan/SKILL.md no longer writes %q; update measuredBaseline (designdrift.go) with it", template)
	}
	line := strings.ReplaceAll(template, "<sha7>", "abc1234")
	// Prose wrapping onto a line starting "Measured" isn't the line.
	if got := measuredBaseline("# Doc\n\nRuns were\nMeasured against last week.\n\n" + line + "\n"); got != "abc1234" {
		t.Errorf("measuredBaseline = %q, want abc1234", got)
	}
}
