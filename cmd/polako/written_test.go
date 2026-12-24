package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// wordy is n words in ten-word sentences, so it breaks no writing rule.
func wordy(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		b.WriteString("word")
		switch {
		case i == n || i%10 == 0:
			b.WriteString(".\n")
		default:
			b.WriteString(" ")
		}
	}
	return b.String()
}

const arrowHit = "It grew from 1 → 2.\n" // 5 words, one hit: the arrow

func overLines(w writtenCount) string { return strings.Join(w.over(), "\n") }

// The limits live in docs/writing.md, and the binary has its own copy.
func TestWordLimitsMatchTheWritingRules(t *testing.T) {
	t.Parallel()
	page := flat(readRepoFile(t, "docs", "writing.md"))
	for _, want := range []string{
		fmt.Sprintf("PR body: %d words.", prBodyMaxWords),
		fmt.Sprintf("Proposed issue: %d words, or %d for an epic.", issueMaxWords, epicMaxWords),
		fmt.Sprintf("Design doc: %d,%d words outside its tickets, and %d a ticket.", docMaxWords/1000, docMaxWords%1000, ticketMaxWords),
	} {
		if !strings.Contains(page, want) {
			t.Errorf("docs/writing.md doesn't say %q; change the constant and the page together", want)
		}
	}
}

// longBodyDrain sends a fix run at issue 1's red PR, whose body is given, and
// waits for its merge: the body is counted after the push, and reported at
// the end.
func longBodyDrain(t *testing.T, body string) (log string, rec issueRecord) {
	t.Helper()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "fixci", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		PRs: map[string]*fakePR{"issue-1": {
			Number: 9, State: "OPEN", Mergeable: "MERGEABLE", Body: body,
			Head: "abc123", Checks: []string{"FAILURE"}, MergeOnRead: 5,
		}},
	})
	dir := t.TempDir()
	cfg.rec = newRecorder(dir)
	cfg.retries = 1
	cfg.pluginVersion = "0.59.0"
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain: %v\n%s", err, buf.String())
	}
	recs := terminalRecords(t, dir, cfg.repo)
	if len(recs) != 1 || recs[0].Outcome != issueMerged {
		t.Fatalf("records = %+v, want one merge", recs)
	}
	return buf.String(), recs[0]
}

func TestDrainNamesAPRBodyOverItsLimit(t *testing.T) {
	t.Parallel()
	log, rec := longBodyDrain(t, wordy(prBodyMaxWords-4)+"\n"+arrowHit)
	if want := "  Long    PR #9's body is 201 words, over the limit of 200"; strings.Count(log, want) != 1 {
		t.Errorf("summary should say once %q\ngot:\n%s", want, log)
	}
	if rec.PRWords != 201 || rec.PRHits != 1 || rec.PluginVersion != "0.59.0" {
		t.Errorf("record = %d words, %d hits, version %q; want 201, 1, 0.59.0", rec.PRWords, rec.PRHits, rec.PluginVersion)
	}
}

// At the limit is within it. polako's own blocks are in the body by the time
// it's counted, and none of their words count.
func TestDrainSaysNothingAboutAPRBodyAtItsLimit(t *testing.T) {
	t.Parallel()
	body := lookBegin + "\n" + lookHead + "> - Changes `x/SKILL.md`, which is a long story to tell here.\n" + lookEnd + "\n\n" +
		wordy(prBodyMaxWords) + "\n" +
		ranOnBegin + "\n" + ranOnHeading + "\n\n- anthropic · opus · effort high (implement)\n" + ranOnEnd + "\n\n" +
		costBegin + "\n## Cost\n\n- Shift abc: 2 runs · $4.10\n" + costEnd + "\n"
	log, rec := longBodyDrain(t, body)
	if strings.Contains(log, "over the limit") {
		t.Errorf("a body at its limit was named:\n%s", log)
	}
	if rec.PRWords != prBodyMaxWords || rec.PRHits != 0 {
		t.Errorf("record = %d words, %d hits; want %d and 0", rec.PRWords, rec.PRHits, prBodyMaxWords)
	}
}

