package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestWithItemMarker(t *testing.T) {
	t.Parallel()
	footer := planFooterPrefix + "docs/VISION.md @ 1111111 — edit freely."
	mk := itemMarker{slug: "VISION", id: "M2", at: "2222222"}
	cases := []struct {
		name, body, from, want string
	}{
		{"above the footer", "## Summary\nx\n\n" + footer + "\n", "",
			"## Summary\nx\n\n" + mk.String() + "\n" + footer + "\n"},
		{"joins markers already there", "x\n\n<!-- polako:item=VISION/M1 -->\n" + footer, "",
			"x\n\n<!-- polako:item=VISION/M1 -->\n" + mk.String() + "\n" + footer + "\n"},
		{"replaces its own, so at moves", "x\n<!-- polako:item=VISION/M2 at=1111111 -->\n" + footer, "",
			"x\n" + mk.String() + "\n" + footer},
		{"rewrites a renumbered one", "x\n<!-- polako:item=VISION/M1 -->\n" + footer, "M1",
			"x\n" + mk.String() + "\n" + footer},
		{"another doc's stays", "x\n<!-- polako:item=other/M2 -->\n" + footer, "",
			"x\n<!-- polako:item=other/M2 -->\n" + mk.String() + "\n" + footer + "\n"},
		{"no footer: at the end", "Filed by hand.", "", "Filed by hand.\n\n" + mk.String() + "\n"},
	}
	for _, tc := range cases {
		if got := withItemMarker(tc.body, mk, tc.from); got != tc.want {
			t.Errorf("%s:\ngot:\n%s\nwant:\n%s", tc.name, got, tc.want)
		}
	}
	got := withDocUpdate("x\n\n"+mk.String()+"\n"+footer+"\n", "M2 changed.")
	if want := "x\n\n## Doc update\n\nM2 changed.\n\n" + mk.String() + "\n" + footer + "\n"; got != want {
		t.Errorf("a doc update goes above the markers and footer:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestParseGuessAnswer(t *testing.T) {
	t.Parallel()
	in := reconFixture(t, "issues.json")
	res := reconcile(in)
	guessed := guessedRows(res) // M2 #4, M6 #8, M7 #9, M8 #9, M12 #13
	byNumber := map[int]reconIssue{}
	for _, is := range in.issues {
		byNumber[is.Number] = is
	}
	cases := []struct {
		answer    string
		confirmed map[int][]string
		rejected  map[string][]int
		err       string
	}{
		{answer: "y", confirmed: map[int][]string{4: {"M2"}, 8: {"M6"}, 9: {"M7", "M8"}, 13: {"M12"}}},
		{answer: "", confirmed: map[int][]string{}},
		{answer: "N", confirmed: map[int][]string{}},
		// Naming the wrong ones confirms the rest.
		{answer: "m2, M12=#14", confirmed: map[int][]string{8: {"M6"}, 9: {"M7", "M8"}, 14: {"M12"}},
			rejected: map[string][]int{"M2": {4}, "M12": {13}}},
		// A missing item can be pointed at the issue that did it.
		{answer: "y M9=#17", confirmed: map[int][]string{4: {"M2"}, 8: {"M6"}, 9: {"M7", "M8"}, 13: {"M12"}, 17: {"M9"}}},
		{answer: "M3", err: "isn't an item with a guess"},
		{answer: "M2=#999", err: "#999 isn't an issue"},
		{answer: "M99=#4", err: "isn't ITEM=#ISSUE"},
	}
	for _, tc := range cases {
		ans, err := parseGuessAnswer(tc.answer, res, guessed, byNumber)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%q: err = %v, want %q", tc.answer, err, tc.err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", tc.answer, err)
			continue
		}
		for n := range ans.confirmed {
			slices.Sort(ans.confirmed[n])
		}
		if !mapsEqual(ans.confirmed, tc.confirmed) || !mapsEqual(ans.rejected, orEmpty(tc.rejected)) {
			t.Errorf("%q: confirmed %v rejected %v, want %v and %v", tc.answer, ans.confirmed, ans.rejected, tc.confirmed, tc.rejected)
		}
	}
}

func orEmpty(m map[string][]int) map[string][]int {
	if m == nil {
		return map[string][]int{}
	}
	return m
}

func mapsEqual[K comparable, V comparable](a, b map[K][]V) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if !slices.Equal(v, b[k]) {
			return false
		}
	}
	return true
}

