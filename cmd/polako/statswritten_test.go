package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fixtureWritten holds every kind that carries counts. Issue 1 has two counted
// records and a later one without, from a shift that only saw the merge: the
// newest counted one stands. Issue 4 is from before the fields.
const fixtureWritten = `{"v":1,"kind":"run","ts":"2026-08-20T09:00:00Z","shift":"s1","repo":"r/r","issue":1,"reason":"implement","status":"ok","cost_usd":1,"plugin_version":"0.9.0"}
{"v":1,"kind":"issue","ts":"2026-08-20T10:00:00Z","shift":"s1","repo":"r/r","issue":1,"pr":11,"outcome":"needs_human","pr_words":900,"pr_hits":9,"plugin_version":"0.9.0"}
{"v":1,"kind":"issue","ts":"2026-08-20T11:00:00Z","shift":"s1","repo":"r/r","issue":1,"pr":11,"outcome":"needs_human","pr_words":300,"pr_hits":6,"plugin_version":"0.9.0"}
{"v":1,"kind":"issue","ts":"2026-08-20T12:00:00Z","shift":"s2","repo":"r/r","issue":1,"pr":11,"outcome":"merged"}
{"v":1,"kind":"issue","ts":"2026-08-21T12:00:00Z","shift":"s2","repo":"r/r","issue":2,"pr":12,"outcome":"merged","pr_words":100,"plugin_version":"0.10.0"}
{"v":1,"kind":"issue","ts":"2026-08-21T13:00:00Z","shift":"s2","repo":"r/r","issue":4,"pr":14,"outcome":"merged"}
{"v":1,"kind":"design-issue","ts":"2026-08-21T14:00:00Z","shift":"s3","repo":"r/r","issue":3,"pr":13,"outcome":"merged","pr_words":200,"pr_hits":3,"doc_words":1000,"doc_hits":5,"ticket_words":[100,150,200],"ticket_hits":9,"plugin_version":"0.10.0"}
{"v":1,"kind":"plan","ts":"2026-08-21T15:00:00Z","shift":"s4","repo":"r/r","status":"ok","issues_created":3,"issue_words":[200,300],"issue_hits":1,"epic_words":[400],"plugin_version":"0.10.0"}
{"v":1,"kind":"health","ts":"2026-08-21T16:00:00Z","shift":"s5","repo":"r/r","status":"ok","issues_created":1,"issue_words":[500],"issue_hits":9,"plugin_version":"0.9.0"}
{"v":1,"kind":"health","ts":"2026-08-21T17:00:00Z","shift":"s6","repo":"r/r","status":"ok","issues_created":1,"plugin_version":"0.9.0"}
`

func TestStatsPrintsWhatRunsWrote(t *testing.T) {
	t.Parallel()
	dir := writeRecords(t, fixtureWritten)
	out := stats(t, "-metrics", dir)
	for _, want := range []string{
		"PR bodies 200 words median, 1.5 style hits per 100 words (3 counted)",
		"Design docs 1000 words median, 0.5 style hits per 100 words (1 counted)",
		"Doc tickets 150 words median, 2.0 style hits per 100 words (3 counted)",
		"Issues 300 words median, 1.0 style hits per 100 words (3 counted)",
		"Epics 400 words median, 0.0 style hits per 100 words (1 counted)",
	} {
		if !hasLine(out, want) {
			t.Errorf("report is missing %q\ngot:\n%s", want, out)
		}
	}
	// The design, plan and health records count here and nowhere else.
	if !hasLine(out, "Terminal 3 — merged 3") || !hasLine(out, "Read 1 file, 4 records") {
		t.Errorf("the word counts moved another section:\n%s", out)
	}
	if strings.Contains(out, writtenVersionTitle) {
		t.Errorf("the by-version table printed without -by version:\n%s", out)
	}
	if one := stats(t, "-metrics", dir, "-shift", "s4"); !hasLine(one, "Issues 250 words median, 0.2 style hits per 100 words (2 counted)") ||
		strings.Contains(one, "PR bodies") {
		t.Errorf("-shift s4 should count the plan run alone:\n%s", one)
	}
}

func TestStatsSplitsWrittenByVersion(t *testing.T) {
	t.Parallel()
	dir := writeRecords(t, fixtureWritten)
	out := stats(t, "-metrics", dir, "-by", byVersion)
	want := `Written, by version
  Version  What         Counted  Median words  Hits/100 words
  0.9.0    PR bodies          1           300             2.0
  0.9.0    Issues             1           500             1.8
  0.10.0   PR bodies          2           150             1.0
  0.10.0   Design docs        1          1000             0.5
  0.10.0   Doc tickets        3           150             2.0
  0.10.0   Issues             2           250             0.2
  0.10.0   Epics              1           400             0.0
`
	if !strings.Contains(out, want) {
		t.Errorf("by-version table differs\n--- got ---\n%s\n--- want ---\n%s", out, want)
	}
	page := htmlReportOf(t, dir, "-by", byVersion)
	for _, want := range []string{writtenVersionTitle, "150 words median, 2.0 style hits per 100 words"} {
		if !strings.Contains(page, want) {
			t.Errorf("-html lacks %q", want)
		}
	}
	var doc statsDoc
	mustUnmarshal(t, stats(t, "-metrics", dir, "-json", "-by", byVersion), &doc)
	if len(doc.Written) != 5 || doc.Written[0] != (statsDocWritten{What: "pr_body", Counted: 3, MedianWords: 200, HitsPer100: 1.5}) {
		t.Errorf("written = %+v", doc.Written)
	}
	if len(doc.By.Written) != 7 || doc.By.Written[1] != (statsDocWritten{Version: "0.9.0", What: "issue", Counted: 1, MedianWords: 500, HitsPer100: 1.8}) {
		t.Errorf("by.written = %+v", doc.By.Written)
	}
}

