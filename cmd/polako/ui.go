package main

// The work verb narrates to two sinks: the terminal, for an operator glancing
// over, and a per-shift log file that keeps everything. Which lines matter is
// decided at the call site — narrate/logf carry milestones, detailf carries
// texture — and how each sink renders a line (timestamps, filtering) is
// decided here, so a call site never has to know how it will be shown.
//
// A call site reaches its ui through config: cfg.narrate, cfg.logf,
// cfg.detailf, cfg.fatal forward to config.ui, or to the package-level sinks
// when that is unset. Threading it rather than keeping a global is what lets
// the test suite run in parallel — each test asserts on its own ui's buffer
// with no shared logger to redirect out from under a neighbour.
//
// The shift log is write-only, like the run-data records: nothing in this
// binary ever reads it back, deleting it mid-drain changes no behaviour, and
// it never leaves the machine. Unlike those records it holds transcript text,
// which is why it gets the recorder's private-by-default permissions.

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// stampLayout matches what log.Ldate|log.Ltime produced before the sinks took
// over stamping, so piped and logged output look like they always did.
const stampLayout = "2006/01/02 15:04:05 "

// ttyStampLayout is what a TTY gets instead: a quiet gutter that still places
// a line in time relative to its neighbours, deliberately shorter than the
// shift log's stamp regardless of whether a shift log is even open this run —
// see stampKind.
const ttyStampLayout = "15:04:05 "

// stampKind controls how — or whether — the terminal sink stamps a line. The
// shift log ignores it entirely: a file write always gets the full
// stampLayout, unconditionally.
type stampKind int

const (
	stampFull   stampKind = iota // the full stampLayout, matching a pipe or redirect exactly — the default until a verb says otherwise
	stampOff                     // no terminal stamp at all — status/stats never open a shift log, so piped output there never had one
	stampTTYDim                  // dim, time-only gutter — work on a capable TTY
)

type ui struct {
	// One writer at a time: the two loggers each serialise their own callers
	// but not each other, and the claude stderr copier is a third writer.
	mu       sync.Mutex
	terminal io.Writer
	stamp    stampKind // how the terminal sink stamps a line
	style    styler    // ANSI on a capable TTY; the zero value renders plain
	tty      bool      // the terminal is a TTY: a refusal gets its block (fixerr.go), even under NO_COLOR
	file     io.Writer // the shift log; nil when -log is off or preflight has not opened it yet
	verbose  bool      // -verbose: detail lines reach the terminal too
	warned   bool      // one warning per process: a full disk must not fill the terminal too
	// lastTerm is when a line last reached the terminal sink — a milestone, or
	// under -verbose any line at all. The heartbeat (see dispatchClaude)
	// samples it to tell a quiet terminal from a quiet run; nothing else reads
	// it, and nothing branches on it. Atomic so that reader never has to take
	// mu, which emit holds while it writes.
	lastTerm atomic.Int64 // UnixNano, 0 until the first terminal write
	// unwatchedSaid is whether this shift's terminal has had its one "no
	// Remote Control reply" warning (claudeVerdict). Narration only.
	unwatchedSaid atomic.Bool
	// live is the footer under a work shift on a capable terminal (live.go),
	// nil everywhere else; guarded by mu like the terminal it draws on.
	// liveOn mirrors live != nil for the callers that only need to know
	// whether there is one — the stream's per-event update, the heartbeat —
	// without taking mu.
	live   *liveFooter
	liveOn atomic.Bool
}

// sinks is the process's one real ui: stderr, and a shift log once preflight
// opens it. Everything that narrates reaches it through config.ui, which
// points here in production and at a test's own capturing ui under the
// suite — the seam that lets parallel tests each assert on their own
// narration without a global to fight over. config.narrate and friends fall
// back here when config.ui is unset, so a config assembled outside parseFlags
// still narrates somewhere real. stampFull is stampKind's zero value, so it
// needs no explicit field here.
var sinks = &ui{terminal: os.Stderr}

