package main

// Fuzz targets for the text polako reads back: its own footers and markers
// here, the CLI's limit wording and stream events in fuzz_cli_test.go. Each
// parser's table test covers the cases its author thought of; these look for
// the rest. Seeds are samples the table tests already use, so `go test` runs
// them every time; the nightly fuzz job in ci.yml searches past them. A crash
// it finds is fixed in a PR that commits the input under testdata/fuzz/, so
// it stays a seed.

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"
)

// ci.yml's fuzz job finds its targets with `go test -list '^Fuzz'`, so a new
// target is fuzzed nightly with no list to update. The list has to keep
// finding them, though: a matrix built from nothing would fuzz nothing.
func TestNightlyFuzzJobFindsItsTargets(t *testing.T) {
	t.Parallel()
	ci := readRepoFile(t, ".github", "workflows", "ci.yml")
	for _, want := range []string{
		"go test ./cmd/polako -run '^$' -list '^Fuzz'",
		"fromJSON(needs.fuzz-targets.outputs.targets)",
	} {
		if !strings.Contains(ci, want) {
			t.Errorf("ci.yml's fuzz job no longer has %q; it should build its matrix from go test -list, not a hand-kept list", want)
		}
	}
	if strings.Contains(ci, "- Fuzz") {
		t.Errorf("ci.yml lists a fuzz target by name; drop it, since the matrix comes from go test -list")
	}
}

// fuzzBodies are issue and comment bodies from footer_test.go: footers in
// every shape the parsers accept or refuse.
var fuzzBodies = []string{
	"",
	"## Summary\nblah\n\nProposed by polako plan from docs/VISION.md @ 1a2b3c4 — edit freely; remove the `proposed` label to queue it.\n",
	"Proposed by polako plan from docs/designs/foo.md @ abc1234 - edit freely\n",
	"Proposed by polako plan from docs/designs/foo.md — edit freely; remove the `proposed` label to queue it.\n",
	"    Proposed by polako plan from docs/designs/foo.md @ abc1234 — edit freely\nmore prose\n",
	"> Proposed by polako plan from docs/designs/old.md @ 0000000 — edit freely\n\nThis supersedes it.\n\nProposed by polako plan from docs/designs/new.md @ 1111111 — edit freely\n",
	"Proposed by polako plan from an earlier version of this document — see the old issue for details.\n",
	"Proposed by polako plan from \n",
	"**polako parked this issue.** ...\n\nRefused: Bash(echo:*)\nPark: permission_refused\n",
	"> Refused: Bash(old:*)\n\nThis supersedes it.\n\nRefused: Bash(echo:*), Bash(ssh:*)\n",
	"Refused: \n",
	"> Park: budget\n\nThis supersedes it.\n\nPark: auth\n",
	"**polako parked this issue.** ...\n\nPark: opus\n",
	"Placed:\n<!-- polako:item=VISION/M12 -->\n  <!--polako:item=VISION/M13   at=ABCDEF1-->  \n" +
		"Inline <!-- polako:item=VISION/M1 --> in prose.\n`<!-- polako:item=VISION/M2 -->`\n" +
		"    <!-- polako:item=VISION/M4 -->\n```\n<!-- polako:item=VISION/M5 -->\n```\n" +
		"<!-- polako:item=M6 -->\n<!-- polako:item=VISION/M7 at=nothex -->\n",
}

// The two contract lines a polako run writes and the binary reads back. The
// rest of each line is the editable tail, fuzzed separately.
func renderPlanFooter(doc, sha, tail string) string {
	return planFooterPrefix + doc + " @ " + sha + " — " + tail
}

// noSpace is the shape a path or sha must have to survive firstField.
func noSpace(s string) bool {
	return s != "" && !strings.ContainsFunc(s, unicode.IsSpace)
}

func FuzzParsePlanFooter(f *testing.F) {
	for _, b := range fuzzBodies {
		f.Add(b, "docs/VISION.md", "1a2b3c4", "edit freely; remove the `proposed` label to queue it.")
	}
	f.Add("", "a.md", "—", "edit freely")
	f.Fuzz(func(t *testing.T, body, doc, sha, tail string) {
		if got, ok := parsePlanFooter(body); ok && (!noSpace(got.doc) || strings.ContainsFunc(got.sha, unicode.IsSpace)) {
			t.Fatalf("parsePlanFooter(%q) = %+v: doc and sha are single fields", body, got)
		}
		if !noSpace(doc) || !noSpace(sha) || !strings.HasSuffix(doc, ".md") && !isHexSHA(sha) {
			return
		}
		if sha == "—" {
			return // renders as `@ — — tail`, and the parser rightly cuts at the first ` — `
		}
		if strings.Contains(tail, "\n") {
			return // a tail with a later footer line in it is a different body
		}
		line := renderPlanFooter(doc, sha, tail)
		got, ok := parsePlanFooter(body + "\n" + line)
		if !ok || got != (planFooter{doc: doc, sha: sha}) {
			t.Fatalf("footer %q after %q parsed as (%+v, %v), want doc %q sha %q", line, body, got, ok, doc, sha)
		}
	})
}

func FuzzParseParkFooter(f *testing.F) {
	for _, b := range fuzzBodies {
		f.Add(b, "Bash(echo:*)\nBash(ssh:*)")
	}
	f.Fuzz(func(t *testing.T, body, joined string) {
		if got, ok := parseParkFooter(body); ok && (len(got) == 0 || slices.Contains(got, "")) {
			t.Fatalf("parseParkFooter(%q) = %q: ok means at least one non-empty entry", body, got)
		}
		entries := strings.Split(joined, "\n")
		for _, e := range entries {
			if e == "" || strings.TrimSpace(e) != e || strings.Contains(e, ", ") {
				return // not an entry parkFooter is ever handed
			}
		}
		footer := parkFooter(entries)
		got, ok := parseParkFooter(body + "\n\n" + footer)
		if !ok || !slices.Equal(got, entries) {
			t.Fatalf("footer %q after %q parsed as (%q, %v), want %q", footer, body, got, ok, entries)
		}
	})
}