func TestPlanChangesFollowTheMilestoneFlag(t *testing.T) {
	t.Parallel()
	in := reconFixture(t, "issues.json")
	in.confirmed = map[int][]string{4: {"M2"}, 8: {"M6"}, 9: {"M7", "M8"}, 13: {"M12"}}
	res := reconcile(in)

	c := planChanges(res, "")
	var ms []string
	for _, it := range c.milestones {
		ms = append(ms, it.id)
	}
	// M9 is a create; its milestone exists already, under the nightly
	// workflow's old name, and gets renamed. M1, M4 and M5 are already in
	// theirs.
	if want := []string{"M2", "M3", "M7", "M9", "M10", "M11", "M12"}; !slices.Equal(ms, want) {
		t.Errorf("milestones = %v, want %v", ms, want)
	}
	if len(c.marks) != 6 || len(c.moves) != 6 || len(c.edits) != 1 || len(c.creates) != 1 || len(c.held) != 0 {
		t.Errorf("marks %d, moves %d, edits %d, creates %d, held %d — want 6, 6, 1, 1, 0",
			len(c.marks), len(c.moves), len(c.edits), len(c.creates), len(c.held))
	}

	if off := planChanges(res, milestonesOff); len(off.milestones) != 0 || len(off.moves) != 0 || off.batch != "" {
		t.Errorf("-milestone off still touches milestones: %+v", off)
	}
	if batch := planChanges(res, "Batch 7"); batch.batch != "Batch 7" || len(batch.moves) != 0 || len(batch.milestones) != 0 {
		t.Errorf("an explicit -milestone is the new issues' batch and moves nothing: %+v", batch)
	}
}

// reconPlanRig is a checkout and a pretend GitHub shaped like the fixtures,
// for plan's reconciling half end to end.
type reconPlanRig struct {
	cfg              config
	statePath        string
	logPath          string
	issuesPath       string // the canned `issue list --state all` answer
	oldSHA, headSHA  string
	original         []map[string]any
	checkout, design string
}

func newReconPlanRig(t *testing.T) *reconPlanRig {
	t.Helper()
	return newReconPlanRigOf(t,
		[]string{string(readReconFixture(t, "vision-old.md")), string(readReconFixture(t, "vision.md"))},
		string(readReconFixture(t, "issues.json")))
}

// newReconPlanRigOf is the rig over a doc and issues of the test's own: each
// of docs committed in turn, the last at HEAD, and issuesJSON the pretend
// repo's issues, with 1111111 and 2222222 standing in for the first and the
// last commit's short SHA.
func newReconPlanRigOf(t *testing.T, docs []string, issuesJSON string) *reconPlanRig {
	t.Helper()
	cfg, statePath, checkout := planTestConfig(t, &ghState{})
	r := &reconPlanRig{cfg: cfg, statePath: statePath, checkout: checkout, design: "docs/VISION.md"}
	r.cfg.repo, r.cfg.ghRepo = "example/repo", "example/repo"
	r.cfg.maxIssues = defaultMaxIssues
	r.logPath = filepath.Join(t.TempDir(), "gh.log")
	setFakeEnv(&r.cfg, fakeClaudeEnv, "planitems", fakeGhLogEnv, r.logPath)

	commit := func(content string) string {
		writeFileAt(t, checkout, r.design, content)
		gitAt(t, checkout, "add", "-A")
		gitAt(t, checkout, "commit", "-q", "-m", "vision")
		return gitAt(t, checkout, "rev-parse", "--short", "HEAD")
	}
	for i, d := range docs {
		r.headSHA = commit(d)
		if i == 0 {
			r.oldSHA = r.headSHA
		}
	}

	raw := strings.NewReplacer("1111111", r.oldSHA, "2222222", r.headSHA).Replace(issuesJSON)
	if err := json.Unmarshal([]byte(raw), &r.original); err != nil {
		t.Fatal(err)
	}
	r.issuesPath = filepath.Join(t.TempDir(), "issues.json")
	prs, _ := filepath.Abs(filepath.Join("testdata", "reconcile", "prs.json"))

	st := &ghState{Repo: "example/repo", ViewerLogin: "op", Labels: []string{needsHumanLabel},
		Issues: map[string]*fakeIssue{},
		Canned: map[string]string{"issue list --state all": r.issuesPath, "pr list --state all": prs}}
	for _, is := range r.original {
		n := strconv.Itoa(int(is["number"].(float64)))
		fi := &fakeIssue{Open: is["state"] == "OPEN", Title: is["title"].(string), Body: is["body"].(string)}
		for _, l := range is["labels"].([]any) {
			fi.Labels = append(fi.Labels, l.(map[string]any)["name"].(string))
		}
		if m, ok := is["milestone"].(map[string]any); ok {
			fi.Milestone = m["title"].(string)
			if !slices.Contains(st.Milestones, fi.Milestone) {
				st.Milestones = append(st.Milestones, fi.Milestone)
			}
		}
		st.Issues[n] = fi
	}
	if err := writeGhState(statePath, st); err != nil {
		t.Fatal(err)
	}
	r.syncListing(t)
	return r
}

