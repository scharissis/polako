package main

// Where a plan or health batch waits and what queues it — the curation
// line a run ends on, and the wording its `proposed` notification shares.

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

// proposalsURL is the issue search that shows a batch for curation: what is
// open behind proposedLabel, narrowed to the batch milestone when the run had
// one. Built from the slug alone, no gh call. "" for anything but a plain
// owner/name — the rule issueURL keeps, for its reason: a fabricated link that
// 404s is worse than no link.
func proposalsURL(repo, milestone string) string {
	if !plainRepo(repo) {
		return ""
	}
	q := "is:open label:" + proposedLabel
	// Not %q: GitHub search has no backslash escape, so Go's \" breaks the
	// query. A title that holds a quote can't be searched for at all; the
	// unnarrowed search is wider but still opens.
	if milestone != "" && !strings.Contains(milestone, `"`) {
		q += ` milestone:"` + milestone + `"`
	}
	return fmt.Sprintf("https://github.com/%s/issues?%s", repo, url.Values{"q": {q}}.Encode())
}

// curationLine is the last thing a run that proposed something prints: where
// the batch is and what queues an issue. The run ends at the curation gate,
// and a report that stops at a dollar figure leaves the operator to remember
// what the gate is. gate is curationLabel's answer.
func curationLine(repo, milestone, gate string) string {
	where := "with `gh issue list --label " + proposedLabel + "`"
	if u := proposalsURL(repo, milestone); u != "" {
		where = "at " + u
	}
	return fmt.Sprintf("review them %s — %s", where, queueHow(gate))
}

// queueHow is what queues a proposal in this repo: dropping proposedLabel,
// plus adding gate when the repo has one — a gated shift skips an issue
// without it. The one wording curationLine and proposedNotifyReason share, so
// the two can't drift apart. With no gate known it stays general: -label can
// name a label setup never marked, so polako can't say none is needed.
func queueHow(gate string) string {
	if gate == "" {
		return fmt.Sprintf("remove the %s label to queue them, and add your gate label if your shifts use one", proposedLabel)
	}
	return fmt.Sprintf("remove the %s label and add %s to queue them", proposedLabel, gate)
}

// curationLabel finds the gate label the way status does: POLAKO_LABEL, else
// the one label setup marked. plan and health take no -label, so the
// environment is the only place an operator names one. None, several marked
// or a lookup gh can't answer all give "": the line goes general rather than
// guess, and a curation hint never fails a run that already filed.
func curationLabel(ctx context.Context, cfg config) string {
	if l := lookupEnv(cfg, envVarName("label")); l != "" {
		return l
	}
	name, _, err := markedGateLabel(ctx, cfg)
	if err != nil {
		return ""
	}
	return name
}
