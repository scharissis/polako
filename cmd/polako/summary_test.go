package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// summarize is drainSummary with no titles and no repo, joined, for the
// tests that only care about the words.
func summarize(results []issueResult, containers, closed []containerInfo, retired []retiredDoc, elapsed time.Duration) string {
	return summaryText(drainSummary(results, nil, "", containers, closed, retired, elapsed))
}

func summaryText(lines []summaryLine) string {
	texts := make([]string, len(lines))
	for i, l := range lines {
		texts[i] = l.text
	}
	return strings.Join(texts, "\n")
}

// A title is anyone's to write: escape sequences, bells and bidi overrides
// never reach the terminal, and a long one is cut.
func TestCleanTitleStripsControlsAndCuts(t *testing.T) {
	t.Parallel()
	raw := "Fix \x1b[31mred\x1b[0m\x07 login\u202e page\x1b]0;pwned\x07 now\t\n" + strings.Repeat("x", 200)
	got := cleanTitle(raw)
	if want := "Fix red login page now " + strings.Repeat("x", 26) + "…"; got != want {
		t.Errorf("cleanTitle = %q\nwant        %q", got, want)
	}
	if n := len([]rune(got)); n != titleMax {
		t.Errorf("cleaned title is %d runes, want %d", n, titleMax)
	}
	for _, bad := range []string{"\x1b", "\x07", "\u202e", "pwned", "[31m"} {
		if strings.Contains(got, bad) {
			t.Errorf("cleaned title still holds %q: %q", bad, got)
		}
	}
	if got := cleanTitle("  Retry   webhook sends on 5xx "); got != "Retry webhook sends on 5xx" {
		t.Errorf("short title = %q, want it left alone bar the spaces", got)
	}
	if got := cleanTitle("a\u2066b\u2069c\x7f\u200fd\u200be\u061cf"); got != "abcdef" {
		t.Errorf("isolates, marks, zero-width and DEL = %q, want %q", got, "abcdef")
	}
}

// The two blocks for one of each ending, as a terminal and a pipe see them.
func TestDrainSummaryBlocksStyledAndPlain(t *testing.T) {
	t.Parallel()
	lines := drainSummary([]issueResult{
		{issue: 2, cost: 1},
		{issue: 3, parked: true, reason: "kept crashing", cost: 2},
		{issue: 4, awaiting: true, cost: 0.5},
		{issue: 5, handedOff: true},
	}, map[int]string{
		2: "Retry webhook sends on 5xx",
		3: "Fix the login page",
		4: "Pick a cache size",
	}, "o/r", nil, nil, nil, 90*time.Minute)

	render := func(on bool) string {
		var buf bytes.Buffer
		u := &ui{terminal: &buf, stamp: stampOff, style: styler{on: on}}
		for _, l := range lines {
			u.narrate(l.sev, "%s", l.text)
		}
		return buf.String()
	}

	plain := strings.Join([]string{
		"Shift over: 1 issue resolved, 1 parked, $3.50 spent, 1h30m of wall clock",
		"#2 Retry webhook sends on 5xx — merged ($1.00)",
		"#3 Fix the login page — parked: kept crashing ($2.00)",
		"#4 Pick a cache size — waiting on your answer ($0.50)",
		"#5 — handed off: reassigned on GitHub, so this shift stepped back ($0.00)",
		"Your turn",
		"Reply on #4: https://github.com/o/r/issues/4",
		"Read the park on #3, then run polako unpark -apply 3",
	}, "\n") + "\n"
	if got := render(false); got != plain {
		t.Errorf("plain summary:\n%s\nwant:\n%s", got, plain)
	}

	styled := strings.Join([]string{
		"\x1b[1mShift over: 1 issue resolved, 1 parked, $3.50 spent, 1h30m of wall clock\x1b[0m",
		"\x1b[32m✓\x1b[0m #2 Retry webhook sends on 5xx — merged ($1.00)",
		"\x1b[33m!\x1b[0m #3 Fix the login page — parked: kept crashing ($2.00)",
		"\x1b[36m→\x1b[0m #4 Pick a cache size — waiting on your answer ($0.50)",
		"\x1b[2m-\x1b[0m #5 — handed off: reassigned on GitHub, so this shift stepped back ($0.00)",
		"\x1b[1mYour turn\x1b[0m",
		"\x1b[36m→\x1b[0m Reply on #4: https://github.com/o/r/issues/4",
		"\x1b[36m→\x1b[0m Read the park on #3, then run polako unpark -apply 3",
	}, "\n") + "\n"
	if got := render(true); got != styled {
		t.Errorf("styled summary:\n%q\nwant:\n%q", got, styled)
	}
}

// A finished epic polako left open is a person's to close, so Your turn says
// so — on a shift that touched no issue too.
func TestDrainSummaryAsksYouToCloseAHeldEpic(t *testing.T) {
	t.Parallel()
	held := []containerInfo{{number: 113, total: 6, completed: 6, held: true}}
	for name, results := range map[string][]issueResult{"with results": {{issue: 2}}, "without": nil} {
		got := summaryText(drainSummary(results, nil, "", held, nil, nil, time.Minute))
		if !strings.Contains(got, "Your turn\nClose epic #113 if the design is satisfied") {
			t.Errorf("%s: summary is missing the close step\ngot:\n%s", name, got)
		}
	}
}

// Nothing left for a person prints no Your turn block at all.
func TestDrainSummaryOmitsYourTurnWithNothingToDo(t *testing.T) {
	t.Parallel()
	got := summaryText(drainSummary([]issueResult{{issue: 2}, {issue: 4, closedNoChange: true}},
		nil, "o/r", nil, nil, nil, time.Minute))
	if strings.Contains(got, "Your turn") {
		t.Errorf("nothing waits on a person, so no Your turn block\ngot:\n%s", got)
	}
}
