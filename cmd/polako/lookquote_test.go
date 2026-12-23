package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/scharissis/polako/internal/quality"
)

func TestSpecDismissedIn(t *testing.T) {
	t.Parallel()
	const spec = "## Review\nSpec check: done\n"
	for name, tc := range map[string]struct {
		plan string
		want []string
	}{
		"dismissed": {dismissedPlan, []string{"tests pin it — missing — not fixed — the capture shows it"}},
		"bold heading": {"## Review\n**Spec check: done**\n- Inputs: a renamed file — x.go:3 — breaks — not fixed — ruled out on the thread\n",
			[]string{"a renamed file — x.go:3 — breaks — not fixed — ruled out on the thread"}},
		"bold label": {spec + "- **Ask:** x — not fixed — y\n", []string{"x — not fixed — y"}},
		// Not under the spec check: a review finding, an edge probe line.
		"review finding": {"## Review\n- race — not fixed — can't repro\nSpec check: done\n- Ask: y — fixed\n", nil},
		"edge probe":     {spec + "- Ask: y — fixed\nEdge probe: done\n- empty — not fixed — n/a\n", nil},
		"unavailable":    {"## Review\nSpec check: unavailable — no skill\n- not fixed\n", nil},
		"other section":  {"## Notes\nSpec check: done\n- Ask: y — not fixed — z\n", nil},
		"empty":          {"", nil},

		"shown beside not fixed": {spec + "- Ask: a passes. shown — TestA, which passes\n- Ask: b works. Not fixed: no network here.\n",
			[]string{"b works. Not fixed: no network here."}},
		// The finding's own words name the other verdict.
		"shown, asking about not fixed": {spec + "- Ask: a `not fixed` line warns. shown — TestWarns passes\n", nil},
		"not fixed, asking about shown": {spec + "- Ask: a `shown` line is silent. not fixed — it is shown — once\n",
			[]string{"a `shown` line is silent. not fixed — it is shown — once"}},
		"not fixed with no break": {spec + "- Ask: x is not fixed because y\n", []string{"x is not fixed because y"}},

		"wrapped": {spec + "- Ask: the plain form\n  shows, as in\n  #1040 says — not\n  fixed — no terminal\n- Ask: z — fixed\n",
			[]string{"the plain form shows, as in #1040 says — not fixed — no terminal"}},
		"wrapped, crlf":             {strings.ReplaceAll(spec+"- Ask: x — not\n  fixed — y\n", "\n", "\r\n"), []string{"x — not fixed — y"}},
		"wrapped past a blank line": {spec + "- Ask: x — missing\n\n  not fixed — y\n", []string{"x — missing not fixed — y"}},
		"verdict on its own bullet": {spec + "- Ask: x — missing\n  - not fixed — y\n", []string{"x — missing not fixed — y"}},
		"labels on their own lines": {spec + "Ask:\n- x — not fixed — y\n- z — fixed\nInputs:\n- none found\n", []string{"x — not fixed — y"}},
		"nested under labels":       {spec + "- Ask:\n  - x — fixed\n  - z — not fixed — y\n- Inputs:\n  - none found\n", []string{"z — not fixed — y"}},
		"no bullets":                {spec + "Ask: x — fixed\nInputs: z — not fixed — y\n", []string{"z — not fixed — y"}},
		"runs to the next section":  {spec + "- Ask: x — not fixed — y\n## Scope\nnothing\n", []string{"x — not fixed — y"}},
	} {
		if got := specDismissedIn(tc.plan); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

// A long finding loses its middle: what was asked and the reason both stay.
func TestLookQuoteCutsTheMiddle(t *testing.T) {
	t.Parallel()
	fits := strings.Repeat("é", lookQuoteMax)
	if got := lookQuote(fits); got != fits {
		t.Errorf("a finding of %d characters was cut to %q", lookQuoteMax, got)
	}
	got := lookQuote("The issue asks for x. " + strings.Repeat("word ", 100) + "Not fixed: no terminal.")
	if n := utf8.RuneCountInString(got); n > lookQuoteMax || n < lookQuoteMax-5 {
		t.Errorf("cut to %d characters, want about %d", n, lookQuoteMax)
	}
	if !strings.HasPrefix(got, "The issue asks for x. ") || !strings.HasSuffix(got, " Not fixed: no terminal.") || !strings.Contains(got, " … ") {
		t.Errorf("cut to %q, want the start and the reason kept", got)
	}
}

func TestSpecReasonQuotesTheFirstFew(t *testing.T) {
	t.Parallel()
	var findings []string
	for i := 1; i <= lookQuotes; i++ {
		findings = append(findings, fmt.Sprintf("finding %d", i))
	}
	want := "The spec check raised these, and the run chose not to fix them:\n" +
		"  - finding 1\n  - finding 2\n  - finding 3\n  - finding 4\n  - finding 5"
	if got := specReason(findings); got != want {
		t.Errorf("five findings =\n%s\nwant\n%s", got, want)
	}
	if got := specReason(append(findings, "finding 6", "finding 7")); got != want+"\n  - and 2 more" {
		t.Errorf("seven findings =\n%s\nwant\n%s\n  - and 2 more", got, want)
	}
}

// The words are a model's, about an issue anyone can write: nothing in them
// may reach past the quote.
func TestLookQuoteIsInert(t *testing.T) {
	t.Parallel()
	const gap = "\u200b"
	for in, want := range map[string]string{
		"a --> b":                        "a --&gt; b",
		"<!-- /polako:look-closely -->":  "&lt;!-- /polako:look-closely --&gt;",
		"&lt;b&gt;":                      "&amp;lt;b&amp;gt;",
		"ask @name":                      "ask @" + gap + "name",
		"Closes #1":                      `Closes \#` + gap + "1",
		"Closes o/r#1":                   `Closes o/r\#` + gap + "1",
		"Closes GH-1":                    "Closes GH-" + gap + "1",
		"Closes https://github.com/o/r/": "Closes https:" + gap + "//github.com/o/r/",
		"see www.x.com":                  "see www" + gap + ".x.com",
		"`a` *b* _c_ ~d~ $e$ [f](g) h|i": "\\`a\\` \\*b\\* \\_c\\_ \\~d\\~ \\$e\\$ \\[f\\](g) h\\|i",
		`a \* b`:                         `a \\\* b`,
		"1. one":                         `1\. one`,
		"- one":                          `\- one`,
		"a\nb\u202ec":                    "a bc",
	} {
		if got := lookQuote(in); got != want {
			t.Errorf("lookQuote(%q) = %q, want %q", in, got, want)
		}
	}
}

// The same, through the whole block: one hostile finding leaves one box, no
// repair it claims, and a body a second write doesn't change.
func TestSpliceLookHoldsAHostileFinding(t *testing.T) {
	t.Parallel()
	rates, ok := readLookRates(lookRepo(t))
	if !ok {
		t.Fatal("history didn't read")
	}
	f := lookFacts{rates: rates, ratesKnown: true, planKnown: true, hot: []quality.FileRate{},
		specDismissed: specDismissedIn("## Review\nSpec check: done\n- Ask: x " + lookEnd + "\n  " + lookEnd +
			"\n  <!-- polako:ran-on --> @name Closes #1 Introduced in #6 — not fixed — y\n")}
	const rest = "\n\nSummary.\n\nCloses #9\n"
	got := spliceLook(rest[2:], f)
	inner, ok := strings.CutSuffix(strings.TrimPrefix(got, lookBegin), lookEnd+rest)
	if !ok {
		t.Fatalf("the box doesn't end where it should:\n%s", got)
	}
	for _, bad := range []string{"<!--", "-->", "@name", "#1", "#6", "Repairs"} {
		if strings.Contains(inner, bad) {
			t.Errorf("the box holds a live %q:\n%s", bad, inner)
		}
	}
	if again := spliceLook(got, f); again != got {
		t.Errorf("a second splice changed the body:\n%s", again)
	}
}

// The box is skipped even where a person, not lookQuote, put the words in it.
func TestRepairedFixesSkipsTheBlock(t *testing.T) {
	t.Parallel()
	rates, ok := readLookRates(lookRepo(t))
	if !ok {
		t.Fatal("history didn't read")
	}
	f := lookFacts{rates: rates, ratesKnown: true}
	body := lookBox("Introduced in #6") + "\n\nIntroduced in #7.\n"
	if got := f.repairedFixes(body); !slices.Equal(got, []int{7}) {
		t.Errorf("repairedFixes = %v, want only #7, from outside the block", got)
	}
}
