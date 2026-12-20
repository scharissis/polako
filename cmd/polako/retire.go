package main

// Garbage-collecting a finished design: once every issue proposed from a
// document under docs/designs/ is closed, file one issue asking for it to move
// to docs/designs/done/ — the "Retire on close" step in
// docs/designs/done/plan-conventions.md. The shift sweeps once at its start,
// again after each merge it sees, and again right after it closes an epic.
//
// The issue is filed ready: no `proposed`, and the shift's own -label when it
// has one, so this shift or the next works it and the human step is merging
// the PR. That's safe because the body is fixed wording plus a path that
// exists in this checkout, never issue text, and because only footers a
// trusted author wrote can make a document look done (retireTrust).
//
// A doc an open PR changes, or one with local edits in -dir, waits for the
// next sweep (retirewait.go).
//
// Best-effort: nothing here can turn a shift into a failure. A read, a query
// or a create that fails is a warning and the shift carries on — worst case a
// finished design sits unmoved, which status still points out.

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// retireMarker marks a retire issue's body, so a later sweep knows the
// document already had one — open or closed. A closed, unmerged one is a
// human saying no, and refiling every shift would argue with them.
const retireMarker = "<!-- polako:retire -->"

// retiredDoc is one retire issue this shift filed, for the exit summary.
// container is the epic whose close triggered it, 0 on the plain route.
type retiredDoc struct {
	container int
	doc       string
	issue     int
}

// isRetireIssue reports whether body is a retire issue's. Bodies filed before
// the marker existed are known by their fixed opening.
func isRetireIssue(body string) bool {
	return strings.Contains(body, retireMarker) ||
		(strings.HasPrefix(body, "Every issue proposed from ") && strings.Contains(body, "Move the document, unchanged"))
}

// retireFinishedDocs files a retire issue for every finished design that has
// none. closedNow is the epics this pass just closed and finished every issue
// this shift merged or closed: the search may still show them open for a
// minute, so they count as closed here. filed is every document this shift
// already retired — checked first, for the same index-lag reason: the search
// can't be trusted to see a create from seconds ago. err is non-nil only for
// a context cancellation.
func retireFinishedDocs(ctx context.Context, cfg config, closedNow []containerInfo, finished map[int]bool, filed map[string]bool) ([]retiredDoc, error) {
	// No designs in this checkout means nothing to retire, and no reason to
	// spend a search finding that out — most repos never have the folder.
	if docs, ok := localPlanDocs(cfg.dir); !ok || len(docs) == 0 {
		return nil, nil
	}
	plans, err := readPlanFooters(ctx, cfg)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		cfg.narrate(sevWarning, "Could not list plan-stamped issues to look for finished designs (%v) — "+
			"none retired this pass", err)
		return nil, nil
	}
	epics := map[int]bool{}
	for _, c := range closedNow {
		epics[c.number] = true
	}
	justClosed := maps.Clone(epics)
	maps.Copy(justClosed, finished)
	var candidates []planDocStatus
	for _, d := range plans.docs {
		if !retireEligible(d, justClosed, filed) {
			continue
		}
		// Past planDocsLimit the repo-wide search may have missed some or all
		// of this doc's issues — the oldest drop off first — and a doc that
		// only looks done gets a bogus PR. Ask again for this doc alone.
		if plans.truncated {
			var err error
			if d, err = docPlanStatus(ctx, cfg, d.path); err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				cfg.narrate(sevWarning, "Could not list the issues naming %s (%v) — not retired this pass", d.path, err)
				continue
			}
			if !retireEligible(d, justClosed, filed) {
				continue
			}
		}
		if len(d.open)+len(d.closed) > 0 {
			candidates = append(candidates, d)
		}
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	var asked []int
	for _, d := range candidates {
		asked = append(asked, d.open...)
		asked = append(asked, d.closed...)
		asked = append(asked, d.retire...)
	}
	facts, err := retireFacts(ctx, cfg, asked)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		cfg.narrate(sevWarning, "Could not check who wrote the issues naming a finished design (%v) — "+
			"none retired this pass", err)
		return nil, nil
	}

	var retired []retiredDoc
	var prs map[string]int // read once, and only once a doc would file
	for _, d := range candidates {
		if !retireDecided(cfg, d, facts, justClosed) {
			continue
		}
		if prs == nil {
			var partial bool
			if prs, partial, err = openPRsByFile(ctx, cfg); err != nil {
				if ctx.Err() != nil {
					return retired, ctx.Err()
				}
				cfg.narrate(sevWarning, "Could not list open PRs to check none changes a finished design (%v) — "+
					"none retired this pass", err)
				return retired, nil
			}
			if partial {
				partialPRsWarning(cfg)
			}
		}
		if h := retireHoldFor(ctx, cfg, d.path, prs); h.held() {
			cfg.logf("Not retiring %s yet: %s", d.path, h.why(cfg.dir))
			continue
		}
		naming := append(slices.Clone(d.open), d.closed...)
		container := 0
		for _, n := range naming {
			if epics[n] && (container == 0 || n < container) {
				container = n
			}
		}
		issue, err := fileRetireIssue(ctx, cfg, d.path, container)
		if err != nil {
			if ctx.Err() != nil {
				return retired, ctx.Err()
			}
			cfg.narrate(sevWarning, "Could not file a retire issue for %s (%v) — file one by hand, or wait for "+
				"the next shift to try again", d.path, err)
			continue
		}
		filed[d.path] = true
		if container != 0 {
			cfg.logf("Epic #%d: filed #%d to retire %s", container, issue, d.path)
		} else {
			cfg.logf("Filed #%d to retire %s — every issue it proposed is closed", issue, d.path)
		}
		retired = append(retired, retiredDoc{container: container, doc: d.path, issue: issue})
	}
	return retired, nil
}

