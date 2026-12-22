package main

// The fake gh's GraphQL and REST answers, and the JSON shapes they build.
// The state, the dispatch and answerGh itself are in work_fakes_test.go.

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// answerMilestones stands in for `gh api repos/{owner}/{repo}/milestones`: a
// GET listing, or a POST when a `-f title=` field is present. Titles live in
// ghState.Milestones, which both the drain's writes and its reads can see.
// answerContents is publishedVersion's own route — `gh api
// repos/scharissis/polako/contents/.claude-plugin/marketplace.json -H
// "Accept: application/vnd.github.raw"`. The real header asks the API to
// hand back the raw file rather than a base64-wrapped JSON envelope; the
// fake doesn't need to inspect the header to honour that, since it only
// ever has the raw shape to answer with anyway. Empty PublishedRef answers
// as though the file could not be read — the same "not set up for this"
// shape an unconfigured fixture gets elsewhere in this file.
func answerContents(st *ghState, args []string) (out string, changed bool, code int) {
	if st.PublishedRef == "" {
		fmt.Fprintln(os.Stderr, "fake gh: no published_ref set on this fixture")
		return "", false, 1
	}
	return fmt.Sprintf(`{"name":"scharissis","plugins":[{"name":%q,"source":{"source":"github",`+
		`"repo":%q,"ref":%q}}]}`, pluginName, updateRepo, st.PublishedRef), false, 0
}

// answerBranchProtection is setup's own branch-protection row: 200 with an
// empty object when BranchProtected, 403 when NoAdminAccess (checked first —
// a token without admin gets that regardless of the real state), 404
// otherwise — the three answers readBranchProtection distinguishes.
func answerBranchProtection(st *ghState) (out string, changed bool, code int) {
	if st.BranchProtectionPlanGated {
		fmt.Fprintln(os.Stderr, "gh: Upgrade to GitHub Pro or make this repository public to enable this feature. (HTTP 403)")
		return "", false, 1
	}
	if st.NoAdminAccess {
		fmt.Fprintln(os.Stderr, "HTTP 403: Resource not accessible by integration")
		return "", false, 1
	}
	if !st.BranchProtected {
		fmt.Fprintln(os.Stderr, "gh: Branch not protected (HTTP 404)")
		return "", false, 1
	}
	return "{}", false, 0
}

// rulesJSON is `api .../rules/branches/<base>`: every ruleset rule on the
// branch, of which one kind lists checks.
func rulesJSON(checks []string) string {
	rules := `{"type":"deletion"},{"type":"pull_request","parameters":{"required_approving_review_count":0}}`
	if len(checks) > 0 {
		nodes := make([]string, len(checks))
		for i, c := range checks {
			nodes[i] = fmt.Sprintf(`{"context":%q}`, c)
		}
		rules += `,{"type":"required_status_checks","parameters":{"required_status_checks":[` + strings.Join(nodes, ",") + `]}}`
	}
	return "[" + rules + "]"
}

// branchJSON is `api .../branches/<base>`, cut to its protection half.
func branchJSON(checks []string) string {
	level := "off"
	if len(checks) > 0 {
		level = "non_admins"
	}
	list, _ := json.Marshal(append([]string{}, checks...))
	return fmt.Sprintf(`{"name":"main","protection":{"enabled":%v,"required_status_checks":{"enforcement_level":%q,"contexts":%s}}}`,
		len(checks) > 0, level, list)
}

// prAlias is one `pN: pullRequest(number: N)` in stats's PR query, and
// branchAlias one `bN: pullRequests(headRefName: $bN, ...)`.
var (
	prAlias     = regexp.MustCompile(`p(\d+): pullRequest\(number: (\d+)\)`)
	branchAlias = regexp.MustCompile(`b(\d+): pullRequests\(headRefName: \$(b\d+),`)
	prFragment  = regexp.MustCompile(`fragment pr on PullRequest \{([^}]*)\}`)
)

