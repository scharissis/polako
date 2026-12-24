package main

import (
	"slices"
	"strings"
	"testing"
)

func TestParsePlanFooter(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		body string
		want planFooter
		ok   bool
	}{
		{
			name: "template line as shipped",
			body: "## Summary\nblah\n\nProposed by polako plan from docs/VISION.md @ 1a2b3c4 — edit freely; remove the `proposed` label to queue it.\n",
			want: planFooter{doc: "docs/VISION.md", sha: "1a2b3c4"},
			ok:   true,
		},
		{
			name: "nested plan path",
			body: "Proposed by polako plan from docs/designs/plan-conventions.md @ fdfedcb — edit freely; remove the `proposed` label to queue it.\n",
			want: planFooter{doc: "docs/designs/plan-conventions.md", sha: "fdfedcb"},
			ok:   true,
		},
		{
			name: "edited tail",
			body: "Proposed by polako plan from docs/designs/foo.md @ abc1234 — reviewed by Sam, ready to go\n",
			want: planFooter{doc: "docs/designs/foo.md", sha: "abc1234"},
			ok:   true,
		},
		{
			name: "tail with plain hyphen",
			body: "Proposed by polako plan from docs/designs/foo.md @ abc1234 - edit freely\n",
			want: planFooter{doc: "docs/designs/foo.md", sha: "abc1234"},
			ok:   true,
		},
		{
			name: "missing sha, tail kept",
			body: "Proposed by polako plan from docs/designs/foo.md — edit freely; remove the `proposed` label to queue it.\n",
			want: planFooter{doc: "docs/designs/foo.md"},
			ok:   true,
		},
		{
			name: "missing sha, no tail",
			body: "Proposed by polako plan from docs/designs/foo.md\n",
			want: planFooter{doc: "docs/designs/foo.md"},
			ok:   true,
		},
		{
			name: "tail separator removed but tail kept",
			body: "Proposed by polako plan from docs/designs/foo.md @ abc1234 edit freely now\n",
			want: planFooter{doc: "docs/designs/foo.md", sha: "abc1234"},
			ok:   true,
		},
		{
			name: "extra lines below the footer",
			body: "Proposed by polako plan from docs/designs/foo.md @ abc1234 — edit freely\n\nPS added a note after the footer\n",
			want: planFooter{doc: "docs/designs/foo.md", sha: "abc1234"},
			ok:   true,
		},
		{
			name: "footer not the last line, indented",
			body: "    Proposed by polako plan from docs/designs/foo.md @ abc1234 — edit freely\nmore prose\n",
			want: planFooter{doc: "docs/designs/foo.md", sha: "abc1234"},
			ok:   true,
		},
		{
			name: "quoted earlier footer then the real one",
			body: "> Proposed by polako plan from docs/designs/old.md @ 0000000 — edit freely\n\nThis supersedes it.\n\nProposed by polako plan from docs/designs/new.md @ 1111111 — edit freely\n",
			want: planFooter{doc: "docs/designs/new.md", sha: "1111111"},
			ok:   true,
		},
		{
			name: "only a quoted footer is still a footer",
			body: "> Proposed by polako plan from docs/designs/old.md @ 0000000 — edit freely\n",
			want: planFooter{doc: "docs/designs/old.md", sha: "0000000"},
			ok:   true,
		},
		{
			name: "no footer",
			body: "## Summary\n\nJust a hand-filed issue with no footer at all.\n",
			ok:   false,
		},
		{
			name: "empty body",
			body: "",
			ok:   false,
		},
		{
			name: "prose mention mid-sentence does not parse",
			body: "The footer reads `Proposed by polako plan from <doc> @ <sha>` and nothing reads it yet.\n",
			ok:   false,
		},
		{
			name: "phrase present but nothing after it",
			body: "Proposed by polako plan from \n",
			ok:   false,
		},
		{
			name: "line-initial prose, not a path",
			body: "Proposed by polako plan from an earlier version of this document — see the old issue for details.\n",
			ok:   false,
		},
		{
			name: "last matching line is prose despite an earlier valid one",
			body: "Proposed by polako plan from docs/designs/foo.md @ abc1234 — edit freely\n\n" +
				"Proposed by polako plan from an unrelated earlier attempt at this issue\n",
			ok: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parsePlanFooter(tc.body)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v (got %+v)", ok, tc.ok, got)
			}
			if ok && got != tc.want {
				t.Errorf("parsePlanFooter() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// parkFooter and parseParkFooter are two sides of the same contract as
// planFooter/parsePlanFooter — issue #432: parkIssue writes the footer,
// unpark and status (not yet built) read it back.
func TestParkFooterRoundTrips(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		entries []string
		want    string
	}{
		{name: "no entries, no footer", entries: nil, want: ""},
		{name: "one entry", entries: []string{"Bash(echo:*)"}, want: "Refused: Bash(echo:*)"},
		{
			name:    "several entries, comma joined",
			entries: []string{"Bash(echo:*)", "Bash(ssh:*)"},
			want:    "Refused: Bash(echo:*), Bash(ssh:*)",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := parkFooter(tc.entries); got != tc.want {
				t.Errorf("parkFooter(%v) = %q, want %q", tc.entries, got, tc.want)
			}
			if tc.want == "" {
				return
			}
			body := "**polako parked this issue.** some reason.\n\n" + tc.want
			gotEntries, ok := parseParkFooter(body)
			if !ok || !slices.Equal(gotEntries, tc.entries) {
				t.Errorf("parseParkFooter(%q) = (%v, %v), want (%v, true)", body, gotEntries, ok, tc.entries)
			}
		})
	}
}

func TestParseParkFooter(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		body string
		want []string
		ok   bool
	}{
		{name: "no footer", body: "**polako parked this issue.** the run completed without opening a PR.", ok: false},
		{name: "empty body", body: "", ok: false},
		{
			name: "footer not the last line",
			body: "**polako parked this issue.** ...\n\nRefused: Bash(echo:*)\n\n" +
				"Nothing will run on it again until needs-human is removed.\n",
			want: []string{"Bash(echo:*)"},
			ok:   true,
		},
		{
			name: "quoted earlier footer then the real one",
			body: "> Refused: Bash(old:*)\n\nThis supersedes it.\n\nRefused: Bash(echo:*), Bash(ssh:*)\n",
			want: []string{"Bash(echo:*)", "Bash(ssh:*)"},
			ok:   true,
		},
		{name: "phrase present but nothing after it", body: "Refused: \n", ok: false},
		{
			name: "prose mention mid-sentence does not parse",
			body: "The comment ends `Refused: <entry>` when polako can derive one.\n",
			ok:   false,
		},
		{
			name: "Refused still found with a Park: category line after it",
			body: "**polako parked this issue.** ...\n\nRefused: Bash(echo:*)\nPark: permission_refused\n",
			want: []string{"Bash(echo:*)"},
			ok:   true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := parseParkFooter(tc.body)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v (got %v)", ok, tc.ok, got)
			}
			if ok && !slices.Equal(got, tc.want) {
				t.Errorf("parseParkFooter() = %v, want %v", got, tc.want)
			}
		})
	}
}

