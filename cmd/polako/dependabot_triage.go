package main

// Manual mode's two writes beyond the rebase ask (ticket 4 of
// docs/designs/done/should-we-add-dependabot-support-to.md): a red PR gets a
// `proposed` issue, a major bump one comment. Both are
// fixed wording plus GitHub's own identifiers — PR number, head sha, check
// names — never the PR's title or body, which carry upstream's text. Neither
// touches Dependabot's branch.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// dependabotMarkerPrefix starts the marker a red PR's issue carries,
// <!-- polako:dependabot=PR@SHA -->: the dedup, found by search.
const dependabotMarkerPrefix = "polako:dependabot="

// majorNotePrefix starts the marker on a major bump's comment. It names the
// head it was written on, for a reader; any one note covers the PR.
const majorNotePrefix = "polako:dependabot-major="

var majorNoteRE = regexp.MustCompile(`<!-- ` + regexp.QuoteMeta(majorNotePrefix) + `([0-9a-f]+) -->`)

func dependabotMarker(n int, head string) string {
	return fmt.Sprintf("<!-- %s%d@%s -->", dependabotMarkerPrefix, n, head)
}

// majorNoteHead is the head a major note names, if the comment is one.
func majorNoteHead(body string) (string, bool) {
	m := majorNoteRE.FindStringSubmatch(body)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// noteMajor comments once on a major bump. Once per PR, not per head: the
// pass's own rebase asks move the head every time the base does, and the
// note stays true across them. The error is only ever Ctrl+C; anything else
// logs and moves on.
func noteMajor(ctx context.Context, cfg config, n int, v dependabotView) error {
	if v.head == "" || len(v.noted) > 0 {
		return nil
	}
	body := "This is a major version bump, or one polako couldn't read as minor or patch, " +
		"so it needs a person to look before it merges. polako won't merge it or push to its branch.\n\n" +
		fmt.Sprintf("<!-- %s%s -->", majorNotePrefix, v.head)
	if _, err := gh(ctx, cfg, "pr", "comment", strconv.Itoa(n), "--body", body); err != nil {
		return dependabotSkip(ctx, cfg, n, fmt.Errorf("commenting on the major bump: %w", err))
	}
	cfg.logf("Dependabot PR #%d: major bump — commented that it needs a person", n)
	return nil
}

// fileDependabotIssue files the one `proposed` issue a red head gets, unless
// an issue already carries its marker. The error is only ever Ctrl+C.
func fileDependabotIssue(ctx context.Context, cfg config, n int, v dependabotView) error {
	if v.head == "" {
		return nil
	}
	marker := dependabotMarker(n, v.head)
	found, err := dependabotIssueFor(ctx, cfg, n, marker)
	if err != nil {
		return dependabotSkip(ctx, cfg, n, fmt.Errorf("looking for its issue: %w", err))
	}
	if found != 0 {
		cfg.detailf("Dependabot PR #%d: #%d already covers this head", n, found)
		return nil
	}
	declareProposedLabel(ctx, cfg)
	raw, err := gh(ctx, cfg, "issue", "create", "--title", "fix: "+dependabotIssueTitle(n),
		"--body", dependabotIssueBody(n, v.head, v.failing, marker), "--label", proposedLabel)
	if err != nil {
		return dependabotSkip(ctx, cfg, n, fmt.Errorf("filing its issue: %w", err))
	}
	if issue, err := issueNumberFromCreateOutput(raw); err == nil {
		cfg.logf("Dependabot PR #%d: filed #%d, proposed, for its failing checks", n, issue)
	} else {
		cfg.logf("Dependabot PR #%d: filed a proposed issue for its failing checks", n)
	}
	return nil
}

// dependabotIssueTitle is the searchable part of a red PR's issue title.
func dependabotIssueTitle(n int) string {
	return fmt.Sprintf("checks fail on Dependabot PR #%d", n)
}

// dependabotIssueFor is the issue that already covers this head, or 0: an
// open one for any head of PR n, or a closed one for this head. The pass
// asks for a rebase each time the base moves, so a red PR changes head
// often; one open issue is enough for all of them. A closed one only counts
// for its own head: a person closing it said no to that head, not to the
// next. The search is on the visible title, since GitHub's search isn't
// promised to index an HTML comment; each hit's body is then checked for the
// marker.
func dependabotIssueFor(ctx context.Context, cfg config, n int, marker string) (int, error) {
	raw, err := retryRead(ctx, cfg, "looking for a Dependabot PR's issue", func() ([]byte, error) {
		return gh(ctx, cfg, "issue", "list", "--state", "all", "--search", `"`+dependabotIssueTitle(n)+`" in:title`,
			"--json", "number,state,body", "--limit", "20")
	})
	if err != nil {
		return 0, err
	}
	var hits []struct {
		Number int    `json:"number"`
		State  string `json:"state"`
		Body   string `json:"body"`
	}
	if err := json.Unmarshal(raw, &hits); err != nil {
		return 0, fmt.Errorf("parsing the issue search: %w", err)
	}
	anyHead := fmt.Sprintf("<!-- %s%d@", dependabotMarkerPrefix, n)
	var covering []int
	for _, h := range hits {
		if strings.Contains(h.Body, marker) || (h.State == "OPEN" && strings.Contains(h.Body, anyHead)) {
			covering = append(covering, h.Number)
		}
	}
	if len(covering) == 0 {
		return 0, nil
	}
	// A head sha is public, so anyone could file and close a look-alike to
	// keep the real one from being filed: only a trusted author's counts.
	facts, err := retireFacts(ctx, cfg, covering)
	if err != nil {
		return 0, err
	}
	for _, m := range covering {
		if facts[m].trusted {
			return m, nil
		}
	}
	return 0, nil
}

// dependabotIssueBody is fixed wording plus identifiers. Check names come
// from the repo's own workflows or apps it installed; backticks and line
// breaks are dropped so one can't break out of its code span.
func dependabotIssueBody(n int, head string, failing []string, marker string) string {
	names := make([]string, 0, len(failing))
	for _, f := range failing {
		f = strings.NewReplacer("`", "", "\n", " ", "\r", " ").Replace(f)
		if f != "" {
			names = append(names, "`"+f+"`")
		}
	}
	checks := "its checks"
	if len(names) > 0 {
		checks = strings.Join(names, ", ")
	}
	return fmt.Sprintf("Dependabot PR #%d fails %s on head %s.\n\n"+
		"Find out why and fix it on the default branch, so the bump passes once Dependabot rebases it. "+
		"Don't push to the Dependabot branch: Dependabot stops managing a PR once anyone else does.\n\n"+
		"Filed by polako's Dependabot pass. Remove `proposed` to queue it; close it to leave this head alone.\n\n%s",
		n, checks, shortSHA(head), marker)
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}