// A run that opens the PR has it counted too, on the way to the record.
func TestDrainCountsTheBodyOfAPRItsRunOpened(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, _ := drainConfig(t, "implementmerged", &ghState{Issues: map[string]*fakeIssue{"1": {Open: true}}})
	dir := t.TempDir()
	cfg.rec = newRecorder(dir)
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	recs := terminalRecords(t, dir, cfg.repo)
	if len(recs) != 1 || recs[0].PRWords == 0 {
		t.Errorf("records = %+v, want one with the PR body's words", recs)
	}
}

// Dependabot wrote its PR's body, so a fix run on it counts nothing.
func TestDependabotFixIsNeverCounted(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	pr := redMinorPR()
	pr.Body = wordy(900)
	cfg, _, _, args := fixDrain(t, "fixci", pr)
	dir := t.TempDir()
	cfg.rec = newRecorder(dir)
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if n := fixRuns(args()); n != 1 {
		t.Fatalf("%d fix runs, want 1", n)
	}
	if strings.Contains(buf.String(), "over the limit") {
		t.Errorf("a Dependabot PR was named:\n%s", buf.String())
	}
	if recs := strings.Join(readRecords(t, dir, cfg.repo), "\n"); strings.Contains(recs, "pr_words") {
		t.Errorf("a Dependabot PR was recorded:\n%s", recs)
	}
}

// A read that fails loses the count, the one before it included: a stale
// number would be named as if it were the body's.
func TestCountWrittenLosesTheCountWhenTheReadFails(t *testing.T) {
	t.Parallel()
	cfg, path := drainConfig(t, "stream", &ghState{
		PRs: map[string]*fakePR{"issue-1": {Number: 9, Body: wordy(300)}},
	})
	st := &issueState{}
	countWritten(context.Background(), cfg, 1, 9, st)
	if st.wrote.PRWords != 300 {
		t.Fatalf("counted %d words, want 300", st.wrote.PRWords)
	}
	if err := writeGhState(path, &ghState{}); err != nil {
		t.Fatal(err)
	}
	countWritten(context.Background(), cfg, 1, 9, st)
	if st.wrote.counted() || overLines(st.wrote) != "" {
		t.Errorf("a failed read left %+v", st.wrote)
	}
}

// designText is a design doc with outside words in its prose (heading words
// included) and one ticket per entry of tickets, the same way.
func designText(outside int, tickets ...int) string {
	// "A design" is 2 words, "Drafted tickets" 2, "Open questions" 2.
	var b strings.Builder
	b.WriteString("# A design\n\n" + wordy(outside-6) + "\n```\nfenced words don't count\n```\n\n## Drafted tickets\n\n")
	for i, n := range tickets {
		// "1. Ticket" is 2 words.
		fmt.Fprintf(&b, "### %d. Ticket\n\n%s\n", i+1, wordy(n-2))
	}
	return b.String() + "## Open questions\n"
}

func TestAddDocCountsTicketsApart(t *testing.T) {
	t.Parallel()
	const doc = "docs/designs/x.md"
	for name, tc := range map[string]struct {
		text    string
		outside int
		tickets []int
		over    string
	}{
		"within": {designText(1300, 200, 40), 1300, []int{200, 40}, ""},
		"doc over": {designText(1301, 200), 1301, []int{200},
			"docs/designs/x.md, outside its tickets, is 1301 words, over the limit of 1300"},
		"ticket over": {designText(100, 40, 201), 100, []int{40, 201},
			"docs/designs/x.md ticket T2 is 201 words, over the limit of 200"},
		"no tickets":   {"# A design\n\n" + wordy(10), 12, nil, ""},
		"crlf":         {strings.ReplaceAll(designText(100, 40), "\n", "\r\n"), 100, []int{40}, ""},
		"clashing IDs": {"## Drafted tickets\n\n### 1. A\n\n### 1. B\n", 0, nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var w writtenCount
			w.addDoc(doc, tc.text)
			if w.DocWords != tc.outside || !slices.Equal(w.TicketWords, tc.tickets) {
				t.Errorf("counted %d outside, tickets %v; want %d, %v", w.DocWords, w.TicketWords, tc.outside, tc.tickets)
			}
			if got := overLines(w); got != tc.over {
				t.Errorf("over = %q, want %q", got, tc.over)
			}
		})
	}
}

