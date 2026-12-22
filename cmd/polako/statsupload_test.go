package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	testStatsRepo = "acme/numbers"
	// The month is the shift's start, in UTC: still January there.
	testStatsURL = "repos/acme/numbers/contents/example--repo/2026-01/shift1.jsonl"
)

// uploadCfg is a config on a fake gh with a stats repo set and a recorder
// started late on 31 January, -metrics off.
func uploadCfg(t *testing.T, st *ghState) (cfg config, statePath string) {
	t.Helper()
	cfg, statePath = drainConfig(t, "stream", st)
	uploads(&cfg, metricsOff)
	return cfg, statePath
}

func uploads(cfg *config, metrics string) {
	cfg.statsRepo, cfg.shiftID = testStatsRepo, "shift1"
	cfg.rec = newRecorder(metrics)
	cfg.rec.upload.started = time.Date(2026, 1, 31, 20, 0, 0, 0, time.FixedZone("west", -3*3600))
}

func recordOne(cfg config, issue int) {
	cfg.rec.recordIssue(cfg, issue, 0, issueMerged, "", prFacts{}, issueUsageSamples{}, "")
}

// checkPuts wants these uploads: each one's sent sha, and how many records it
// held. Every upload is the whole file, so each must start with the last.
func checkPuts(t *testing.T, statePath string, want ...string) []statsPut {
	t.Helper()
	puts := finalGhState(t, statePath).StatsPuts
	var got []string
	last := ""
	for _, p := range puts {
		got = append(got, fmt.Sprintf("%s:%d", p.SHA, strings.Count(p.Content, "\n")))
		if !strings.HasPrefix(p.Content, last) {
			t.Errorf("an upload dropped earlier records:\n%s\nafter\n%s", p.Content, last)
		}
		last = p.Content
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("uploads (sha:records) = %v, want %v", got, want)
	}
	return puts
}

func TestStatsUploadCreatesThenUpdates(t *testing.T) {
	t.Parallel()
	log := captureLog(t)
	cfg, path := uploadCfg(t, &ghState{})
	ghLog := filepath.Join(t.TempDir(), "gh.log")
	setFakeEnv(&cfg, fakeGhLogEnv, ghLog)

	cfg.rec.flush(context.Background(), cfg) // nothing recorded, nothing to send
	recordOne(cfg, 1)
	cfg.rec.flush(context.Background(), cfg)
	recordOne(cfg, 2)
	cfg.rec.flush(context.Background(), cfg)

	puts := checkPuts(t, path, ":1", "blob1:2")
	for _, p := range puts {
		if p.Path != testStatsURL {
			t.Errorf("uploaded to %s, want %s", p.Path, testStatsURL)
		}
	}
	checkOneWarning(t, log.String(), "")
	// The body is on stdin, so argv is these words and nothing else.
	argv, err := os.ReadFile(ghLog)
	if err != nil {
		t.Fatal(err)
	}
	want := "api -X PUT " + testStatsURL + " --input - --jq .content.sha\n"
	if string(argv) != want+want {
		t.Errorf("gh calls:\n%s\nwant twice:\n%s", argv, want)
	}
}

func TestStatsUploadRetries(t *testing.T) {
	t.Parallel()
	conflict := func(times int) map[string]*fakeFailure {
		return map[string]*fakeFailure{"api stats-put": {Times: times, Stderr: "gh: is at a but expected b (HTTP 409)"}}
	}
	for _, tc := range []struct {
		name string
		st   ghState
		sha  string // what the shift thinks its file is; empty before its first upload
		want []string
		warn string
	}{
		{name: "a stale sha is read again", sha: "old",
			st: ghState{StatsFiles: map[string]string{testStatsURL: "new"}}, want: []string{"new:1"}},
		// Another machine uploaded at the same moment: 409 with no file to
		// read a sha from.
		{name: "a create that lost the branch race", st: ghState{FailWith: conflict(1)}, want: []string{":1"}},
		{name: "only once", st: ghState{FailWith: conflict(2)},
			warn: "Run data not uploaded to acme/numbers (GitHub refused the write twice, check the repo has no branch rule that blocks a push) — the shift continues; -stats-repo off silences this"},
		{name: "a rate limit",
			st:   ghState{FailWith: map[string]*fakeFailure{"api stats-put": {Times: 1, Stderr: "gh: API rate limit exceeded for user ID 1. (HTTP 403)"}}},
			warn: "(GitHub's rate limit is used up, wait for it to reset)"},
		{name: "a token that can't write",
			st:   ghState{FailWith: map[string]*fakeFailure{"api stats-put": {Times: 1, Stderr: "gh: Not Found (HTTP 404)"}}},
			warn: "(GitHub won't let this account write there, check it can push to the repo)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			log := captureLog(t)
			cfg, path := uploadCfg(t, &tc.st)
			cfg.rec.upload.sha, cfg.rec.upload.tried = tc.sha, tc.sha != ""
			recordOne(cfg, 1)
			cfg.rec.flush(context.Background(), cfg)
			checkPuts(t, path, tc.want...)
			checkOneWarning(t, log.String(), tc.warn)
		})
	}
}