// retireEligible is status's done rule, read for filing: a design still in
// docs/designs/ with every issue proposed from it closed. The caller also
// wants at least one such issue, and whether a retire issue already exists
// waits for retireFacts.
func retireEligible(d planDocStatus, justClosed map[int]bool, filed map[string]bool) bool {
	if !strings.HasPrefix(d.path, planDocsDir+"/") || strings.HasPrefix(d.path, planDocsDoneDir+"/") ||
		d.path == designsReadmePath || filed[d.path] || d.nameTaken {
		return false
	}
	for _, n := range d.open {
		if !justClosed[n] {
			return false
		}
	}
	return true
}

// docPlanStatus is readPlanDocs for one doc: the issues whose footer names
// it, from a search narrowed by its file name, which also finds footers
// still on the pre-#554 docs/plans/ path. Still truncated means still
// unsure, so it errors rather than guess.
func docPlanStatus(ctx context.Context, cfg config, doc string) (planDocStatus, error) {
	base := doc[strings.LastIndexByte(doc, '/')+1:]
	raw, err := retryRead(ctx, cfg, "listing the issues naming "+doc, func() ([]byte, error) {
		return gh(ctx, cfg, "issue", "list", "--state", "all",
			"--search", `"`+planFooterSearchPhrase+`" "`+base+`" in:body`,
			"--json", "number,state,labels,body", "--limit", strconv.Itoa(planDocsLimit+1))
	})
	if err != nil {
		return planDocStatus{path: doc}, err
	}
	var issues []ghPlanIssue
	if err := json.Unmarshal(raw, &issues); err != nil {
		return planDocStatus{path: doc}, fmt.Errorf("parsing the issue list: %w", err)
	}
	if len(issues) > planDocsLimit {
		return planDocStatus{path: doc}, fmt.Errorf("more than %d issues name it", planDocsLimit)
	}
	issues = slices.DeleteFunc(issues, func(is ghPlanIssue) bool {
		f, ok := parsePlanFooter(is.Body)
		return !ok || canonicalPlanDocPath(f.doc) != doc
	})
	return planDocStatusFrom(doc, issues, nil), nil
}

// retireDecided is whether the sweep files for d: retireVerdictFor says so.
func retireDecided(cfg config, d planDocStatus, facts map[int]retireFact, justClosed map[int]bool) bool {
	return retireVerdictFor(cfg.label, d, facts, justClosed) == retireFiles
}

// retireVerdict is what the sweep does about a done design, and when it does
// nothing, why. status reads the same verdict (plansretire.go), so it asks a
// person to act only on a doc no shift will retire.
type retireVerdict string

const (
	retireFiles       retireVerdict = "next_shift"
	retireFiled       retireVerdict = "filed"
	retireNotShipped  retireVerdict = "not_shipped"
	retireNoGateLabel retireVerdict = "no_gate_label"
	retireUntrusted   retireVerdict = "untrusted_only"
	// retireUnknown is status's alone: retireFacts failed, so it can't say.
	retireUnknown retireVerdict = "unknown"
)

// retireVerdictFor is the rest of the rule, on what retireFacts read. Only
// trusted authors count, since anyone can paste a footer or the retire
// marker. A trusted retire issue, open or closed, means one was filed. At
// least one trusted issue has to have shipped — closed as completed, or
// just finished by this shift — so a design whose tickets were all closed
// as not planned isn't retired. With a label, at least one trusted issue
// has to carry it: two shifts with disjoint labels then retire different
// docs rather than racing on the same one.
func retireVerdictFor(label string, d planDocStatus, facts map[int]retireFact, justClosed map[int]bool) retireVerdict {
	if slices.ContainsFunc(d.retire, func(n int) bool { return facts[n].trusted }) {
		return retireFiled
	}
	trusted, shipped, inScope := false, false, label == ""
	for _, n := range append(slices.Clone(d.open), d.closed...) {
		f := facts[n]
		if !f.trusted {
			continue
		}
		trusted = true
		shipped = shipped || justClosed[n] || f.completed
		inScope = inScope || hasLabel(f.labels, label)
	}
	switch {
	case !trusted:
		return retireUntrusted
	case !shipped:
		return retireNotShipped
	case !inScope:
		return retireNoGateLabel
	}
	return retireFiles
}

