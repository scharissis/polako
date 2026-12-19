package main

// The README is a landing page: what polako is, a picture, install, a first
// run, and links to the page that owns each detail. Left alone it grows by a
// sentence per feature and nothing takes one out — it reached 449 lines and
// eighteen sections that way — and docsBudget's 500 lines left it room to
// keep going. So its shape is pinned here, the same way docsbudget_test.go
// pins the pages: a gate that doesn't depend on anyone remembering.

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// readmeOutline is the README's `##` headings, in order. A new section is a
// change to this list, which a reviewer sees; most new detail belongs on the
// docs page that owns it instead, linked from "Learn more".
var readmeOutline = []string{
	"Install",
	"Get started",
	"Commands",
	"Filling the backlog",
	"Ground rules",
	"What it costs",
	"What it won't do",
	"Learn more",
	"License",
}

// The README's budget. Same rule as docsDebt: these numbers only go down. A
// change that needs more room moves something to a docs page instead.
const (
	readmeMaxLines = 150
	readmeMaxWords = 1000
)

func TestReadmeKeepsItsOutline(t *testing.T) {
	t.Parallel()
	var got []string
	for _, m := range regexp.MustCompile(`(?m)^## (.+)$`).FindAllStringSubmatch(readRepoFile(t, "README.md"), -1) {
		got = append(got, m[1])
	}
	if !slices.Equal(got, readmeOutline) {
		t.Errorf("README.md's sections are %q, want %q — put the new detail on the docs page that owns it, or change readmeOutline on purpose",
			got, readmeOutline)
	}
}

func TestReadmeStaysWithinBudget(t *testing.T) {
	t.Parallel()
	readme := readRepoFile(t, "README.md")
	if lines := countRepoFileLines(t, "README.md"); lines > readmeMaxLines {
		t.Errorf("README.md is %d lines, over its %d — move detail to the docs page that owns it; the budget only goes down",
			lines, readmeMaxLines)
	}
	if words := len(strings.Fields(readme)); words > readmeMaxWords {
		t.Errorf("README.md is %d words, over its %d — move detail to the docs page that owns it; the budget only goes down",
			words, readmeMaxWords)
	}
}

// readmeFirstSentence is the README's first prose paragraph up to its first
// period, skipping the title, badges and any HTML before it. start-release.yml
// reads it the same way, with awk, to check the live About text — change one,
// change both.
func readmeFirstSentence(readme string) string {
	var para []string
	for _, line := range strings.Split(readme, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			if len(para) > 0 {
				break
			}
			continue
		}
		if len(para) == 0 && strings.ContainsAny(line[:1], "#[<!") {
			continue
		}
		para = append(para, line)
	}
	first, _, _ := strings.Cut(strings.Join(para, " "), ".")
	return first + "."
}

// The About text is the README's first sentence, applied by hand from
// releasing.md's command. A README edit that skips the command leaves the
// next person to copy it applying a stale description.
func TestAboutTextIsTheReadmesFirstSentence(t *testing.T) {
	t.Parallel()
	want := readmeFirstSentence(readRepoFile(t, "README.md"))
	if want == "." {
		t.Fatal("found no prose paragraph in README.md — readmeFirstSentence broke, or the README lost its opening")
	}
	m := regexp.MustCompile(`--description "([^"]*)"`).FindStringSubmatch(readRepoFile(t, "docs", "releasing.md"))
	if m == nil {
		t.Fatal(`docs/releasing.md has no --description "…" in its gh repo edit command`)
	}
	if m[1] != want {
		t.Errorf("docs/releasing.md's About text is %q, want README.md's first sentence %q — update the command, then run it", m[1], want)
	}
}

// The loop diagram is drawn by hand, once per theme. An edit to one that
// skips the other would show light-mode and dark-mode readers different
// words, so the two must say the same thing in the same order.
func TestLoopDiagramThemesSayTheSameThing(t *testing.T) {
	t.Parallel()
	text := regexp.MustCompile(`<text[^>]*>([^<]*)</text>`)
	words := func(name string) []string {
		var out []string
		for _, m := range text.FindAllStringSubmatch(readRepoFile(t, "docs", "assets", name), -1) {
			out = append(out, m[1])
		}
		return out
	}
	light, dark := words("loop-light.svg"), words("loop-dark.svg")
	if len(light) == 0 {
		t.Fatal("found no <text> in loop-light.svg — the matcher broke, or the diagram lost its words")
	}
	if !slices.Equal(light, dark) {
		t.Errorf("loop-light.svg and loop-dark.svg say different things — change both:\nlight: %q\ndark:  %q", light, dark)
	}
}
