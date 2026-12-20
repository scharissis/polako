package main

import (
	"context"
	"strings"
	"testing"
)

// titledStatus renders status over a small backlog with titles, through
// rpt, and returns the text report and the -json document.
func titledStatus(t *testing.T, rpt report, title14 string) (string, string) {
	t.Helper()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{
			"7":  {Open: true, Labels: []string{awaitingAnswerLabel}, Title: "Dark mode"},
			"9":  {Open: true, Labels: []string{needsHumanLabel}, Title: "Cache avatars"},
			"14": {Open: true, Title: title14},
		},
		PRs: map[string]*fakePR{
			"issue-14": {Number: 61, State: "OPEN", Mergeable: "MERGEABLE", Checks: []string{"SUCCESS"},
				URL: "https://github.com/you/your-repo/pull/61"},
		},
	})
	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	var text, doc strings.Builder
	renderStatus(&text, rpt, cfg, snap)
	if err := renderStatusJSON(&doc, cfg, snap); err != nil {
		t.Fatalf("renderStatusJSON: %v", err)
	}
	return text.String(), doc.String()
}

func TestStatusNamesIssuesByTitle(t *testing.T) {
	t.Parallel()
	got, doc := titledStatus(t, report{}, "Retry webhook sends on 5xx")
	for _, want := range []string{
		"Ready         1 issue — #14 Retry webhook sends on 5xx\n",
		"Awaiting you  1 issue — #7 Dark mode\n",
		"Parked        1 issue — #9 Cache avatars\n",
		// The title would carry this row past statusWidth, and the Ready
		// row above already names it.
		"Next          #14 — its branch already has PR #61",
		"  - Reply on #7 Dark mode\n",
		"  - Review and merge PR #61\n",
		"  - Decide what to do about #9 Cache avatars (drop needs-human to requeue)",
		// A pipe keeps every column, URL included, and no marks.
		"#61  issue-14  #14    mergeable  passing  clear   https://github.com/you/your-repo/pull/61",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("report is missing %q\ngot:\n%s", want, got)
		}
	}
	// -json keeps its own words: no titles, no sentence case.
	for _, unwanted := range []string{"Dark mode", "Retry webhook", "Reply on"} {
		if strings.Contains(doc, unwanted) {
			t.Errorf("-json carries %q, which only the text report adds:\n%s", unwanted, doc)
		}
	}
}

// A title is anyone's to write, so it reaches the screen cleaned, piped or
// not, and never decides a row's colour.
func TestStatusTitleWithEscapesNeverReachesTheTerminalRaw(t *testing.T) {
	t.Parallel()
	evil := "Fix failing \x1b]8;;https://evil.example\x07link\x1b]8;;\x07 \x1b[31mred\x1b[0m \u202edesrever"
	for name, rpt := range map[string]report{
		"pipe":     {},
		"terminal": {style: styler{on: true}, tty: true, links: true},
	} {
		got, _ := titledStatus(t, rpt, evil)
		for _, raw := range []string{"evil.example", "\x07", "\x1b[31m", "\u202e"} {
			if strings.Contains(got, raw) {
				t.Errorf("%s: report carries %q from the title:\n%q", name, raw, got)
			}
		}
		if !strings.Contains(got, "Fix failing link red desrever") {
			t.Errorf("%s: report is missing the cleaned title:\n%q", name, got)
		}
		if strings.Contains(got, "\x1b[33m"+"Ready") || strings.Contains(got, "\x1b[33m1 issue — #14") {
			t.Errorf("%s: the title's \"failing\" turned the ready row yellow:\n%q", name, got)
		}
	}
}