func writeFileAt(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// syncListing rewrites the canned issue listing from the pretend repo, so
// the next read sees every body, milestone and new issue the last run wrote.
func (r *reconPlanRig) syncListing(t *testing.T) {
	t.Helper()
	st := r.state(t)
	var rows []map[string]any
	seen := map[string]bool{}
	for _, orig := range r.original {
		n := strconv.Itoa(int(orig["number"].(float64)))
		seen[n] = true
		row := map[string]any{}
		for k, v := range orig {
			row[k] = v
		}
		row["body"] = st.Issues[n].Body
		row["milestone"] = milestoneJSON(st.Issues[n].Milestone)
		rows = append(rows, row)
	}
	for n, is := range st.Issues {
		if seen[n] {
			continue
		}
		num, _ := strconv.Atoi(n)
		var labels []map[string]string
		for _, l := range is.Labels {
			labels = append(labels, map[string]string{"name": l})
		}
		rows = append(rows, map[string]any{"number": num, "title": is.Title, "body": is.Body, "state": "OPEN",
			"stateReason": "", "labels": labels, "milestone": milestoneJSON(is.Milestone), "author": map[string]string{"login": "op"},
			"closedByPullRequestsReferences": []any{}, "subIssuesSummary": map[string]int{"total": 0}})
	}
	b, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.issuesPath, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func milestoneJSON(title string) any {
	if title == "" {
		return nil
	}
	return map[string]string{"title": title}
}

func (r *reconPlanRig) state(t *testing.T) *ghState {
	t.Helper()
	st, err := readGhState(r.statePath)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// writes is every gh call in the log that changes something.
func (r *reconPlanRig) writes(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(r.logPath)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "issue edit") || strings.HasPrefix(l, "issue create") || strings.HasPrefix(l, "issue comment") ||
			strings.HasPrefix(l, "label create") || strings.Contains(l, "-X PATCH") ||
			(strings.Contains(l, "milestones") && strings.Contains(l, " -f ")) {
			out = append(out, l)
		}
	}
	return out
}

func (r *reconPlanRig) run(t *testing.T, opt planOptions, stdin string, tty bool) (string, error) {
	t.Helper()
	opt.design = r.design
	if opt.maxIssues == 0 {
		opt.maxIssues = defaultMaxIssues
	}
	var out strings.Builder
	err := planReconcile(context.Background(), r.cfg, opt, strings.NewReader(stdin), tty, &out)
	return out.String(), err
}

// The whole promise: plan confirms its guesses with the operator, makes the
// changes, files only what was missing — and the next run, over what that
// left on GitHub, changes nothing at all.
func TestPlanReconcileAppliesThenTheNextRunChangesNothing(t *testing.T) {
	t.Parallel()
	captureLog(t)
	r := newReconPlanRig(t)

	out, err := r.run(t, planOptions{}, "y\ny\n", true)
	if err != nil {
		t.Fatalf("first run: %v\n%s", err, out)
	}
	for _, want := range []string{
		// the guess: the item's line over the issue's state and title
		"  M2    HTTP fetcher with retries.\n        #4 (closed) feat: add the http fetcher\n",
		"You confirm them below.",
		`move        #4 (M2) to milestone "[VISION] M2: HTTP fetcher with retries"`,
		"milestones  create or rename 7 item milestones to the doc's names, where they differ: M2, M3, M7, M9, M10, M11, M12",
		"Confirm them? [y = all, N = none, or name the wrong ones: ID drops its guess, ID=#N points it at #N]",
		"Make these changes? [y/N]",
		"create      1 issue, one plan-backlog run capped at 11: M9", // one item plus the default's 10
	} {
		if !strings.Contains(out, want) {
			t.Errorf("first run's output missing %q:\n%s", want, out)
		}
	}
	if n := strings.Count(out, "no marker ties"); n != 1 {
		t.Errorf("what a guess is should be said once, under the table; said %d times:\n%s", n, out)
	}

	st := r.state(t)
	marked := func(n int, ids ...string) {
		t.Helper()
		body := st.Issues[strconv.Itoa(n)].Body
		for _, id := range ids {
			if !strings.Contains(body, "<!-- polako:item=VISION/"+id+" at="+r.headSHA+" -->") {
				t.Errorf("#%d isn't marked %s at HEAD:\n%s", n, id, body)
			}
		}
	}
	marked(4, "M2")
	marked(8, "M6")
	marked(9, "M7", "M8")
	marked(10, "M10")
	marked(13, "M12")
	marked(5, "M3")
	if body := st.Issues["10"].Body; strings.Contains(body, "VISION/M9") {
		t.Errorf("#10's renumbered marker wasn't rewritten:\n%s", body)
	}
	if body := st.Issues["5"].Body; !strings.Contains(body, "## Doc update") || !strings.Contains(body, "> Widget importer with fixtures.") {
		t.Errorf("#5 is stale and queued, so its body gets the doc's new text:\n%s", body)
	}
	for n, want := range map[string]string{
		"4": "[VISION] M2: HTTP fetcher with retries", "5": "[VISION] M3: Widget importer with fixtures",
		"9": "[VISION] M7: Store and lifecycle, with health-aware misses", "10": "[VISION] M10: Nightly workflow that commits data",
		"13": "[VISION] M12: Known-postings import", "17": "[VISION] M11: Pay parsing", "8": "VISION", // dropped: never moved
	} {
		if got := st.Issues[n].Milestone; got != want {
			t.Errorf("#%s's milestone = %q, want %q", n, got, want)
		}
	}
	if !slices.Contains(st.Milestones, "[VISION] M9: explain command") ||
		slices.Contains(st.Milestones, "[VISION] M9: Nightly workflow that commits data") {
		t.Errorf("M9's milestone should be renamed to the item's new name, not left behind: %q", st.Milestones)
	}
	var filed []*fakeIssue
	for _, is := range st.Issues {
		if is.Mine {
			filed = append(filed, is)
		}
	}
	if len(filed) != 1 || !strings.Contains(filed[0].Body, "<!-- polako:item=VISION/M9 -->") ||
		filed[0].Milestone != "[VISION] M9: explain command" || !slices.Equal(filed[0].Labels, []string{proposedLabel}) {
		t.Errorf("filed %d issues, want one for M9, marked, proposed, in its milestone: %+v", len(filed), filed)
	}
	if _, err := os.Stat(filepath.Join(r.checkout, itemsManifestPath)); !os.IsNotExist(err) {
		t.Errorf("the items file outlived the run (err %v)", err)
	}

	// The next run reads what the first left behind.
	r.syncListing(t)
	if err := os.Remove(r.logPath); err != nil {
		t.Fatal(err)
	}
	out, err = r.run(t, planOptions{}, "", false)
	if err != nil {
		t.Fatalf("second run: %v\n%s", err, out)
	}
	if !strings.Contains(out, "nothing to change") {
		t.Errorf("second run's output:\n%s\nwant it to say there's nothing to change", out)
	}
	if w := r.writes(t); len(w) > 0 {
		t.Errorf("the second run wrote to GitHub:\n  %s", strings.Join(w, "\n  "))
	}
}

func TestPlanReconcileAsksFirst(t *testing.T) {
	t.Parallel()
	captureLog(t)
	r := newReconPlanRig(t)

	if _, err := r.run(t, planOptions{}, "", false); err == nil || !strings.Contains(err.Error(), "pass -yes") {
		t.Errorf("no terminal, no -yes: err = %v, want a refusal naming -yes", err)
	}
	out, err := r.run(t, planOptions{}, "y\nn\n", true)
	if err != nil || !strings.Contains(out, "nothing changed") {
		t.Errorf("a no at the prompt: err %v, output:\n%s", err, out)
	}
	out, err = r.run(t, planOptions{intakeOptions: intakeOptions{dryRun: true}}, "", false)
	if err != nil || !strings.Contains(out, "if you confirmed them all, it would:") || !strings.Contains(out, itemsManifestPath) {
		t.Errorf("-dry-run: err %v, output:\n%s", err, out)
	}
	if w := r.writes(t); len(w) > 0 {
		t.Errorf("nothing approved, yet plan wrote:\n  %s", strings.Join(w, "\n  "))
	}
}

// On a doc with items the cap follows what plan files: the items to create
// plus the default's headroom, carried into the create line and the skill's
// cap argument alike. An explicit -max-issues is used as is.
func TestPlanReconcileCapFollowsItems(t *testing.T) {
	t.Parallel()
	captureLog(t)
	r := newReconPlanRig(t)
	for _, tc := range []struct {
		name      string
		maxIssues int
		explicit  bool
		want      int
	}{
		{"defaulted", defaultMaxIssues, false, 1 + defaultMaxIssues},
		{"explicit", 3, true, 3},
	} {
		opt := planOptions{intakeOptions: intakeOptions{maxIssues: tc.maxIssues, dryRun: true}, maxIssuesExplicit: tc.explicit}
		out, err := r.run(t, opt, "", false)
		if err != nil {
			t.Fatalf("%s: %v\n%s", tc.name, err, out)
		}
		for _, want := range []string{
			fmt.Sprintf("create      1 issue, one plan-backlog run capped at %d: M9", tc.want),
			fmt.Sprintf(" %d %s", tc.want, itemsManifestPath), // the skill's cap argument, right before the items file
		} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: -dry-run output missing %q:\n%s", tc.name, want, out)
			}
		}
	}
}

