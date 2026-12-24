package main

// Health's ledger (docs/designs/health-loop.md, ticket 2): every issue
// `polako health` filed and what became of it, read back from GitHub each
// time and stored nowhere. status prints one row from it, and a health run is
// handed it as its memory (healthmemory.go).
//
// The hard part is a close. Closing a proposal is how a person says no
// (docs/planning.md), but finished work is closed too, sometimes by a commit
// with no PR, and calling that declined would teach health never to look
// there again. So the closed event decides, and it's only in GraphQL, as is
// who opened the issue. One search answers all of it.

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// healthLedgerPage is GitHub's largest search page, and healthLedgerLimit
	// how many issues are read before the ledger says it was cut short.
	healthLedgerPage  = 100
	healthLedgerLimit = 500

	// healthWaitingCap is how many proposals the design lets wait on a person.
	// Shown, not enforced: no run stops at it yet.
	healthWaitingCap = 5

	// healthUnmarked stands in for the lens of an issue with no readable
	// marker: all of them before issue #1141, and any a curator edited it out of.
	healthUnmarked = "unmarked"
)

type healthState string

const (
	healthWaiting  healthState = "waiting"  // open, with proposed
	healthApproved healthState = "approved" // open, without it
	healthBuilt    healthState = "built"    // closed by a merged PR or a commit
	healthDeclined healthState = "declined" // closed any other way
)

// healthStates is the order a lens's counts are shown in.
var healthStates = []healthState{healthWaiting, healthApproved, healthBuilt, healthDeclined}

// healthIssue is one issue health filed. marker is the zero value when the
// body has none that parses. sha is the commit its footer says it was filed at.
type healthIssue struct {
	number int
	title  string
	state  healthState
	marker findingMarker
	sha    string
	// closedAt is zero for an open one.
	closedAt time.Time
}

// healthLedger is what readHealthLedger found, newest issue first. truncated
// means there are older ones it didn't read.
type healthLedger struct {
	issues    []healthIssue
	truncated bool
}

// healthLensCount is how many of one lens's findings are in each state.
type healthLensCount struct {
	lens   string
	counts map[healthState]int
}

// ghHealthIssue is one node of the search.
type ghHealthIssue struct {
	Number            int       `json:"number"`
	Title             string    `json:"title"`
	State             string    `json:"state"`
	ClosedAt          time.Time `json:"closedAt"`
	StateReason       string    `json:"stateReason"`
	AuthorAssociation string    `json:"authorAssociation"`
	Body              string    `json:"body"`
	Labels            ghLabelsV `json:"labels"`
	SubIssues         struct {
		Total int `json:"total"`
	} `json:"subIssuesSummary"`
	ClosingPRs struct {
		Nodes []struct {
			Merged     bool `json:"merged"`
			Repository struct {
				NameWithOwner string `json:"nameWithOwner"`
			} `json:"repository"`
		} `json:"nodes"`
	} `json:"closedByPullRequestsReferences"`
	Closed struct {
		Nodes []struct {
			// Closer is null for a close by hand, `gh issue close` included.
			Closer *struct {
				Type   string `json:"__typename"`
				Merged bool   `json:"merged"`
			} `json:"closer"`
		} `json:"nodes"`
	} `json:"timelineItems"`
}

var healthLedgerQuery = "query($q: String!, $after: String) { search(query: $q, type: ISSUE, first: " +
	strconv.Itoa(healthLedgerPage) + ", after: $after) { pageInfo { hasNextPage endCursor } nodes { ... on Issue { " +
	"number title state closedAt stateReason authorAssociation body labels(first: 50) { nodes { name } } subIssuesSummary { total } " +
	"closedByPullRequestsReferences(first: 20) { nodes { merged repository { nameWithOwner } } } " +
	"timelineItems(last: 10,itemTypes: [CLOSED_EVENT]) { nodes { ... on ClosedEvent { " +
	"closer { __typename ... on PullRequest { merged } } } } } } } } }"