// severity is what a call site declares about a milestone line, so render
// can choose its mark and colour without re-deriving meaning from the
// wording the way the rule table it replaces did. sevProgress, the zero
// value, is what a plain progress line (logf) gets — no mark, only the
// mark's width of indent. sevSection is not one of the
// semantic severities a caller "feels" (success/warning/error/settings); it
// marks the shift's own two structural headings, which need a colour but no
// sentiment: the issue's acceptance criteria pin the other five colours to
// named severities but also require "bold for section marks," and no
// combination of those five leaves a slot for bold without turning some
// unrelated severity bold too — so it gets a sixth, purely structural value
// instead.
//
// sevTurn and sevHint came with the marks (see render). sevTurn is the one
// severity that is about the reader rather than the run: a PR waiting on
// their merge, a question waiting on their reply — the moments nothing moves
// until a person does. sevHint is a follow-up line that belongs to the
// milestone above it, such as the resume command under a park, so it sits
// under that milestone the way a settings row sits under the startup header.
type severity int

const (
	sevProgress severity = iota
	sevSuccess
	sevWarning
	sevError
	sevSettings
	sevSection
	sevTurn
	sevHint
	// sevAside is an ending that needs nobody and moved nothing forward: an
	// issue closed with no change, or handed off. Only the exit summary uses it.
	sevAside
)

// narrate emits one milestone line at the severity its caller declares.
// logf is the plain-progress shorthand, detailf the second channel — lines
// kept in the shift log but off the terminal unless -verbose. config's thin
// wrappers forward straight to these.
func (u *ui) narrate(sev severity, format string, args ...any) {
	s := fmt.Sprintf(format, args...)
	if len(s) == 0 || s[len(s)-1] != '\n' {
		s += "\n"
	}
	u.emit([]byte(s), true, sev)
}

func (u *ui) logf(format string, args ...any) { u.narrate(sevProgress, format, args...) }

// sink resolves the ui this config narrates into: its own, or the process
// sinks when it has none (a config built outside parseFlags, mostly a test
// that does not care about narration).
func (c config) sink() *ui {
	if c.ui != nil {
		return c.ui
	}
	return sinks
}

func (c config) narrate(sev severity, format string, args ...any) {
	c.sink().narrate(sev, format, args...)
}
func (c config) logf(format string, args ...any)    { c.sink().logf(format, args...) }
func (c config) detailf(format string, args ...any) { c.sink().detailf(format, args...) }
func (c config) fatal(format string, args ...any)   { c.sink().fatal(format, args...) }

func (u *ui) detailf(format string, args ...any) {
	s := fmt.Sprintf(format, args...)
	if len(s) == 0 || s[len(s)-1] != '\n' {
		s += "\n"
	}
	u.emit([]byte(s), false, sevProgress)
}

// fatal narrates at error severity, then exits 1. The footer comes down
// first, so the last thing on screen is the error and the cursor is back.
func (u *ui) fatal(format string, args ...any) {
	u.closeLive()
	u.narrate(sevError, format, args...)
	os.Exit(1)
}

// emit renders one record to the sinks. The log package delivers each record
// as a single Write call, so stamping per call never splits a line.
func (u *ui) emit(p []byte, milestone bool, sev severity) {
	u.mu.Lock()
	defer u.mu.Unlock()
	now := time.Now()
	if milestone || u.verbose {
		u.liveWrite(u.termStamp(now, sev) + u.style.render(string(p), milestone, sev))
		// The heartbeat keys off this: any line the terminal was actually
		// given resets its clock, which is also why a -verbose run — where
		// every line lands here — never sees a heartbeat.
		u.lastTerm.Store(now.UnixNano())
	}
	if u.file == nil {
		return
	}
	if _, err := u.file.Write(append([]byte(now.Format(stampLayout)), p...)); err != nil && !u.warned {
		u.warned = true
		// Straight to the terminal rather than through the logger, which would
		// re-enter emit while mu is held — but still through render, so this
		// warning gets the same yellow the styler promises it.
		u.liveWrite(u.termStamp(now, sevWarning) + u.style.render(fmt.Sprintf(logLostFmt+"\n", err), true, sevWarning))
	}
}

