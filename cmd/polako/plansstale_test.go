package main

import (
	"slices"
	"testing"
	"time"
)

// A draft untouched for 14 days gets its own ask saying why; younger, or with
// no commit time at all, it stays in the grouped one.
func TestStaleDraftGetsItsOwnAsk(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_800_000_000, 0)
	daysAgo := func(n int) int64 { return now.Add(-time.Duration(n) * 24 * time.Hour).Unix() }
	grouped := "Needs you\n" +
		"  - Propose tickets from this draft:\n" +
		"      polako plan -design docs/designs/x.md"
	for _, tc := range []struct {
		name      string
		committed int64
		want      string
		reasons   []string
	}{
		{"13 days", daysAgo(13), grouped, nil},
		{"no commit time", 0, grouped, nil},
		{"15 days", daysAgo(15), "Needs you\n" +
			"  - docs/designs/x.md is stale: untouched for 15d. Refresh it, plan it as is, or move it to docs/designs/done/ if it shipped:\n" +
			"      polako design -refresh docs/designs/x.md\n" +
			"      polako plan -design docs/designs/x.md\n" +
			"      git mv docs/designs/x.md docs/designs/done/",
			[]string{"untouched for 15d"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			plans := planDocsSnapshot{checkout: true, docs: []planDocStatus{
				{path: "docs/designs/x.md", state: planDraft, committed: tc.committed},
			}}
			markStaleDrafts(&plans, now)
			if got := plans.docs[0].staleReasons; !slices.Equal(got, tc.reasons) {
				t.Errorf("staleReasons = %q, want %q", got, tc.reasons)
			}
			if got := needsYou(statusSnapshot{plans: plans}); got != tc.want {
				t.Errorf("needsYou =\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

// A stale draft leaves the grouped ask, which still covers the fresh ones,
// and fillBacklogHint still sees every draft.
func TestStaleDraftLeavesFreshOnesGrouped(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_800_000_000, 0)
	plans := planDocsSnapshot{checkout: true, docs: []planDocStatus{
		{path: "docs/designs/old.md", state: planDraft, committed: now.Add(-30 * 24 * time.Hour).Unix()},
		{path: "docs/designs/new.md", state: planDraft, committed: now.Add(-time.Hour).Unix()},
	}}
	markStaleDrafts(&plans, now)
	asks := planDocClauses(plans)
	if len(asks) != 2 {
		t.Fatalf("asks = %+v, want a stale ask and a grouped one", asks)
	}
	if want := "propose tickets from this draft"; asks[1].say != want || !slices.Equal(asks[1].cmds, []string{"polako plan -design docs/designs/new.md"}) {
		t.Errorf("grouped ask = %+v, want only new.md", asks[1])
	}
	if got := draftDocs(plans); len(got) != 2 {
		t.Errorf("draftDocs = %q, want both drafts", got)
	}
	docs := statusDocFrom(config{}, statusSnapshot{plans: plans}).Plans.Docs
	if !slices.Equal(docs[0].StaleReasons, []string{"untouched for 30d"}) || docs[1].StaleReasons != nil {
		t.Errorf("stale_reasons = %q, %q; want old.md's only", docs[0].StaleReasons, docs[1].StaleReasons)
	}
}