// What the derived cap is for, end to end: a doc with more missing items
// than the flag's default files all of them in one run when nobody set a
// cap, where a flat 10 would kill the run at its tenth create. A real run,
// not a dry one, so both copies are held to the derived number: the kill
// reads cfg's and lets the run finish, while the log line and the record
// carry opt's. Milestones are off to keep it to the cap; per-item ones are
// TestPlanReconcileAppliesThenTheNextRunChangesNothing's.
func TestPlanReconcileFilesABigDocInOneRun(t *testing.T) {
	t.Parallel()
	logged := captureLog(t)
	const items = defaultMaxIssues + 2
	var doc strings.Builder
	doc.WriteString("# gadget\n\n## Milestones\n\n")
	var ids []string
	for i := 1; i <= items; i++ {
		fmt.Fprintf(&doc, "%d. Importer number %d.\n", i, i)
		ids = append(ids, fmt.Sprintf("M%d", i))
	}
	r := newReconPlanRigOf(t, []string{doc.String()}, "[]")
	records := t.TempDir()
	r.cfg.rec = newRecorder(records)
	want := items + defaultMaxIssues

	out, err := r.run(t, planOptions{milestone: milestonesOff}, "y\n", true)
	if err != nil {
		t.Fatalf("plan stopped short of the doc's %d items: %v\n%s", items, err, out)
	}
	if line := fmt.Sprintf("create      %d issues, one plan-backlog run capped at %d: %s", items, want, strings.Join(ids, ", ")); !strings.Contains(out, line) {
		t.Errorf("output missing %q:\n%s", line, out)
	}
	if line := fmt.Sprintf("for %d missing items — capped at %d issues", items, want); !strings.Contains(logged.String(), line) {
		t.Errorf("log missing %q:\n%s", line, logged)
	}
	filed := 0
	for _, is := range r.state(t).Issues {
		if is.Mine {
			filed++
		}
	}
	if filed != items {
		t.Errorf("filed %d issues, want one per item, %d", filed, items)
	}
	lines := readRecords(t, records, r.cfg.repo)
	if len(lines) != 1 {
		t.Fatalf("wrote %d records, want one plan record", len(lines))
	}
	var rec map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
		t.Fatalf("record is not JSON: %v", err)
	}
	for key, w := range map[string]any{"status": "ok", "cap": float64(want), "issues_created": float64(items)} {
		if rec[key] != w {
			t.Errorf("record[%q] = %v, want %v", key, rec[key], w)
		}
	}
}

