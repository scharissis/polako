package main

// The refresher for testdata/snapshot/ (snapshot_test.go). It needs the
// network, gh and this repo's history, so it's the one test that isn't
// hermetic, and it runs only by hand: scripts/snapshot.sh, which sets
// -refresh-snapshot. Without the flag it skips, so check.sh and CI never
// reach GitHub through it.
//
// It writes the issues, PRs and milestones as gh's own --json shapes, so the
// replay decodes them with the binary's own structs. GitHub's GraphQL API,
// not `gh issue list`: the list has no authorAssociation, which the retire
// check and the link search read.

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var refreshSnapshot = flag.Bool("refresh-snapshot", false,
	"fetch this repo's GitHub data into testdata/snapshot/ (snapshot_refresh_test.go; needs gh and the network)")

// snapPageSize is how many nodes one GraphQL page asks for. Bodies make an
// issue page heavy, and GitHub refuses a response past its own limits.
const snapPageSize = 50

func TestRefreshSnapshot(t *testing.T) {
	t.Parallel()
	if !*refreshSnapshot {
		t.Skip("run by hand with -refresh-snapshot (scripts/snapshot.sh)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	root, err := filepath.Abs(repoRoot())
	if err != nil {
		t.Fatal(err)
	}

	var repo struct {
		NameWithOwner string `json:"nameWithOwner"`
		Visibility    string `json:"visibility"`
	}
	snapJSON(t, snapRun(t, ctx, root, "gh", "repo", "view", "--json", "nameWithOwner,visibility"), &repo)
	owner, name, _ := strings.Cut(repo.NameWithOwner, "/")
	var labels []struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	snapJSON(t, snapRun(t, ctx, root, "gh", "label", "list", "--limit", "500", "--json", "name,description"), &labels)
	meta := snapMeta{
		Repo:       repo.NameWithOwner,
		Visibility: repo.Visibility,
		Viewer:     strings.TrimSpace(string(snapRun(t, ctx, root, "gh", "api", "user", "--jq", ".login"))),
		SHA:        strings.TrimSpace(string(snapRun(t, ctx, root, "git", "rev-parse", "HEAD"))),
		Fetched:    time.Now().UTC().Format("2006-01-02"),
	}
	for _, l := range labels {
		if l.Description == gateLabelDescription {
			meta.Gate = l.Name
		}
	}

	issues := snapIssues(t, ctx, root, owner, name)
	prs := snapPRs(t, ctx, root, owner, name)
	milestones := snapMilestones(t, ctx, root, owner, name)

	var files []string
	for _, p := range strings.Split(string(snapRun(t, ctx, root, "git", "ls-tree", "-r", "-z", "--name-only", meta.SHA)), "\x00") {
		if p != "" {
			files = append(files, p)
		}
	}
	docs := map[string]string{}
	for _, p := range files {
		if strings.HasPrefix(p, "docs/") && strings.HasSuffix(p, ".md") {
			docs[p] = string(snapRun(t, ctx, root, "git", "show", meta.SHA+":"+p))
		}
	}

	// The doc texts reconcile reads at older commits: docTextsAt itself picks
	// them, and every read that worked is kept for the replay to answer with.
	var recon []reconIssue
	snapJSON(t, mustJSON(t, issues), &recon)
	oldDocs := map[string]string{}
	show := func(sha, path string) ([]byte, error) {
		out, err := exec.CommandContext(ctx, "git", "-C", root, "show", sha+":"+path).Output()
		if err == nil {
			oldDocs[sha+":"+path] = string(out)
		}
		return out, err
	}
	for _, p := range snapDesignDocs(docs) {
		if doc, err := parseDocItems(p, docs[p]); err == nil && len(doc.items) > 0 {
			docTextsAt(doc, recon, show)
		}
	}

	dir := filepath.Join("testdata", "snapshot")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for file, v := range map[string]any{
		"meta.json": meta, "issues.json": issues, "prs.json": prs, "milestones.json": milestones,
		"files.json": files, "docs.json": docs, "old-docs.json": oldDocs,
	} {
		if err := os.WriteFile(filepath.Join(dir, file), append(mustJSON(t, v), '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("%s @ %s: %d issues, %d PRs, %d milestones, %d docs, %d old doc texts",
		meta.Repo, meta.SHA[:7], len(issues), len(prs), len(milestones), len(docs), len(oldDocs))
}

// snapGraphQL pages through one connection under repository, newest first,
// and returns its nodes. fields is the node selection.
func snapGraphQL(t *testing.T, ctx context.Context, root, owner, name, conn, args, fields string) []json.RawMessage {
	t.Helper()
	query := fmt.Sprintf("query($owner: String!, $name: String!, $after: String) { repository(owner: $owner, name: $name) "+
		"{ %s(first: %d, after: $after%s) { pageInfo { hasNextPage endCursor } nodes { %s } } } }",
		conn, snapPageSize, args, fields)
	var nodes []json.RawMessage
	after := ""
	for {
		cmd := []string{"api", "graphql", "-f", "query=" + query, "-f", "owner=" + owner, "-f", "name=" + name}
		if after != "" {
			cmd = append(cmd, "-f", "after="+after)
		}
		var page struct {
			Data struct {
				Repository map[string]struct {
					PageInfo struct {
						HasNextPage bool   `json:"hasNextPage"`
						EndCursor   string `json:"endCursor"`
					} `json:"pageInfo"`
					Nodes []json.RawMessage `json:"nodes"`
				} `json:"repository"`
			} `json:"data"`
		}
		snapJSON(t, snapRun(t, ctx, root, "gh", cmd...), &page)
		c := page.Data.Repository[conn]
		nodes = append(nodes, c.Nodes...)
		if !c.PageInfo.HasNextPage {
			return nodes
		}
		after = c.PageInfo.EndCursor
	}
}

// gqlNumbers is a connection of numbered nodes, as GraphQL sends it.
type gqlNumbers struct {
	Nodes []snapNumber `json:"nodes"`
}

func snapIssues(t *testing.T, ctx context.Context, root, owner, name string) []snapIssue {
	t.Helper()
	raw := snapGraphQL(t, ctx, root, owner, name, "issues", ", orderBy: {field: CREATED_AT, direction: DESC}",
		"number title body state stateReason authorAssociation author { login } "+
			"labels(first: 50) { nodes { name } } milestone { title } subIssuesSummary { total completed } "+
			"closedByPullRequestsReferences(first: 25) { nodes { number } }")
	var out []snapIssue
	for _, r := range raw {
		var n struct {
			snapIssue
			Labels   struct{ Nodes []ghLabel } `json:"labels"`
			ClosedBy gqlNumbers                `json:"closedByPullRequestsReferences"`
		}
		snapJSON(t, r, &n)
		is := n.snapIssue
		is.Labels, is.ClosedBy = listOrEmpty(n.Labels.Nodes), listOrEmpty(n.ClosedBy.Nodes)
		out = append(out, is)
	}
	return out
}

func snapPRs(t *testing.T, ctx context.Context, root, owner, name string) []snapPR {
	t.Helper()
	raw := snapGraphQL(t, ctx, root, owner, name, "pullRequests", ", orderBy: {field: CREATED_AT, direction: DESC}",
		"number state headRefName createdAt mergedAt closedAt additions deletions changedFiles isCrossRepository "+
			"closingIssuesReferences(first: 25) { nodes { number } }")
	var out []snapPR
	for _, r := range raw {
		var n struct {
			snapPR
			Closes gqlNumbers `json:"closingIssuesReferences"`
		}
		snapJSON(t, r, &n)
		pr := n.snapPR
		pr.Closes = listOrEmpty(n.Closes.Nodes)
		out = append(out, pr)
	}
	return out
}

func snapMilestones(t *testing.T, ctx context.Context, root, owner, name string) []snapMilestone {
	t.Helper()
	var out []snapMilestone
	for _, r := range snapGraphQL(t, ctx, root, owner, name, "milestones", "", "number title state") {
		var m snapMilestone
		snapJSON(t, r, &m)
		out = append(out, m)
	}
	return out
}

func snapRun(t *testing.T, ctx context.Context, root, bin string, args ...string) []byte {
	t.Helper()
	if bin == "git" {
		args = append([]string{"-C", root}, args...)
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		var stderr string
		if ee, ok := err.(*exec.ExitError); ok {
			stderr = string(ee.Stderr)
		}
		t.Fatalf("%s %s: %v\n%s", bin, args[0], err, stderr)
	}
	return out
}

func snapJSON(t *testing.T, raw []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(raw, v); err != nil {
		t.Fatalf("decoding: %v", err)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// listOrEmpty keeps an empty list a list, as gh's --json writes it, not null.
func listOrEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// snapDesignDocs is every doc under docs/designs/, done/ included, sorted.
func snapDesignDocs(docs map[string]string) []string {
	var out []string
	for p := range docs {
		if strings.HasPrefix(p, planDocsDir+"/") {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}
