package main

import (
	"fmt"
	"strings"
	"time"
)

// staleDraftAge is how long a draft sits untouched before status asks about
// it on its own. A draft leaves the list only by being planned, so one that
// shipped another way or was dropped would otherwise ask to be planned
// forever (issue #871).
const staleDraftAge = 14 * 24 * time.Hour

// markStaleDrafts sets each draft's stale reasons against now. The reasons
// are a list so markDriftedDrafts (designdrift.go) only appends. A draft with no commit time counts as fresh: git couldn't say, and
// guessing old would tell someone to retire a design they just merged.
func markStaleDrafts(plans *planDocsSnapshot, now time.Time) {
	for i := range plans.docs {
		d := &plans.docs[i]
		if d.state != planDraft || d.committed == 0 {
			continue
		}
		if age := now.Sub(time.Unix(d.committed, 0)); age >= staleDraftAge {
			d.staleReasons = append(d.staleReasons, fmt.Sprintf("untouched for %dd", int(age/(24*time.Hour))))
		}
	}
}

// staleDraftAsk is one stale draft's own ask: why it's stale, and the three
// ways out of the list. Refresh comes first whatever the reason: it keeps the
// design and fixes what moved under it.
func staleDraftAsk(path string, reasons []string) needsYouAsk {
	return needsYouAsk{
		say: fmt.Sprintf("%s is stale: %s. Refresh it, plan it as is, or move it to %s/ if it shipped",
			path, strings.Join(reasons, "; "), planDocsDoneDir),
		cmds: []string{"polako design -refresh " + path, "polako plan -design " + path,
			fmt.Sprintf("git mv %s %s/", path, planDocsDoneDir)},
	}
}