// answerPRQuery answers stats's PR query the way GitHub does: each PR asked
// for by number, null for one it can't resolve with an errors list beside the
// data — over which gh exits 1 with the body still on stdout — and each
// branch's PR as a one-node connection, empty for a branch with none. A PR
// carries only the fields the query's fragment names, so a caller that reads
// a field it forgot to ask for reads nothing here too. A hidden repo answers
// null for the whole repository the same way.
// answerAuthorQuery is retireTrust's query: each `iN: issue(number: N)` alias
// answered with that issue's Association, OWNER when unset.
func answerAuthorQuery(st *ghState, args []string) (out string, changed bool, code int) {
	var query string
	for i, a := range args {
		if a == "-f" && i+1 < len(args) && strings.HasPrefix(args[i+1], "query=") {
			query = strings.TrimPrefix(args[i+1], "query=")
		}
	}
	var rows []string
	for _, m := range regexp.MustCompile(`i(\d+): issue\(number: \d+\)`).FindAllStringSubmatch(query, -1) {
		is := st.Issues[m[1]]
		if is == nil {
			rows = append(rows, fmt.Sprintf(`"i%s":null`, m[1]))
			continue
		}
		assoc := is.Association
		if assoc == "" {
			assoc = "OWNER"
		}
		reason := is.StateReason
		if reason == "" && !is.Open {
			reason = "COMPLETED"
		}
		var labels []string
		for _, l := range is.Labels {
			labels = append(labels, fmt.Sprintf(`{"name":%q}`, l))
		}
		rows = append(rows, fmt.Sprintf(`"i%s":{"authorAssociation":%q,"stateReason":%q,"labels":{"nodes":[%s]}}`,
			m[1], assoc, reason, strings.Join(labels, ",")))
	}
	return `{"data":{"repository":{` + strings.Join(rows, ",") + `}}}`, false, 0
}

// answerLinkSearch is readDocLinks's search (plandoclinks.go): every issue
// whose body holds the first quoted phrase, none of the NOT "…" ones and
// none of the -label: ones, ascending, capped at the query's first:, with
// issueCount the uncapped total the way GitHub reports it.
// FailReads["api graphql"] fails it like any other read.
func answerLinkSearch(st *ghState, args []string) (out string, changed bool, code int) {
	vars := map[string]string{}
	for i, a := range args {
		if a == "-f" && i+1 < len(args) {
			k, v, _ := strings.Cut(args[i+1], "=")
			vars[k] = v
		}
	}
	phrase := searchPhrases(vars["q"])[0]
	var not, notLabels []string
	for _, m := range regexp.MustCompile(`NOT "([^"]*)"`).FindAllStringSubmatch(vars["q"], -1) {
		not = append(not, m[1])
	}
	for _, m := range regexp.MustCompile(`-label:(\S+)`).FindAllStringSubmatch(vars["q"], -1) {
		notLabels = append(notLabels, m[1])
	}
	first := 100
	if m := regexp.MustCompile(`first: (\d+)`).FindStringSubmatch(vars["query"]); m != nil {
		first, _ = strconv.Atoi(m[1])
	}
	numbers := make([]int, 0, len(st.Issues))
	for k, is := range st.Issues {
		n, err := strconv.Atoi(k)
		if err != nil || !strings.Contains(is.Body, phrase) ||
			slices.ContainsFunc(not, func(p string) bool { return strings.Contains(is.Body, p) }) ||
			slices.ContainsFunc(notLabels, func(l string) bool { return slices.Contains(is.Labels, l) }) {
			continue
		}
		numbers = append(numbers, n)
	}
	slices.Sort(numbers)
	var nodes []string
	for _, n := range numbers[:min(first, len(numbers))] {
		is := st.Issues[strconv.Itoa(n)]
		state, assoc := "CLOSED", is.Association
		if is.Open {
			state = "OPEN"
		}
		if assoc == "" {
			assoc = "OWNER"
		}
		var labels []string
		for _, l := range is.Labels {
			labels = append(labels, fmt.Sprintf(`{"name":%q}`, l))
		}
		nodes = append(nodes, fmt.Sprintf(`{"number":%d,"state":%q,"authorAssociation":%q,"body":%q,"labels":{"nodes":[%s]}}`,
			n, state, assoc, is.Body, strings.Join(labels, ",")))
	}
	return fmt.Sprintf(`{"data":{"search":{"issueCount":%d,"nodes":[%s]}}}`, len(numbers), strings.Join(nodes, ",")), false, 0
}