// termStamp renders the stamp for the terminal sink alone, "" for stampOff.
// stampTTYDim is time-only and dim, styled by the same styler that gates
// every other colour, so NO_COLOR, TERM=dumb and Windows get it unstyled
// rather than dropped; stampFull is the same full stampLayout a pipe or
// redirect has always seen.
//
// A settings row on a TTY gets blanks instead: the startup block prints in
// one instant, so its header's stamp already dates every row, and ten copies
// of the same second add nothing. The blanks keep the rows aligned under the
// header. A hint gets them for the same reason: it prints in the instant of
// the milestone it follows. Piped output keeps the full stamp on every row,
// which docs/designs/done/terminal-output.md §2 promised for compatibility.
func (u *ui) termStamp(now time.Time, sev severity) string {
	switch u.stamp {
	case stampOff:
		return ""
	case stampTTYDim:
		if sev == sevSettings || sev == sevHint {
			return strings.Repeat(" ", len(ttyStampLayout))
		}
		return u.style.dim(now.Format(ttyStampLayout))
	default:
		return now.Format(stampLayout)
	}
}

// logLostFmt is said at both moments a shift log can fail — opening it and
// writing to it — one spelling so the two cannot drift apart, and so the
// styler's rule for it matches both. It is honest about the stakes: the quiet
// terminal carries milestones alone, so a lost log is a lost stream, not a
// duplicate.
const logLostFmt = "shift log not written (%v) — the shift continues, but the full claude stream " +
	"is lost unless -verbose mirrors it here; -log <dir> moves the log, -log off silences this"

// openShiftLog turns the file sink on. Called once preflight learns which
// repository to name the file after; everything logged before that had nowhere
// durable to go, and everything after lands in the file. O_APPEND like the
// recorder: the shift id in the name makes a collision an accident worth
// surviving, not one worth locking against.
func (u *ui) openShiftLog(dir, repo, shiftID string) (string, error) {
	// 0o700/0o600 for the same reason the run-data records get them: this
	// file holds the whole transcript stream of runs on repositories that may
	// be private, and a default umask would share it.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, repoSlug(repo)+"--"+shiftID+".log")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	u.mu.Lock()
	u.file = f
	u.mu.Unlock()
	return path, nil
}

// styler is the terminal's one concession to presentation: whole lines get a
// colour when their content earns one, and nothing gets coloured anywhere but
// a capable TTY. The zero value is off, which is what every test and every
// pipe sees.
type styler struct{ on bool }

// isTerminal reports whether f is a character device — the portable half of
// the decision; whether ANSI is worth emitting there is ansiCapable's half.
func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// styleFor decides whether a terminal gets ANSI colour: only on a TTY, on a
// platform that renders ANSI (see ui_windows.go), with NO_COLOR unset —
// presence disables, even set to nothing, per no-color.org — and TERM not
// declaring itself "dumb".
func styleFor(tty bool) styler {
	_, noColor := os.LookupEnv("NO_COLOR")
	return styler{on: tty && ansiCapable && !noColor && os.Getenv("TERM") != "dumb"}
}

func (s styler) wrap(code, line string) string {
	if !s.on {
		return line
	}
	return code + line + "\x1b[0m"
}

// dim is the styler's one low-emphasis code, shared by every caller that
// wants "present, but not what the eye should land on first" — detail
// lines, the settings recap, a report's column headers, and the terminal's
// own stamp — so the four cannot drift to different codes independently.
func (s styler) dim(text string) string {
	return s.wrap("\x1b[2m", text)
}

// The marks are gh's own vocabulary (Primer's CLI rules), so a polako
// operator who already reads `gh pr checks` reads these without a legend:
// ✓ done, X lost something, ! needs an eye. → is polako's one addition, for
// sevTurn: your move. Each mark has one colour and one meaning in every
// verb, and only the mark is coloured — the words carry the meaning, the
// mark only speeds up the glance, which is also why a pipe, NO_COLOR and
// the shift log get the words alone. markIndent is the width a mark and its
// space take, so a plain progress line's words line up with a marked one's.
const (
	markSuccess = "✓"
	markError   = "X"
	markWarning = "!"
	markTurn    = "→"
	markAside   = "-"
	markIndent  = "  "
)

