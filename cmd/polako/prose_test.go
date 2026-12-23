package main

// Issue #894: the tone rule lived in one CLAUDE.md paragraph and nothing
// checked it, so the README said "Github" and "We have engineered for
// correctness over speed". docs/writing.md is the rule; this is the part of it
// a word list can see. Tone a word list can't see stays with review.
//
// Scope is docsbudget_test.go's: README.md plus docs/*.md, not recursive, so
// docs/designs/ stays out — those record the past as it was written.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/scharissis/polako/internal/prose"
)

const proseOptOut = "<!-- prose:ok -->"

// The README is the one page a newcomer reads first, so it keeps to the words
// they already know.
var readmeJargon = regexp.MustCompile(`(?i)\b(drain(?:s|ed|ing)?|remediations?|orchestration|invariants?|halves|write\s+surfaces?)\b`)

// proseProblems checks one page. Every problem names the file, the line and
// the fix. The word list and the sentence rule are internal/prose's, which a
// run's PR body is held to too; the opt-out, the `!` rule and the README's
// jargon are the docs' own.
func proseProblems(name, text string, readme bool) []string {
	var problems []string
	report := func(n int, format string, args ...any) {
		problems = append(problems, fmt.Sprintf("%s:%d: %s", name, n, fmt.Sprintf(format, args...)))
	}

	lines := prose.Parse(text)
	for i, l := range lines {
		if strings.Contains(l.Prose, proseOptOut) {
			lines[i].Prose = ""
			continue
		}
		s := prose.Text(l.Prose)
		for _, p := range prose.WordProblems(s) {
			report(l.N, "%s", p)
		}
		if strings.Contains(strings.ReplaceAll(s, "![", ""), "!") {
			report(l.N, "`!` outside code — end the sentence with a full stop")
		}
		if readme {
			for _, m := range readmeJargon.FindAllString(s, -1) {
				report(l.N, "%q is polako's own jargon — the README uses plain words; move the detail to the docs page that owns it, or reword", m)
			}
		}
	}
	if !readme {
		return problems
	}
	for _, s := range prose.Sentences(lines) {
		if s.Words > prose.MaxSentenceWords {
			report(s.Line, "a %d-word sentence — split it; README sentences stay at %d words or fewer", s.Words, prose.MaxSentenceWords)
		}
	}
	return problems
}

func TestDocsProse(t *testing.T) {
	t.Parallel()
	pages := map[string]bool{"README.md": true}
	entries, err := os.ReadDir(filepath.Join(repoRoot(), "docs"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".md" {
			pages["docs/"+e.Name()] = false
		}
	}
	if len(pages) < 10 {
		t.Fatalf("found only %d pages — the walk has gone stale", len(pages))
	}
	for name, readme := range pages {
		for _, p := range proseProblems(name, readRepoFile(t, filepath.FromSlash(name)), readme) {
			t.Error(p)
		}
	}
}

// One seeded hit per rule, so a matcher that stops matching fails here
// rather than passing quietly on the real docs.
func TestProseProblemsCatchesEachRule(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("word ", 36) + "end."
	for _, tc := range []struct {
		name, text string
		readme     bool
		want       string
	}{
		{"hype word", "It simply works.", false, `"simply" is filler`},
		{"hype word, any case", "Robust by design.", false, `"Robust" is filler`},
		{"bang", "It works!", false, "`!` outside code"},
		{"GitHub", "Open it on Github.", false, `spell it "GitHub"`},
		{"Claude Code", "Run claude code first.", false, `spell it "Claude Code"`},
		{"macOS", "Works on MacOS.", false, `spell it "macOS"`},
		{"README jargon", "Each drain picks an issue.", true, `"drain" is polako's own jargon`},
		{"README jargon, two words", "Its write surface is small.", true, `"write surface"`},
		{"README long sentence", long, true, "a 37-word sentence"},
		{"long sentence across an issue ref", strings.Repeat("word ", 20) + "\n#894 " + strings.Repeat("word ", 20) + "end.", true, "a 42-word sentence"},
		{"long sentence across a code-only line", strings.Repeat("word ", 20) + "\n`polako work`\n" + strings.Repeat("word ", 20) + "end.", true, "a 42-word sentence"},
		{"long sentence in a blockquote", "> " + strings.Repeat("word ", 20) + "\n> " + strings.Repeat("word ", 20) + "end.", true, "a 41-word sentence"},
		{"long sentence past an abbreviation", strings.Repeat("word ", 20) + "e.g. " + strings.Repeat("word ", 20) + "end.", true, "a 42-word sentence"},
		{"long sentence across lines", strings.Repeat("word ", 20) + "\n" + strings.Repeat("word ", 20) + "end.", true, "a 41-word sentence"},
	} {
		got := strings.Join(proseProblems("x.md", tc.text, tc.readme), "\n")
		if !strings.Contains(got, tc.want) {
			t.Errorf("%s: got %q, want a problem containing %q", tc.name, got, tc.want)
		}
	}
}

func TestProseProblemsSkipsCodeAndOptOuts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, text string
		readme     bool
	}{
		{"code span", "Run `just build!` on `Github`.", true},
		{"fenced block", "```\necho simply amazing!\ndrain the github queue\n```", true},
		{"opt-out line", "It just works! " + proseOptOut, true},
		{"html comment and image", "<!-- polako:gen x -->\n![a picture](docs/a.png)", false},
		{"URL", "See https://github.com/x/y and github.com/x.", false},
		{"link target", "[the repo](https://github.com/x/y) on GitHub.", false},
		{"jargon off the README", "Each drain picks an issue.", false},
		{"long sentence off the README", strings.Repeat("word ", 40) + "end.", false},
		{"short sentences", "One. Two words. " + strings.Repeat("word ", 30) + "end.", true},
		{"stop inside bold", "- **" + strings.Repeat("word ", 20) + "end.** " + strings.Repeat("word ", 20) + "end.", true},
		{"stop inside a bracket and a quote", "(" + strings.Repeat("word ", 20) + "end.) \"" + strings.Repeat("word ", 20) + "end.\" " + strings.Repeat("word ", 20), true},
		{"dashes and markup aren't words", strings.Repeat("word — ", 20) + "**word** [x](y.md).", true},
		{"stop after a URL", strings.Repeat("word ", 10) + "see https://example.com/x. " + strings.Repeat("word ", 30) + "end.", true},
		{"list items are their own sentences", strings.Repeat("- "+strings.Repeat("word ", 20)+"\n", 3), true},
	} {
		if got := proseProblems("x.md", tc.text, tc.readme); len(got) != 0 {
			t.Errorf("%s: want no problems, got %q", tc.name, got)
		}
	}
}
