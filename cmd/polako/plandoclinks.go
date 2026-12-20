package main

// A design planned by hand has tickets with no plan footer, so the footer
// derivation (plans.go) reads it as a draft forever, and status keeps telling
// someone to run `polako plan` on it — which files its tickets twice (issue
// #837). So an open issue that links the doc by path lifts a doc with no
// footer issues out of draft. A link never makes a doc done, though: a
// closed mention may only have quoted it (issue #910, planDocStatusFrom).
// retire.go stays footer-only: it reads readPlanFooters and never sees these.
//
// Only some linking issues count. A design request (`design`) links the doc
// it asked for but isn't a ticket for it. A retire issue has its own column.
// An issue with a plan footer belongs to its footer's doc, even when its body
// points at another doc for context. And only an OWNER, MEMBER or
// COLLABORATOR's issue counts: on a public repo anyone can open one that
// mentions a path, and that shouldn't be enough to hide a draft.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// planDocLinksLimit bounds the link search: GitHub's GraphQL search pages at
// 100 at most, and one page keeps the whole report at two gh calls. Past it,
// issueCount says so and the draft hints go quiet rather than guess.
const planDocLinksLimit = 100

// planDocLinkSearchPhrase is what the search asks bodies for. A done/ path and
// a full GitHub URL to the file both contain it. The pre-#554 docs/plans/
// alias isn't searched — linkedPlanDocs still reads it off a body the search
// found for another reason.
const planDocLinkSearchPhrase = planDocsDir

// planDocLinkPattern finds a design doc's path in prose or a URL. The name
// stops at anything that can't be in one, so a trailing `)` or `#section`
// isn't part of it.
var planDocLinkPattern = regexp.MustCompile(`docs/(?:designs|plans)/(?:done/)?([A-Za-z0-9._-]+\.md)`)

// linkedPlanDocs is every doc body links, by its canonical
// docs/designs/<name>.md key — the one a done/ doc's footers already group
// under — once each, in order of first mention. A path inside a code fence
// is quoted output, such as a pasted status table, not a link (issue #910).
func linkedPlanDocs(body string) []string {
	var docs []string
	for _, line := range scanMarkdown(body) {
		if line.fenced {
			continue
		}
		for _, m := range planDocLinkPattern.FindAllStringSubmatch(line.text, -1) {
			doc := planDocsDir + "/" + m[1]
			if !slices.Contains(docs, doc) {
				docs = append(docs, doc)
			}
		}
	}
	return docs
}

// ghLinkIssue is one node of the link search.
type ghLinkIssue struct {
	Number            int       `json:"number"`
	State             string    `json:"state"`
	AuthorAssociation string    `json:"authorAssociation"`
	Body              string    `json:"body"`
	Labels            ghLabelsV `json:"labels"`
}

// asLink is the node as a plans row, and whether it counts as a link at all —
// the filter in the package comment above.
func (is ghLinkIssue) asLink() (ghPlanIssue, bool) {
	row := ghPlanIssue{Number: is.Number, State: is.State, Body: is.Body, Labels: is.Labels.Nodes}
	if is.Number == 0 || !trustedReviewer(is.AuthorAssociation) || isRetireIssue(is.Body) ||
		hasLabel(row.Labels, designLabel) {
		return row, false
	}
	_, footer := parsePlanFooter(is.Body)
	return row, !footer
}

// readDocLinks groups the issues that count as links by the doc they link.
// complete is false when the search failed or hit planDocLinksLimit: a
// missing link can only make a planned doc look like a draft, so the caller
// stops naming drafts rather than invite a second `plan` run.
func readDocLinks(ctx context.Context, cfg config) (byDoc map[string][]ghPlanIssue, complete bool) {
	owner, name, ok := strings.Cut(cfg.repo, "/")
	if !ok {
		return nil, false
	}
	query := "query($q: String!) { search(query: $q, type: ISSUE, first: " + strconv.Itoa(planDocLinksLimit) +
		") { issueCount nodes { ... on Issue { number state authorAssociation body " +
		"labels(first: 50) { nodes { name } } } } } }"
	// Footer issues (retire issues carry the footer too) and design requests
	// are left out by the search itself, not just by asLink: every one names
	// a docs/designs path, and counted against the bound they'd fill it on
	// any repo with a real plan history, silencing the draft hints for good.
	search := fmt.Sprintf(`repo:%s/%s is:issue in:body "%s" NOT "%s" -label:%s`,
		owner, name, planDocLinkSearchPhrase, planFooterSearchPhrase, designLabel)
	raw, err := retryRead(ctx, cfg, "listing issues that link a design doc", func() ([]byte, error) {
		return gh(ctx, cfg, "api", "graphql", "-f", "query="+query, "-f", "q="+search)
	})
	if err != nil {
		return nil, false
	}
	var resp struct {
		Data struct {
			Search struct {
				IssueCount int           `json:"issueCount"`
				Nodes      []ghLinkIssue `json:"nodes"`
			} `json:"search"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, false
	}
	return docLinksFrom(resp.Data.Search.Nodes, resp.Data.Search.IssueCount)
}

// docLinksFrom is readDocLinks on the search's answer: its nodes, and how
// many issues it says matched.
func docLinksFrom(nodes []ghLinkIssue, issueCount int) (byDoc map[string][]ghPlanIssue, complete bool) {
	byDoc = map[string][]ghPlanIssue{}
	for _, is := range nodes {
		row, ok := is.asLink()
		if !ok {
			continue
		}
		for _, doc := range linkedPlanDocs(is.Body) {
			byDoc[doc] = append(byDoc[doc], row)
		}
	}
	return byDoc, issueCount <= len(nodes)
}
