package main

// Fuzz targets for the text polako reads back: its own footers and markers,
// and the CLI's limit wording and stream events. Each parser's table test
// covers the cases its author thought of; these look for the rest. Seeds are
// samples the table tests already use, so `go test` runs them every time; the
// nightly fuzz job in ci.yml searches past them. A crash it finds is fixed in
// a PR that commits the input under testdata/fuzz/, so it stays a seed.

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
)

// ci.yml's fuzz job lists its targets by name, and Go fuzzes one per run, so
// a target missing from the list is never fuzzed past its seeds, with
// nothing going red to say so.
func TestNightlyFuzzJobListsEveryTarget(t *testing.T) {
	t.Parallel()
	var targets []string
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("reading the package dir: %v", err)
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, e.Name(), nil, 0)
		if err != nil {
			t.Fatalf("parsing %s: %v", e.Name(), err)
		}
		for _, decl := range f.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && strings.HasPrefix(fn.Name.Name, "Fuzz") {
				targets = append(targets, fn.Name.Name)
			}
		}
	}
	var listed []string
	for line := range strings.SplitSeq(readRepoFile(t, ".github", "workflows", "ci.yml"), "\n") {
		if name, ok := strings.CutPrefix(strings.TrimSpace(line), "- Fuzz"); ok {
			listed = append(listed, "Fuzz"+name)
		}
	}
	slices.Sort(targets)
	slices.Sort(listed)
	if len(targets) == 0 || !slices.Equal(targets, listed) {
		t.Errorf("ci.yml's fuzz matrix lists %v, but the package has %v — keep the two the same", listed, targets)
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

// fuzzLimitMessages are the CLI's refusals, and quotes of them, from
// limit_test.go.
var fuzzLimitMessages = []string{
	"You've hit your session limit · resets 10:50am (Europe/London)",
	"You've hit your usage limit · resets 9pm (America/New_York)",
	"Session limit reached ∙ resets 6pm",
	"Weekly limit reached ∙ resets Oct 14, 10am",
	"  **You've hit your session limit** · resets 10:50am",
	"You've hit your 5-hour limit · resets 8:10pm (Europe/Zagreb)",
	"You've hit your weekly limit · resets Sep 2 at 6:30pm (Europe/London)",
	"You\u2019ve hit your 5-hour limit",
	"You've hit your context limit",
	"The resume said You've hit your 5-hour limit, so I stopped",
	"resets 9pm (Atlantis/Lost)",
	"resets 12am (Europe/London)",
	"",
}

func FuzzLimitRefusal(f *testing.F) {
	for _, m := range fuzzLimitMessages {
		f.Add(m)
	}
	f.Fuzz(func(t *testing.T, msg string) {
		// A refusal is read off the head: the same words after a lowercase
		// word of prose are a quote, and must not put the drain to sleep.
		if limitRefusal(msg) && limitRefusal("quoting "+strings.TrimSpace(msg)) {
			t.Fatalf("limitRefusal reads %q as a refusal after a word of prose too", msg)
		}
	})
}

func FuzzLimitReset(f *testing.F) {
	for _, m := range fuzzLimitMessages {
		f.Add(m, time.Date(2026, 8, 27, 7, 56, 0, 0, time.UTC).Unix())
	}
	f.Fuzz(func(t *testing.T, msg string, unix int64) {
		// Years 1970 to about 2514: past that, the arithmetic is the time
		// package's business, not this parser's.
		now := time.Unix(unix&(1<<34-1), 0).UTC()
		reset, ok := limitReset(msg, now)
		if ok && !reset.After(now) {
			t.Fatalf("limitReset(%q, %v) = %v, not after now", msg, now, reset)
		}
	})
}

func FuzzParseRateLimitInfo(f *testing.F) {
	for _, raw := range []string{
		`{"status":"rejected","resetsAt":1798311000,"rateLimitType":"five_hour"}`,
		`{"status":"allowed"}`,
		`"rejected"`,
		`null`,
		``,
	} {
		f.Add([]byte(raw))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		if info, ok := parseRateLimitInfo(raw); ok && info.Status == "" {
			t.Fatalf("parseRateLimitInfo(%q) = ok with no status", raw)
		}
	})
}

func FuzzParseEvent(f *testing.F) {
	for _, line := range []string{
		`{"type":"system","subtype":"init","model":"opus","session_id":"0f8c1e22-6b4d-4a01-9c3e-2d5f77a1b0e9"}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Read","input":{"file_path":"a.go"}}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"gh issue create --title x"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"toolu_1","is_error":true,"content":"This command requires approval"}]}}`,
		`{"type":"system","subtype":"permission_denied","tool_name":"Bash","tool_use_id":"toolu_1","message":"A variable in this command can't be checked before it runs","session_id":"s"}`,
		`{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":1798311000,"rateLimitType":"five_hour"}}`,
		`{"type":"rate_limit_event","rate_limit_info":"rejected"}`,
		`{"type":"assistant","error":"rate_limit","message":{"content":[{"type":"text","text":"API Error: 429"}]}}`,
		`{"type":"assistant","parent_tool_use_id":"t9","message":{"id":"msg_sub","content":[{"type":"text","text":"Sub."}],"usage":{"input_tokens":70,"output_tokens":1,"cache_read_input_tokens":7000,"cache_creation_input_tokens":700}}}`,
		`{"type":"result","subtype":"success","is_error":true,"num_turns":1,"result":"You've hit your 5-hour limit"}`,
		`{"type":"user","message":null}`,
		`not json`,
	} {
		f.Add([]byte(line))
	}
	f.Fuzz(func(t *testing.T, line []byte) {
		ev, ok := parseEvent(line)
		if !ok {
			return
		}
		if !json.Valid(line) {
			t.Fatalf("parseEvent accepted %q, which is not JSON", line)
		}
		// Every parsed event is folded into a run's report next; a line that
		// parses must not be able to crash that either.
		var rep runReport
		rep.observe(ev)
		rep.observe(ev)
	})
}