// answerStatsRepoQuery answers resolveStatsRepo's query the way GitHub does:
// a repo it can't find is null beside a NOT_FOUND, over which gh exits 1 with
// the body still on stdout.
func answerStatsRepoQuery(st *ghState, args []string) (out string, changed bool, code int) {
	if st.StatsRepoHangs {
		time.Sleep(5 * time.Second)
	}
	vars := map[string]string{}
	for i, a := range args {
		if a == "-f" && i+1 < len(args) {
			k, v, _ := strings.Cut(args[i+1], "=")
			vars[k] = v
		}
	}
	owner, wrap := vars["owner"], `{"data":{"repository":%s}%s}`
	if strings.Contains(vars["query"], "viewer") {
		owner, wrap = viewerLogin(st), `{"data":{"viewer":{"login":"`+viewerLogin(st)+`","repository":%s}}%s}`
	}
	repo := owner + "/" + vars["name"]
	visibility, ok := st.StatsRepos[repo]
	if !ok {
		fmt.Fprintf(os.Stderr, "gh: Could not resolve to a Repository with the name '%s'.\n", repo)
		return fmt.Sprintf(wrap, "null", `,"errors":[{"type":"NOT_FOUND"}]`), false, 1
	}
	return fmt.Sprintf(wrap, fmt.Sprintf(`{"nameWithOwner":%q,"visibility":%q}`, repo, visibility), ""), false, 0
}

func answerPRQuery(st *ghState, args []string) (out string, changed bool, code int) {
	vars := map[string]string{}
	for i, a := range args {
		if a == "-f" && i+1 < len(args) {
			k, v, _ := strings.Cut(args[i+1], "=")
			vars[k] = v
		}
	}
	if repo := vars["owner"] + "/" + vars["name"]; slices.Contains(st.HiddenRepos, repo) {
		fmt.Fprintf(os.Stderr, "gh: Could not resolve to a Repository with the name '%s'.\n", repo)
		return `{"data":{"repository":null},"errors":[{"type":"NOT_FOUND"}]}`, false, 1
	}
	query := vars["query"]
	for _, m := range prAlias.FindAllStringSubmatch(query, -1) {
		if n, _ := strconv.Atoi(m[2]); slices.Contains(st.DropQueriesNaming, n) {
			fmt.Fprintln(os.Stderr, "could not connect to api.github.com")
			return "", false, 1
		}
	}
	var fields []string
	if m := prFragment.FindStringSubmatch(query); m != nil {
		fields = strings.Fields(m[1])
	}
	node := func(pr *fakePR) string {
		all := map[string]any{"number": pr.Number, "state": pr.State, "mergedAt": nil, "closedAt": nil,
			"additions": pr.Additions, "deletions": pr.Deletions, "changedFiles": pr.ChangedFiles}
		if pr.MergedAt != "" {
			all["mergedAt"] = pr.MergedAt
		}
		if pr.ClosedAt != "" {
			all["closedAt"] = pr.ClosedAt
		}
		row := map[string]any{}
		for _, f := range fields {
			if v, ok := all[f]; ok {
				row[f] = v
			}
		}
		b, _ := json.Marshal(row)
		return string(b)
	}
	var aliases, errs []string
	for _, m := range prAlias.FindAllStringSubmatch(query, -1) {
		n, _ := strconv.Atoi(m[2])
		var pr *fakePR
		for _, p := range st.PRs {
			if p.Number == n {
				pr = p
			}
		}
		if pr == nil {
			aliases = append(aliases, fmt.Sprintf(`"p%s":null`, m[1]))
			errs = append(errs, fmt.Sprintf(`{"type":"NOT_FOUND","path":["repository","p%s"]}`, m[1]))
			continue
		}
		aliases = append(aliases, fmt.Sprintf(`"p%s":%s`, m[1], node(pr)))
	}
	for _, m := range branchAlias.FindAllStringSubmatch(query, -1) {
		nodes := ""
		if pr, ok := st.PRs[vars[m[2]]]; ok {
			nodes = node(pr)
		}
		aliases = append(aliases, fmt.Sprintf(`"b%s":{"nodes":[%s]}`, m[1], nodes))
	}
	body := `{"data":{"repository":{` + strings.Join(aliases, ",") + `}}`
	if len(errs) == 0 {
		return body + "}", false, 0
	}
	fmt.Fprintln(os.Stderr, "gh: Could not resolve to a PullRequest with that number.")
	return body + `,"errors":[` + strings.Join(errs, ",") + "]}", false, 1
}

