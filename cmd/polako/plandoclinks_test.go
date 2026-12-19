package main

// Issues that link a design doc by path count toward its state the way footer
// issues do (issue #837), within plandoclinks.go's filter.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestPlanDocsCountsHandLinkedIssues(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{
			// footer.md: planned by polako plan, as before.
			"1": {Open: true, Labels: []string{proposedLabel}, Body: planFooterFor("docs/designs/footer.md", "1a2b3c4")},
			// by-hand.md: a ticket a maintainer filed, linking the doc.
			"2": {Open: true, Body: "Ticket 1 of docs/designs/by-hand.md."},
			// stranger.md: the same link from someone outside the repo.
			"3": {Open: true, Body: "See docs/designs/stranger.md", Association: "NONE"},
			// requested.md: its own design request links it.
			"4": {Open: true, Labels: []string{designLabel}, Body: "Wrote docs/designs/requested.md for this."},
			// retiring.md: a retire issue with its marker but no footer.
			"5": {Open: true, Body: "Move docs/designs/retiring.md.\n\n" + retireMarker},
			// url.md: a full link to the file, open.
			"6": {Open: true, Body: "https://github.com/example/repo/blob/main/docs/designs/url.md#ticket-2"},
			// done/ and the old docs/plans/ alias both land on the same doc.
			"7": {Open: true, Body: "Was docs/designs/done/archived.md, also docs/plans/alias.md."},
			// A footer issue for footer.md that mentions another doc counts
			// only for its footer's doc.
			"8": {Open: true, Body: "Like docs/designs/mentioned.md.\n\n" + planFooterFor("docs/designs/footer.md", "1a2b3c4")},
		},
	})
	for _, name := range []string{"footer.md", "by-hand.md", "stranger.md", "requested.md", "retiring.md",
		"url.md", "alias.md", "mentioned.md"} {
		writeDesignDoc(t, cfg.dir, name)
	}
	done := filepath.Join(cfg.dir, "docs", "designs", "done")
	if err := os.MkdirAll(done, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(done, "archived.md"), []byte("# archived\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	snap, err := readPlanDocs(context.Background(), cfg)
	if err != nil {
		t.Fatalf("readPlanDocs: %v", err)
	}
	if snap.linksIncomplete {
		t.Error("linksIncomplete = true, want false — the search answered in full")
	}
	got := map[string]planDocStatus{}
	for _, d := range snap.docs {
		got[d.path] = d
	}
	for path, want := range map[string]planDocState{
		"docs/designs/footer.md":        planActive,
		"docs/designs/by-hand.md":       planActive,
		"docs/designs/stranger.md":      planDraft,
		"docs/designs/requested.md":     planDraft,
		"docs/designs/retiring.md":      planDraft,
		"docs/designs/url.md":           planActive,
		"docs/designs/alias.md":         planActive,
		"docs/designs/mentioned.md":     planDraft,
		"docs/designs/done/archived.md": planDone,
	} {
		if got[path].state != want {
			t.Errorf("%s state = %s, want %s", path, got[path].state, want)
		}
	}
	// Links feed the state, never what retire.go decides on.
	if d := got["docs/designs/by-hand.md"]; len(d.open)+len(d.closed)+len(d.retire) != 0 {
		t.Errorf("by-hand.md issue lists = %+v, want none: retire stays footer-only", d)
	}
	if drafts := draftDocs(snap); !slices.Contains(drafts, "docs/designs/stranger.md") ||
		slices.Contains(drafts, "docs/designs/by-hand.md") {
		t.Errorf("draftDocs = %v, want stranger.md named and by-hand.md not", drafts)
	}
}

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

	var moves, mentionAsk []needsYouAsk
	for _, ask := range planDocClauses(snap) {
		switch {
		case strings.HasPrefix(ask.say, "move "):
			moves = append(moves, ask)
		case strings.Contains(ask.say, "mention"):
			mentionAsk = append(mentionAsk, ask)
		}
	}
	if len(moves) != 1 || !strings.Contains(moves[0].say, "footer-done.md") {
		t.Errorf("move asks = %+v, want just footer-done.md's", moves)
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

// retire.go reads footers alone: no link search, so one gh call, and a doc
// planned by hand never looks finished to it.
func TestPlanFootersSkipTheLinkSearch(t *testing.T) {
	t.Parallel()
	cfg, _ := statusConfigFor(t, &ghState{
		Issues: map[string]*fakeIssue{"2": {Open: false, Body: "Ticket for docs/designs/by-hand.md."}},
	})
	writeDesignDoc(t, cfg.dir, "by-hand.md")
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)

	snap, err := readPlanFooters(context.Background(), cfg)
	if err != nil {
		t.Fatalf("readPlanFooters: %v", err)
	}
	if len(snap.docs) != 1 || snap.docs[0].state != planDraft {
		t.Errorf("docs = %+v, want by-hand.md a draft to retire.go", snap.docs)
	}
	argv, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(argv), "graphql") {
		t.Errorf("readPlanFooters ran the link search:\n%s", argv)
	}
}

