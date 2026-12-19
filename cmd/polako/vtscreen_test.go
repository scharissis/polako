package main

// vtScreen is a test-only terminal: just enough of a VT100 to replay what
// ui writes to a TTY and say what a person would see, scrollback included.
// It knows the moves the live footer makes (live.go) — CR, LF, cursor up,
// clear to the end of the screen, autowrap on and off, cursor show and
// hide, synchronized output, the title and its stack, tab progress and
// links — and ignores colour.
// Anything else it meets fails the test, so a new escape sequence can't
// slip past the replay unexamined.

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

type vtScreen struct {
	t          *testing.T
	cols, rows int
	scrollback []string // rows scrolled off the top, oldest first
	screen     [][]rune
	cx, cy     int
	pending    bool // xterm's deferred wrap: the last column was just written
	wrap       bool
	hidden     bool
	sync       int
	title      string
	titles     []string
	progress   []string // each OSC 9;4 state sent, "3", "4;100", "0"
	links      []string // each OSC 8 link opened, by URL
}

func newVTScreen(t *testing.T, cols, rows int) *vtScreen {
	v := &vtScreen{t: t, cols: cols, rows: rows, wrap: true}
	v.screen = make([][]rune, rows)
	for i := range v.screen {
		v.screen[i] = blankRow(cols)
	}
	return v
}

func blankRow(cols int) []rune { return []rune(strings.Repeat(" ", cols)) }

// feed replays bytes exactly as a terminal receives them. LF is CR+LF, as a
// TTY's onlcr makes it.
func (v *vtScreen) feed(b string) {
	v.t.Helper()
	for i := 0; i < len(b); {
		switch c := b[i]; c {
		case '\x1b':
			i = v.escape(b, i)
		case '\r':
			v.cx, v.pending = 0, false
			i++
		case '\n':
			v.cx, v.pending = 0, false
			v.lineFeed()
			i++
		case '\a':
			v.t.Fatalf("stray BEL at byte %d", i)
		default:
			r, n := utf8.DecodeRuneInString(b[i:])
			v.put(r)
			i += n
		}
	}
}

func (v *vtScreen) lineFeed() {
	if v.cy < v.rows-1 {
		v.cy++
		return
	}
	v.scrollback = append(v.scrollback, strings.TrimRight(string(v.screen[0]), " "))
	copy(v.screen, v.screen[1:])
	v.screen[v.rows-1] = blankRow(v.cols)
}

func (v *vtScreen) put(r rune) {
	if v.pending && v.wrap {
		v.cx, v.pending = 0, false
		v.lineFeed()
	}
	v.screen[v.cy][v.cx] = r
	if v.cx == v.cols-1 {
		// At the margin: with autowrap the next character wraps, without
		// it the next one overwrites this column.
		v.pending = v.wrap
		return
	}
	v.cx++
}

// escape handles one sequence starting at b[i] and returns the index after it.
func (v *vtScreen) escape(b string, i int) int {
	v.t.Helper()
	if i+1 >= len(b) {
		v.t.Fatalf("escape cut off at the end of the stream")
	}
	switch b[i+1] {
	case '[':
		j := i + 2
		for j < len(b) && (b[j] < 0x40 || b[j] > 0x7e) {
			j++
		}
		if j >= len(b) {
			v.t.Fatalf("CSI cut off: %q", b[i:])
		}
		v.csi(b[i+2:j], b[j])
		return j + 1
	case ']':
		// BEL ends the title and progress sequences, ST (ESC \) a link.
		end, next := strings.IndexByte(b[i:], '\a'), 1
		if st := strings.Index(b[i:], "\x1b\\"); st >= 0 && (end < 0 || st < end) {
			end, next = st, 2
		}
		if end < 0 {
			v.t.Fatalf("OSC with no terminator: %q", b[i:])
		}
		body := b[i+2 : i+end]
		num, text, _ := strings.Cut(body, ";")
		switch {
		case num == "2" && next == 1:
			v.title = text
		case num == "9" && next == 1 && strings.HasPrefix(text, "4;"):
			v.progress = append(v.progress, strings.TrimPrefix(text, "4;"))
		case num == "8" && next == 2:
			if _, url, _ := strings.Cut(text, ";"); url != "" {
				v.links = append(v.links, url)
			}
		default:
			v.t.Fatalf("unexpected OSC %q", body)
		}
		return i + end + next
	}
	v.t.Fatalf("unexpected escape %q", b[i:min(i+4, len(b))])
	return len(b)
}

func (v *vtScreen) csi(params string, final byte) {
	v.t.Helper()
	switch {
	case final == 'm':
		// colour: not what this emulator checks
	case final == 'A':
		n := 1
		if params != "" {
			n, _ = strconv.Atoi(params)
		}
		v.cy, v.pending = max(0, v.cy-n), false
	case final == 'J' && params == "":
		for x := v.cx; x < v.cols; x++ {
			v.screen[v.cy][x] = ' '
		}
		for y := v.cy + 1; y < v.rows; y++ {
			v.screen[y] = blankRow(v.cols)
		}
	case final == 't' && params == "22;2":
		v.titles = append(v.titles, v.title)
	case final == 't' && params == "23;2":
		if n := len(v.titles); n > 0 {
			v.title, v.titles = v.titles[n-1], v.titles[:n-1]
		}
	case final == 'h' || final == 'l':
		on := final == 'h'
		switch params {
		case "?7":
			v.wrap = on
		case "?25":
			v.hidden = !on
		case "?2026":
			if on {
				v.sync++
			} else {
				v.sync--
			}
		default:
			v.t.Fatalf("unexpected mode %q%c", params, final)
		}
	default:
		v.t.Fatalf("unexpected CSI %q%c", params, final)
	}
}

// lines is everything a person could scroll through: scrollback, then the
// screen up to its last non-blank row, trailing spaces trimmed.
func (v *vtScreen) lines() []string {
	out := append([]string(nil), v.scrollback...)
	last := -1
	for y := range v.screen {
		if strings.TrimSpace(string(v.screen[y])) != "" {
			last = y
		}
	}
	for y := 0; y <= last; y++ {
		out = append(out, strings.TrimRight(string(v.screen[y]), " "))
	}
	return out
}
