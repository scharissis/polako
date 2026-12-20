package main

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// A closed mention never makes a doc done (issue #910): with no footer
// issues the doc stays a draft and its plan ask names the mentions, a path
// in a fence isn't a link, and footers alone decide a doc that has them.
func TestPlanDocsClosedLinksNeverMakeADocDone(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{
			"2": {Open: false, Body: "Same shape as docs/designs/mentioned.md."},
			"3": {Open: false, Body: "Also see docs/designs/mentioned.md."},
			"4": {Open: true, Body: "status says:\n\n```\n| docs/designs/quoted.md | draft |\n```\n"},
			"5": {Open: false, Body: planFooterFor("docs/designs/footer-done.md", "1a2b3c4")},
			"6": {Open: true, Body: "Follow-up to docs/designs/footer-done.md."},
		},
	})
	for _, name := range []string{"mentioned.md", "quoted.md", "footer-done.md"} {
		writeDesignDoc(t, cfg.dir, name)
	}
	snap, err := readPlanDocs(context.Background(), cfg)
	if err != nil {
		t.Fatalf("readPlanDocs: %v", err)
	}
	got := map[string]planDocStatus{}
	for _, d := range snap.docs {
		got[d.path] = d
	}
	for path, want := range map[string]planDocState{
		"docs/designs/mentioned.md":   planDraft,
		"docs/designs/quoted.md":      planDraft,
		"docs/designs/footer-done.md": planDone,
	} {
		if got[path].state != want {
			t.Errorf("%s state = %s, want %s", path, got[path].state, want)
		}
	}
	if m := got["docs/designs/mentioned.md"].mentions; !slices.Equal(m, []int{2, 3}) {
		t.Errorf("mentioned.md mentions = %v, want [2 3]", m)
	}
	if m := got["docs/designs/quoted.md"].mentions; len(m) != 0 {
		t.Errorf("quoted.md mentions = %v, want none: a fenced path isn't a link", m)
	}

	markRetireVerdicts(context.Background(), cfg, &snap)
	for _, d := range snap.docs {
		if want := map[bool]retireVerdict{true: retireFiles}[d.path == "docs/designs/footer-done.md"]; d.verdict != want {
			t.Errorf("%s verdict = %q, want %q", d.path, d.verdict, want)
		}
	}
	var mentionAsk []needsYouAsk
	for _, ask := range planDocClauses(snap) {
		if strings.Contains(ask.say, "retire") {
			t.Errorf("ask %q, want no retire ask: footer-done.md retires next shift", ask.say)
		}
		if strings.Contains(ask.say, "mention") {
			mentionAsk = append(mentionAsk, ask)
		}
	}
	wantSay := "propose tickets from this draft (#2 and #3 mention it: check they didn't plan it by hand)"
	if len(mentionAsk) != 1 || mentionAsk[0].say != wantSay ||
		!slices.Equal(mentionAsk[0].cmds, []string{"polako plan -design docs/designs/mentioned.md"}) {
		t.Errorf("mention asks = %+v, want one: %q", mentionAsk, wantSay)
	}
	// The empty-backlog hint has no room for the warning, so it names the
	// draft nobody mentions instead.
	if hint := fillBacklogHint(cfg.dir, snap); hint != "fill it with `polako plan -design docs/designs/quoted.md`" {
		t.Errorf("fillBacklogHint = %q, want quoted.md, never mentioned.md", hint)
	}
}

func TestMentionsNote(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in   []int
		want string
	}{
		{nil, ""},
		{[]int{848}, " (#848 mentions it: check they didn't plan it by hand)"},
		{[]int{837, 848, 864}, " (#837, #848 and #864 mention it: check they didn't plan it by hand)"},
	} {
		if got := mentionsNote(tc.in); got != tc.want {
			t.Errorf("mentionsNote(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
