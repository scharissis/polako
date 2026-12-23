// Package prose holds the part of polako's writing rules a program can check:
// how long a text is, and which of its sentences break a rule. docs/writing.md
// states the rules. implement-issue's helper runs Check on a PR body before
// the PR opens, and cmd/polako's prose test holds the docs to the same list.
package prose

import (
	"regexp"
	"strings"
)

// CodeMark stands in a Line's Prose for each code span, so a sentence's
// length and its share of code names can be counted without the code's own
// text being read as wording. It's a private-use rune no real text holds.
const CodeMark = "\uE000"

// Line is one line of a markdown page, split into the text a command can hide
// in (fenced blocks, code spans) and the prose links and headings live in.
type Line struct {
	N       int
	Code    []string
	Prose   string // empty inside a fence
	Heading string // raw heading text, outside fences only
}

var (
	// A backtick fence can't have a backtick after it on its line: that is a
	// code span, and reading it as a fence would swallow the rest of the page.
	// One can open on a list item's or a quote's own line; missed there, its
	// close would read as an opener and swallow the page the same way.
	fenceOpen   = regexp.MustCompile("^((?:\\s|>|(?:[-*+]|\\d+[.)])\\s)*)(?:(`{3,})[^`]*|(~{3,}).*)$")
	headingLine = regexp.MustCompile(`^ {0,3}#{1,6}\s+(.*?)(?:\s+#+)?\s*$`)
	setextLine  = regexp.MustCompile(`^ {0,3}(?:=+|-+)\s*$`)
	backticks   = regexp.MustCompile("`+")
)

// blankSpans puts CodeMark in place of each code span in raw. A span closes on
// a run of backticks as long as the one that opened it. When one never closes
// on this line, run is the first such opener and openAt its place in out.
func blankSpans(raw string) (out string, code []string, openAt int, run string) {
	for {
		loc := backticks.FindStringIndex(raw)
		if loc == nil {
			return out + raw, code, openAt, run
		}
		opener := raw[loc[0]:loc[1]]
		out += raw[:loc[0]]
		raw = raw[loc[1]:]
		if at := findRun(raw, opener); at >= 0 {
			code = append(code, raw[:at])
			out += CodeMark
			raw = raw[at+len(opener):]
			continue
		}
		if run == "" {
			openAt, run = len(out), opener
		}
		out += opener
	}
}

// findRun is where s first holds a run of backticks exactly as long as run,
// or -1.
func findRun(s, run string) int {
	for _, loc := range backticks.FindAllStringIndex(s, -1) {
		if loc[1]-loc[0] == len(run) {
			return loc[0]
		}
	}
	return -1
}

// continues reports whether raw can be the next line of a paragraph.
func continues(raw string) bool {
	return strings.TrimSpace(raw) != "" && !blockStart.MatchString(strings.TrimLeft(raw, "> \t")) && !fenceOpen.MatchString(raw)
}

// Parse splits text into its lines. A `\r\n` ending reads the same as `\n`.
func Parse(text string) []Line {
	var lines []Line
	fence, quoted := "", false
	raws := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, raw := range raws {
		l := Line{N: i + 1}
		if quoted && !strings.HasPrefix(strings.TrimSpace(raw), ">") {
			fence, quoted = "", false // the quote ended, and its fence with it
		}
		if fence != "" {
			if strings.HasPrefix(strings.TrimLeft(raw, "> \t"), fence) {
				fence, quoted = "", false
			} else {
				l.Code = []string{raw}
			}
			lines = append(lines, l)
			continue
		}
		if m := fenceOpen.FindStringSubmatch(raw); m != nil {
			fence, quoted = m[2]+m[3], strings.Contains(m[1], ">")
			lines = append(lines, l)
			continue
		}
		var openAt int
		var run string
		l.Prose, l.Code, openAt, run = blankSpans(raw)
		// A hard-wrapped page breaks a span over two lines. It counts on the
		// first; the rest of the second stays prose, behind a comment that
		// keeps a line with nothing left on it from ending the paragraph.
		if run != "" && i+1 < len(raws) && continues(raws[i+1]) {
			if at := findRun(raws[i+1], run); at >= 0 {
				l.Code = append(l.Code, l.Prose[openAt+len(run):]+" "+strings.TrimSpace(raws[i+1][:at]))
				l.Prose = l.Prose[:openAt] + CodeMark
				raws[i+1] = "<!-- -->" + raws[i+1][at+len(run):]
			}
		}
		if m := headingLine.FindStringSubmatch(raw); m != nil {
			l.Heading = m[1]
		}
		// A setext underline makes the paragraph line above it a heading.
		// Fenced lines keep an empty Prose, so they never qualify.
		if i > 0 && setextLine.MatchString(raw) {
			if p := &lines[i-1]; p.Heading == "" && strings.TrimSpace(p.Prose) != "" {
				p.Heading = strings.TrimSpace(raws[i-1])
			}
		}
		lines = append(lines, l)
	}
	return lines
}

var (
	// GitHub makes a table of a header line only when this row follows it.
	tableRule  = regexp.MustCompile(`^\s*\|?\s*:?-+:?\s*(?:\|\s*:?-+:?\s*)*\|?\s*$`)
	blockBegin = regexp.MustCompile(`^<!-- polako:((?:[\w-]+:)?)begin -->$`)
	blockOpen  = regexp.MustCompile(`^<!-- polako:([\w-]+)(?:\s[^>]*)?-->$`)
)

// blankUncounted empties the lines the word limits leave out besides fences:
// tables, and the blocks polako writes between its own markers.
func blankUncounted(lines []Line) {
	blank := func(from, to int) {
		for i := from; i <= to; i++ {
			lines[i].Prose, lines[i].Heading = "", ""
		}
	}
	for i := 0; i < len(lines); i++ {
		if end := markedBlockEnd(lines, i); end > i {
			blank(i, end)
			i = end
			continue
		}
		p := lines[i].Prose
		if i == 0 || !strings.Contains(p, "|") || !tableRule.MatchString(p) ||
			!strings.Contains(lines[i-1].Prose, "|") {
			continue
		}
		end := i
		for end+1 < len(lines) {
			next := lines[end+1]
			row := strings.TrimSpace(next.Prose)
			if row == "" || next.Heading != "" || (blockStart.MatchString(row) && row[0] != '|') {
				break
			}
			end++
		}
		blank(i-1, end)
		i = end
	}
}

// markedBlockEnd is the index of the line closing the polako block line i
// opens, or -1. A begin marker met again first means line i's was never
// closed, the same reading blockMarkers in cmd/polako gives a body.
func markedBlockEnd(lines []Line, i int) int {
	begin := strings.TrimSpace(lines[i].Prose)
	end := ""
	if m := blockBegin.FindStringSubmatch(begin); m != nil {
		end = "<!-- polako:" + m[1] + "end -->"
	} else if m := blockOpen.FindStringSubmatch(begin); m != nil {
		end = "<!-- /polako:" + m[1] + " -->"
	} else {
		return -1
	}
	for j := i + 1; j < len(lines); j++ {
		switch strings.TrimSpace(lines[j].Prose) {
		case end:
			return j
		case begin:
			return -1
		}
	}
	return -1
}