// Somebody else's file under this shift's name: never overwritten, and never
// asked about again.
func TestStatsUploadStopsOnATakenName(t *testing.T) {
	t.Parallel()
	log := captureLog(t)
	cfg, path := uploadCfg(t, &ghState{StatsFiles: map[string]string{testStatsURL: "theirs"}})
	ghLog := filepath.Join(t.TempDir(), "gh.log")
	setFakeEnv(&cfg, fakeGhLogEnv, ghLog)
	for n := range 2 {
		recordOne(cfg, n+1)
		cfg.rec.flush(context.Background(), cfg)
	}
	checkPuts(t, path)
	checkOneWarning(t, log.String(), "Stats repo acme/numbers already has example--repo/2026-01/shift1.jsonl")
	if b, _ := os.ReadFile(ghLog); strings.Count(string(b), "\n") != 1 {
		t.Errorf("want one gh call, then none:\n%s", b)
	}
}

// A create that landed but whose reply was lost leaves this shift's own file
// behind. The 422 that follows isn't a taken name.
func TestStatsUploadRecoversALostReply(t *testing.T) {
	t.Parallel()
	log := captureLog(t)
	cfg, path := uploadCfg(t, &ghState{FailWith: map[string]*fakeFailure{
		"api stats-put": {Times: 1, Stderr: "gh: HTTP 502", Apply: true}}})
	for n := range 2 {
		recordOne(cfg, n+1)
		cfg.rec.flush(context.Background(), cfg)
	}
	checkPuts(t, path, ":1", "blob1:2")
	checkOneWarning(t, log.String(), "(GitHub had a server error)")
}

func TestStatsUploadTimesOutAndWarnsOnce(t *testing.T) {
	t.Parallel()
	log := captureLog(t)
	cfg, path := uploadCfg(t, &ghState{StatsPutHangs: true})
	cfg.statsRepoTimeout = 500 * time.Millisecond
	for n := range 2 {
		recordOne(cfg, n+1)
		cfg.rec.flush(context.Background(), cfg)
	}
	checkPuts(t, path)
	checkOneWarning(t, log.String(), "(gh didn't answer in ")
}

func TestStatsUploadStaysQuiet(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(*config){
		"no stats repo": func(cfg *config) { cfg.statsRepo = "" },
		"dry run":       func(cfg *config) { cfg.dryRun = true },
		"no recorder":   func(cfg *config) { cfg.rec = nil },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			log := captureLog(t)
			cfg, path := uploadCfg(t, &ghState{})
			set(&cfg)
			recordOne(cfg, 1)
			cfg.rec.flush(context.Background(), cfg)
			checkPuts(t, path)
			checkOneWarning(t, log.String(), "")
		})
	}
}

// twoIssues is a backlog of one issue that parks after a run and one whose PR
// is already merged: three records.
func twoIssues() *ghState {
	return &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}, "2": {Open: true}},
		PRs:    map[string]*fakePR{"issue-2": {Number: 9, State: "MERGED"}},
	}
}

// One upload as each issue ends and one at exit, each the whole file, the
// same bytes the local file holds.
func TestDrainUploadsAfterEachIssueAndAtExit(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, path := drainConfig(t, "stream", twoIssues())
	records := t.TempDir()
	uploads(&cfg, records)
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	puts := checkPuts(t, path, ":2", "blob1:3", "blob2:3")
	if len(puts) == 0 {
		return
	}
	local := strings.Join(readRecords(t, records, cfg.repo), "\n") + "\n"
	if got := puts[len(puts)-1].Content; got != local {
		t.Errorf("uploaded:\n%s\nwant the local file:\n%s", got, local)
	}
}

// A stats repo nobody can write to costs one warning, and the shift finishes.
func TestDrainFinishesWhenUploadsFail(t *testing.T) {
	t.Parallel()
	log := captureLog(t)
	st := twoIssues()
	st.FailReads = map[string]int{"api stats-put": 99}
	cfg, path := drainConfig(t, "stream", st)
	uploads(&cfg, t.TempDir())
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(log.String(), "Run data not uploaded"); n != 1 {
		t.Errorf("%d upload warnings, want 1:\n%s", n, log)
	}
	if finalGhState(t, path).Issues["2"].Open {
		t.Error("issue 2 should have closed: a failed upload must not stop the shift")
	}
}

