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
	"unicode"
)

const proseOptOut = "<!-- prose:ok -->"

var (
	hypeWord = regexp.MustCompile(`(?i)\b(simply|just|easily|seamless(?:ly)?|powerful|robust|blazing(?:ly)?|effortless(?:ly)?|revolutionary)\b`)
	// Each brand, matched any case; anything but the right spelling is a hit.
	brandSpellings = []struct {
		re   *regexp.Regexp
		want string
	}{
		{regexp.MustCompile(`(?i)\bgithub\b`), "GitHub"},
		{regexp.MustCompile(`(?i)\bclaude\s+code\b`), "Claude Code"},
		{regexp.MustCompile(`(?i)\bmacos\b`), "macOS"},
	}
	// The README is the one page a newcomer reads first, so it keeps to the
	// words they already know.
	readmeJargon = regexp.MustCompile(`(?i)\b(drain(?:s|ed|ing)?|remediations?|orchestration|invariants?|halves|write\s+surfaces?)\b`)

	htmlComment = regexp.MustCompile(`<!--.*?-->`)
	// A URL never ends in punctuation, so a full stop after one still ends
	// the sentence.
	bareURL = regexp.MustCompile(`\b[a-z][a-z0-9+.-]*://\S*[^\s.,;:!?)"']|\b[\w-]+(?:\.[\w-]+)*\.(?:com|io|org|dev)(?:/\S*[^\s.,;:!?)"'])?`)
	// Closing emphasis, brackets and quotes can sit between the stop and the
	// space: `**Nothing merges itself.** Next`.
	proseStop  = regexp.MustCompile(`[.?!]+[*_)"'’”]*(?:\s+|$)`)
	// A list item, table row or heading starts its own block. A wrapped line
	// may start with `#894`, and a blockquote's lines are one paragraph.
	blockStart   = regexp.MustCompile(`^\s*(?:[-*+]\s|\d+\.\s|\||#{1,6}\s)`)
	abbreviation = regexp.MustCompile(`(?i)\b(e\.g|i\.e|vs)\.`)
)

const readmeMaxSentenceWords = 35

// proseText is what a reader sees of a line, minus anything that isn't
// wording polako chose: comments, link targets, URLs and tags. Code spans
// are already blanked by parseMarkdown.
func proseText(prose string) string {
	s := htmlComment.ReplaceAllString(prose, " ")
	s = markdownLink.ReplaceAllString(s, " $1 ")
	s = xmlTag.ReplaceAllString(s, " ")
	return bareURL.ReplaceAllString(s, " ")
}

// proseProblems checks one page. Every problem names the file, the line and
// the fix.
func proseProblems(name, text string, readme bool) []string {
	var problems []string
	report := func(n int, format string, args ...any) {
		problems = append(problems, fmt.Sprintf("%s:%d: %s", name, n, fmt.Sprintf(format, args...)))
	}

	type block struct {
		n    int
		text string
	}
	var blocks []block
	cur := -1 // index into blocks of the paragraph this line continues

	raws := strings.Split(text, "\n")
	for _, l := range parseMarkdown(text) {
		// A blank line or a fence ends a paragraph; a line that is all code
		// span is still part of one.
		if strings.TrimSpace(raws[l.n-1]) == "" || l.prose == "" {
			cur = -1
			continue
		}
		if strings.Contains(l.prose, proseOptOut) {
			cur = -1
			continue
		}
		s := proseText(l.prose)
		for _, m := range hypeWord.FindAllString(s, -1) {
			report(l.n, "%q is filler — cut it, or say what it stands for", m)
		}
		if strings.Contains(strings.ReplaceAll(s, "![", ""), "!") {
			report(l.n, "`!` outside code — end the sentence with a full stop")
		}
		for _, b := range brandSpellings {
			for _, m := range b.re.FindAllString(s, -1) {
				if m != b.want {
					report(l.n, "%q — spell it %q", m, b.want)
				}
			}
		}
		if !readme {
			continue
		}
		for _, m := range readmeJargon.FindAllString(s, -1) {
			report(l.n, "%q is polako's own jargon — the README uses plain words; move the detail to the docs page that owns it, or reword", m)
		}
		if cur < 0 || blockStart.MatchString(l.prose) || l.heading != "" {
			blocks = append(blocks, block{n: l.n})
			cur = len(blocks) - 1
		}
		// A reader counts a code span as words too; one is enough.
		blocks[cur].text += " " + s + strings.Repeat(" code", len(l.code))
		if l.heading != "" {
			cur = -1
		}
	}

	for _, b := range blocks {
		rest := abbreviation.ReplaceAllString(b.text, "$1")
		for rest != "" {
			cut := len(rest)
			next := ""
			if loc := proseStop.FindStringIndex(rest); loc != nil {
				cut, next = loc[1], rest[loc[1]:]
			}
			if words := sentenceWords(rest[:cut]); words > readmeMaxSentenceWords {
				report(b.n, "a %d-word sentence — split it; README sentences stay at %d words or fewer", words, readmeMaxSentenceWords)
			}
			rest = next
		}
	}
	return problems
}

// sentenceWords skips tokens a reader doesn't count: a spaced dash, a stop
// left behind by a link, bits of markup.
func sentenceWords(s string) int {
	n := 0
	for _, f := range strings.Fields(s) {
		if strings.IndexFunc(f, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0 {
			n++
		}
	}
	return n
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
		{"long sentence across lines",strings.Repeat("word ", 20) + "\n" + strings.Repeat("word ", 20) + "end.", true, "a 41-word sentence"},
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