// parkCategoryFooter and parseParkCategory are two sides of the same
// contract as parkFooter/parseParkFooter — issue #530: parkIssue writes the
// footer, unpark reads it back.
func TestParkCategoryFooterRoundTrips(t *testing.T) {
	t.Parallel()
	for _, category := range parkReasonOrder {
		category := category
		t.Run(category, func(t *testing.T) {
			t.Parallel()
			got := parkCategoryFooter(category)
			want := "Park: " + category
			if got != want {
				t.Errorf("parkCategoryFooter(%q) = %q, want %q", category, got, want)
			}
			body := "**polako parked this issue.** some reason.\n\n" + got
			if gotCategory := parseParkCategory(body); gotCategory != category {
				t.Errorf("parseParkCategory(%q) = %q, want %q", body, gotCategory, category)
			}
		})
	}
}

func TestParseParkCategory(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		body string
		want string
	}{
		{name: "no footer", body: "**polako parked this issue.** the run completed without opening a PR.", want: ""},
		{name: "empty body", body: "", want: ""},
		{name: "known category", body: "**polako parked this issue.** ...\n\nPark: budget\n", want: "budget"},
		{name: "unknown round-trips as itself", body: "Park: unknown\n", want: "unknown"},
		{
			name: "forged category not in parkReasonOrder parses as none",
			body: "**polako parked this issue.** ...\n\nPark: opus\n",
			want: "",
		},
		{
			name: "after a Refused: entries line",
			body: "**polako parked this issue.** ...\n\nRefused: Bash(echo:*)\nPark: permission_refused\n",
			want: "permission_refused",
		},
		{
			name: "quoted earlier footer then the real one",
			body: "> Park: budget\n\nThis supersedes it.\n\nPark: auth\n",
			want: "auth",
		},
		{
			name: "prose mention mid-sentence does not parse",
			body: "The comment ends `Park: <category>` when polako can classify it.\n",
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := parseParkCategory(tc.body); got != tc.want {
				t.Errorf("parseParkCategory(%q) = %q, want %q", tc.body, got, tc.want)
			}
		})
	}
}

