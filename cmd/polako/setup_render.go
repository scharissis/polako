package main

// How `polako setup` prints its rows (issue #932). A pipe gets the table it
// always had, for scripts and diffs. A terminal gets a checklist: the table's
// detail cells ran to 250 characters and wrapped mid-word at 80 columns, so
// the one missing row was hard to find. Same rows, same exit code; only the
// layout differs.

import (
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

func renderSetup(w io.Writer, rpt report, cfg config, rows []setupRow, next string) {
	header := cfg.repo
	if header == "" {
		header = cfg.dir
	}
	fmt.Fprintf(w, "%s\n", rpt.bold(header))
	if rpt.tty {
		renderSetupChecklist(w, rpt, rows)
	} else {
		tableRows := make([][]string, len(rows))
		for i, r := range rows {
			name := r.name
			if !r.isLabel {
				name = capitalFirst(name)
			}
			tableRows[i] = []string{name, r.status, setupDetail(r)}
		}
		printTable(w, rpt, "setup", []string{"check", "status", "detail"}, tableRows, 3)
	}
	if next != "" {
		writeSetupNext(w, rpt, next)
	}
}

// writeSetupNext prints the report's last line, after a blank one. A pipe
// keeps the bare line; a terminal gets the turn mark, the command in cyan,
// and, under a dry run, a dim line saying what it does.
func writeSetupNext(w io.Writer, rpt report, next string) {
	fmt.Fprintf(w, "\n%s\n", setupNextLine(rpt, next))
	if why := setupNextWhy(next); why != "" && rpt.tty {
		fmt.Fprintln(w, rpt.dim(markIndent+why))
	}
}

// setupNextLine is the report's last line itself.
func setupNextLine(rpt report, next string) string {
	if !rpt.tty {
		return next
	}
	return rpt.style.wrap("\x1b[36m", markTurn) + " Next: " + setupCommands(rpt, strings.TrimPrefix(next, "Next: "))
}

var setupGroups = []string{"Required", "Recommended", "Optional"}

func renderSetupChecklist(w io.Writer, rpt report, rows []setupRow) {
	for _, group := range setupGroups {
		var lines []string
		for _, r := range rows {
			if setupGroup(r) == group {
				lines = append(lines, setupChecklistRow(rpt, r)...)
			}
		}
		if len(lines) == 0 {
			continue
		}
		fmt.Fprintf(w, "\n%s\n", rpt.bold(group))
		for _, l := range lines {
			fmt.Fprintln(w, l)
		}
	}
}

func setupGroup(r setupRow) string {
	switch {
	case r.required:
		return "Required"
	case r.optional:
		return "Optional"
	default:
		return "Recommended"
	}
}

// setupChecklistRow is a row's mark and label, then, unless it's ok, its fix
// on the next line. An ok row's one-word detail (a version, "on", a login)
// stays on its line; a longer one is a note worth its own.
func setupChecklistRow(rpt report, r setupRow) []string {
	label := capitalFirst(r.name)
	if r.isLabel {
		label = r.name + " label"
	}
	first := markIndent + setupMark(rpt, r) + " " + label
	detail := setupDetail(r)
	switch {
	case detail == "":
		return []string{first}
	case r.status == setupOK && !r.warn && !strings.ContainsAny(detail, " \t"):
		return []string{first + "  " + rpt.dim(detail)}
	case r.status == setupOK && !r.warn:
		return []string{first, markIndent + markIndent + dimNote(rpt, detail)}
	default:
		return []string{first, markIndent + markIndent + setupCommands(rpt, detail)}
	}
}

// setupMark is gh's vocabulary again (see the marks in ui.go): ✓ ok, X a
// required row missing, ! a recommended one missing, an ok row with a
// warning, or a check nobody could answer, - an optional one left off.
func setupMark(rpt report, r setupRow) string {
	switch {
	case r.optional && (r.status == setupMissing || setupOff(r)):
		return rpt.dim(markAside)
	case r.status == setupOK && !r.warn:
		return rpt.style.wrap("\x1b[32m", markSuccess)
	case r.status == setupMissing && r.required:
		return rpt.style.wrap("\x1b[31m", markError)
	default:
		return rpt.style.wrap("\x1b[33m", markWarning)
	}
}

// setupOff is a switch row reading plain off — claims, Dependabot, health or
// the stats repo: ok, since a repo is ready without any of them, but not
// something it has, so all get the same - . An off with a hint or a warning
// after it is a warn row instead.
func setupOff(r setupRow) bool {
	switch r.name {
	case claimsRowName, dependabotRowName, healthRowName, statsRepoRowName:
		return r.status == setupOK && r.detail == "off" && !r.warn
	}
	return false
}

// setupCommandWords start a detail that is itself a command to paste.
var setupCommandWords = []string{"gh", "git", "polako", "claude", "go", "npm", "npx"}

// setupCommands colours the commands in a line cyan: the whole line when it
// is one, else each backticked span, whose backticks the colour replaces.
// With colour off the line is left alone, backticks and all.
func setupCommands(rpt report, s string) string {
	if !rpt.style.on {
		return s
	}
	first, _, _ := strings.Cut(s, " ")
	for _, c := range setupCommandWords {
		if first == c {
			return rpt.command(s)
		}
	}
	parts := strings.Split(s, "`")
	if len(parts)%2 == 0 {
		return s // an unpaired backtick: no telling where a command ends
	}
	var b strings.Builder
	for i, p := range parts {
		if i%2 == 1 {
			p = rpt.command(p)
		}
		b.WriteString(p)
	}
	return b.String()
}

// dimNote is an ok row's note: dim, since nothing needs doing, but with
// any backticked command still cyan like every other command here, rather
// than its backticks left showing. Colour off leaves it alone, the way
// setupCommands does.
func dimNote(rpt report, s string) string {
	parts := strings.Split(s, "`")
	if !rpt.style.on || len(parts)%2 == 0 {
		return rpt.dim(s)
	}
	var b strings.Builder
	for i, p := range parts {
		switch {
		case p == "":
		case i%2 == 1:
			b.WriteString(rpt.command(p))
		default:
			b.WriteString(rpt.dim(p))
		}
	}
	return b.String()
}

func setupDetail(r setupRow) string {
	if r.detailAsIs {
		return r.detail
	}
	return capitalFirst(r.detail)
}

// capitalFirst puts a row's name or detail in sentence case for display. The rows
// keep their lowercase words because code matches on them (claimsOffDetail,
// unmarkedGateLabelDetail and the rest); only what prints changes. A line
// that opens with a command, a path, a flag or a name already cased its own
// way is left as it is.
func capitalFirst(s string) string {
	first, _, _ := strings.Cut(s, " ")
	for _, c := range setupCommandWords {
		if first == c {
			return s
		}
	}
	if strings.ContainsAny(first, "./:`\"") {
		return s
	}
	r, size := utf8.DecodeRuneInString(s)
	if !unicode.IsLower(r) {
		return s
	}
	return string(unicode.ToUpper(r)) + s[size:]
}