// Ctrl+C ends the issue with no terminal record, so only the exit's upload
// carries its run.
func TestStatsUploadAtExitSurvivesCtrlC(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, path := uploadCfg(t, &ghState{})
	recordOne(cfg, 1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cfg.rec.flush(ctx, cfg) // a flush the Ctrl+C lands in says nothing
	if err := newShift(cfg).finish(ctx, ctx.Err()); !errors.Is(err, context.Canceled) {
		t.Errorf("finish = %v, want the Ctrl+C back", err)
	}
	checkPuts(t, path, ":1")
}

// The caps read the shift's own tally. A dear record waiting to be uploaded
// must not park an issue.
func TestCapsIgnoreTheUploadBuffer(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, _ := drainConfig(t, "stream", &ghState{Issues: map[string]*fakeIssue{"1": {Open: true}}})
	records := t.TempDir()
	uploads(&cfg, records)
	cfg.maxCost, cfg.maxSessionCost = 5, 5
	cfg.rec.upload.lines.WriteString(`{"v":1,"kind":"run","issue":1,"cost_usd":999}` + "\n")
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if recs := terminalRecords(t, records, cfg.repo); len(recs) != 1 || recs[0].ParkReason != parkNothing {
		t.Errorf("terminal records = %+v, want one parked %s", recs, parkNothing)
	}
}

// health and plan share intakeRun: one record, one upload, at exit.
func TestHealthUploadsItsRecord(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, path := healthRunConfig(t, &ghState{Labels: []string{proposedLabel}}, "plan")
	uploads(&cfg, metricsOff)
	cfg.maxIssues = 10
	if err := healthRun(context.Background(), cfg, healthOptions{maxIssues: 10}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if puts := checkPuts(t, path, ":1"); len(puts) == 1 && !strings.Contains(puts[0].Content, `"kind":"health"`) {
		t.Errorf("uploaded %s, want the health record", puts[0].Content)
	}
}

func TestPlanUploadsItsRecord(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, path := planRunConfig(t, &ghState{Labels: []string{proposedLabel}}, "plan")
	uploads(&cfg, metricsOff)
	cfg.maxIssues = 10
	opt := planOptions{intakeOptions: intakeOptions{maxIssues: 10}, design: "VISION.md"}
	if err := planRun(context.Background(), cfg, opt, "", io.Discard); err != nil {
		t.Fatal(err)
	}
	if puts := checkPuts(t, path, ":1"); len(puts) == 1 && !strings.Contains(puts[0].Content, `"kind":"plan"`) {
		t.Errorf("uploaded %s, want the plan record", puts[0].Content)
	}
}

func TestDesignUploadsAtIssueEndAndExit(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, path := designTestConfig(t, "design", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true, Labels: []string{designLabel}}},
		Labels: []string{designLabel, awaitingAnswerLabel},
	})
	uploads(&cfg, metricsOff)
	if err := designRun(context.Background(), cfg, 1); err != nil {
		t.Fatal(err)
	}
	if puts := checkPuts(t, path, ":2", "blob1:2"); len(puts) > 0 && !strings.Contains(puts[0].Content, `"kind":"design-issue"`) {
		t.Errorf("uploaded %s, want the design-issue record", puts[0].Content)
	}
}

// plan and health print no startup recap, so preflight says it for them.
func TestIntakePreflightNamesTheStatsRepo(t *testing.T) {
	t.Parallel()
	for _, dry := range []bool{false, true} {
		t.Run(fmt.Sprintf("dry run %v", dry), func(t *testing.T) {
			t.Parallel()
			log := captureLog(t)
			cfg, _, _ := healthTestConfig(t, &ghState{StatsRepos: map[string]string{testStatsRepo: "PRIVATE"}})
			cfg.statsRepoSpec = testStatsRepo
			if _, err := healthPreflight(context.Background(), &cfg, &healthOptions{maxIssues: 10, dryRun: dry}); err != nil {
				t.Fatal(err)
			}
			if said := strings.Contains(log.String(), "This run's data goes to acme/numbers too, numbers only (-stats-repo off)"); said == dry {
				t.Errorf("named the stats repo = %v, want %v:\n%s", said, !dry, log)
			}
		})
	}
}

// -metrics off alone doesn't thin out what the stats repo gets.
func TestRecordingWithMetricsOff(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		metrics, repo string
		want          bool
	}{{metricsOff, "", false}, {metricsOff, testStatsRepo, true}, {"dir", "", true}} {
		if got := (config{rec: newRecorder(tc.metrics), statsRepo: tc.repo}).recording(); got != tc.want {
			t.Errorf("-metrics %s, stats repo %q: recording = %v, want %v", tc.metrics, tc.repo, got, tc.want)
		}
	}
}

// Startup says where the numbers go, unless it's a dry run, which sends none.
func TestPreflightNamesTheStatsRepo(t *testing.T) {
	t.Parallel()
	row := func(name string, cfg config) string {
		for _, p := range preflightPairs(cfg) {
			if p[0] == name {
				return p[1]
			}
		}
		return ""
	}
	on := config{statsRepo: testStatsRepo, rec: &recorder{dir: "/tmp/metrics"}}
	if got, want := row("Stats repo", on), "acme/numbers — run data goes there too, numbers only (-stats-repo off)"; got != want {
		t.Errorf("Stats repo row = %q, want %q", got, want)
	}
	if got, want := row("Run data", on), "numbers only, this machine's copy (-metrics off)"; !strings.HasSuffix(got, want) {
		t.Errorf("Run data row = %q, want it to end %q", got, want)
	}
	if got := row("Stats repo", config{statsRepo: testStatsRepo, dryRun: true}) + row("Stats repo", config{}); got != "" {
		t.Errorf("Stats repo row = %q on a dry run or with no repo, want none", got)
	}
}
