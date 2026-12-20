package main

// What kind of bump a Dependabot PR is, read off its title and body for a
// decision only. Neither is ever copied out: both are upstream's text.

import (
	"regexp"
	"strconv"
	"strings"
)

const (
	bumpPatch = "patch"
	bumpMinor = "minor"
	bumpMajor = "major"
)

// bump is what bumpKind read: the largest move among the PR's updates, and
// whether it's a group PR, whose Dependabot commands have to name a
// dependency. unread is a major that is only major because nothing could be
// read: auto mode leaves it to a person rather than ignore it on a guess.
// ignorable is a major `@dependabot ignore this major version` means what it
// says on: read, and its leading number moved. A 0.x minor is major here, but
// to Dependabot its major is 0, so an ignore would drop every 0.x release.
//
// single is one dependency, read: the only PR whose Dependabot commands
// needn't name it, so the only one auto mode ever asks to ignore.
type bump struct {
	kind      string
	grouped   bool
	unread    bool
	ignorable bool
	single    bool
}

var (
	// bumpUpdatesLine is the line Dependabot writes per dependency, single or
	// grouped. Anchored to a line of its own: the release notes below it sit
	// in HTML list items, and their "Bump y from 1 to 2" lines are upstream's
	// own history, not this PR's.
	bumpUpdatesLine = regexp.MustCompile("(?m)^Updates `[^`]+` from (\\S+) to (\\S+?)(?: in \\S+)?\\s*$")
	// bumpAnyUpdate is every such line, read or not: Dependabot has other
	// wordings ("Updates the requirements on …"), and one it can't read
	// has to count as major, not as nothing.
	bumpAnyUpdate = regexp.MustCompile(`(?m)^Updates `)
	// bumpTitle is a single-dependency title, with or without a conventional
	// prefix and an " in /dir" or " in the x group" tail.
	bumpTitle   = regexp.MustCompile(`(?i)\bbump \S+ from (\S+) to (\S+?)(?: in .*)?$`)
	bumpGrouped = regexp.MustCompile(`(?i)\bthe \S+ group\b`)
)

// bumpKind says how big a Dependabot PR's bump is: the largest move among
// the body's Updates lines and the title's own from/to, when it has one.
// Both count, so a stray Updates line in the body can't make a major title
// read as a patch, now that auto mode merges on it. Anything it can't read
// as two dotted version numbers — a sha pin, a wording it doesn't know — is
// major, the kind that asks a person to look.
func bumpKind(title, body string) bump {
	b := bump{kind: bumpMajor, grouped: bumpGrouped.MatchString(title), unread: true}
	body = strings.ReplaceAll(body, "\r\n", "\n")
	pairs := bumpUpdatesLine.FindAllStringSubmatch(body, -1)
	if len(pairs) != len(bumpAnyUpdate.FindAllStringIndex(body, -1)) {
		return b
	}
	// Dependabot also opens ungrouped PRs for several dependencies ("Bump
	// react and @types/react"), one Updates line each; the single-dependency
	// ignore isn't theirs.
	single := !b.grouped && len(pairs) <= 1
	if m := bumpTitle.FindStringSubmatch(strings.TrimSpace(title)); m != nil {
		pairs = append(pairs, m)
	}
	if len(pairs) == 0 {
		return b
	}
	worst := bumpPatch
	for _, p := range pairs {
		if !readableMove(p[1], p[2]) {
			return b
		}
	}
	b.unread, b.single = false, single
	for _, p := range pairs {
		if leadingMoved(p[1], p[2]) {
			b.ignorable = single
			return b
		}
	}
	for _, p := range pairs {
		switch versionMove(p[1], p[2]) {
		case bumpMajor:
			return b
		case bumpMinor:
			worst = bumpMinor
		}
	}
	b.kind = worst
	return b
}

// versionMove compares two versions part by part. Below 1.0 a minor move is
// major: semver lets anything break there.
func versionMove(from, to string) string {
	a, okA := versionParts(from)
	c, okC := versionParts(to)
	if !okA || !okC {
		return bumpMajor
	}
	at := func(v []int, i int) int {
		if i < len(v) {
			return v[i]
		}
		return 0
	}
	switch {
	case at(a, 0) != at(c, 0):
		return bumpMajor
	case at(a, 1) != at(c, 1):
		if at(a, 0) == 0 {
			return bumpMajor
		}
		return bumpMinor
	}
	return bumpPatch
}

// leadingMoved is a move in the first version number, on a pair
// readableMove already read.
func leadingMoved(from, to string) bool {
	a, _ := versionParts(from)
	c, _ := versionParts(to)
	return a[0] != c[0]
}

// readableMove is both ends of an update read as version numbers.
func readableMove(from, to string) bool {
	_, okA := versionParts(from)
	_, okC := versionParts(to)
	return okA && okC
}

// versionParts reads "v1.2.3" as [1 2 3]. A pre-release or build tail on the
// last part is dropped; any other non-number fails.
func versionParts(v string) ([]int, bool) {
	v = strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	if v == "" {
		return nil, false
	}
	var out []int
	for _, s := range strings.Split(v, ".") {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			return nil, false
		}
		out = append(out, n)
	}
	return out, true
}
