package main

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// findingKinds is every lens review-health looks through and the kinds of
// finding each one files. SKILL.md carries the same table, and a test holds
// the two equal. An epic can come out of any lens, so findingEpic is a kind of
// all of them.
var findingKinds = map[string][]string{
	"shape":    {"split", "share", "drop", "gate", "bug"},
	"prompts":  {"pattern"},
	"docs":     {"contradicted", "sample", "repeated", "misplaced"},
	"history":  {"untested"},
	"deadcode": {"unreached", "test-only"},
}

const findingEpic = "epic"

// findingWholeFile is the kinds that may leave the name out, since each can be
// about a whole file and the path alone then tells two apart. The skill still
// names one that is about less, or more, than its file. Any other kind can turn
// up twice in a file, and without a name both would read as one finding.
var findingWholeFile = []string{"split", findingEpic, "untested", "unreached", "test-only"}

// findingMarker is the hidden line above a health proposal's footer: which
// lens filed it, what kind of finding it is, and what it's about. Two issues
// with equal markers are the same finding.
type findingMarker struct {
	lens string
	kind string
	path string
	name string
}

// String is the marker as the skill writes it, without the comment around it.
func (m findingMarker) String() string {
	s := m.lens + "/" + m.kind + "/" + m.path
	if m.name != "" {
		s += ":" + m.name
	}
	return s
}

// findingMarkerRe is a whole marker line, the same rule itemMarkerRe has.
var findingMarkerRe = regexp.MustCompile(`^<!--\s*polako:finding=([a-z]+)/([a-z-]+)/(.+?)\s*-->$`)

// findingLineRe is a line number where the name goes. It moves with every
// edit above it, so one finding would get a new marker each run.
var findingLineRe = regexp.MustCompile(`^\d+(-\d+)?(:\S|$)`)

// healthFooterNext reports whether the first line with anything on it is the
// health footer.
func healthFooterNext(lines []mdLine) bool {
	for _, l := range lines {
		if strings.TrimSpace(l.text) != "" {
			return strings.HasPrefix(l.text, healthFooterPrefix)
		}
	}
	return false
}

// parseFindingMarker reads an issue body's marker. False, never an error, for
// one that has none: every issue health filed before the marker, and any a
// curator edited it out of. A lens or kind this binary doesn't know reads the
// same way, since a newer skill's word can't be counted under any lens here.
//
// Only a line that is the marker and nothing else counts, as in
// parseItemMarkers. The last one wins, since the marker sits above the footer
// and a body that shows another issue's does it earlier. A fence doesn't hide
// the one directly above the footer: a prompt finding quotes its new text in a
// fence, and one opened on a bullet, or around text with fences of its own,
// leaves scanMarkdown calling everything below it fenced.
func parseFindingMarker(body string) (findingMarker, bool) {
	lines := scanMarkdown(body)
	var m []string
	for i, l := range lines {
		if indentOf(l.text) > 3 || l.fenced && !healthFooterNext(lines[i+1:]) {
			continue
		}
		if found := findingMarkerRe.FindStringSubmatch(strings.TrimSpace(l.text)); found != nil {
			m = found
		}
	}
	if m == nil {
		return findingMarker{}, false
	}
	// A heading or function name reads the same with its backticks or without.
	subject := strings.ReplaceAll(m[3], "`", "")
	if strings.Contains(subject, "-->") {
		return findingMarker{}, false
	}
	lens, kind := m[1], m[2]
	kinds, known := findingKinds[lens]
	if !known || kind != findingEpic && !slices.Contains(kinds, kind) {
		return findingMarker{}, false
	}
	file, name, _ := strings.Cut(subject, ":")
	name = strings.TrimSpace(name)
	if file = strings.TrimSpace(file); file == "" || findingLineRe.MatchString(name) {
		return findingMarker{}, false
	}
	// A run on Windows may write the path its own way.
	file = path.Clean(strings.ReplaceAll(file, `\`, "/"))
	// "./ a.go" cleans to " a.go", which would read back as another path.
	if strings.TrimSpace(file) != file {
		return findingMarker{}, false
	}
	if name == "" && !slices.Contains(findingWholeFile, kind) {
		return findingMarker{}, false
	}
	return findingMarker{lens: lens, kind: kind, path: file, name: name}, true
}
