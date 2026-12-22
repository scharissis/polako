package main

// Replays on a snapshot of this repo's own GitHub data. Every other fixture
// here was written by the run that wrote the code it tests, so it checks the
// author's idea of GitHub. Real data broke status, plan's reconcile and the
// retire check anyway (#885, #943, #982). So these run the same derivations
// over testdata/snapshot/, which scripts/snapshot.sh fetches by hand, and hold
// what they print to golden files under testdata/snapshot/golden/. After a
// change to what they print, rerun with -update and read the diff: every
// changed line is a real issue or doc that now reads differently.
//
// Hermetic like the rest: no network, no gh, no git. A case found broken in
// use adds its shape to the snapshot in its fix PR, by refreshing it.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// snapMeta is the snapshot's meta.json: where and when it was taken.
type snapMeta struct {
	Repo       string `json:"repo"`
	Visibility string `json:"visibility"`
	Viewer     string `json:"viewer"`
	SHA        string `json:"sha"`
	Gate       string `json:"gate"` // the label setup marked as the gate, empty for none
	Fetched    string `json:"fetched"`
}

type snapNumber struct {
	Number int `json:"number"`
}

// snapIssue is one issue in gh's --json shape, plus authorAssociation, which
// gh issue list can't give.
type snapIssue struct {
	Number            int       `json:"number"`
	Title             string    `json:"title"`
	Body              string    `json:"body"`
	State             string    `json:"state"`
	StateReason       string    `json:"stateReason"`
	AuthorAssociation string    `json:"authorAssociation"`
	Author            *ghLogin  `json:"author"`
	Labels            []ghLabel `json:"labels"`
	Milestone         *struct {
		Title string `json:"title"`
	} `json:"milestone"`
	SubIssues struct {
		Total     int `json:"total"`
		Completed int `json:"completed"`
	} `json:"subIssuesSummary"`
	ClosedBy []snapNumber `json:"closedByPullRequestsReferences"`
}

// snapPR is one pull request in gh's --json shape, with the fields stats
// asks GraphQL for.
type snapPR struct {
	Number       int          `json:"number"`
	State        string       `json:"state"`
	HeadRefName  string       `json:"headRefName"`
	CreatedAt    string       `json:"createdAt"`
	MergedAt     string       `json:"mergedAt"`
	ClosedAt     string       `json:"closedAt"`
	Additions    int          `json:"additions"`
	Deletions    int          `json:"deletions"`
	ChangedFiles int          `json:"changedFiles"`
	Closes       []snapNumber `json:"closingIssuesReferences"`
	CrossRepo    bool         `json:"isCrossRepository"`
}

type snapMilestone struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	State  string `json:"state"`
}

// snapshot is testdata/snapshot/ read back. The raw issue and PR lists stay
// raw too, so each replay decodes them with the struct its own code path
// uses.
type snapshot struct {
	meta                 snapMeta
	issuesRaw, prsRaw    []byte
	issues               []snapIssue
	prs                  []snapPR
	files                []string
	docs, oldDocs        map[string]string
	milestones           []snapMilestone
	reconIssues          []reconIssue
	reconPRs             []reconPR
	planIssues, allPlans []ghPlanIssue
}

var loadSnapshotOnce = sync.OnceValues(func() (*snapshot, error) {
	dir := filepath.Join("testdata", "snapshot")
	read := func(name string, v any) ([]byte, error) {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, v); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		return b, nil
	}
	s := &snapshot{}
	var err error
	for _, f := range []struct {
		name string
		v    any
		raw  *[]byte
	}{
		{"meta.json", &s.meta, nil}, {"issues.json", &s.issues, &s.issuesRaw}, {"prs.json", &s.prs, &s.prsRaw},
		{"files.json", &s.files, nil}, {"docs.json", &s.docs, nil}, {"old-docs.json", &s.oldDocs, nil},
		{"milestones.json", &s.milestones, nil},
		{"issues.json", &s.reconIssues, nil}, {"prs.json", &s.reconPRs, nil}, {"issues.json", &s.allPlans, nil},
	} {
		var b []byte
		if b, err = read(f.name, f.v); err != nil {
			return nil, err
		}
		if f.raw != nil {
			*f.raw = b
		}
	}
	// What the footer search finds: `"<phrase>" in:body`, newest first, one
	// past the bound, as readPlanDocsWith asks for it.
	for _, is := range s.allPlans {
		if strings.Contains(is.Body, planFooterSearchPhrase) && len(s.planIssues) <= planDocsLimit {
			s.planIssues = append(s.planIssues, is)
		}
	}
	return s, nil
})

func loadSnapshot(t *testing.T) *snapshot {
	t.Helper()
	s, err := loadSnapshotOnce()
	if err != nil {
		t.Fatalf("reading testdata/snapshot: %v — refresh it with scripts/snapshot.sh", err)
	}
	return s
}

