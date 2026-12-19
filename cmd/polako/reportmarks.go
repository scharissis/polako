package main

import "strings"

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

// markFirst colours the mark a table's first column leads with.
func markFirst(rpt report) func(row, col int, cell string) string {
	return func(_, col int, cell string) string {
		if col != 0 {
			return cell
		}
		return rpt.markCell(cell)
	}
}