// Hits land with the part they're in.
func TestAddDocSplitsTheHits(t *testing.T) {
	t.Parallel()
	var w writtenCount
	w.addDoc("d.md", "# A\n\n"+arrowHit+"\n## Drafted tickets\n\n### 1. T\n\n"+arrowHit+"\n"+arrowHit)
	if w.DocHits != 1 || w.TicketHits != 2 {
		t.Errorf("hits = %d outside, %d in tickets; want 1, 2", w.DocHits, w.TicketHits)
	}
}

// A design run's doc is read off what the run pushed, and only for a
// design run.
func TestCountWrittenReadsTheDesignDocOffTheBranch(t *testing.T) {
	t.Parallel()
	const doc = "docs/designs/x.md"
	cfg, _ := drainConfig(t, "stream", &ghState{
		PRs: map[string]*fakePR{"issue-1": {Number: 9, Body: wordy(20), Files: []string{doc}}},
	})
	cfg.dir = lookRepo(t)
	gitAt(t, cfg.dir, "checkout", "-q", "-b", "issue-1")
	if err := os.MkdirAll(filepath.Join(cfg.dir, "docs", "designs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.dir, doc), []byte(designText(1400, 250)), 0o644); err != nil {
		t.Fatal(err)
	}
	gitAt(t, cfg.dir, "add", "-A")
	gitAt(t, cfg.dir, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "docs: a design")
	gitAt(t, cfg.dir, "update-ref", "refs/remotes/origin/issue-1", "HEAD")
	// A fix run on a detached checkout pushes without moving the local branch.
	gitAt(t, cfg.dir, "checkout", "-q", "main")
	gitAt(t, cfg.dir, "branch", "-f", "issue-1", "main")

	st := &issueState{}
	countWritten(context.Background(), cfg, 1, 9, st)
	if st.wrote.PRWords != 20 || st.wrote.DocWords != 0 {
		t.Errorf("a work run counted %+v, want the body alone", st.wrote)
	}

	cfg.verb = designVerb
	countWritten(context.Background(), cfg, 1, 9, st)
	got := summaryText(writtenLines([]issueResult{spend(st, issueResult{issue: 1})}))
	want := "  Long    docs/designs/x.md, outside its tickets, is 1400 words, over the limit of 1300\n" +
		"  Long    docs/designs/x.md ticket T1 is 250 words, over the limit of 200"
	if got != want {
		t.Errorf("summary lines =\n%s\nwant\n%s", got, want)
	}
}

// An issue handed off and picked up again has two results for one PR.
func TestWrittenLinesNameAPROnce(t *testing.T) {
	t.Parallel()
	at := func(words int) writtenCount {
		return writtenCount{pr: 9, prWritten: prWritten{PRWords: words}}
	}
	got := summaryText(writtenLines([]issueResult{
		{issue: 1, handedOff: true, wrote: at(400)}, {issue: 2}, {issue: 1, wrote: at(300)}}))
	if want := "  Long    PR #9's body is 300 words, over the limit of 200"; got != want {
		t.Errorf("lines = %q, want %q", got, want)
	}
}

// The label pass counts what the run filed, an epic against its own limit,
// and nothing that was there before or is someone else's.
func TestLabelPassCountsProposals(t *testing.T) {
	t.Parallel()
	mine := func(words, subs int) *fakeIssue {
		return &fakeIssue{Open: true, Mine: true, Labels: []string{proposedLabel}, Body: wordy(words), SubIssues: subs}
	}
	issues := map[string]*fakeIssue{
		"1":  mine(900, 0), // there before the run
		"10": mine(250, 0),
		"11": mine(251, 0),
		"12": mine(500, 2),
		"13": mine(501, 2),
		"14": {Open: true, Body: wordy(900)}, // another account's
	}
	issues["10"].Body = wordy(245) + "\n" + arrowHit
	buf := captureLog(t)
	cfg, _, _ := planTestConfig(t, &ghState{Labels: []string{proposedLabel}, Issues: issues})
	cfg.repo, cfg.ghRepo = "example/repo", "example/repo"

	out := normaliseProposals(context.Background(), cfg, map[int]bool{1: true}, "", "plan")
	w := out.wrote
	if !slices.Equal(w.IssueWords, []int{250, 251}) || w.IssueHits != 1 ||
		!slices.Equal(w.EpicWords, []int{500, 501}) || w.EpicHits != 0 {
		t.Errorf("counted %+v", w)
	}
	out.report(cfg, "plan", 0, runReport{})
	log := buf.String()
	for _, want := range []string{
		"plan: #11 is 251 words, over the limit of 250",
		"plan: Epic #13 is 501 words, over the limit of 500",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("report is missing %q\ngot:\n%s", want, log)
		}
	}
	if n := strings.Count(log, "over the limit"); n != 2 {
		t.Errorf("%d issues named, want 2:\n%s", n, log)
	}
	if out.err() != nil {
		t.Errorf("a long issue failed the pass: %v", out.err())
	}
}