// The flag-or-env decision over plan's real flag set: argv through a real
// parse, the environment through a stand-in lookup (t.Setenv would make the
// test serial). applyEnvDefaults has already put an env value into the flag
// by the time runPlan asks, so the env cases set the value the same way.
func TestPlanItemsCap(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		args    []string
		env     string // POLAKO_MAX_ISSUES, "" for unset
		creates int
		want    int
	}{
		{"defaulted", nil, "", 40, 40 + defaultMaxIssues},
		{"defaulted, nothing to file", nil, "", 0, defaultMaxIssues},
		{"flag", []string{"-max-issues", "5"}, "", 40, 5},
		{"flag at the default's value", []string{"-max-issues", "10"}, "", 40, 10},
		{"env", nil, "5", 40, 5},
		{"flag above the count", []string{"-max-issues", "50"}, "", 2, 50},
	} {
		var opt planOptions
		fs := flag.NewFlagSet("plan", flag.ContinueOnError)
		registerIntakeFlags(fs, &opt.intakeOptions, planVerb)
		if tc.env != "" {
			// As applyEnvDefaults does it: Value.Set, not fs.Set, so fs.Visit
			// doesn't count it as typed.
			if err := fs.Lookup("max-issues").Value.Set(tc.env); err != nil {
				t.Fatal(err)
			}
		}
		if err := fs.Parse(tc.args); err != nil {
			t.Fatal(err)
		}
		lookup := func(name string) (string, bool) {
			if name == envVarName("max-issues") && tc.env != "" {
				return tc.env, true
			}
			return "", false
		}
		opt.maxIssuesExplicit = maxIssuesExplicit(fs, lookup)
		if got := planItemsCap(tc.creates, opt); got != tc.want {
			t.Errorf("%s: cap for %d items = %d, want %d", tc.name, tc.creates, got, tc.want)
		}
	}
}

