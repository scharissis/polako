package prose

import "strings"

// OptOut on a line of a docs page leaves that line out of the page's checks.
const OptOut = "<!-- prose:ok -->"

// ParsePage is Parse for a page kept in a repo, with its opted-out lines left
// empty. A PR body goes through Parse instead: it gets no opt-out.
func ParsePage(text string) []Line {
	lines := Parse(text)
	for i, l := range lines {
		if strings.Contains(l.Prose, OptOut) {
			lines[i].Prose = ""
		}
	}
	return lines
}

// LongSentences lists the sentences over MaxSentenceWords. It reads each table
// cell by itself: a row's cells rarely end in a full stop, so read as one line
// they'd add up to a sentence nobody wrote.
func LongSentences(lines []Line) []Sentence {
	var cells []Line
	for _, l := range lines {
		if !strings.HasPrefix(strings.TrimSpace(l.Prose), "|") {
			cells = append(cells, l)
			continue
		}
		for _, cell := range strings.Split(strings.ReplaceAll(l.Prose, `\|`, " "), "|") {
			cells = append(cells, Line{N: l.N, Prose: cell}, Line{N: l.N})
		}
	}
	var long []Sentence
	for _, s := range Sentences(cells) {
		if s.Words > MaxSentenceWords {
			long = append(long, s)
		}
	}
	return long
}