// Records from before the fields print what they always printed: no section,
// no table, no key.
func TestStatsWithoutWordCountsPrintsNothingNew(t *testing.T) {
	t.Parallel()
	old := `{"v":1,"kind":"plan","ts":"2026-08-20T09:00:00Z","repo":"r/r","status":"ok","issues_created":3,"plugin_version":"0.9.0"}` + "\n"
	dir := writeRecords(t, fixtureVersions+old)
	for _, args := range [][]string{{"-by", byVersion}, {"-by", byVersion, "-json"}} {
		with, without := stats(t, append(args, "-metrics", dir)...), stats(t, append(args, "-metrics", writeRecords(t, fixtureVersions))...)
		if strings.Contains(strings.ToLower(with), "written") {
			t.Errorf("stats %v printed a Written section:\n%s", args, with)
		}
		tail := func(s string) string { _, rest, _ := strings.Cut(s, "\n"); return rest }
		if args[len(args)-1] != "-json" && tail(with) != tail(without) {
			t.Errorf("an old plan record changed the report:\n%s\nwant\n%s", with, without)
		}
	}
	if page := htmlReportOf(t, dir, "-by", byVersion); strings.Contains(page, "<h2>Written") {
		t.Error("-html printed a Written section")
	}
}

// With no runs or issues to pick from, "last" is the newest plan, health or
// design shift. Beside them it stays the newest work shift.
func TestStatsShiftLastFindsAPlanOnlyMachinesShift(t *testing.T) {
	t.Parallel()
	const plans = `{"v":1,"kind":"plan","ts":"2026-08-20T09:00:00Z","shift":"p1","repo":"r/r","status":"ok","issue_words":[200]}
{"v":1,"kind":"plan","ts":"2026-08-21T09:00:00Z","shift":"p2","repo":"r/r","status":"ok","issue_words":[100]}
`
	const want = "Issues 100 words median, 0.0 style hits per 100 words (1 counted)"
	if out := stats(t, "-metrics", writeRecords(t, plans), "-shift", "last"); !hasLine(out, want) {
		t.Errorf("-shift last should pick p2:\n%s", out)
	}
	mixed := `{"v":1,"kind":"issue","ts":"2026-08-19T09:00:00Z","shift":"w1","repo":"r/r","issue":1,"outcome":"merged"}` + "\n" + plans
	if out := stats(t, "-metrics", writeRecords(t, mixed), "-shift", "last"); !strings.Contains(out, "w1") || strings.Contains(out, "\nWritten") {
		t.Errorf("-shift last should stay on work's shift w1:\n%s", out)
	}
}

// The fixtures above are typed by hand. This goes through the real recorder,
// so a tag the writer and the reader spell differently shows up.
func TestStatsReadsTheCountsRunsRecord(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfg := metricsConfig(t, dir)
	cfg.verb = designVerb
	cfg.rec.recordIssue(cfg, 2, 20, issueMerged, "", prFacts{wrote: prWritten{PRWords: 100, PRHits: 1,
		DocWords: 1000, DocHits: 5, TicketWords: []int{100, 300}, TicketHits: 2}}, issueUsageSamples{}, "")
	cfg.rec.recordPlan(cfg, runReport{}, planFacts{proposalFacts: proposalFacts{
		wrote: proposalWritten{IssueWords: []int{200}, IssueHits: 1, EpicWords: []int{400}, EpicHits: 8}}})
	cfg.rec.recordHealth(cfg, runReport{}, healthFacts{proposalFacts: proposalFacts{
		wrote: proposalWritten{IssueWords: []int{200}, IssueHits: 3}}})

	out := stats(t, "-metrics", dir)
	for _, want := range []string{
		"PR bodies 100 words median, 1.0 style hits per 100 words (1 counted)",
		"Design docs 1000 words median, 0.5 style hits per 100 words (1 counted)",
		"Doc tickets 200 words median, 0.5 style hits per 100 words (2 counted)",
		"Issues 200 words median, 1.0 style hits per 100 words (2 counted)",
		"Epics 400 words median, 2.0 style hits per 100 words (1 counted)",
	} {
		if !hasLine(out, want) {
			t.Errorf("report is missing %q\ngot:\n%s", want, out)
		}
	}
}

// A machine that only plans still sees what its runs wrote.
func TestStatsWrittenWithNoIssueRuns(t *testing.T) {
	t.Parallel()
	dir := writeRecords(t, `{"v":1,"kind":"plan","ts":"2026-08-20T09:00:00Z","repo":"r/r","status":"ok","issue_words":[200]}`+"\n")
	const want = "Issues 200 words median, 0.0 style hits per 100 words (1 counted)"
	if out := stats(t, "-metrics", dir); !hasLine(out, "No run data in "+dir) || !hasLine(out, want) {
		t.Errorf("report should say there are no runs and still count:\n%s", out)
	}
	// A file nobody can open is named, and doesn't take the counts with it.
	// Windows and root can open it, so there this only checks the table.
	blocked := filepath.Join(dir, "x--y.jsonl")
	if err := os.WriteFile(blocked, nil, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(blocked, 0o600) })
	out := stats(t, "-metrics", dir, "-by", byVersion)
	if !hasLine(out, want) || !strings.Contains(out, writtenVersionTitle) {
		t.Errorf("report should split the counts by version here too:\n%s", out)
	}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 && !strings.Contains(out, "x--y.jsonl") {
		t.Errorf("the file nobody could open isn't named:\n%s", out)
	}
	if page := htmlReportOf(t, dir); !strings.Contains(page, "200 words median") {
		t.Error("-html dropped the count")
	}
}