// An explicit cap with no headroom files items in order and may stop short
// (an epic takes a slot per child); the create line says so, and to rerun
// plan for any left over — never that one rerun files "the rest", which a
// big gap can take several of and a cap equal to the count usually doesn't.
func TestReconSummaryCapBelowCount(t *testing.T) {
	t.Parallel()
	c := reconChanges{creates: []reconRow{{item: docItem{id: "M1"}}, {item: docItem{id: "M2"}}, {item: docItem{id: "M3"}}}}
	for _, cap := range []int{2, 3} {
		want := fmt.Sprintf("create      3 issues, one plan-backlog run capped at %d — it files items in order up to the cap, "+
			"epics included; rerun plan for any left over: M1, M2, M3", cap)
		if got := c.summary(reconResult{}, cap); !slices.Contains(got, want) {
			t.Errorf("summary = %q, want a line %q", got, want)
		}
	}
	for _, l := range c.summary(reconResult{}, 4) {
		if strings.Contains(l, "rerun") {
			t.Errorf("a cap that covers every item shouldn't mention a rerun: %q", l)
		}
	}
}

// Nothing to create means no create line, not "create 0 issues".
func TestReconSummaryNoCreates(t *testing.T) {
	t.Parallel()
	c := reconChanges{comments: []reconChange{{row: reconRow{item: docItem{id: "M1"}}, issue: 7}}}
	for _, l := range c.summary(reconResult{}, 20) {
		if strings.HasPrefix(l, "create") {
			t.Errorf("summary with nothing to create has %q", l)
		}
	}
}

// The batch milestone's line says plan creates it and who goes in it; a move
// names its issues and their milestone.
func TestReconSummaryNamesMilestonesAndMoves(t *testing.T) {
	t.Parallel()
	t3 := reconRow{item: docItem{id: "T3", kind: itemTicket}, milestone: "design-x"}
	c := reconChanges{
		creates: []reconRow{{item: docItem{id: "T1", kind: itemTicket}, milestone: "design-x"}, {item: docItem{id: "T2", kind: itemTicket}, milestone: "design-x"}},
		moves:   []reconChange{{row: t3, issue: 55, milestone: "design-x"}},
		batch:   "design-x",
	}
	got := c.summary(reconResult{}, 20)
	for _, want := range []string{
		`milestone   create "design-x" (if it's not there yet), for 2 new issues and #55`,
		`move        #55 (T3) to milestone "design-x"`,
	} {
		if !slices.Contains(got, want) {
			t.Errorf("summary = %q, want a line %q", got, want)
		}
	}
	for _, l := range got {
		if strings.Contains(l, "make sure") {
			t.Errorf("a line reads like a job for the operator: %q", l)
		}
	}
}

// The guess list shows a long title whole, well past the 70 runes it once
// clipped at, under the item's own line.
func TestAskGuessesShowsLongTitles(t *testing.T) {
	t.Parallel()
	title := "Tell the skill it gets one turn: a run that pauses for background work ends instead of waiting on it"
	row := reconRow{item: docItem{id: "T3", text: "Run the pass in work: rebase and wait after the queue empties\nBody."},
		matches: []itemMatch{{issue: 55, how: matchWeak}}}
	var out strings.Builder
	askGuesses(context.Background(), newAnswers(strings.NewReader("n\n"), &out), guessesHead, reconResult{rows: []reconRow{row}}, []reconRow{row},
		map[int]reconIssue{55: {Number: 55, State: "CLOSED", Title: title}})
	want := "  T3    Run the pass in work: rebase and wait after the queue empties\n        #55 (closed) " + title + "\n"
	if !strings.Contains(out.String(), want) {
		t.Errorf("guess list:\n%s\nwant:\n%s", out.String(), want)
	}
}