// TestParkCommentBodyCategoryFooter pins parkCommentBody's placement of the
// Park: line — on its own for a budget park (no -add-tools entries), after
// Refused: for a permission park.
func TestParkCommentBodyCategoryFooter(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		entries  []string
		category string
		want     string
	}{
		{name: "budget park, no entries", entries: nil, category: parkBudget, want: "Park: budget"},
		{
			name:     "permission park, entries after Refused:",
			entries:  []string{"Bash(echo:*)"},
			category: parkPermission,
			want:     "Refused: Bash(echo:*)\nPark: permission_refused",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body := parkCommentBody(16, "some reason", "", tc.entries, tc.category)
			if !strings.HasSuffix(body, tc.want) {
				t.Errorf("parkCommentBody(...) = %q, want suffix %q", body, tc.want)
			}
			if gotCategory := parseParkCategory(body); gotCategory != tc.category {
				t.Errorf("parseParkCategory(parkCommentBody(...)) = %q, want %q", gotCategory, tc.category)
			}
		})
	}
}

// parseMilestoneLine reads plan-backlog's closing `Milestone:` line — issue
// #674 — raw; planRunMilestone does the cleaning and capping.
func TestParseMilestoneLine(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, text, want string
	}{
		{"no line", "Filed 3 proposals.", ""},
		{"empty text", "", ""},
		{"last line", "Filed 3.\n\nCurate on GitHub: ...\n\nMilestone: Ran-On Lines Section\n", "Ran-On Lines Section"},
		{"trailing space and CRLF", "Milestone:   Horse Barns  \r\n", "Horse Barns"},
		{"blank title", "Milestone: \n", ""},
		{"the last of two wins", "Milestone: Old\n\nMilestone: New\n", "New"},
		{"prose mention mid-sentence does not parse", "It ends with `Milestone: <words>`.\n", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := parseMilestoneLine(tc.text); got != tc.want {
				t.Errorf("parseMilestoneLine(%q) = %q, want %q", tc.text, got, tc.want)
			}
		})
	}
}

func TestParseHealthFooter(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
		want       healthFooter
	}{
		{"as shipped", "x\n\nProposed by review-health against polako @ 1a2b3c4 — edit freely; remove the `proposed` label to queue it.\n",
			healthFooter{"polako", "1a2b3c4"}},
		{"a folder name with spaces", "Proposed by review-health against My Project - v2 @ 1a2b3c4 — edit freely\n", healthFooter{"My Project - v2", "1a2b3c4"}},
		{"edited tail and CRLF", "Proposed by review-health against polako @ 1a2b3c4\r\nPS a note\r\n", healthFooter{"polako", "1a2b3c4"}},
		{"the last of two wins", "> Proposed by review-health against old @ 0000000\n\nProposed by review-health against new @ 1111111\n", healthFooter{"new", "1111111"}},
		{"no sha", "Proposed by review-health against polako — edit freely\n", healthFooter{}},
		{"prose", "Proposed by review-health against my advice @ the last review\n", healthFooter{}},
		{"no repo", "Proposed by review-health against  @ 1a2b3c4\n", healthFooter{}},
		{"plan's footer", "Proposed by polako plan from docs/VISION.md @ 1a2b3c4\n", healthFooter{}},
		{"empty body", "", healthFooter{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := parseHealthFooter(tc.body)
			if got != tc.want || ok != (tc.want != healthFooter{}) {
				t.Errorf("parseHealthFooter(%q) = (%+v, %v), want %+v", tc.body, got, ok, tc.want)
			}
		})
	}
}