func answerMilestones(st *ghState, args []string) (out string, changed bool, code int) {
	if i := slices.Index(args, "-X"); i >= 0 && i+1 < len(args) && args[i+1] == "PATCH" {
		// plan renaming an item's milestone after the item was renamed:
		// repos/{owner}/{repo}/milestones/<number> -f title=<new>.
		var n int
		var title string
		for j, a := range args {
			if k := strings.LastIndex(a, "milestones/"); k >= 0 {
				n, _ = strconv.Atoi(a[k+len("milestones/"):])
			}
			if a == "-f" && j+1 < len(args) {
				title, _ = strings.CutPrefix(args[j+1], "title=")
			}
		}
		if n < 1 || n > len(st.Milestones) || title == "" {
			fmt.Fprintf(os.Stderr, "no milestone %d\n", n)
			return "", false, 1
		}
		st.Milestones[n-1] = title
		return fmt.Sprintf(`{"number":%d,"title":%q,"state":"open"}`, n, title), true, 0
	}
	var title string
	for i, a := range args {
		if (a == "-f" || a == "-F" || a == "--raw-field" || a == "--field") && i+1 < len(args) {
			if t, ok := strings.CutPrefix(args[i+1], "title="); ok {
				title = t
			}
		}
	}
	if title != "" { // a POST
		if slices.Contains(st.Milestones, title) {
			fmt.Fprintf(os.Stderr, "milestone already exists: %s\n", title)
			return "", false, 1
		}
		st.Milestones = append(st.Milestones, title)
		return fmt.Sprintf(`{"number":%d,"title":%q,"state":"open"}`, len(st.Milestones), title), true, 0
	}
	rows := make([]string, 0, len(st.Milestones))
	for i, m := range st.Milestones {
		rows = append(rows, fmt.Sprintf(`{"number":%d,"title":%q,"state":"open"}`, i+1, m))
	}
	return "[" + strings.Join(rows, ",") + "]", false, 0
}

// prListJSON renders one row of `gh pr list --json <fields>`, holding only
// the fields asked for, the way gh does — so a caller that reads a field it
// forgot to request reads nothing here too. An empty Base is "main",
// upstream()'s default branch; an empty Author is viewer, the way Author's
// own doc says.
func prListJSON(branch string, pr *fakePR, fields, viewer string) string {
	base := pr.Base
	if base == "" {
		base = "main"
	}
	author := pr.Author
	if author == "" {
		author = viewer
	}
	url := cmp.Or(pr.URL, fmt.Sprintf("https://example.invalid/pr/%d", pr.Number))
	all := map[string]any{"number": pr.Number, "state": pr.State, "headRefName": branch, "headRefOid": pr.Head,
		"baseRefName": base, "url": url,
		"mergedAt": pr.MergedAt, "closedAt": pr.ClosedAt,
		"author": map[string]any{"login": author}, "isCrossRepository": pr.CrossRepo,
		"title": pr.Title, "body": pr.Body, "statusCheckRollup": json.RawMessage(rollupJSON(pr.Checks))}
	files := make([]map[string]any, len(pr.Files))
	for i, f := range pr.Files {
		files[i] = map[string]any{"path": f}
	}
	all["files"] = files
	row := map[string]any{}
	for _, f := range strings.Split(fields, ",") {
		if v, ok := all[f]; ok {
			row[f] = v
		}
	}
	b, _ := json.Marshal(row)
	return string(b)
}

