package main

// How `polako update` prints. One report shape for -check and a real run:
// a line naming the newest release, one row per half, then what's left for
// you. A row's mark says where that half stands (✓ current or just updated,
// ! behind or needing a fix, - not update's to manage), and a real run
// rewrites a row in place once its commands finish, so a slow `go install`
// shows what it's doing instead of nothing. The commands a real run would
// run sit under the row only under -check: there they're the by-hand
// recipe, on a real run they're noise.

import (
	"fmt"
	"io"
	"strings"
)

// updateHalf is one half's row in each form update can print it: as planned,
// while it runs, and once it ran.
type updateHalf struct {
	name   string // "Plugin" or "Binary"; same width, so the rows line up
	sev    severity
	text   string
	detail []string // lines under the row; a whole command, or prose with `commands` in it
	// current is the half already on the newest release, the one state
	// that lets the whole report shrink to one line.
	current bool
	// from is the release this half is on when it's behind, for the
	// what's-new line. "" when it carries none.
	from string
	// action is a real run having something to run for this half; doing,
	// doneSev, doneText and doneDetail only mean anything with it.
	action     bool
	doing      string
	doneSev    severity
	doneText   string
	doneDetail []string
}

// moving fills in a half that differs from the release: its row as planned,
// while it runs and once it ran. A copy newer than the release is moved back
// rather than skipped — a reverted publish (docs/releasing.md) has to reach
// the machines that took it — and has no what's-new to link, so no from.
func (h *updateHalf) moving(current, published string) {
	h.sev, h.action, h.doneSev = sevWarning, true, sevSuccess
	if newerRelease(current, published) {
		h.text = fmt.Sprintf("%s, newer than the release, can move back to %s", current, published)
		h.doing = "moving back to " + published
		h.doneText = fmt.Sprintf("moved back %s → %s", current, published)
		return
	}
	h.from = current
	h.text = fmt.Sprintf("%s, can update to %s", current, published)
	h.doing = "updating to " + published
	h.doneText = fmt.Sprintf("updated %s → %s", current, published)
}

// newerRelease is whether a names a release strictly after b.
func newerRelease(a, b string) bool {
	_, ap, aok := releaseVersion(a)
	_, bp, bok := releaseVersion(b)
	return aok && bok && semverLess(bp, ap)
}

// updateRun runs one half's commands: applyPlugin or a binary apply in
// production, a no-op for the docs' sample.
type updateRun func(h updateHalf) error

// runningShiftLine answers what an update does to a shift already running. A
// run that moved something says it, one whose binary half failed included.
const runningShiftLine = "A shift that's already running finishes on the version it started with."

// writeUpdate prints the report and, unless check, runs each half that has
// something to run, in order: the plugin first, so a failed plugin update
// leaves the binary where it was and the two still match. It stops at the
// first failure and returns it; the caller turns it into the refusal.
func writeUpdate(w io.Writer, rpt report, published string, check bool, halves []updateHalf, run updateRun) error {
	if allCurrent(halves) {
		fmt.Fprintln(w, rpt.marked(sevSuccess,
			fmt.Sprintf("Up to date: the plugin and the binary are on %s, the newest release", published)))
		return nil
	}
	fmt.Fprintf(w, "%s\n\n", rpt.bold(fmt.Sprintf("polako %s is the newest release", published)))
	moved := false
	for _, h := range halves {
		if !h.action || check {
			writeUpdateRow(w, rpt, h.sev, h.name, h.text, h.detail)
			continue
		}
		moved = true
		live := rpt.tty && rpt.style.on
		if live {
			// No newline: the finished row overwrites it. Short enough never
			// to wrap, which is what lets \r find the start of it again.
			fmt.Fprint(w, rpt.dim(markIndent+h.name+"  "+h.doing+"…"))
		}
		err := run(h)
		if live {
			fmt.Fprint(w, "\r\x1b[2K")
		}
		if err != nil {
			return err
		}
		writeUpdateRow(w, rpt, h.doneSev, h.name, h.doneText, h.doneDetail)
	}
	if next := updateNext(halves, check); next != "" {
		fmt.Fprintf(w, "\n%s\n", setupNextLine(rpt, "Next: "+next))
	} else {
		fmt.Fprintln(w)
	}
	indent := ""
	if rpt.tty {
		indent = markIndent
	}
	if moved {
		fmt.Fprintln(w, indent+runningShiftLine)
	}
	if from := oldestBehind(halves); from != "" {
		fmt.Fprintf(w, "%sWhat's new since %s: %s\n", indent, from, changelogURL(published))
	}
	return nil
}

func allCurrent(halves []updateHalf) bool {
	for _, h := range halves {
		if !h.current {
			return false
		}
	}
	return true
}

// writeUpdateRow is one row and its detail. A pipe gets no mark and no
// colour, and the words line up the same either way.
func writeUpdateRow(w io.Writer, rpt report, sev severity, name, text string, detail []string) {
	line := name + "  " + text
	under := markIndent
	if rpt.tty {
		under = markIndent + markIndent
		if sev == sevAside {
			line = rpt.dim(markAside) + " " + line
		} else {
			line = rpt.marked(sev, line)
		}
	}
	fmt.Fprintln(w, line)
	for _, d := range detail {
		fmt.Fprintln(w, under+setupCommands(rpt, d))
	}
}

// updateNext is the one thing left for you, or "". A check that found work
// needs the real run; a missing plugin needs installing. Nothing else does:
// every other row's fix sits under it already. A real run that moved the
// plugin needs nothing either: the next polako command loads the new copy,
// and a shift already running keeps its own (pluginpin.go). Only a Claude Code session already open keeps
// the old one, and docs/install.md says so rather than every run.
func updateNext(halves []updateHalf, check bool) string {
	if check {
		var todo []string
		for _, h := range halves {
			if h.action {
				todo = append(todo, "the "+strings.ToLower(h.name))
			}
		}
		switch len(todo) {
		case 1:
			return "run `polako update` to update " + todo[0]
		case 2:
			return "run `polako update` to update both"
		}
	}
	for _, h := range halves {
		if h.name == "Plugin" && h.text == pluginNotInstalledText {
			return "install the plugin with the two commands above"
		}
	}
	return ""
}

// oldestBehind is the oldest release a behind half is on, for the
// what's-new line: the changelog from there up is what this update brings.
func oldestBehind(halves []updateHalf) string {
	oldest := ""
	var oldestParts [3]int
	for _, h := range halves {
		if h.from == "" {
			continue
		}
		parts, err := parseSemver(h.from)
		if err != nil {
			continue
		}
		if oldest == "" || semverLess(parts, oldestParts) {
			oldest, oldestParts = h.from, parts
		}
	}
	return oldest
}

// changelogURL is CHANGELOG.md at the release's own tag: newest first, so
// it reads down to the release you were on, however many you skipped. Each
// section there is also that release's GitHub release notes.
func changelogURL(published string) string {
	return fmt.Sprintf("https://github.com/%s/blob/v%s/CHANGELOG.md", updateRepo, published)
}