// render styles one terminal record. A milestone gets the mark of the
// severity its call site declared, never one derived from the wording — a
// caller that forgets to declare one renders as plain progress, never as
// something it isn't, and every future rewording keeps its mark for free.
// Detail lines (seen only under -verbose) are dimmed as a block, indented
// like progress, so the milestones keep standing out.
func (s styler) render(line string, milestone bool, sev severity) string {
	if !s.on {
		return line
	}
	text, nl, _ := strings.Cut(line, "\n")
	if !milestone {
		return s.dim(markIndent+text) + "\n" + nl
	}
	switch sev {
	case sevSection:
		text = s.wrap("\x1b[1m", text) // bold: the shift's section marks
	case sevError:
		text = s.mark("\x1b[31m", markError, text) // red: the shift lost something here
	case sevSuccess:
		text = s.mark("\x1b[32m", markSuccess, text) // green: forward progress
	case sevWarning:
		text = s.mark("\x1b[33m", markWarning, text) // yellow: needs an eye, not a stop
	case sevTurn:
		text = s.mark("\x1b[36m", markTurn, text) // cyan: the commands colour, since what follows is yours to do
	case sevAside:
		text = s.dim(markAside) + " " + text // dim: done, but nothing shipped
	case sevSettings:
		text = s.dim(text) // dim: the startup preference recap, which brings its own indent
	case sevHint:
		text = s.dim(markIndent + text) // dim, under the milestone it follows
	default:
		text = markIndent + text
	}
	return text + "\n" + nl
}

// mark prefixes text with a coloured mark. The words stay uncoloured.
func (s styler) mark(code, mark, text string) string {
	return s.wrap(code, mark) + " " + text
}

// report renders `status` and `stats`: printPairs and printTable share it,
// styled sparingly in work's own palette. TTY-detected on stdout — printing to
// a terminal and piping are different acts, and pipe output must stay exactly
// what it always was. The zero value renders plain, which is what every
// existing test and every pipe sees.
type report struct {
	style styler
	// tty is stdout being a terminal, apart from style: NO_COLOR turns the
	// colour off, not a layout meant for a person (setup's checklist).
	tty bool
	// links turns PR and issue numbers into OSC 8 links (termlinks.go). Set
	// only at status's dispatch, never by newReport, so no test's result
	// depends on the terminal it runs in.
	links bool
}

// mark prefixes s with mark on a terminal and leaves it alone in a pipe,
// whose words must not change shape under a script reading it.
func (r report) mark(mark, s string) string {
	if !r.tty {
		return s
	}
	return mark + " " + s
}

// sevMark is the mark and colour a severity carries, the same pair work's
// own lines use (styler.render), for the reports that mark a line too.
func sevMark(sev severity) (code, mark string, ok bool) {
	switch sev {
	case sevSuccess:
		return "\x1b[32m", markSuccess, true
	case sevError:
		return "\x1b[31m", markError, true
	case sevWarning:
		return "\x1b[33m", markWarning, true
	}
	return "", "", false
}

// marked prefixes s with sev's coloured mark on a terminal; a pipe gets s
// alone, the same rule mark keeps.
func (r report) marked(sev severity, s string) string {
	code, mark, ok := sevMark(sev)
	if !r.tty || !ok {
		return s
	}
	return r.style.wrap(code, mark) + " " + s
}

// markCell colours the mark a table cell leads with (put there plain by
// mark), for printTableWith's decorate: colour codes added after padding
// never count toward a column's width.
func (r report) markCell(cell string) string {
	for _, sev := range []severity{sevSuccess, sevError, sevWarning} {
		code, mark, _ := sevMark(sev)
		if rest, ok := strings.CutPrefix(cell, mark+" "); ok {
			return r.style.wrap(code, mark) + " " + rest
		}
	}
	return cell
}