// rollupJSON renders the statusCheckRollup half of `pr view --json`. Every
// entry is a CheckRun, which is what a GitHub Actions workflow produces; the
// StatusContext shape the array can also carry is covered by the classifier's
// own tests, where both can be written out literally.
func rollupJSON(checks []string) string {
	nodes := make([]string, 0, len(checks))
	for i, c := range checks {
		name, c, named := strings.Cut(c, ":")
		if !named {
			name, c = fmt.Sprintf("check-%d", i+1), name
		}
		status, conclusion := "COMPLETED", c
		if c == "PENDING" {
			status, conclusion = "IN_PROGRESS", ""
		}
		nodes = append(nodes, fmt.Sprintf(
			`{"__typename":"CheckRun","name":%q,"status":%q,"conclusion":%q}`,
			name, status, conclusion))
	}
	return "[" + strings.Join(nodes, ",") + "]"
}

// reviewsJSON renders the reviews half of `pr view --json`, oldest first. The
// reviewDecision beside it is left empty, which is what GitHub reports on a
// repository whose branch protection requires no review — the common case, and
// the one where the reviews themselves have to carry the verdict.
func reviewsJSON(reviews []fakeReview) string {
	nodes := make([]string, 0, len(reviews))
	for _, r := range reviews {
		association := cmp.Or(r.Association, "OWNER")
		nodes = append(nodes, fmt.Sprintf(
			`{"author":{"login":%q},"authorAssociation":%q,"state":%q,"submittedAt":%q}`,
			r.Author, association, r.State, r.SubmittedAt))
	}
	return "[" + strings.Join(nodes, ",") + "]"
}

// commentsJSON renders the conversation half: author, body and date, the
// three fields latestShots reads, and the association, url and reaction
// groups readCommands reads.
func commentsJSON(comments []fakeComment) string {
	nodes := make([]string, 0, len(comments))
	for _, c := range comments {
		url := ""
		if c.ID > 0 {
			url = fmt.Sprintf("https://github.com/o/n/pull/9#issuecomment-%d", c.ID)
		}
		groups := "[]"
		if len(c.Eyes) > 0 {
			groups = fmt.Sprintf(`[{"content":"EYES","users":{"totalCount":%d}}]`, len(c.Eyes))
		}
		nodes = append(nodes, fmt.Sprintf(
			`{"author":{"login":%q},"authorAssociation":%q,"body":%q,"createdAt":%q,"url":%q,"reactionGroups":%s}`,
			c.Author, cmp.Or(c.Association, "OWNER"), c.Body, c.CreatedAt, url, groups))
	}
	return "[" + strings.Join(nodes, ",") + "]"
}

// answerReactions serves a comment's 👀: the read readCommands' follow-up
// makes, and the write handleCommands makes once a run answered it.
func answerReactions(st *ghState, args []string, write bool) (string, bool, int) {
	var path string
	for _, a := range args {
		if strings.Contains(a, "/reactions") {
			path = a
		}
	}
	_, rest, _ := strings.Cut(path, "/issues/comments/")
	idText, _, _ := strings.Cut(rest, "/")
	id, _ := strconv.ParseInt(idText, 10, 64)
	for _, pr := range st.PRs {
		for i := range pr.Comments {
			c := &pr.Comments[i]
			if c.ID != id {
				continue
			}
			if write {
				c.Eyes = append(c.Eyes, viewerLogin(st))
				return `{"content":"eyes"}`, true, 0
			}
			rows := make([]string, 0, len(c.Eyes))
			for _, login := range c.Eyes {
				rows = append(rows, fmt.Sprintf(`{"user":{"login":%q},"content":"eyes"}`, login))
			}
			return "[" + strings.Join(rows, ",") + "]", false, 0
		}
	}
	fmt.Fprintf(os.Stderr, "no comment %d\n", id)
	return "", false, 1
}

