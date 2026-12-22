package main

import (
	"strings"
	"testing"
)

// needsYou is the closing block as plain text, with snap's titles and links.
func needsYou(snap statusSnapshot) string {
	return formatNeedsYouText(needsYouParts(snap), newStatusText(report{}, snap))
}

// formatNeedsYou is formatNeedsYouText with no titles or links to add.
func formatNeedsYou(asks []needsYouAsk, rpt report) string {
	return formatNeedsYouText(asks, statusText{rpt: rpt})
}

// Several drafts share one sentence, so they share one ask: the commands are
// what differ, one per line, newest first.
func TestNeedsYouGroupsDraftsUnderOneAsk(t *testing.T) {
	t.Parallel()
	snap := statusSnapshot{plans: planDocsSnapshot{docs: []planDocStatus{
		{path: "docs/designs/reconcile.md", state: planDraft, committed: 100},
		{path: "docs/designs/dependabot.md", state: planDraft, committed: 300},
	}}}
	want := "Needs you\n" +
		"  - Propose tickets from these drafts, one run each, newest first:\n" +
		"      polako plan -design docs/designs/dependabot.md\n" +
		"      polako plan -design docs/designs/reconcile.md"
	if got := needsYou(snap); got != want {
		t.Errorf("needsYou =\n%s\nwant\n%s", got, want)
	}
}

// Every command line is the whole line a shell runs: pasted as printed, its
// leading spaces are ignored, and nothing on it is a comment. An issue
// written "#5" is exactly that, so no command may carry one.
func TestNeedsYouCommandsPasteAsPrinted(t *testing.T) {
	t.Parallel()
	asks := []needsYouAsk{
		parkedDesignClause(parkListItem{issue: 7, design: true, category: parkBudget}),
		parkedDesignClause(parkListItem{issue: 8, design: true, entries: []string{"Bash(make:*)"}}),
		designResumeHint(9),
		unattendedClause(unattendedPR{number: 61, issue: 12, reason: brokenChecks, holder: "alice"}, 0),
		unattendedClause(unattendedPR{number: 62, issue: 13, reason: brokenChecks}, 4),
	}
	asks = append(asks, designClauses([]designInfo{{number: 10}})...)
	asks = append(asks, planDocClauses(planDocsSnapshot{checkout: true, docs: []planDocStatus{
		{path: "docs/designs/a.md", state: planDone},
		{path: "docs/designs/b.md", state: planDraft},
	}})...)
	for _, a := range asks {
		if len(a.cmds) == 0 {
			t.Errorf("ask %q carries no command", a.say)
		}
		for _, c := range a.cmds {
			if strings.Contains(c, "#") || strings.Contains(c, "`") || strings.HasPrefix(c, "run ") {
				t.Errorf("command %q won't paste as printed", c)
			}
		}
	}
}

// On a terminal the commands get their own colour and the bullets turn to →;
// -json carries each ask flat, its commands in backticks, in its own lower
// case.
func TestNeedsYouStylesCommandsAndFlattensForJSON(t *testing.T) {
	t.Parallel()
	asks := []needsYouAsk{{say: "reply on #3"}, designResumeHint(8)}
	got := formatNeedsYou(asks, report{style: styler{on: true}})
	want := "\x1b[1mNeeds you\x1b[0m\n" +
		"  - Reply on #3\n" +
		"  - Reply on #8 — the next polako work shift picks it up, or resume it now:\n" +
		"      \x1b[36mpolako design -issue 8\x1b[0m"
	if got != want {
		t.Errorf("formatNeedsYou = %q, want %q", got, want)
	}
	got = formatNeedsYou(asks, report{style: styler{on: true}, tty: true})
	if want := "\x1b[1mNeeds you\x1b[0m\n  \x1b[36m→\x1b[0m Reply on #3\n"; !strings.HasPrefix(got, want) {
		t.Errorf("on a TTY formatNeedsYou = %q, want it to start %q", got, want)
	}
	flat := needsYouFlat(asks)
	if want := "reply on #8 — the next polako work shift picks it up, or resume it now: `polako design -issue 8`"; flat[1] != want {
		t.Errorf("flat = %q, want %q", flat[1], want)
	}
	if flat[0] != "reply on #3" {
		t.Errorf("flat = %q, want an ask with no command unchanged", flat[0])
	}
}