func TestParseFindingMarker(t *testing.T) {
	t.Parallel()
	const footer = "\nProposed by review-health against polako @ 1a2b3c4 — edit freely\n"
	for _, tc := range []struct {
		name, body string
		want       findingMarker
	}{
		{"no name", "<!-- polako:finding=shape/split/cmd/polako/main.go -->", findingMarker{"shape", "split", "cmd/polako/main.go", ""}},
		{"with a name", "<!-- polako:finding=shape/share/evals/notify.sh:notify_slack -->", findingMarker{"shape", "share", "evals/notify.sh", "notify_slack"}},
		{"a path with a space", "<!-- polako:finding=docs/repeated/docs/Getting started.md:Install it -->", findingMarker{"docs", "repeated", "docs/Getting started.md", "Install it"}},
		{"a path with a space and no name", "<!-- polako:finding=history/untested/my app/main.go -->", findingMarker{"history", "untested", "my app/main.go", ""}},
		{"a name with colons", "<!-- polako:finding=shape/drop/src/a.cc:Foo::bar -->", findingMarker{"shape", "drop", "src/a.cc", "Foo::bar"}},
		{"a heading that starts with a number", "<!-- polako:finding=docs/misplaced/README.md:404: not found -->", findingMarker{"docs", "misplaced", "README.md", "404: not found"}},
		{"a kind with a dash", "<!-- polako:finding=deadcode/test-only/a.go -->", findingMarker{"deadcode", "test-only", "a.go", ""}},
		{"an epic under any lens", "<!-- polako:finding=docs/epic/docs/ -->", findingMarker{"docs", "epic", "docs", ""}},
		{"the whole repo", "<!-- polako:finding=shape/gate/.:code -->", findingMarker{"shape", "gate", ".", "code"}},
		{"one file spelled another way", `<!--polako:finding=shape/split/./cmd\a.go-->`, findingMarker{"shape", "split", "cmd/a.go", ""}},
		{"CRLF", "x\r\n<!-- polako:finding=shape/split/a.go -->\r", findingMarker{"shape", "split", "a.go", ""}},
		{"the last of two wins", "Like #12:\n<!-- polako:finding=shape/split/old.go -->\n\n<!-- polako:finding=shape/split/new.go -->", findingMarker{"shape", "split", "new.go", ""}},

		{"indented by three", "   <!-- polako:finding=shape/split/a.go -->", findingMarker{"shape", "split", "a.go", ""}},
		{"below a fence opened on a bullet", "- ```text\n  new wording\n  ```\n\n<!-- polako:finding=prompts/pattern/a.md:Rules -->", findingMarker{"prompts", "pattern", "a.md", "Rules"}},
		{"below a fence that quotes a fence", "```\nRun:\n```\n./x\n```\n```\nEstimate: S\n\n```\n<!-- polako:finding=prompts/pattern/a.md:Rules -->", findingMarker{"prompts", "pattern", "a.md", "Rules"}},
		{"a blank line before the footer", "- ```text\n  x\n  ```\n<!-- polako:finding=shape/split/a.go -->\n", findingMarker{"shape", "split", "a.go", ""}},
		{"backticks in the name", "<!-- polako:finding=docs/contradicted/README.md:The `status` verb -->", findingMarker{"docs", "contradicted", "README.md", "The status verb"}},

		{"a space the clean path uncovers", "<!-- polako:finding=shape/split/./ b.cc -->", findingMarker{}},
		{"only backticks for a name", "<!-- polako:finding=shape/share/a.go:`` -->", findingMarker{}},
		{"no marker", "## Summary\nAn issue filed before the marker.\n", findingMarker{}},
		{"an unknown lens", "<!-- polako:finding=security/bug/a.go:f -->", findingMarker{}},
		{"an unknown kind", "<!-- polako:finding=shape/rename/a.go:f -->", findingMarker{}},
		{"another lens's kind", "<!-- polako:finding=shape/untested/a.go -->", findingMarker{}},
		{"a missing name", "<!-- polako:finding=shape/share/a.go -->", findingMarker{}},
		{"a blank name", "<!-- polako:finding=shape/share/a.go: -->", findingMarker{}},
		{"a line number for a name", "<!-- polako:finding=shape/split/a.go:120 -->", findingMarker{}},
		{"a line range for a name", "<!-- polako:finding=docs/sample/README.md:12-20 -->", findingMarker{}},
		{"a line number before the name", "<!-- polako:finding=shape/drop/a.go:120:f -->", findingMarker{}},
		{"no path", "<!-- polako:finding=shape/gate/:code -->", findingMarker{}},
		{"the template unfilled", "<!-- polako:finding=<lens>/<kind>/<path>[:<name>] -->", findingMarker{}},
		{"in prose", "It writes <!-- polako:finding=shape/split/a.go --> there.", findingMarker{}},
		{"quoted", "> <!-- polako:finding=shape/split/a.go -->", findingMarker{}},
		{"in a code span", "`<!-- polako:finding=shape/split/a.go -->`", findingMarker{}},
		{"in a fence", "```\n<!-- polako:finding=shape/split/a.go -->\n```", findingMarker{}},
		{"in an indented block", "    <!-- polako:finding=shape/split/a.go -->", findingMarker{}},
		{"two comments on a line", "<!-- polako:finding=shape/split/a.go --> x <!-- y -->", findingMarker{}},
		{"an item marker", "<!-- polako:item=VISION/M1 -->", findingMarker{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := parseFindingMarker("## Summary\nx\n\n" + tc.body + footer)
			if got != tc.want || ok != (tc.want != findingMarker{}) {
				t.Errorf("parseFindingMarker(%q) = (%+v, %v), want %+v", tc.body, got, ok, tc.want)
			}
		})
	}
}