// retireFact is what retireFacts reads about one issue.
type retireFact struct {
	trusted   bool
	completed bool
	labels    []ghLabel
}

// retireFacts asks GitHub who opened each issue, how it closed and its
// labels, in one GraphQL query: gh issue list has no author association.
// Trusted is trustedReviewer's three, OWNER, MEMBER or COLLABORATOR.
// Completed is a stateReason of COMPLETED, or none, which is how an issue
// closed before GitHub had close reasons reads.
func retireFacts(ctx context.Context, cfg config, issues []int) (map[int]retireFact, error) {
	owner, name, ok := strings.Cut(cfg.repo, "/")
	if !ok {
		return nil, fmt.Errorf("no repository name to ask about (got %q)", cfg.repo)
	}
	var asks strings.Builder
	for _, n := range issues {
		fmt.Fprintf(&asks, " i%d: issue(number: %d) { authorAssociation stateReason labels(first: 50) { nodes { name } } }", n, n)
	}
	query := "query($owner: String!, $name: String!) { repository(owner: $owner, name: $name) {" +
		asks.String() + " } }"
	raw, err := retryRead(ctx, cfg, "checking who opened the issues naming a finished design", func() ([]byte, error) {
		return gh(ctx, cfg, "api", "graphql", "-f", "query="+query, "-f", "owner="+owner, "-f", "name="+name)
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Data struct {
			Repository map[string]*struct {
				AuthorAssociation string    `json:"authorAssociation"`
				StateReason       string    `json:"stateReason"`
				Labels            ghLabelsV `json:"labels"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("parsing the author query: %w", err)
	}
	facts := map[int]retireFact{}
	for _, n := range issues {
		is := resp.Data.Repository["i"+strconv.Itoa(n)]
		if is == nil {
			continue
		}
		facts[n] = retireFactOf(is.AuthorAssociation, is.StateReason, is.Labels.Nodes)
	}
	return facts, nil
}

// retireFactOf is one issue's fact from what GitHub said about it.
func retireFactOf(authorAssociation, stateReason string, labels []ghLabel) retireFact {
	return retireFact{
		trusted:   trustedReviewer(authorAssociation),
		completed: stateReason == "" || stateReason == "COMPLETED",
		labels:    labels,
	}
}

// ghLabelsV is a GraphQL labels connection, names only.
type ghLabelsV struct {
	Nodes []ghLabel `json:"nodes"`
}

// fileRetireIssue creates the retire issue and returns its number. Never
// `proposed`: the shift's own -label, when it has one, is the operator's
// opt-in, and the PR is still one a human merges.
func fileRetireIssue(ctx context.Context, cfg config, doc string, container int) (int, error) {
	args := []string{"issue", "create", "--title", retireIssueTitle(doc), "--body", retireIssueBody(doc, container)}
	if cfg.label != "" {
		args = append(args, "--label", cfg.label)
	}
	raw, err := gh(ctx, cfg, args...)
	if err != nil {
		return 0, err
	}
	return issueNumberFromCreateOutput(raw)
}

// issueNumberFromCreateOutput reads the issue number off the end of the URL
// `gh issue create` prints on success.
func issueNumberFromCreateOutput(raw []byte) (int, error) {
	url := strings.TrimSpace(string(raw))
	i := strings.LastIndexByte(url, '/')
	if i < 0 {
		return 0, fmt.Errorf("unrecognised `gh issue create` output: %q", url)
	}
	n, err := strconv.Atoi(url[i+1:])
	if err != nil {
		return 0, fmt.Errorf("unrecognised `gh issue create` output: %q", url)
	}
	return n, nil
}

// retireIssueTitle is the title every retire issue is filed under, by the
// sweep or by `plan -retire`.
func retireIssueTitle(doc string) string {
	return fmt.Sprintf("docs: move %s to done/ — every issue it proposed is closed", doc)
}

// retireIssueBody is fixed wording built from the document's path alone, plus
// the epic that closed when there was one. It ends with the marker and the
// same footer the document's proposals carry, so the next sweep groups it
// with the document and files nothing.
func retireIssueBody(doc string, container int) string {
	return retireIssueBodyBy(doc, container, "work")
}

// retireIssueBodyBy is retireIssueBody naming the verb that filed it.
func retireIssueBodyBy(doc string, container int, verb string) string {
	done := planDocsDoneDir + "/" + strings.TrimPrefix(doc, planDocsDir+"/")
	why := ""
	if container != 0 {
		why = fmt.Sprintf(" — #%d was the last", container)
	}
	return fmt.Sprintf("Every issue proposed from %s is closed%s. Move the document, "+
		"unchanged: `git mv %s %s`, then fix any inbound links. Behaviour it describes that is now "+
		"true belongs in `docs/` proper. Nothing is deleted.\n\n%s\n%s%s — filed by polako %s; edit freely.",
		doc, why, doc, done, retireMarker, planFooterPrefix, doc, verb)
}