// -yes makes the settled changes and files what's missing, but a guess needs
// a person: its item is neither marked nor filed, so nothing is duplicated.
func TestPlanReconcileYesLeavesGuessesAlone(t *testing.T) {
	t.Parallel()
	captureLog(t)
	r := newReconPlanRig(t)
	out, err := r.run(t, planOptions{yes: true}, "", false)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(out, "Confirm them?") || !strings.Contains(out, "leave       5 items matched only by a guess") {
		t.Errorf("-yes output:\n%s", out)
	}
	st := r.state(t)
	for _, n := range []string{"4", "8", "9", "13"} {
		if strings.Contains(st.Issues[n].Body, "polako:item=VISION/") {
			t.Errorf("#%s was only guessed, yet -yes marked it:\n%s", n, st.Issues[n].Body)
		}
	}
	if !strings.Contains(st.Issues["10"].Body, "VISION/M10") || !strings.Contains(st.Issues["5"].Body, "## Doc update") {
		t.Error("-yes should still make the settled changes: #10's renumbered marker and #5's doc update")
	}
}

// A gh older than 2.94.0 has no subIssuesSummary or parent, and turns down
// any --json set naming one before it asks GitHub anything. Plan reconciles
// all the same: it lists again without the rollup, says once what that
// costs, and still marks and places what its run filed. The refusal isn't
// flakiness, so nothing waits to retry it.
func TestPlanReconcileOnAGhFromBeforeSubIssues(t *testing.T) {
	t.Parallel()
	logged := captureLog(t)
	r := newReconPlanRig(t)
	st := r.state(t)
	st.OldGh = true
	if err := writeGhState(r.statePath, st); err != nil {
		t.Fatal(err)
	}

	// That gh can't see #2 is an epic, so #2 is offered for M2; the
	// operator points M2 back at #4 and confirms the rest.
	out, err := r.run(t, planOptions{}, "M2=#4\ny\n", true)
	if err != nil {
		t.Fatalf("plan on an old gh: %v\n%s", err, out)
	}
	if !strings.Contains(out, "#2 (closed) epic(feat): read the first boards end to end") {
		t.Errorf("the epic should be offered as a guess, the cost the warning names:\n%s", out)
	}
	if n := strings.Count(logged.String(), "gh too old to see sub-issues (gh "+ghSubIssuesVersion+" has them)"); n != 1 {
		t.Errorf("the warning should come once, came %d times:\n%s", n, logged)
	}
	if strings.Contains(logged.String(), "transient") {
		t.Errorf("a refused field was retried as though it were flaky:\n%s", logged)
	}

	st = r.state(t)
	if body := st.Issues["4"].Body; !strings.Contains(body, "<!-- polako:item=VISION/M2 at="+r.headSHA+" -->") {
		t.Errorf("#4 isn't marked M2:\n%s", body)
	}
	if body := st.Issues["2"].Body; strings.Contains(body, "polako:item=") {
		t.Errorf("the epic was marked though the operator pointed M2 elsewhere:\n%s", body)
	}
	var filed []*fakeIssue
	for _, is := range st.Issues {
		if is.Mine {
			filed = append(filed, is)
		}
	}
	if len(filed) != 1 || !strings.Contains(filed[0].Body, "<!-- polako:item=VISION/M9 -->") ||
		filed[0].Milestone != "[VISION] M9: explain command" {
		t.Errorf("filed %d issues, want one for M9, marked and in its milestone: %+v", len(filed), filed)
	}

	calls, err := os.ReadFile(r.logPath)
	if err != nil {
		t.Fatal(err)
	}
	listings := 0
	for _, l := range strings.Split(string(calls), "\n") {
		if strings.HasPrefix(l, "issue list --state all") && strings.Contains(l, subIssuesField) {
			listings++
		}
	}
	if listings != 1 {
		t.Errorf("asked for the rollup %d times, want once, then never again:\n%s", listings, calls)
	}
}

// placeNewIssues on that same old gh, over several issues: parent is turned
// down once and not asked again, and every issue the run filed is still
// read, marked and put in its item's milestone.
func TestPlanReconcilePlacesSeveralIssuesOnAnOldGh(t *testing.T) {
	t.Parallel()
	captureLog(t)
	r := newReconPlanRigOf(t, []string{"# gadget\n\n## Milestones\n\n1. Importer one.\n2. Importer two.\n3. Importer three.\n"}, "[]")
	st := r.state(t)
	st.OldGh = true
	if err := writeGhState(r.statePath, st); err != nil {
		t.Fatal(err)
	}

	out, err := r.run(t, planOptions{}, "y\n", true)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	filed := 0
	for _, is := range r.state(t).Issues {
		if !is.Mine {
			continue
		}
		filed++
		if !strings.Contains(is.Body, "<!-- polako:item=VISION/M") || !strings.HasPrefix(is.Milestone, "[VISION] M") {
			t.Errorf("a filed issue isn't marked and placed: milestone %q, body:\n%s", is.Milestone, is.Body)
		}
	}
	if filed != 3 {
		t.Errorf("filed %d issues, want 3", filed)
	}
	calls, err := os.ReadFile(r.logPath)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(calls), "--json title,body,parent"); n != 1 {
		t.Errorf("asked for parent %d times over 3 issues, want once:\n%s", n, calls)
	}
}