// The footers are the skills' own templates, read out of the SKILL.md files so
// a reworded one can't quietly start counting again.
func TestCountProposalLeavesTheFooterOut(t *testing.T) {
	t.Parallel()
	for skill, prefix := range map[string]string{"plan-backlog": planFooterPrefix, "review-health": healthFooterPrefix} {
		footer := ""
		for _, l := range strings.Split(readRepoFile(t, "skills", skill, "SKILL.md"), "\n") {
			if l = strings.TrimSpace(l); strings.HasPrefix(l, prefix) {
				footer = l
			}
		}
		if footer == "" {
			t.Errorf("%s/SKILL.md has no footer starting %q", skill, prefix)
			continue
		}
		var out labelPassOutcome
		out.countProposal(7, false, wordy(issueMaxWords)+"\n<!-- polako:item=VISION/M1 -->\n"+
			"<!-- polako:finding=docs/repeated/docs/Getting started.md:Install it -->\n"+footer+"\n")
		if !slices.Equal(out.wrote.IssueWords, []int{issueMaxWords}) || out.wrote.IssueHits != 0 || len(out.overLimit) != 0 {
			t.Errorf("%s: counted %+v, over %v; want %d words and no hits", skill, out.wrote, out.overLimit, issueMaxWords)
		}
	}
}

// Both intake verbs put the counts on their record.
func TestPlanAndHealthRecordTheirWordCounts(t *testing.T) {
	t.Parallel()
	for _, verb := range []string{"plan", "health"} {
		t.Run(verb, func(t *testing.T) {
			t.Parallel()
			captureLog(t)
			cfg, _ := planRunConfig(t, &ghState{Labels: []string{proposedLabel}}, "plan")
			dir := t.TempDir()
			cfg.rec = newRecorder(dir)
			cfg.maxIssues = 10
			var err error
			if verb == "plan" {
				err = planRun(context.Background(), cfg, planOptions{intakeOptions: intakeOptions{maxIssues: 10}, design: "VISION.md"}, "", io.Discard)
			} else {
				err = healthRun(context.Background(), cfg, healthOptions{maxIssues: 10}, io.Discard)
			}
			if err != nil {
				t.Fatal(err)
			}
			lines := readRecords(t, dir, cfg.repo)
			var rec struct {
				Kind       string `json:"kind"`
				IssueWords []int  `json:"issue_words"`
			}
			if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
				t.Fatal(err)
			}
			// The fake skill files three issues with no body.
			if rec.Kind != verb || !slices.Equal(rec.IssueWords, []int{0, 0, 0}) {
				t.Errorf("record = %+v, want kind %s and three counts", rec, verb)
			}
		})
	}
}
