package main

// status's side of the retire sweep (retire.go). A done design either gets
// its retire issue from the next work shift, already has one, or never will.
// Only the last needs a person, and the ask is `polako plan -retire`, never a
// hand `git mv`: that authors in the mirror and races the shift's own PR.

import (
	"context"
	"fmt"
	"strings"
)

// retireAsked is whether status decides a verdict for d: a done doc still
// directly under docs/designs/, the same set the sweep looks at. Needs a
// checkout, since footer paths alone can't say whether it already moved.
func retireAsked(d planDocStatus, checkout bool) bool {
	return checkout && d.state == planDone && strings.HasPrefix(d.path, planDocsDir+"/") &&
		!strings.HasPrefix(d.path, planDocsDoneDir+"/") && d.path != designsReadmePath && !d.nameTaken
}

// markRetireVerdicts sets each done doc's verdict, from one retireFacts query
// over all of them, skipped when none is done. cfg.label is the gate label
// status already scopes by. A query that fails, or a truncated footer search,
// leaves them unknown rather than failing the report.
func markRetireVerdicts(ctx context.Context, cfg config, plans *planDocsSnapshot) {
	idx := setRetireVerdicts(plans, cfg.label, func(issues []int) (map[int]retireFact, error) {
		return retireFacts(ctx, cfg, issues)
	})
	if len(idx) > 0 {
		markRetireHolds(ctx, cfg, plans, idx)
	}
}

// setRetireVerdicts is markRetireVerdicts up to the holds, with the facts
// query passed in so the snapshot replay (snapshot_test.go) can answer it.
// It returns the docs it decided for: none when none was done, or when
// every verdict is unknown, since holds have nothing to add then.
func setRetireVerdicts(plans *planDocsSnapshot, label string, readFacts func([]int) (map[int]retireFact, error)) []int {
	var asked []int
	var idx []int
	for i, d := range plans.docs {
		if !retireAsked(d, plans.checkout) {
			continue
		}
		idx = append(idx, i)
		asked = append(asked, d.open...)
		asked = append(asked, d.closed...)
		asked = append(asked, d.retire...)
	}
	if len(idx) == 0 {
		return nil
	}
	plans.retireLabel = label
	// A truncated search may have dropped an open issue naming the doc, and
	// the sweep re-asks per doc, so "retires next shift" would be a guess.
	if plans.truncated {
		for _, i := range idx {
			plans.docs[i].verdict = retireUnknown
		}
		return nil
	}
	var facts map[int]retireFact
	if len(asked) > 0 {
		var err error
		if facts, err = readFacts(asked); err != nil {
			for _, i := range idx {
				plans.docs[i].verdict = retireUnknown
			}
			return nil
		}
	}
	for _, i := range idx {
		plans.docs[i].verdict = retireVerdictFor(label, plans.docs[i], facts, nil)
	}
	return idx
}

// markRetireHolds reads what holds back each doc in idx not yet filed for,
// the sweep's and `plan -retire`'s check alike: one open-PR listing, then
// -dir. A held doc's ask would only be refused, so a PR hold asks nothing
// (the PR clearing clears it) and local edits ask for themselves. A listing
// that fails makes "retires next shift" unknown, since the sweep files
// nothing then; a doc already asking for plan -retire keeps its ask, which
// runs the same check and says what holds it.
func markRetireHolds(ctx context.Context, cfg config, plans *planDocsSnapshot, idx []int) {
	var waiting []int
	for _, i := range idx {
		if v := plans.docs[i].verdict; v != retireFiled && v != retireUnknown {
			waiting = append(waiting, i)
		}
	}
	if len(waiting) == 0 {
		return
	}
	// Past the cap the sweep checks the newest PRs and files anyway, so
	// status reads the same partial set and says nothing more.
	prs, _, err := openPRsByFile(ctx, cfg)
	for _, i := range waiting {
		d := &plans.docs[i]
		if err != nil {
			if d.verdict == retireFiles {
				d.verdict = retireUnknown
			}
			continue
		}
		d.hold, d.dir = retireHoldFor(ctx, cfg, d.path, prs), cfg.dir
	}
}

// retireAsk is the needs-you ask for a done doc no shift will retire, and
// false for one that needs nothing: the next shift files for it, or a retire
// issue already exists.
func retireAsk(d planDocStatus, label string) (needsYouAsk, bool) {
	switch {
	case d.hold.pr != 0:
		return needsYouAsk{}, false
	case d.hold.local:
		return needsYouAsk{say: fmt.Sprintf("stash your edits to %s in %s, or commit them on a branch of their own: its retire waits on them", d.path, d.dir)}, true
	}
	var say string
	switch d.verdict {
	case retireNotShipped:
		say = fmt.Sprintf("every issue on %s closed as not planned: retire it if it's dropped", d.path)
	case retireNoGateLabel:
		say = fmt.Sprintf("no issue on %s carries %s, so no work shift retires it: retire it if it shipped", d.path, label)
	case retireUntrusted:
		say = fmt.Sprintf("only outside contributors' issues name %s, so no work shift retires it: retire it if it shipped", d.path)
	case retireUnknown:
		say = fmt.Sprintf("couldn't check whether a work shift retires %s: retire it if none does", d.path)
	default:
		return needsYouAsk{}, false
	}
	return needsYouAsk{say: say, cmds: []string{"polako plan -retire " + d.path}}, true
}
