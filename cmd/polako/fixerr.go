package main

// A refusal that ends in the fix (issue #930). The plain sentence each one has
// always printed stays its Error(), so a pipe, the shift log, errors.Is and
// every test that matched the old wording see no change. Only a terminal gets
// the block: a short headline under the error mark, the reason, then each fix
// as a few words and one command to paste.

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// fixError is a refusal with its fixes spelled out. plain is the one-line
// sentence; everything else is only ever rendered on a TTY.
type fixError struct {
	plain    string
	headline string // what's wrong, sentence case, under 70 characters
	reason   string
	fixes    []fixStep
	docs     string // a docs page, repo-relative; "" for none
	cause    error  // what Unwrap returns, so errors.Is still sees through
	// said labels a cause worth showing ("gh said"); "" keeps it off the
	// block. A gh error can run on for a screen, so only its first line shows.
	said string
}

// fixStep is one way out: a few words, then one command.
type fixStep struct{ say, cmd string }

func (e *fixError) Error() string          { return e.plain }
func (e *fixError) Unwrap() error          { return e.cause }
func (e *fixError) refusalView() *fixError { return e }

// fixer is what the renderer looks for in an error chain. An error type
// other code already matches with errors.As (queueOverlap) implements it
// rather than becoming a *fixError, so that match keeps working.
type fixer interface {
	error
	refusalView() *fixError
}

// asRefusal finds the fixError in err's chain, if there is one.
func asRefusal(err error) (*fixError, bool) {
	var r fixer
	if !errors.As(err, &r) {
		return nil, false
	}
	return r.refusalView(), true
}

// lines renders the block below the headline: reason, fixes with their
// commands lined up and cyan, the cause's first line, the docs page.
func (e *fixError) lines(s styler) []string {
	var out []string
	if e.reason != "" {
		out = append(out, e.reason)
	}
	width := 0
	for _, f := range e.fixes {
		width = max(width, utf8.RuneCountInString(f.say)+1)
	}
	for _, f := range e.fixes {
		label := f.say + ":"
		pad := strings.Repeat(" ", width-utf8.RuneCountInString(label)+2)
		out = append(out, label+pad+s.wrap("\x1b[36m", f.cmd))
	}
	if e.said != "" && e.cause != nil {
		first, _, _ := strings.Cut(strings.TrimSpace(e.cause.Error()), "\n")
		out = append(out, s.dim(e.said+": "+first))
	}
	if e.docs != "" {
		out = append(out, "More: "+e.docs)
	}
	return out
}

// refuse narrates the error a verb stops on: prefix and err as one error
// line, the way it has always read — unless this ui is a TTY and err carries
// a refusal. Then the terminal gets the block, and the shift log still gets
// the plain line. The block drops the prefix: its headline says it better.
func (u *ui) refuse(prefix string, err error) {
	fe, ok := asRefusal(err)
	if !ok || !u.tty {
		u.narrate(sevError, "%s: %v", prefix, err)
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	now := time.Now()
	var b strings.Builder
	b.WriteString(u.termStamp(now, sevError) + u.style.render(fe.headline+"\n", true, sevError))
	for _, l := range fe.lines(u.style) {
		b.WriteString(u.termStamp(now, sevHint) + markIndent + l + "\n")
	}
	u.liveWrite(b.String())
	u.lastTerm.Store(now.UnixNano())
	if u.file != nil {
		_, _ = fmt.Fprintf(u.file, "%s%s: %v\n", now.Format(stampLayout), prefix, err)
	}
}

// writeRefusal renders a refusal straight to w with no stamp — for the verb
// errors, which print before any ui is set up. tty picks the block over the
// plain sentence.
func writeRefusal(w io.Writer, tty bool, e *fixError) {
	if !tty {
		fmt.Fprintln(w, e.plain)
		return
	}
	s := styleFor(true)
	fmt.Fprint(w, s.render(e.headline+"\n", true, sevError))
	for _, l := range e.lines(s) {
		fmt.Fprintln(w, markIndent+l)
	}
}

// polakoCmd is the command a fix reruns: config.verb, or work when unset.
func polakoCmd(verb string) string {
	if verb == "" {
		verb = "work"
	}
	return "polako " + verb
}

// sentenceCase reports whether a headline reads as a sentence: a capital
// first letter, and no later word capitalised like a title ("Public Repo").
// A word with a capital past its first letter (GitHub) or none lowercase
// (PATH) is a name, not title case.
func sentenceCase(s string) bool {
	words := strings.Fields(s)
	if len(words) == 0 {
		return false
	}
	first, _ := utf8.DecodeRuneInString(words[0])
	if !unicode.IsUpper(first) {
		return false
	}
	for _, w := range words[1:] {
		r, size := utf8.DecodeRuneInString(w)
		if !unicode.IsUpper(r) {
			continue
		}
		rest := w[size:]
		if rest != "" && strings.ToLower(rest) == rest && strings.IndexFunc(rest, unicode.IsLetter) >= 0 {
			return false
		}
	}
	return !strings.HasSuffix(s, ".")
}