func TestStatusOnALinkingTerminal(t *testing.T) {
	t.Parallel()
	got, _ := titledStatus(t, report{style: styler{on: true}, tty: true, links: true}, "Retry webhook sends on 5xx")
	for _, want := range []string{
		oscLink("https://github.com/you/your-repo/pull/61", "#61"),
		// The issue's own URL from the listing, never a host polako guessed.
		oscLink("https://example.invalid/issues/14", "#14"),
		// In the rows and the needs-you block too, title outside the link.
		oscLink("https://example.invalid/issues/7", "#7") + " Dark mode",
		"\x1b[36m→\x1b[0m Reply on ",
		"✓ passing",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("report is missing %q\ngot:\n%q", want, got)
		}
	}
	if strings.Contains(got, "URL") || strings.Contains(got, "  https://") {
		t.Errorf("the URL column stayed with links on:\n%q", got)
	}

	// A terminal without links keeps the URL column and the marks.
	got, _ = titledStatus(t, report{style: styler{on: true}, tty: true}, "x")
	if !strings.Contains(got, "URL") || strings.Contains(got, "\x1b]8;") || !strings.Contains(got, "✓ passing") {
		t.Errorf("a terminal without links lost its URL column or its marks:\n%q", got)
	}
}

// Scoped to a gate label, a design request and a proposal from beyond it
// still get their titles: they come from the second, unscoped listing.
func TestGatedStatusTitlesWhatReachesPastTheGate(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{
			"1":  {Open: true, Labels: []string{"ready"}, Title: "In the gate"},
			"14": {Open: true, Labels: []string{proposedLabel}, Title: "A proposal"},
			"15": {Open: true, Labels: []string{designLabel}, Title: "A design"},
		},
	})
	cfg.label = "ready"
	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	var out strings.Builder
	renderStatus(&out, report{}, cfg, snap)
	for _, want := range []string{"#1 In the gate", "#14 A proposal", "#15 A design\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("report is missing %q\ngot:\n%s", want, out.String())
		}
	}
}

func TestStatusTextRefs(t *testing.T) {
	t.Parallel()
	text := statusText{titles: map[int]string{3: "Fix it", 5: "Five", 9: "Nine #5"}, issues: map[int]string{},
		prs: map[int]string{40: "u"}}
	for in, want := range map[string]string{
		"reply on #3, #9":     "reply on #3 Fix it, #9 Nine #5",
		"write #3's doc":      "write #3's doc",
		"#3–#5 and #5":        "#3–#5 and #5 Five",
		"review PR #40, #77":  "review PR #40, #77",
		"#30 is not #3":       "#30 is not #3 Fix it",
		"#3 (behind #5), #9":  "#3 Fix it (behind #5), #9 Nine #5",
		"no refs here at all": "no refs here at all",
	} {
		if got := text.refs(in); got != want {
			t.Errorf("refs(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSentence(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"reply on #7":                "Reply on #7",
		"#5 hit its cap":             "#5 hit its cap",
		"docs/designs/x.md is stale": "docs/designs/x.md is stale",
		"":                           "",
		"Already":                    "Already",
	} {
		if got := sentence(in); got != want {
			t.Errorf("sentence(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTermLinks(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"iTerm", map[string]string{"TERM_PROGRAM": "iTerm.app"}, true},
		{"kitty", map[string]string{"TERM": "xterm-kitty"}, true},
		{"Windows Terminal", map[string]string{"WT_SESSION": "x"}, true},
		{"new VTE", map[string]string{"VTE_VERSION": "7200"}, true},
		{"old VTE", map[string]string{"VTE_VERSION": "4800"}, false},
		{"Apple Terminal", map[string]string{"TERM_PROGRAM": "Apple_Terminal"}, false},
		{"iTerm under tmux", map[string]string{"TERM_PROGRAM": "iTerm.app", "TMUX": "/tmp/x"}, false},
		{"screen", map[string]string{"TERM": "screen-256color", "VTE_VERSION": "7200"}, false},
		{"nothing known", map[string]string{"TERM": "xterm-256color"}, false},
	} {
		if got := termLinks(func(k string) string { return tc.env[k] }); got != tc.want {
			t.Errorf("%s: termLinks = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestOSCLinkDropsAURLWithAControlCharacter(t *testing.T) {
	t.Parallel()
	if got := oscLink("https://x/\x1b\\evil", "#1"); got != "#1" {
		t.Errorf("oscLink = %q, want the bare text", got)
	}
}