// commitsJSON renders the commits half. Only the newest date matters, so one
// commit says everything two would; an empty date stands for a PR whose commits
// GitHub did not report.
func commitsJSON(committedAt, pushedBy string) string {
	if committedAt == "" {
		return "[]"
	}
	if pushedBy == "" {
		return fmt.Sprintf(`[{"committedDate":%q}]`, committedAt)
	}
	// Dependabot's own commit, then the one pushed on top of it.
	return fmt.Sprintf(`[{"committedDate":%q,"authors":[{"login":"","name":"dependabot[bot]"}]},`+
		`{"committedDate":%q,"authors":[{"login":%q,"name":%q}]}]`, committedAt, committedAt, pushedBy, pushedBy)
}

// listIssues renders `gh issue list --json ...` in ascending order, which is
// the order the real thing is only relied on not to guarantee. It also ticks
// the countdowns that stand in for a human acting on the repository between one
// listing and the next, so it reports whether it changed anything.
//
// fields is what the caller asked for, because a payload only carries the
// sub-issue rollup when the rollup was asked for, and the same for the
// blockedBy connection and the milestone. An OldGh's refusal comes earlier,
// in answerGh (oldGhRefuses). author is `--author @me` when the plan label
// pass wants only what this account filed, "" otherwise.
func listIssues(st *ghState, label, author, fields string) (out string, changed bool, code int) {
	subIssues := strings.Contains(fields, "subIssuesSummary")
	blockedBy := strings.Contains(fields, "blockedBy")
	milestone := strings.Contains(fields, "milestone")
	numbers := make([]int, 0, len(st.Issues))
	for k := range st.Issues {
		n, err := strconv.Atoi(k)
		if err != nil {
			continue
		}
		numbers = append(numbers, n)
	}
	slices.Sort(numbers)

	// Every countdown ticks in one pass before any row is built, so a
	// blockedBy lookup below sees every issue's Open exactly as this listing
	// leaves it — not whatever it was before a higher-numbered blocker's own
	// countdown had its turn.
	for _, n := range numbers {
		is := st.Issues[strconv.Itoa(n)]
		if is.CloseOnList > 0 {
			is.CloseOnList--
			if is.CloseOnList == 0 {
				is.Open = false // the human closes it on this listing
			}
			changed = true
		}
		if is.HandOverOnList > 0 {
			is.HandOverOnList--
			if is.HandOverOnList == 0 {
				is.Assignees = []string{"alice"} // reassigned on this listing
			}
			changed = true
		}
	}

	var rows []string
	for _, n := range numbers {
		is := st.Issues[strconv.Itoa(n)]
		if !is.Open || (label != "" && !slices.Contains(is.Labels, label)) {
			continue
		}
		if author == "@me" && !is.Mine {
			continue
		}
		var labels []string
		for _, l := range is.Labels {
			labels = append(labels, fmt.Sprintf(`{"name":%q}`, l))
		}
		row := fmt.Sprintf(`{"number":%d,"labels":[%s]`, n, strings.Join(labels, ","))
		if strings.Contains(fields, "body") {
			// findRefreshIssue's read: the marker is in the body.
			row += fmt.Sprintf(`,"body":%q`, is.Body)
		}
		if strings.Contains(fields, "updatedAt") && is.UpdatedAt != "" {
			row += fmt.Sprintf(`,"updatedAt":%q`, is.UpdatedAt)
		}
		if strings.Contains(fields, "title") && is.Title != "" {
			// The summary's, the footer's and status's titles. JSON-encoded,
			// not %q: a test title carries escapes Go writes as \x1b.
			title, _ := json.Marshal(is.Title)
			row += `,"title":` + string(title)
		}
		if strings.Contains(fields, "url") {
			row += fmt.Sprintf(`,"url":"https://example.invalid/issues/%d"`, n)
		}
		if strings.Contains(fields, "assignees") {
			var as []string
			for _, a := range slices.Sorted(slices.Values(is.Assignees)) {
				as = append(as, fmt.Sprintf(`{"login":%q}`, a))
			}
			row += `,"assignees":[` + strings.Join(as, ",") + `]`
		}
		if milestone {
			if is.Milestone == "" {
				row += `,"milestone":null`
			} else {
				row += fmt.Sprintf(`,"milestone":{"title":%q}`, is.Milestone)
			}
		}
		if subIssues {
			// The whole rollup rather than the two numbers the queue reads, so
			// the payload is the shape gh really hands back.
			row += fmt.Sprintf(`,"subIssuesSummary":{"total":%d,"completed":%d,"percentCompleted":0}`,
				is.SubIssues, is.SubIssuesCompleted)
		}
		if blockedBy {
			var nodes []string
			for _, bn := range is.BlockedBy {
				state := "CLOSED"
				if blocker, ok := st.Issues[strconv.Itoa(bn)]; ok && blocker.Open {
					state = "OPEN"
				}
				nodes = append(nodes, fmt.Sprintf(`{"number":%d,"state":%q}`, bn, state))
			}
			for _, bn := range is.BlockedByNoState {
				nodes = append(nodes, fmt.Sprintf(`{"number":%d}`, bn))
			}
			row += fmt.Sprintf(`,"blockedBy":{"nodes":[%s]}`, strings.Join(nodes, ","))
		}
		rows = append(rows, row+"}")
	}
	return "[" + strings.Join(rows, ",") + "]", changed, 0
}

