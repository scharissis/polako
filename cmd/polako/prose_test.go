package main

// Issue #894: the tone rule lived in one CLAUDE.md paragraph and nothing
// checked it, so the README said "Github" and "We have engineered for
// correctness over speed". docs/writing.md is the rule; this is the part of it
// a word list can see. Tone a word list can't see stays with review.
//
// Scope is docsbudget_test.go's: README.md plus docs/*.md, not recursive, so
// docs/designs/ stays out — those record the past as it was written. The count
// of long sentences covers CLAUDE.md and the skills as well.

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/scharissis/polako/internal/prose"
)

const proseOptOut = "<!-- prose:ok -->"

// The README is the one page a newcomer reads first, so it keeps to the words
// they already know.
var readmeJargon = regexp.MustCompile(`(?i)\b(drain(?:s|ed|ing)?|remediations?|orchestration|invariants?|halves|write\s+surfaces?)\b`)

// longSentenceBudget is how many sentences over prose.MaxSentenceWords each
// file may hold: its count the day this landed (issue #1114). A file that
// isn't listed may hold none. Counted per file rather than in one total, so a
// failure can list the few places to look. The README isn't here because
// proseProblems allows it none.
var longSentenceBudget = map[string]int{
	"CLAUDE.md":                       47,
	"skills/design-plan/SKILL.md":     19,
	"skills/implement-issue/SKILL.md": 88,
	"skills/plan-backlog/SKILL.md":    21,
	"skills/review-health/SKILL.md":   17,
	"skills/spec-check/SKILL.md":      1,
	"docs/behaviour.md":               20,
	"docs/continuous-improvement.md":  8,
	"docs/experiments.md":             13,
	"docs/getting-started.md":         3,
	"docs/hardening.md":               5,
	"docs/install.md":                 5,
	"docs/parks.md":                   7,
	"docs/planning.md":                7,
	"docs/reconcile.md":               2,
	"docs/reference.md":               31,
	"docs/releasing.md":               18,
	"docs/run-data.md":                13,
	"docs/security.md":                20,
	"docs/setup.md":                   13,
	"docs/stats-json.md":              1,
}

// proseLines is text's lines, with the opted-out ones left empty.
func proseLines(text string) []prose.Line {
	lines := prose.Parse(text)
	for i, l := range lines {
		if strings.Contains(l.Prose, proseOptOut) {
			lines[i].Prose = ""
		}
	}
	return lines
}

// longSentences reads each table cell by itself. A row's cells rarely end in
// a full stop, so read as one line they'd add up to a sentence nobody wrote.
func longSentences(lines []prose.Line) []prose.Sentence {
	var cells []prose.Line
	for _, l := range lines {
		if !strings.HasPrefix(strings.TrimSpace(l.Prose), "|") {
			cells = append(cells, l)
			continue
		}
		for _, cell := range strings.Split(strings.ReplaceAll(l.Prose, `\|`, " "), "|") {
			cells = append(cells, prose.Line{N: l.N, Prose: cell}, prose.Line{N: l.N})
		}
	}
	var long []prose.Sentence
	for _, s := range prose.Sentences(cells) {
		if s.Words > prose.MaxSentenceWords {
			long = append(long, s)
		}
	}
	return long
}

// longSentenceProblems holds CLAUDE.md, each skill and each docs page under
// root to its count.
func longSentenceProblems(t *testing.T, root string) []string {
	t.Helper()
	files := append([]string{"CLAUDE.md"}, skillFiles(t, root)...)
	for _, page := range docsPages(t, root) {
		if page != "README.md" {
			files = append(files, page)
		}
	}
	var problems []string
	seen := map[string]bool{}
	for _, file := range files {
		seen[file] = true
		long, most := longSentences(proseLines(readUnder(t, root, file))), longSentenceBudget[file]
		if len(long) <= most {
			continue
		}
		var at []string
		for _, s := range long {
			at = append(at, strconv.Itoa(s.Line))
		}
		problems = append(problems, fmt.Sprintf("%s: sentences over %d words: %d, and it may hold %d. Split the new one; "+
			"they start on these lines: %s. If it has to stay long, set longSentenceBudget[%q] in cmd/polako/prose_test.go to %d and say why in the PR.",
			file, prose.MaxSentenceWords, len(long), most, strings.Join(at, ", "), file, len(long)))
	}
	for file := range longSentenceBudget {
		if !seen[file] {
			problems = append(problems, fmt.Sprintf("longSentenceBudget in cmd/polako/prose_test.go lists %q, which isn't there any more. "+
				"If the file was renamed, rename the entry. If it's gone, remove it.", file))
		}
	}
	return problems
}

func TestLongSentencesDoNotRise(t *testing.T) {
	t.Parallel()
	for _, p := range longSentenceProblems(t, repoRoot()) {
		t.Error(p)
	}
}

// proseProblems checks one page. Every problem names the file, the line and
// the fix. The word list and the sentence rule are internal/prose's, which a
// run's PR body is held to too; the opt-out, the `!` rule and the README's
// jargon are the docs' own.
func proseProblems(name, text string, readme bool) []string {
	var problems []string
	report := func(n int, format string, args ...any) {
		problems = append(problems, fmt.Sprintf("%s:%d: %s", name, n, fmt.Sprintf(format, args...)))
	}

	lines := proseLines(text)
	for _, l := range lines {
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
	for _, s := range longSentences(lines) {
		report(s.Line, "a %d-word sentence — split it; README sentences stay at %d words or fewer", s.Words, prose.MaxSentenceWords)
	}
	return problems
}

func TestDocsProse(t *testing.T) {
	t.Parallel()
	for _, name := range docsPages(t, repoRoot()) {
		for _, p := range proseProblems(name, readRepoFile(t, filepath.FromSlash(name)), name == "README.md") {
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
		{"long sentence in a table cell", "| Flag | What |\n| --- | --- |\n| x | " + long + " |", true, "x.md:3: a 37-word sentence"},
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
		{"table cells are their own sentences", "| Flag | What |\n| --- | --- |\n| " + strings.Repeat("word ", 10) + "| " + strings.Repeat("word ", 30) + "|", true},
		{"list items are their own sentences", strings.Repeat("- "+strings.Repeat("word ", 20)+"\n", 3), true},
	} {
		if got := proseProblems("x.md", tc.text, tc.readme); len(got) != 0 {
			t.Errorf("%s: want no problems, got %q", tc.name, got)
		}
	}
}