func TestItemMarkerRoundTrip(t *testing.T) {
	t.Parallel()
	for _, m := range []itemMarker{
		{slug: "VISION", id: "M23"},
		{slug: "db-migration", id: "T3", at: "1a2b3c4"},
	} {
		got := parseItemMarkers("## Summary\nx\n\n" + m.String() + "\nProposed by polako plan from docs/VISION.md @ 1a2b3c4\n")
		if len(got) != 1 || got[0] != m {
			t.Errorf("parseItemMarkers(%q) = %+v, want %+v", m.String(), got, m)
		}
	}
	if got := (itemMarker{slug: "VISION", id: "M23"}).String(); got != "<!-- polako:item=VISION/M23 -->" {
		t.Errorf("String() = %q — the marker's wording is a contract", got)
	}
}

func TestParseItemMarkersCountsOnlyPlacedOnes(t *testing.T) {
	t.Parallel()
	body := "Placed:\n<!-- polako:item=VISION/M12 -->\n" +
		"  <!--polako:item=VISION/M13   at=ABCDEF1-->  \n" +
		"<!-- polako:item=VISION/M12 -->\n" + // once per item
		"Inline <!-- polako:item=VISION/M1 --> in prose.\n" +
		"`<!-- polako:item=VISION/M2 -->`\n" +
		"> <!-- polako:item=VISION/M3 -->\n" +
		"    <!-- polako:item=VISION/M4 -->\n" +
		"```\n<!-- polako:item=VISION/M5 -->\n```\n" +
		"<!-- polako:item=M6 -->\n" + // no slug
		"<!-- polako:item=VISION/6x -->\n" + // not an ID
		"<!-- polako:item=VISION/M7 at=nothex -->\n"
	got := parseItemMarkers(body)
	want := []itemMarker{{slug: "VISION", id: "M12"}, {slug: "VISION", id: "M13", at: "abcdef1"}}
	if !slices.Equal(got, want) {
		t.Errorf("parseItemMarkers = %+v, want %+v", got, want)
	}
}