// readHealthLedger reads every issue health filed, newest first, up to
// healthLedgerLimit. A page that fails fails the whole read: a ledger missing
// its middle would undercount without saying so.
func readHealthLedger(ctx context.Context, cfg config) (healthLedger, error) {
	if !strings.Contains(cfg.repo, "/") {
		return healthLedger{}, fmt.Errorf("no repository name to ask about (got %q)", cfg.repo)
	}
	args := []string{"api", "graphql", "-f", "query=" + healthLedgerQuery, "-f",
		fmt.Sprintf(`q=repo:%s is:issue in:body "%s" sort:created-desc`, cfg.repo, strings.TrimSpace(healthFooterPrefix))}
	var nodes []ghHealthIssue
	after := ""
	for {
		page := args
		if after != "" {
			page = append(slices.Clone(args), "-f", "after="+after)
		}
		raw, err := retryRead(ctx, cfg, "listing the issues health filed", func() ([]byte, error) {
			return gh(ctx, cfg, page...)
		})
		if err != nil {
			return healthLedger{}, err
		}
		var resp struct {
			Data struct {
				Search struct {
					PageInfo struct {
						HasNextPage bool   `json:"hasNextPage"`
						EndCursor   string `json:"endCursor"`
					} `json:"pageInfo"`
					Nodes []ghHealthIssue `json:"nodes"`
				} `json:"search"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			return healthLedger{}, fmt.Errorf("parsing the list of issues health filed: %w", err)
		}
		found := resp.Data.Search
		nodes = append(nodes, found.Nodes...)
		more := found.PageInfo.HasNextPage && found.PageInfo.EndCursor != ""
		if !more || len(nodes) >= healthLedgerLimit {
			return healthLedgerFrom(cfg.repo, nodes, more), nil
		}
		after = found.PageInfo.EndCursor
	}
}

// healthLedgerFrom is readHealthLedger on what the search answered.
func healthLedgerFrom(repo string, nodes []ghHealthIssue, truncated bool) healthLedger {
	led := healthLedger{truncated: truncated}
	seen := map[int]bool{}
	for _, is := range nodes {
		// An issue filed between two pages shifts the last of one onto the next.
		if is.Number == 0 || seen[is.Number] {
			continue
		}
		seen[is.Number] = true
		// Anyone can paste a footer, and a stranger's must not count.
		footer, ours := ownHealthFooter(is.Body)
		if !ours || !trustedReviewer(is.AuthorAssociation) {
			continue
		}
		state, ok := healthStateOf(repo, is)
		if !ok {
			continue
		}
		marker, _ := parseFindingMarker(is.Body)
		led.issues = append(led.issues, healthIssue{number: is.Number, title: is.Title, state: state,
			marker: marker, sha: footer.sha, closedAt: is.ClosedAt})
	}
	slices.SortFunc(led.issues, func(a, b healthIssue) int { return b.number - a.number })
	return led
}

// ownHealthFooter is body's own footer, false when that isn't health's. The
// search also finds an issue about health that only shows that footer, quoted,
// in a fence, or above plan's own. A fence doesn't hide the body's last line,
// since one a finding opened and never closed swallows the real footer
// (parseFindingMarker).
func ownHealthFooter(body string) (healthFooter, bool) {
	own, last := "", ""
	for _, l := range scanMarkdown(body) {
		if strings.TrimSpace(l.text) == "" {
			continue
		}
		last = l.text
		if !l.fenced && isProposalFooter(l.text) {
			own = l.text
		}
	}
	if isProposalFooter(last) {
		own = last
	}
	return parseHealthFooter(own)
}

func isProposalFooter(line string) bool {
	return strings.HasPrefix(line, healthFooterPrefix) || strings.HasPrefix(line, planFooterPrefix)
}

// healthStateOf is where one issue stands, and false for one that says
// nothing about its finding: a duplicate, whose finding another issue holds,
// and a closed epic, which the drain closes once its children are. The drain
// never closes one as not planned, or one still proposed, so either is a no.
func healthStateOf(repo string, is ghHealthIssue) (healthState, bool) {
	if strings.EqualFold(is.State, "open") {
		if hasLabel(is.Labels.Nodes, proposedLabel) {
			return healthWaiting, true
		}
		return healthApproved, true
	}
	if is.StateReason == "DUPLICATE" {
		return "", false
	}
	// "Not planned" is a person's no, whatever merged before it. Any other
	// close by hand is still built when a commit or PR closed the issue before
	// it was reopened, or when its PR merged without closing it.
	if is.StateReason == "NOT_PLANNED" {
		return healthDeclined, true
	}
	if is.SubIssues.Total > 0 {
		return healthDeclined, hasLabel(is.Labels.Nodes, proposedLabel)
	}
	for _, ev := range is.Closed.Nodes {
		if ev.Closer != nil && (ev.Closer.Type == "Commit" || ev.Closer.Merged) {
			return healthBuilt, true
		}
	}
	// A PR in another repo doesn't count here, since anyone can merge one of
	// their own that names this issue.
	for _, pr := range is.ClosingPRs.Nodes {
		if pr.Merged && strings.EqualFold(pr.Repository.NameWithOwner, repo) {
			return healthBuilt, true
		}
	}
	return healthDeclined, true
}

// waiting is the issues waiting on a person, ascending. Issues, not findings:
// two that say the same thing still take two reads.
func (l healthLedger) waiting() []int {
	var out []int
	for _, is := range l.issues {
		if is.state == healthWaiting {
			out = append(out, is.number)
		}
	}
	slices.Sort(out)
	return out
}

// findings is one issue per finding. Issues with equal markers are one
// finding, and it stands where its open issue does, or the last one closed
// with none open: a refile after a no is waiting again, and a copy closed by
// hand while its twin was being built isn't a no. An unmarked issue is a
// finding of its own.
func (l healthLedger) findings() []healthIssue {
	open := func(s healthState) bool { return s == healthWaiting || s == healthApproved }
	at := map[findingMarker]int{}
	var out []healthIssue
	for _, is := range l.issues { // newest first, which breaks a tie
		if is.marker != (findingMarker{}) {
			if i, ok := at[is.marker]; ok {
				if !open(out[i].state) && (open(is.state) || is.closedAt.After(out[i].closedAt)) {
					out[i] = is
				}
				continue
			}
			at[is.marker] = len(out)
		}
		out = append(out, is)
	}
	return out
}

// lenses counts findings by lens, in name order with unmarked last, leaving
// out a lens that filed nothing.
func (l healthLedger) lenses() []healthLensCount {
	counts := map[string]map[healthState]int{}
	for _, is := range l.findings() {
		lens := cmp.Or(is.marker.lens, healthUnmarked)
		if counts[lens] == nil {
			counts[lens] = map[healthState]int{}
		}
		counts[lens][is.state]++
	}
	var out []healthLensCount
	for _, lens := range slices.Sorted(maps.Keys(counts)) {
		if lens != healthUnmarked {
			out = append(out, healthLensCount{lens, counts[lens]})
		}
	}
	if c := counts[healthUnmarked]; c != nil {
		out = append(out, healthLensCount{healthUnmarked, c})
	}
	return out
}

// healthLedgerLines is status's Health row, "" for a repo health never filed
// on. Each lens is one part, and a part that won't fit in room columns starts
// a new line.
func healthLedgerLines(l healthLedger, room int) []string {
	if len(l.issues) == 0 && !l.truncated {
		return nil
	}
	head := fmt.Sprintf("%d waiting, against a cap of %d", len(l.waiting()), healthWaitingCap)
	if l.truncated {
		head += fmt.Sprintf(" (only the newest %d issues were read, so these are low)", healthLedgerLimit)
	}
	var parts []string
	for _, lc := range l.lenses() {
		var ns []string
		for _, s := range healthStates {
			if n := lc.counts[s]; n > 0 {
				ns = append(ns, fmt.Sprintf("%d %s", n, s))
			}
		}
		parts = append(parts, lc.lens+": "+strings.Join(ns, ", "))
	}
	lines := []string{head}
	for i, p := range parts {
		sep := "; "
		if i == 0 {
			sep = " — "
		}
		last := &lines[len(lines)-1]
		if utf8.RuneCountInString(*last+sep+p) > room {
			lines = append(lines, p)
			continue
		}
		*last += sep + p
	}
	return lines
}

// statusDocHealth is the ledger in -json. Waiting is the issue numbers the
// text row only counts.
type statusDocHealth struct {
	Waiting   []int                 `json:"waiting"`
	Cap       int                   `json:"cap"`
	Lenses    []statusDocHealthLens `json:"lenses"`
	Truncated bool                  `json:"truncated"`
}

type statusDocHealthLens struct {
	Lens     string `json:"lens"`
	Waiting  int    `json:"waiting"`
	Approved int    `json:"approved"`
	Built    int    `json:"built"`
	Declined int    `json:"declined"`
}

// toStatusDocHealth is nil for a ledger that wouldn't read, which -json
// leaves out rather than print as zeros.
func toStatusDocHealth(l *healthLedger) *statusDocHealth {
	if l == nil {
		return nil
	}
	doc := &statusDocHealth{Waiting: nonNilSlice(l.waiting()), Cap: healthWaitingCap,
		Lenses: []statusDocHealthLens{}, Truncated: l.truncated}
	for _, lc := range l.lenses() {
		doc.Lenses = append(doc.Lenses, statusDocHealthLens{Lens: lc.lens, Waiting: lc.counts[healthWaiting],
			Approved: lc.counts[healthApproved], Built: lc.counts[healthBuilt], Declined: lc.counts[healthDeclined]})
	}
	return doc
}