// A link search past its bound, or one that fails, can't say a doc wasn't
// planned by hand, so no draft gets named and the report says why.
func TestPlanDocsLinkSearchIncomplete(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		setup func(st *ghState)
	}{
		{"past the bound", func(st *ghState) {
			for i := 1; i <= planDocLinksLimit+1; i++ {
				st.Issues[strconv.Itoa(i)] = &fakeIssue{Open: true, Body: "About docs/designs/flood.md."}
			}
		}},
		{"search fails", func(st *ghState) { st.FailReads = map[string]int{"api graphql": 100} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			st := &ghState{Issues: map[string]*fakeIssue{}}
			tc.setup(st)
			cfg, _ := statusConfigFor(t, st)
			writeDesignDoc(t, cfg.dir, "flood.md")
			writeDesignDoc(t, cfg.dir, "other.md")

			snap, err := readPlanDocs(context.Background(), cfg)
			if err != nil {
				t.Fatalf("readPlanDocs: %v", err)
			}
			if !snap.linksIncomplete {
				t.Fatal("linksIncomplete = false, want true")
			}
			if snap.truncated {
				t.Error("truncated = true, want false — only the link search fell short")
			}
			if drafts := draftDocs(snap); len(drafts) != 0 {
				t.Errorf("draftDocs = %v, want none named on an incomplete link search", drafts)
			}
			var out strings.Builder
			printPlanDocs(&out, report{}, snap)
			if !strings.Contains(out.String(), "linking a doc by path") {
				t.Errorf("report missing the link-search note:\n%s", out.String())
			}
		})
	}
}

// Footer issues and design requests all name a docs/designs path, but the
// search leaves them out, so a long plan history never fills the link bound
// and silences the draft hints.
func TestPlanDocsLinkBoundIgnoresFooterAndDesignIssues(t *testing.T) {
	t.Parallel()
	st := &ghState{Issues: map[string]*fakeIssue{}}
	for i := 1; i <= planDocLinksLimit+20; i++ {
		st.Issues[strconv.Itoa(i)] = &fakeIssue{Open: false, Body: planFooterFor("docs/designs/old.md", "abc0000")}
	}
	for i := planDocLinksLimit + 21; i <= 2*planDocLinksLimit+20; i++ {
		st.Issues[strconv.Itoa(i)] = &fakeIssue{Open: true, Labels: []string{designLabel}, Body: "Write docs/designs/old.md."}
	}
	cfg, _ := statusConfigFor(t, st)
	writeDesignDoc(t, cfg.dir, "old.md")
	writeDesignDoc(t, cfg.dir, "new.md")
	snap, err := readPlanDocs(context.Background(), cfg)
	if err != nil {
		t.Fatalf("readPlanDocs: %v", err)
	}
	if snap.linksIncomplete {
		t.Error("linksIncomplete = true, want false — none of these is a link")
	}
	if drafts := draftDocs(snap); !slices.Equal(drafts, []string{"docs/designs/new.md"}) {
		t.Errorf("draftDocs = %v, want just new.md", drafts)
	}
}

// Exactly at the bound is a complete answer.
func TestPlanDocsLinkSearchExactlyAtTheBound(t *testing.T) {
	t.Parallel()
	st := &ghState{Issues: map[string]*fakeIssue{}}
	for i := 1; i <= planDocLinksLimit; i++ {
		st.Issues[strconv.Itoa(i)] = &fakeIssue{Open: true, Body: "About docs/designs/flood.md."}
	}
	cfg, _ := statusConfigFor(t, st)
	writeDesignDoc(t, cfg.dir, "flood.md")
	snap, err := readPlanDocs(context.Background(), cfg)
	if err != nil {
		t.Fatalf("readPlanDocs: %v", err)
	}
	if snap.linksIncomplete {
		t.Error("linksIncomplete = true, want false at exactly planDocLinksLimit")
	}
}

func TestLinkedPlanDocs(t *testing.T) {
	t.Parallel()
	body := "See docs/designs/a.md, (docs/designs/done/b.md) and " +
		"https://github.com/o/r/blob/main/docs/plans/c.md#x, again docs/designs/a.md.\n\n" +
		"```\nmove docs/designs/fenced.md to docs/designs/done/\n```\n\n~~~\ndocs/designs/tilde.md\n~~~\n"
	want := []string{"docs/designs/a.md", "docs/designs/b.md", "docs/designs/c.md"}
	if got := linkedPlanDocs(body); !slices.Equal(got, want) {
		t.Errorf("linkedPlanDocs = %v, want %v", got, want)
	}
}
