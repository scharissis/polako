package main

// Issue titles on the terminal. A title is anyone's to write on a public
// repo, so it is cleaned before it reaches a terminal: an escape sequence in
// one could recolour the screen, move the cursor or retitle the tab, and a
// bidi control could make the line read differently from what it says.
// Titles go to the terminal and the shift log only, never into run data.

import (
	"strconv"
	"strings"
	"unicode"
)

// titleMax is how many characters of a title the summary and the footer
// show, "…" included.
const titleMax = 50

// cleanTitle makes a title safe and short for one terminal line.
func cleanTitle(s string) string { return cutTitle(safeTitle(s), titleMax) }

// cutTitle cuts an already safe title to max characters, "…" included.
func cutTitle(s string, max int) string {
	out := []rune(s)
	if len(out) > max {
		out = append([]rune(strings.TrimRight(string(out[:max-1]), " ")), '…')
	}
	return string(out)
}

// safeTitle drops what could move the cursor, recolour the screen or reorder
// the line, and leaves one space between words.
func safeTitle(s string) string {
	var b strings.Builder
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == 0x1b:
			i = skipEscape(rs, i)
		case unicode.Is(unicode.Cf, r):
			// Format characters: every bidi control and mark, and the
			// zero-width ones that hide text. A joined emoji comes apart,
			// which is the cheap side of that trade.
		case unicode.IsSpace(r):
			b.WriteRune(' ')
		case unicode.IsControl(r):
		default:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// skipEscape returns the index of the last rune of the escape sequence that
// starts at rs[i]: CSI (ESC [ … final byte), OSC (ESC ] … BEL or ESC \), or
// ESC plus one character for anything else. An unterminated one runs to the
// end, since nothing after it can be trusted to be text.
func skipEscape(rs []rune, i int) int {
	if i+1 >= len(rs) {
		return i
	}
	switch rs[i+1] {
	case '[':
		for j := i + 2; j < len(rs); j++ {
			if rs[j] >= 0x40 && rs[j] <= 0x7e {
				return j
			}
		}
		return len(rs) - 1
	case ']', 'P', '_', '^':
		for j := i + 2; j < len(rs); j++ {
			if rs[j] == 0x07 {
				return j
			}
			if rs[j] == 0x1b && j+1 < len(rs) && rs[j+1] == '\\' {
				return j + 1
			}
		}
		return len(rs) - 1
	}
	return i + 1
}

// titled names an issue by number and, when one is known, its title.
func titled(issue int, title string) string {
	ref := "#" + strconv.Itoa(issue)
	if title == "" {
		return ref
	}
	return ref + " " + title
}