func FuzzParseParkCategory(f *testing.F) {
	for _, b := range fuzzBodies {
		f.Add(b, uint(0))
	}
	f.Fuzz(func(t *testing.T, body string, pick uint) {
		if got := parseParkCategory(body); got != "" && !slices.Contains(parkReasonOrder, got) {
			t.Fatalf("parseParkCategory(%q) = %q, not a category", body, got)
		}
		category := parkReasonOrder[pick%uint(len(parkReasonOrder))]
		if got := parseParkCategory(body + "\n" + parkCategoryFooter(category)); got != category {
			t.Fatalf("Park: %s after %q parsed as %q", category, body, got)
		}
	})
}

// itemAtRe is the at= sha the parser hands back: lowercased, or none.
var itemAtRe = regexp.MustCompile(`^([0-9a-f]{4,40})?$`)

func FuzzParseItemMarkers(f *testing.F) {
	for _, b := range fuzzBodies {
		f.Add(b, "VISION", "M23", "")
		f.Add(b, "db-migration", "T3", "1a2b3c4")
	}
	f.Fuzz(func(t *testing.T, body, slug, id, at string) {
		seen := map[string]bool{}
		for _, m := range parseItemMarkers(body) {
			key := strings.ToLower(m.fullID())
			if seen[key] {
				t.Fatalf("parseItemMarkers(%q) returned %s twice", body, key)
			}
			seen[key] = true
			if again := parseItemMarkers(m.String()); len(again) != 1 || again[0] != m {
				t.Fatalf("marker %+v from %q renders as %q, which parses as %+v", m, body, m.String(), again)
			}
		}
		if !slugRe.MatchString(slug) || !itemIDRe.MatchString(id) || !itemAtRe.MatchString(at) {
			return
		}
		// A fixed body: an open fence earlier in an arbitrary one rightly hides
		// the marker, so the round trip only holds where the line is placed.
		m := itemMarker{slug: slug, id: id, at: at}
		got := parseItemMarkers("## Summary\nx\n\n" + m.String() + "\nProposed by polako plan from docs/VISION.md @ 1a2b3c4\n")
		if len(got) != 1 || got[0] != m {
			t.Fatalf("marker %q parsed as %+v, want %+v", m.String(), got, m)
		}
	})
}

func FuzzParseHealthLines(f *testing.F) {
	for _, b := range append([]string{
		"<!-- polako:finding=docs/repeated/docs/Getting started.md:Install it -->\nProposed by review-health against My Project @ 1a2b3c4 — edit freely\n",
		"<!-- polako:finding=shape/split/./ b.cc -->\n",
		"<!-- polako:finding=shape/drop/a.go:x--`> -->\n",
		"<!-- polako:finding=shape/split/a.go:120 -->\n<!-- polako:finding=shape/drop/./b.cc:Foo::bar -->\n",
	}, fuzzBodies...) {
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, body string) {
		if got, ok := parseHealthFooter(body); ok && (got.repo == "" || !isHexSHA(got.sha)) {
			t.Fatalf("parseHealthFooter(%q) = %+v: ok means a repo and a sha", body, got)
		}
		m, ok := parseFindingMarker(body)
		if !ok {
			return
		}
		line := "<!-- polako:finding=" + m.lens + "/" + m.kind + "/" + m.path
		if m.name != "" {
			line += ":" + m.name
		}
		if again, ok := parseFindingMarker(line + " -->"); !ok || again != m {
			t.Fatalf("marker %+v from %q parses back as (%+v, %v)", m, body, again, ok)
		}
	})
}

var measuredShaShape = regexp.MustCompile(`^([0-9a-f]{7,40})?$`)

func FuzzMeasuredBaseline(f *testing.F) {
	for _, doc := range []string{
		"# Doc\n\nRuns were\nMeasured against last week.\n\nMeasured on this worktree at `abc1234`, 2026-12-01.\n",
		"# Doc\n\nMeasured on this worktree at `abc1234`, 2026-11-01; re-measured at `def5678`, 2026-12-01.\n",
		"",
	} {
		f.Add(doc, "abc1234", "def5678", "2026-12-01")
	}
	f.Fuzz(func(t *testing.T, doc, oldSha, newSha, date string) {
		if got := measuredBaseline(doc); !measuredShaShape.MatchString(got) {
			t.Fatalf("measuredBaseline(%q) = %q, not a sha", doc, got)
		}
		if !measuredShaShape.MatchString(oldSha) || oldSha == "" || strings.ContainsAny(date, "`\n") {
			return
		}
		// design-plan's two templates (design_skill_test.go holds the skill to
		// them): the measured line, and a refresh's, newest sha last.
		line := "Measured on this worktree at `" + oldSha + "`, " + date + "."
		want := oldSha
		if measuredShaShape.MatchString(newSha) && newSha != "" {
			line = "Measured on this worktree at `" + oldSha + "`, " + date + "; re-measured at `" + newSha + "`, " + date + "."
			want = newSha
		}
		if got := measuredBaseline("# Doc\n\n" + line + "\n"); got != want {
			t.Fatalf("measuredBaseline on %q = %q, want %q", line, got, want)
		}
	})
}