// listPlanIssues renders the plans derivation's one search call: every
// issue, open or closed, whose body contains the footer phrase — a literal
// substring stand-in for GitHub's body search, which is all a fake needs
// since the phrase this binary ever searches for is fixed. limit caps the
// rows the same way gh's own --limit does, oldest-numbered first, so a test
// can prove the truncation warning fires.
// searchPhrases is every double-quoted phrase in a --search value.
func searchPhrases(search string) []string {
	var out []string
	for _, m := range regexp.MustCompile(`"([^"]*)"`).FindAllStringSubmatch(search, -1) {
		out = append(out, m[1])
	}
	if len(out) == 0 {
		out = []string{""}
	}
	return out
}

func listPlanIssues(st *ghState, fields, limit string, also ...string) (out string, changed bool, code int) {
	subIssues := strings.Contains(fields, "subIssuesSummary")
	rowCap := planDocsLimit
	if n, err := strconv.Atoi(limit); err == nil && n > 0 {
		rowCap = n
	}

	numbers := make([]int, 0, len(st.Issues))
	for k := range st.Issues {
		if n, err := strconv.Atoi(k); err == nil {
			numbers = append(numbers, n)
		}
	}
	slices.Sort(numbers)

	var rows []string
	for _, n := range numbers {
		is := st.Issues[strconv.Itoa(n)]
		if !strings.Contains(is.Body, planFooterSearchPhrase) ||
			slices.ContainsFunc(also, func(p string) bool { return !strings.Contains(is.Body, p) }) {
			continue
		}
		if len(rows) >= rowCap {
			break
		}
		state := "CLOSED"
		if is.Open {
			state = "OPEN"
		}
		var labels []string
		for _, l := range is.Labels {
			labels = append(labels, fmt.Sprintf(`{"name":%q}`, l))
		}
		row := fmt.Sprintf(`{"number":%d,"state":%q,"labels":[%s],"body":%q`,
			n, state, strings.Join(labels, ","), is.Body)
		if subIssues {
			row += fmt.Sprintf(`,"subIssuesSummary":{"total":%d,"completed":%d,"percentCompleted":0}`,
				is.SubIssues, is.SubIssuesCompleted)
		}
		rows = append(rows, row+"}")
	}
	return "[" + strings.Join(rows, ",") + "]", false, 0
}
