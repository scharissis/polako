package prose

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// MaxSentenceWords is the longest a sentence gets before it wants splitting.
const MaxSentenceWords = 35

var (
	filler = regexp.MustCompile(`(?i)\b(simply|just|easily|seamless(?:ly)?|powerful|robust|blazing(?:ly)?|effortless(?:ly)?|revolutionary)\b`)
	// Each brand, matched any case; anything but the right spelling is a hit.
	brands = []struct {
		re   *regexp.Regexp
		want string
	}{
		{regexp.MustCompile(`(?i)\bgithub\b`), "GitHub"},
		{regexp.MustCompile(`(?i)\bclaude\s+code\b`), "Claude Code"},
		{regexp.MustCompile(`(?i)\bmacos\b`), "macOS"},
	}

	htmlComment  = regexp.MustCompile(`<!--.*?-->`)
	markdownLink = regexp.MustCompile(`!?\[([^\]]*)\]\(\s*<?([^)\s>]*)>?(?:\s+"[^"]*")?\s*\)`)
	htmlTag      = regexp.MustCompile(`</?[A-Za-z][^>]*>`)
	// A URL never ends in punctuation, so a full stop after one still ends
	// the sentence.
	bareURL = regexp.MustCompile(`\b[a-z][a-z0-9+.-]*://\S*[^\s.,;:!?)"']|\b[\w-]+(?:\.[\w-]+)*\.(?:com|io|org|dev)(?:/\S*[^\s.,;:!?)"'])?`)

	// Closing emphasis, brackets and quotes can sit between the stop and the
	// space: `**Nothing merges itself.** Next`.
	stop = regexp.MustCompile(`[.?!]+[*_)"'’”]*(?:\s+|$)`)
	// A list item, table row or heading starts its own block. A wrapped line
	// may start with `#894`, and a blockquote's lines are one paragraph.
	blockStart   = regexp.MustCompile(`^\s*(?:[-*+]\s|\d+[.)]\s|\||#{1,6}\s)`)
	abbreviation = regexp.MustCompile(`(?i)\b(e\.g|i\.e|vs)\.`)
	// Quote and list markers open a line without being part of its sentence;
	// left in, a nested list's `-` would read as a dash between words.
	lineMarkers = regexp.MustCompile(`^\s*(?:>\s?)*\s*(?:(?:[-*+]|\d+[.)])\s+)?`)

	arrow = regexp.MustCompile(`[\x{2190}-\x{21FF}\x{27F5}-\x{27FF}\x{2794}\x{2798}-\x{27BE}]|[-=]>`)
	// An unspaced en dash or hyphen is a range or a compound, not glue.
	dash = regexp.MustCompile(`—|\s(?:–|--?)\s`)
)

// Text is what a reader sees of a line's Prose, minus anything that isn't the
// writer's wording: comments, link targets and tags go, and a URL becomes the
// one word it reads as.
func Text(prose string) string {
	s := htmlComment.ReplaceAllString(prose, " ")
	s = markdownLink.ReplaceAllString(s, " $1 ")
	s = htmlTag.ReplaceAllString(s, " ")
	return bareURL.ReplaceAllString(s, "link")
}

// WordProblems names every word in text that is on the list: filler, and a
// brand spelt wrong.
func WordProblems(text string) []string {
	var problems []string
	for _, w := range filler.FindAllString(text, -1) {
		problems = append(problems, fmt.Sprintf("%q is filler; cut it, or say what it stands for", w))
	}
	for _, b := range brands {
		for _, w := range b.re.FindAllString(text, -1) {
			if strings.Join(strings.Fields(w), " ") != b.want {
				problems = append(problems, fmt.Sprintf("%q is misspelt; spell it %q", w, b.want))
			}
		}
	}
	return problems
}

// Sentence is one sentence of a paragraph, list item or heading. Code spans
// are CodeMark in Text and count as one word each.
type Sentence struct {
	Line  int // where it starts
	Text  string
	Words int
	Code  int // how many of Words hold a code span
}

// Sentences splits lines into sentences. One can run over a line end; a line
// with no Prose ends it, which is also how a caller leaves a line out.
func Sentences(lines []Line) []Sentence {
	type block struct {
		n    int
		text string
	}
	var blocks []block
	open := false // whether this line continues the last block
	for _, l := range lines {
		if strings.TrimSpace(l.Prose) == "" {
			open = false
			continue
		}
		quoted := strings.TrimLeft(l.Prose, "> \t")
		text := Text(lineMarkers.ReplaceAllString(l.Prose, ""))
		if open && !blockStart.MatchString(quoted) && l.Heading == "" {
			blocks[len(blocks)-1].text += "\n" + text
		} else {
			blocks = append(blocks, block{l.N, text})
		}
		open = l.Heading == ""
	}

	var out []Sentence
	for _, b := range blocks {
		n, rest := b.n, abbreviation.ReplaceAllString(b.text, "$1")
		for rest != "" {
			cut := len(rest)
			if loc := stop.FindStringIndex(rest); loc != nil {
				cut = loc[1]
			}
			s := Sentence{Line: n, Text: strings.TrimSpace(rest[:cut])}
			for _, f := range strings.Fields(s.Text) {
				if strings.Contains(f, CodeMark) {
					s.Code++
					s.Words++
				} else if strings.ContainsFunc(f, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
					// A spaced dash, or a stop left behind by a link, isn't
					// a word a reader counts.
					s.Words++
				}
			}
			if s.Words > 0 {
				out = append(out, s)
			}
			n += strings.Count(rest[:cut], "\n")
			rest = rest[cut:]
		}
	}
	return out
}

// Hit is one broken rule: the line its sentence starts on, and what to do.
type Hit struct {
	Line    int
	Problem string
}

// Report is what Check found.
type Report struct {
	Words int
	Hits  []Hit
}

// Check counts text's words and lists every rule its sentences break. Fenced
// blocks, tables and polako's marked blocks are left out of both.
func Check(text string) Report {
	lines := Parse(text)
	blankUncounted(lines)
	var r Report
	for _, s := range Sentences(lines) {
		r.Words += s.Words
		hit := func(problem string) {
			r.Hits = append(r.Hits, Hit{s.Line, problem + ": " + excerpt(s.Text)})
		}
		if s.Words > MaxSentenceWords {
			hit(fmt.Sprintf("a %d-word sentence; split it, %d words is the most", s.Words, MaxSentenceWords))
		}
		if s.Code*3 >= s.Words {
			hit(fmt.Sprintf("code names are %d of %d words; say it in plain words", s.Code, s.Words))
		}
		if arrow.MatchString(s.Text) {
			hit("an arrow stands in for words; write them out")
		}
		if dash.MatchString(s.Text) {
			hit("a dash used as glue; use a word or a full stop")
		}
		for _, p := range WordProblems(s.Text) {
			hit(p)
		}
	}
	return r
}

// excerpt quotes enough of a sentence to find it by.
func excerpt(s string) string {
	const most = 8
	words := strings.Fields(strings.ReplaceAll(s, CodeMark, "`…`"))
	if len(words) > most {
		words = append(words[:most:most], "…")
	}
	return `"` + strings.Join(words, " ") + `"`
}