// sharedStatsDoc and statsIssueJSON are the real case behind the two tests
// below: a doc's tickets, and a closed issue whose title shares "stats" and
// "repo" with both of them.
const sharedStatsDoc = "# Shared stats\n\n## Drafted tickets\n\n" +
	"### 1. M1: Find the stats repo at startup\n\nBody.\n\n" +
	"### 2. M1: Upload a shift's records to the stats repo\n\nBody.\n"

func statsIssueJSON(t *testing.T, body string) string {
	t.Helper()
	b, err := json.Marshal([]map[string]any{{"number": 963, "title": "feat: add -by repo to polako stats", "body": body,
		"state": "CLOSED", "stateReason": "COMPLETED", "labels": []any{}, "milestone": nil,
		"author": map[string]string{"login": "op"}, "closedByPullRequestsReferences": []any{},
		"subIssuesSummary": map[string]int{"total": 0}}})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func filedIssues(st *ghState) int {
	n := 0
	for _, is := range st.Issues {
		if is.Mine {
			n++
		}
	}
	return n
}

// An issue another doc in the checkout holds, by marker and footer, is
// never offered as a guess: plan asks nothing and files both items.
func TestPlanReconcileLeavesAnotherDocsIssueAlone(t *testing.T) {
	t.Parallel()
	captureLog(t)
	body := "Body.\n\n<!-- polako:item=break-stats/T1 -->\n" +
		planFooterPrefix + "docs/designs/break-stats.md @ abc1234 — edit freely."
	r := newReconPlanRigOf(t, []string{sharedStatsDoc}, statsIssueJSON(t, body))
	writeFileAt(t, r.checkout, "docs/designs/break-stats.md", "# Break stats down by repository\n")
	gitAt(t, r.checkout, "add", "-A")
	gitAt(t, r.checkout, "commit", "-q", "-m", "other doc")

	out, err := r.run(t, planOptions{}, "y\n", true)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(out, "Confirm them?") || !strings.Contains(out, "create      2 issues") {
		t.Errorf("want no guess and both items filed:\n%s", out)
	}
	st := r.state(t)
	if n := filedIssues(st); n != 2 {
		t.Errorf("filed %d issues, want 2", n)
	}
	if got := st.Issues["963"].Body; got != body {
		t.Errorf("#963 is the other doc's, yet plan changed it:\n%s", got)
	}
}

// Dropping a guess frees its issue, and the next item may guess it by the
// same words. Plan asks about that guess too, so no item is left out on a
// guess the operator never saw. A "no" asks once: nothing it frees.
func TestPlanReconcileAsksAboutAGuessItsAnswerFreed(t *testing.T) {
	t.Parallel()
	captureLog(t)
	guess := func(id, item string) string {
		return fmt.Sprintf("  %-5s M1: %s\n        #963 (closed) feat: add -by repo to polako stats\n", id, item)
	}

	r := newReconPlanRigOf(t, []string{sharedStatsDoc}, statsIssueJSON(t, "Body, by hand."))
	out, err := r.run(t, planOptions{}, "T1\nT2\ny\n", true)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	first := strings.Index(out, guessesHead+"\n"+guess("T1", "Find the stats repo at startup"))
	again := strings.Index(out, guessesAgainHead+"\n"+guess("T2", "Upload a shift's records to the stats repo"))
	if first < 0 || again < first {
		t.Errorf("want T1's guess asked, then T2's, which dropping T1's made:\n%s", out)
	}
	if strings.Contains(out, "leave ") || !strings.Contains(out, "create      2 issues") {
		t.Errorf("want both items filed and none left on a guess:\n%s", out)
	}
	if n := filedIssues(r.state(t)); n != 2 {
		t.Errorf("filed %d issues, want 2", n)
	}

	r = newReconPlanRigOf(t, []string{sharedStatsDoc}, statsIssueJSON(t, "Body, by hand."))
	out, err = r.run(t, planOptions{}, "N\nn\n", true)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if n := strings.Count(out, "Confirm them?"); n != 1 || !strings.Contains(out, "leave       1 item matched only by a guess you didn't confirm: T1") {
		t.Errorf("a no should ask once and leave T1 (asked %d times):\n%s", n, out)
	}
	if w := r.writes(t); len(w) > 0 {
		t.Errorf("nothing approved, yet plan wrote:\n  %s", strings.Join(w, "\n  "))
	}
}