func newReport(tty bool) report {
	return report{style: styleFor(tty), tty: tty}
}

// bold marks a section head: a printTable title, and the two report lines
// that aren't printPairs/printTable output at all — the status repo line and
// stats' "run data from …" line — wrapped directly at their call sites.
func (r report) bold(s string) string { return r.style.wrap("\x1b[1m", s) }

// dim marks a printTable header row, the same code narration uses for detail
// lines: present, but not what the eye should land on first.
func (r report) dim(s string) string { return r.style.dim(s) }

// command marks a line meant to be pasted into a shell: cyan, a colour the
// palette gives no other meaning, so it can't read as a warning or a win.
func (r report) command(s string) string { return r.style.wrap("\x1b[36m", s) }

// attentionMarkers are the cell contents worth an eye: a failing check, a
// review still blocking, a park, an unreviewed proposal, or a state nobody
// looked up. Substring match because a cell can carry more than the marker
// alone — checksCell appends the failing checks' names, for one. "proposed"
// belongs beside "parked": needsYou treats curating one and deciding the
// other with the same urgency, so the report should too. setupMissing and
// setupUnknown are setup's own two words for the same two ideas — a failing
// row and one nobody could answer — so its rows highlight on a TTY exactly
// as status's and tidy's already do.
var attentionMarkers = []string{"failing", "changes requested", "parked", "proposed", unknownCell,
	setupMissing, setupUnknown}

// cell styles one printPairs/printTable cell — key or value alike, so a
// "parked" row label gets the same yellow a "not read" value cell does.
// Centralised here rather than decided per call site, which is what lets
// the stats and status renderers pass plain strings and never think about colour.
// Case-blind, so status's sentence-case "Parked" row label still lights up.
func (r report) cell(s string) string {
	lower := strings.ToLower(s)
	for _, m := range attentionMarkers {
		if strings.Contains(lower, m) {
			return r.style.wrap("\x1b[33m", s)
		}
	}
	return s
}

// lineWriter carries a child process's stderr into the narration stream one
// line at a time, so it lands in the shift log stamped and prefixed instead of
// tearing raw and unattributed across whatever else is printing. Written from
// os/exec's copier goroutine alone; emit and the sinks do their own locking
// downstream. u is the ui to narrate into — the dispatch's config.ui.
type lineWriter struct {
	u      *ui
	prefix string
	buf    []byte
}

// maxStderrLine bounds what lineWriter holds while waiting for a newline. A
// child painting \r progress into the pipe never sends one, and — as the
// neighbouring tailWriter's cap already records — a run that logs for hours
// must not be held in memory. A chunk that long is emitted as a line of its
// own instead of waiting.
const maxStderrLine = 64 * 1024

func (w *lineWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			if len(w.buf) > maxStderrLine {
				w.emit(w.buf)
				w.buf = w.buf[:0]
			}
			return len(p), nil
		}
		w.emit(w.buf[:i])
		w.buf = w.buf[i+1:]
	}
}

// flush renders whatever a child left unterminated. Call it after cmd.Wait,
// when the copier is done writing.
func (w *lineWriter) flush() {
	w.emit(w.buf)
	w.buf = nil
}

func (w *lineWriter) emit(line []byte) {
	// A CRLF child's \r would otherwise land in the shift log on every line.
	line = bytes.TrimSuffix(line, []byte("\r"))
	// Blank lines carry nothing worth a timestamp and a prefix.
	if len(bytes.TrimSpace(line)) == 0 {
		return
	}
	w.u.detailf("%s %s", w.prefix, line)
}

// resolveLogDir resolves the -log flag: a directory, or "off". The default
// lives beside the run-data directory, deliberately outside any checkout —
// the skill commits things there, and a transcript must not become
// committable by accident.
func resolveLogDir(spec string) string {
	return resolveDataDir(spec, "logs", "log", "for the shift log")
}