// checkGolden compares got with testdata/snapshot/golden/<name>, or rewrites
// it under -update.
func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "snapshot", "golden", filepath.FromSlash(name))
	if *updateDocs {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v — run go test ./cmd/polako -run TestSnapshot -update", err)
	}
	if got != string(want) {
		t.Errorf("%s differs from the snapshot's golden output — if the change is meant, rerun with -update "+
			"and check the diff\n%s", name, lineDiff(string(want), got))
	}
}

// checkNoStaleGoldens fails on a golden file under golden/<sub>/ that no
// case produced, say a doc the snapshot no longer has, so a dropped case
// can't pass by leaving its old output behind. -update deletes them.
func checkNoStaleGoldens(t *testing.T, sub string, produced map[string]bool) {
	t.Helper()
	root := filepath.Join("testdata", "snapshot", "golden")
	err := filepath.WalkDir(filepath.Join(root, sub), func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil || produced[filepath.ToSlash(rel)] {
			return err
		}
		if *updateDocs {
			return os.Remove(p)
		}
		t.Errorf("%s has no case behind it — rerun with -update to delete it", filepath.ToSlash(rel))
		return nil
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

// lineDiff is the lines only one side has, a few of each: enough to say what
// moved without a diff library.
func lineDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	var b strings.Builder
	shown := 0
	for _, l := range w {
		if !slices.Contains(g, l) && shown < 10 {
			fmt.Fprintf(&b, "- %s\n", l)
			shown++
		}
	}
	shown = 0
	for _, l := range g {
		if !slices.Contains(w, l) && shown < 10 {
			fmt.Fprintf(&b, "+ %s\n", l)
			shown++
		}
	}
	return b.String()
}

// reconInputFor is gatherRecon on the snapshot.
func (s *snapshot) reconInputFor(doc planDoc) reconInput {
	in := reconInput{doc: doc, sha: s.meta.SHA[:7], branchPrefix: "issue-", gate: s.meta.Gate,
		issues: slices.Clone(s.reconIssues), prs: slices.Clone(s.reconPRs)}
	if len(in.issues) > reconListLimit {
		in.issues, in.truncated = in.issues[:reconListLimit], true
	}
	if len(in.prs) > reconListLimit {
		in.prs, in.truncated = in.prs[:reconListLimit], true
	}
	if strings.EqualFold(s.meta.Visibility, "PUBLIC") {
		in.viewer = s.meta.Viewer
	} else {
		in.trustAll = true
	}
	in.oldTexts = docTextsAt(doc, in.issues, func(sha, path string) ([]byte, error) {
		if text, ok := s.oldDocs[sha+":"+path]; ok {
			return []byte(text), nil
		}
		return nil, errors.New("not in the snapshot")
	})
	in.liveDocs = slugsOf(s.files)
	return in
}

// TestSnapshotReconcile is `status -design` on every design doc with items.
func TestSnapshotReconcile(t *testing.T) {
	t.Parallel()
	s := loadSnapshot(t)
	n := 0
	produced := map[string]bool{}
	defer func() { checkNoStaleGoldens(t, "reconcile", produced) }()
	for _, path := range snapDesignDocs(s.docs) {
		produced[snapReconGolden(path)] = true
		// Every doc gets a golden file, even one that fails to parse: a parse
		// break on real data is what this test is for, so it can't skip one.
		var got string
		if doc, err := parseDocItems(path, s.docs[path]); err != nil {
			got = "parse error: " + err.Error() + "\n"
		} else {
			if len(doc.items) > 0 {
				n++
			}
			var buf bytes.Buffer
			renderRecon(&buf, newReport(false), s.meta.Repo, reconcile(s.reconInputFor(doc)), false)
			got = buf.String()
		}
		checkGolden(t, snapReconGolden(path), got)
	}
	if n == 0 {
		t.Fatal("no design doc in the snapshot has items — is docs.json empty?")
	}
}

// snapReconGolden is a doc's golden file, named by its path under
// docs/designs/ rather than its slug: docs/designs/x.md and done/x.md share
// a slug, and planDocsFrom allows both at once.
func snapReconGolden(path string) string {
	return "reconcile/" + strings.TrimSuffix(strings.TrimPrefix(path, planDocsDir+"/"), ".md") + ".txt"
}

// snapPlanDocs is the plans section on the snapshot: docs written to a temp
// checkout, the footer and link searches answered from its issues, and the
// retire verdicts from its authors. No commit times, so drafts keep folder
// order, and no stale or drift marks, which read git history.
func snapPlanDocs(t *testing.T, s *snapshot) planDocsSnapshot {
	t.Helper()
	dir := t.TempDir()
	for path, text := range s.docs {
		p := filepath.Join(dir, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// The link search: bodies naming docs/designs, not footer issues, not
	// design requests, newest first, one page.
	var links []ghLinkIssue
	for _, is := range s.issues {
		if !strings.Contains(is.Body, planDocLinkSearchPhrase) || strings.Contains(is.Body, planFooterSearchPhrase) ||
			hasLabel(is.Labels, designLabel) {
			continue
		}
		links = append(links, ghLinkIssue{Number: is.Number, State: is.State, AuthorAssociation: is.AuthorAssociation,
			Body: is.Body, Labels: ghLabelsV{Nodes: is.Labels}})
	}
	count := len(links)
	if len(links) > planDocLinksLimit {
		links = links[:planDocLinksLimit]
	}
	src := planDocSources{issues: slices.Clone(s.planIssues)}
	src.linked, src.linksComplete = docLinksFrom(links, count)
	plans := planDocsFrom(dir, src)

	byNumber := map[int]snapIssue{}
	for _, is := range s.issues {
		byNumber[is.Number] = is
	}
	setRetireVerdicts(&plans, s.meta.Gate, func(asked []int) (map[int]retireFact, error) {
		facts := map[int]retireFact{}
		for _, n := range asked {
			if is, ok := byNumber[n]; ok {
				facts[n] = retireFactOf(is.AuthorAssociation, is.StateReason, is.Labels)
			}
		}
		return facts, nil
	})
	return plans
}

// TestSnapshotStatusDocs is status's design docs section and the asks it
// adds to needs you.
func TestSnapshotStatusDocs(t *testing.T) {
	t.Parallel()
	plans := snapPlanDocs(t, loadSnapshot(t))
	var buf bytes.Buffer
	printPlanDocs(&buf, newReport(false), plans)
	buf.WriteString("\nneeds you:\n")
	for _, ask := range planDocClauses(plans) {
		fmt.Fprintf(&buf, "- %s\n", ask.say)
		for _, c := range ask.cmds {
			fmt.Fprintf(&buf, "    %s\n", c)
		}
	}
	checkGolden(t, "status-docs.txt", buf.String())
}

// TestSnapshotRetire is the retire check's verdict on each done design still
// under docs/designs/, the set a work shift's sweep and status both decide.
func TestSnapshotRetire(t *testing.T) {
	t.Parallel()
	plans := snapPlanDocs(t, loadSnapshot(t))
	var buf bytes.Buffer
	for _, d := range plans.docs {
		if !retireAsked(d, plans.checkout) {
			continue
		}
		fmt.Fprintf(&buf, "%s: %s (open %v, closed %v, retire %v)\n", d.path, d.verdict, d.open, d.closed, d.retire)
	}
	if buf.Len() == 0 {
		buf.WriteString("no done design left under docs/designs/\n")
	}
	checkGolden(t, "retire.txt", buf.String())
}

// TestSnapshotStatsPRs is stats' PR lookup for every issue with a PR on its
// issue-N branch, as if a run had worked it and recorded nothing since: the
// newest PR on the branch, as the query asks for it, decides.
func TestSnapshotStatsPRs(t *testing.T) {
	t.Parallel()
	s := loadSnapshot(t)
	newest := map[string]prState{}
	created := map[string]string{}
	for _, pr := range s.prs {
		if pr.CrossRepo {
			continue
		}
		// RFC 3339 in UTC sorts as text.
		if c, ok := created[pr.HeadRefName]; ok && c >= pr.CreatedAt {
			continue
		}
		created[pr.HeadRefName] = pr.CreatedAt
		newest[pr.HeadRefName] = prState{Number: pr.Number, State: pr.State, MergedAt: pr.MergedAt, ClosedAt: pr.ClosedAt,
			Additions: pr.Additions, Deletions: pr.Deletions, ChangedFiles: pr.ChangedFiles}
	}
	ans := prAnswers{byNumber: map[int]prState{}, byBranch: newest}
	var buf bytes.Buffer
	for _, is := range slices.Backward(s.issues) { // oldest first
		branch := issueBranch("issue-", is.Number)
		if _, ok := newest[branch]; !ok {
			continue
		}
		st := &issueStats{key: issueKey{repo: s.meta.Repo, issue: is.Number},
			runs: []runRecord{{TS: time.Unix(0, 0).UTC().Format(time.RFC3339)}}}
		rec, ok := ans.verdict(st, branch)
		if !ok {
			fmt.Fprintf(&buf, "#%d: in flight\n", is.Number)
			continue
		}
		fmt.Fprintf(&buf, "#%d: %s by #%d (+%d -%d, %d files)\n", is.Number, rec.Outcome, rec.PR,
			rec.Additions, rec.Deletions, rec.ChangedFiles)
	}
	checkGolden(t, "stats-prs.txt", buf.String())
}
