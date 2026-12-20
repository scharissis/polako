package main

// The queue block's rows, and how each one stays on a line. A row names its
// issues with their titles while that fits statusWidth. Past it, the row says
// the same with numbers alone: issues filed back to back with the same note
// fold into a range, their quiet spans fold into the longest, and what still
// won't fit is counted rather than listed. A plan run files twenty issues in
// a minute, and with a title and a span each they made one line of 1,500
// characters. -json never sees any of this.

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// statusRow is one row of the queue block. value is the row in full, and the
// text report gives each open issue in it its title. short, when set, is the
// row with numbers alone in at most room columns, for when value with its
// titles won't fit; the Next row's is its own words without the title.
type statusRow struct {
	label string
	value string
	short func(room int) string
}

// rowRef is one issue on a row and what its brackets say. note stays in the
// short form ("opus, high", "budget", "behind #23"); quiet is a span, given
// per issue only in full.
type rowRef struct {
	n        int
	note     string
	quiet    time.Duration
	hasQuiet bool
}

// issuesRow is a row of refs: "3 issues — #14 (opus, high), #19, #23", then
// suffix, which both forms keep.
func issuesRow(label string, refs []rowRef, suffix string) statusRow {
	return statusRow{
		label: label,
		value: plural(len(refs), "issue") + " — " + fullRefs(refs) + suffix,
		short: func(room int) string { return shortRefs(refs, room-utf8.RuneCountInString(suffix)) + suffix },
	}
}

func fullRefs(refs []rowRef) string {
	out := make([]string, len(refs))
	for i, r := range refs {
		var notes []string
		if r.note != "" {
			notes = append(notes, r.note)
		}
		if r.hasQuiet {
			notes = append(notes, quietText(r.quiet))
		}
		out[i] = "#" + strconv.Itoa(r.n)
		if len(notes) > 0 {
			out[i] += " (" + strings.Join(notes, ", ") + ")"
		}
	}
	return strings.Join(out, ", ")
}

// quietText is a span as a row shows it: to the minute, since the seconds on
// an issue that has sat for an hour are noise.
func quietText(d time.Duration) string { return "quiet " + medianDur(d) }

// shortRefs is refs in at most room columns: "21 issues, quiet up to 2h24m —
// #1000–#1014, #1030–#1035". Refs are in ascending order, as every queue
// keeps them. The first shortKept parts always show, so only a long row
// loses its tail to a count: three containers a few columns over keep all
// three.
func shortRefs(refs []rowRef, room int) string {
	type part struct {
		text string
		size int
	}
	var parts []part
	for i := 0; i < len(refs); {
		j := i
		for j+1 < len(refs) && refs[j+1].n == refs[j].n+1 && refs[j+1].note == refs[i].note {
			j++
		}
		text := "#" + strconv.Itoa(refs[i].n)
		if j > i {
			text += "–#" + strconv.Itoa(refs[j].n)
		}
		if refs[i].note != "" {
			text += " (" + refs[i].note + ")"
		}
		parts = append(parts, part{text, j - i + 1})
		i = j + 1
	}
	out := plural(len(refs), "issue") + quietSummary(refs) + " — "
	shown := 0
	for i, p := range parts {
		next := out
		if i > 0 {
			next += ", "
		}
		next += p.text
		// Room kept for the count that ends the row if the part after this
		// one won't fit, so stopping there never overruns.
		tail := ""
		if rest := len(refs) - shown - p.size; rest > 0 {
			tail = moreText(rest)
		}
		if i >= shortKept && utf8.RuneCountInString(next+tail) > room {
			return out + moreText(len(refs)-shown)
		}
		out = next
		shown += p.size
	}
	return out
}

// shortKept is how many parts a short row shows before it may count the
// rest.
const shortKept = 3

func moreText(n int) string { return fmt.Sprintf(" and %d more", n) }

// quietSummary is the spans a short row folds into one: ", quiet 3d" when
// every issue's reads the same, ", quiet up to 3d" when they differ, and ""
// when none has one.
func quietSummary(refs []rowRef) string {
	var lo, hi time.Duration
	seen := false
	for _, r := range refs {
		if !r.hasQuiet {
			continue
		}
		if !seen || r.quiet < lo {
			lo = r.quiet
		}
		if !seen || r.quiet > hi {
			hi = r.quiet
		}
		seen = true
	}
	switch {
	case !seen:
		return ""
	case quietText(lo) == quietText(hi):
		return ", " + quietText(hi)
	default:
		return ", quiet up to " + medianDur(hi)
	}
}

// printQueueRows prints the queue block: labels aligned, and each value whole
// with titles when it fits statusWidth, else its short form. The colour is
// decided on the bare words before titles go in: a title is anyone's to
// write, and "Fix failing test" must not turn a ready row yellow.
func printQueueRows(w io.Writer, rpt report, text statusText, rows []statusRow) {
	width := 0
	for _, r := range rows {
		width = max(width, len(r.label))
	}
	room := statusWidth - 2 - width - 2
	for _, r := range rows {
		value, decorate := sentence(r.value), text.refs
		if text.width(value) > room && r.short != nil {
			value, decorate = sentence(r.short(room)), text.numbers
		}
		label := rpt.cell(fmt.Sprintf("%-*s", width, sentence(r.label)))
		fmt.Fprintf(w, "  %s  %s\n", label, decorate(rpt.cell(value)))
	}
}
