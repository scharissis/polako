package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// scratchText copies the files the text ceilings read into a temp dir, so a
// test can cut or grow one and run the real check on it.
func scratchText(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := append([]string{"CLAUDE.md"}, docsPages(t, repoRoot())...)
	for _, file := range append(files, skillFiles(t, repoRoot())...) {
		writeFileAt(t, root, file, readUnder(t, repoRoot(), file))
	}
	return root
}

// resize rewrites file under root to exactly n words.
func resize(t *testing.T, root, file string, n int) {
	t.Helper()
	words := strings.Fields(readUnder(t, root, file))
	for len(words) < n {
		words = append(words, "word")
	}
	writeFileAt(t, root, file, strings.Join(words[:n], " "))
}

func TestWordCeilingsHoldFromBothSides(t *testing.T) {
	t.Parallel()
	docsRest := 0 // every docs page but the one resized
	for _, page := range docsPages(t, repoRoot()) {
		if page != "docs/reference.md" {
			docsRest += len(strings.Fields(readUnder(t, repoRoot(), page)))
		}
	}
	type ceiling struct {
		file, setting string
		budget, rest  int
		check         func(*testing.T, string) []string
	}
	ceilings := []ceiling{
		{"CLAUDE.md", "claudeWordBudget", claudeWordBudget, 0, standingWordProblems},
		{"docs/reference.md", "docsWordBudget", docsWordBudget, docsRest, standingWordProblems},
	}
	for name, budget := range skillWordBudget {
		ceilings = append(ceilings, ceiling{"skills/" + name + "/SKILL.md", `skillWordBudget["` + name + `"]`, budget, 0, skillWordProblems})
	}
	printed := regexp.MustCompile(` to (\d+)`)
	for _, c := range ceilings {
		t.Run(c.file, func(t *testing.T) {
			t.Parallel()
			root := scratchText(t)
			for _, tc := range []struct {
				name  string
				words int
				want  string // empty when it fits
			}{
				{"6% under", c.budget * 94 / 100, "more than 5% under"},
				{"5% under", (c.budget*95 + 99) / 100, ""},
				{"at the ceiling", c.budget, ""},
				{"one word over", c.budget + 1, "over the ceiling"},
			} {
				resize(t, root, c.file, tc.words-c.rest)
				got := strings.Join(c.check(t, root), "\n")
				if tc.want == "" {
					if got != "" {
						t.Errorf("%s: want no problem, got %q", tc.name, got)
					}
					continue
				}
				if !strings.Contains(got, tc.want) || !strings.Contains(got, "set "+c.setting+" in cmd/polako/") {
					t.Errorf("%s: got %q, want %q and the line to change", tc.name, got, tc.want)
					continue
				}
				next, _ := strconv.Atoi(printed.FindStringSubmatch(got)[1])
				if p := wordBudgetProblem(c.file, c.setting, tc.words, next); p != "" {
					t.Errorf("%s: the ceiling the message prints fails its own check: %s", tc.name, p)
				}
			}
		})
	}
}

// Rounding up to the next hundred would give 800 here, which 750 words are
// more than 5% under.
func TestPrintedCeilingPassesItselfAtAnySize(t *testing.T) {
	t.Parallel()
	if got := wordBudgetProblem("spec-check", "x", 750, 800); !strings.HasSuffix(got, "set x to 772.") {
		t.Errorf("750 words of 800: got %q, want it to print 772", got)
	}
	for words := range 2000 {
		if p := wordBudgetProblem("x", "x", words, nextWordBudget(words)); p != "" {
			t.Fatal(p)
		}
	}
}

// A rename leaves the old entry behind, and the message has to say to move it:
// splitting a page's old sentences isn't the fix.
func TestRenamedFileSaysToRenameItsEntry(t *testing.T) {
	t.Parallel()
	root := scratchText(t)
	for from, to := range map[string]string{"docs/parks.md": "docs/parking.md", "skills/spec-check": "skills/ask-check"} {
		if err := os.Rename(filepath.Join(root, filepath.FromSlash(from)), filepath.Join(root, filepath.FromSlash(to))); err != nil {
			t.Fatal(err)
		}
	}
	sentences := strings.Join(longSentenceProblems(t, root), "\n")
	words := strings.Join(skillWordProblems(t, root), "\n")
	for _, tc := range []struct{ got, want string }{
		{sentences, `prose_test.go lists "docs/parks.md", which isn't there any more. If the file was renamed, rename the entry.`},
		{sentences, `prose_test.go lists "skills/spec-check/SKILL.md"`},
		{words, `skillbudget_test.go lists "spec-check", which has no skills/spec-check/SKILL.md. If the skill was renamed, rename the entry.`},
	} {
		if !strings.Contains(tc.got, tc.want) {
			t.Errorf("got %q, want it to say %q", tc.got, tc.want)
		}
	}
}

func TestOneMoreLongSentenceFails(t *testing.T) {
	t.Parallel()
	long := "\n\n" + strings.Repeat("word ", 36) + "end.\n"
	files := append([]string{"CLAUDE.md"}, skillFiles(t, repoRoot())...)
	files = append(files, "docs/reference.md", "docs/brand-new.md")
	for _, file := range files {
		t.Run(file, func(t *testing.T) {
			t.Parallel()
			root := scratchText(t)
			if got := longSentenceProblems(t, root); len(got) != 0 {
				t.Fatalf("an untouched copy already fails: %q", got)
			}
			before, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			writeFileAt(t, root, file, string(before)+long)
			got := longSentenceProblems(t, root)
			want := `set longSentenceBudget["` + file + `"] in cmd/polako/prose_test.go to ` + strconv.Itoa(longSentenceBudget[file]+1)
			if len(got) != 1 || !strings.Contains(got[0], want) {
				t.Errorf("got %q, want one problem saying %q", got, want)
			}
		})
	}
}
