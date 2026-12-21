package main

// Drain tests for the cost, time, session-budget and usage caps.

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// The point of the cost cap: a run reports what it spent, the cap says that is
// the lot, and the issue is parked with the arithmetic in the reason rather
// than resumed into another bill.
func TestDrainParksAnIssueOverItsCostCap(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "costlycrash", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})
	cfg.maxCost = 1
	cfg.retries = 2 // without the cap, this run would be resumed twice

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("a cap is a park, not a fatal error: %v", err)
	}

	st := finalGhState(t, path)
	if got := st.Issues["1"].Labels; !slices.Contains(got, needsHumanLabel) {
		t.Errorf("issue 1 labels = %v, want %s", got, needsHumanLabel)
	}

	out := buf.String()
	for _, want := range []string{
		"Parked #1 for a human: this shift has spent $9.00 on it, the whole of its -max-cost of $1.00",
		"#1 — parked: this shift has spent $9.00 on it",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
	// One run, not three: the cap has to be read before the resume budget, or
	// it only ever fires after -retries has spent the money anyway.
	if got := strings.Count(out, "Session started"); got != 1 {
		t.Errorf("%d runs dispatched, want 1 — the cap must be read before the resume", got)
	}
	// And the park has to be reported instead of the resume, not after it: an
	// unattended log that announces a resume, sleeps -retry-wait for it and
	// then parks anyway is a worse diagnosis than the park on its own.
	if strings.Contains(out, "Trying again") {
		t.Errorf("the log promises a resume the cap will refuse\ngot:\n%s", out)
	}
}

// Issue #950: from CLI 2.1.277 a resume reports the session's running total,
// so summing three records of $2, $3 and $3.50 would bill $8.50 for $3.50 of
// work. Each record holds its own process's share and -max-cost 4 lets the
// third run go; an older CLI's numbers are each their own and still sum,
// which parks the issue after the second run at $5.
func TestDrainCountsAResumedRunsOwnCost(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode  string
		runs  int
		costs []float64
		park  string
	}{
		{"runningtotals", 3, []float64{2, 1, 0.5}, "crashed and 2 resume attempts failed"},
		{"runningtotalsold", 2, []float64{2, 3}, "this shift has spent $5.00 on it, the whole of its -max-cost of $4.00"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			t.Parallel()
			buf := captureLog(t)
			cfg, path := drainConfig(t, tc.mode, &ghState{
				Issues: map[string]*fakeIssue{"1": {Open: true}},
			})
			cfg.maxCost = 4
			cfg.retries = 2
			metrics := t.TempDir()
			cfg.rec = newRecorder(metrics)

			if err := drain(context.Background(), cfg); err != nil {
				t.Fatalf("drain: %v", err)
			}
			if got := finalGhState(t, path).ClaudeRuns; got != tc.runs {
				t.Errorf("%d runs dispatched, want %d\nlog:\n%s", got, tc.runs, buf.String())
			}
			if out := buf.String(); !strings.Contains(out, tc.park) {
				t.Errorf("log is missing %q\ngot:\n%s", tc.park, out)
			}
			var costs []float64
			var opusIn []int64
			for _, line := range readRecords(t, metrics, cfg.repo) {
				var rec runRecord
				if err := json.Unmarshal([]byte(line), &rec); err != nil {
					t.Fatalf("record is not JSON: %v\n%s", err, line)
				}
				if rec.Kind != "run" {
					continue
				}
				costs = append(costs, rec.CostUSD)
				opusIn = append(opusIn, int64(rec.ModelUsage["claude-opus-5"].In))
			}
			if !slices.Equal(costs, tc.costs) {
				t.Errorf("recorded costs = %v, want %v", costs, tc.costs)
			}
			if tc.mode == "runningtotals" && !slices.Equal(opusIn, []int64{100, 100, 100}) {
				t.Errorf("recorded opus input tokens = %v, want each run's own 100", opusIn)
			}
		})
	}
}

// The gap -stall leaves: this run is not silent, it just never stops. The
// budget watchdog kills it, and the kill is a park rather than the crash it
// looks like — a resume would spend the same allowance reaching the same kill.
func TestDrainParksAnIssueOverItsTimeCap(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "hang", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})
	cfg.stall = 0 // only the budget may end this run
	cfg.maxIssueTime = 100 * time.Millisecond
	cfg.retries = 2

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("a cap is a park, not a fatal error: %v", err)
	}

	st := finalGhState(t, path)
	if got := st.Issues["1"].Labels; !slices.Contains(got, needsHumanLabel) {
		t.Errorf("issue 1 labels = %v, want %s", got, needsHumanLabel)
	}

	out := buf.String()
	if !strings.Contains(out, "Parked #1 for a human:") || !strings.Contains(out, "-max-issue-time") {
		t.Errorf("log should park issue 1 and name the cap that did it\ngot:\n%s", out)
	}
	if got := strings.Count(out, "Session started"); got != 1 {
		t.Errorf("%d runs dispatched, want 1 — a run the cap killed must not be resumed", got)
	}
}

// The session budget ends the drain rather than parking anything: the operator
// asked to stop spending, not to hand issues back. Everything is on GitHub, so
// raising it and starting again carries on from here.
func TestDrainStopsCleanlyOnTheSessionBudget(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{
			"1": {Open: true},
			"2": {Open: true},
		},
	})
	cfg.maxSessionCost = 0.4 // one run of the fake CLI costs $0.50

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("an exhausted session budget is a clean exit: %v", err)
	}

	st := finalGhState(t, path)
	if got := st.Issues["2"]; slices.Contains(got.Labels, needsHumanLabel) || got.Comments != 0 {
		t.Errorf("issue 2 = %+v, want it left untouched rather than parked", got)
	}
	if !st.Issues["2"].Open {
		t.Error("issue 2 should still be open — the budget must not close anything")
	}

	out := buf.String()
	if want := "spent $0.50 of its -max-session-cost of $0.40 — stopping here"; !strings.Contains(out, want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, out)
	}
	if strings.Contains(out, "=== Issue #2 ===") {
		t.Errorf("issue 2 was picked up after the budget was spent\ngot:\n%s", out)
	}
}

// The plan's own usage limit does not end the drain — it is a fact about the
// account, not about any one issue, and the pool resets on its own. So the
// gate waits it out and carries on once the pool drops, the fence matching the
// wall a mid-run refusal hits. Nothing is parked or closed while it waits.
func TestDrainWaitsOutTheWeekUsageGateThenCarriesOn(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		// Already merged, so the drain closes issue 1 without a claude run once
		// it gets past the gate — the fixture's later probes report the pool
		// back under the ceiling, as if the block had reset during the wait.
		PRs: map[string]*fakePR{"issue-1": {Number: 9, State: "MERGED"}},
	})
	setFakeEnv(&cfg, fakeUsageEnv, "over-then-under")
	cfg.maxWeekUsage = 50

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("the usage gate must not end the drain: %v", err)
	}

	st := finalGhState(t, path)
	if got := st.Issues["1"]; slices.Contains(got.Labels, needsHumanLabel) {
		t.Errorf("issue 1 = %+v, want the gate wait not to park it", got)
	}
	if st.Issues["1"].Open {
		t.Error("issue 1 should have closed once the pool dropped and the drain carried on")
	}

	out := buf.String()
	for _, want := range []string{
		"This shift's week usage is at 95%, at or over its -max-week-usage of 50%",
		"re-checking every", // no reset clause in the fixture, so it polls rather than sleeping
		"=== Issue #1 ===",  // and then it actually works the queue
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
	if strings.Contains(out, "stopping here") {
		t.Errorf("the gate stopped the shift instead of waiting\ngot:\n%s", out)
	}
}

// -max-session-usage is the sibling pool, gated and waited out the same way.
func TestDrainWaitsOutTheSessionUsageGate(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		PRs:    map[string]*fakePR{"issue-1": {Number: 9, State: "MERGED"}},
	})
	setFakeEnv(&cfg, fakeUsageEnv, "over-then-under")
	cfg.maxSessionUsage = 40

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("the usage gate must not end the drain: %v", err)
	}

	if got := finalGhState(t, path).Issues["1"]; slices.Contains(got.Labels, needsHumanLabel) {
		t.Errorf("issue 1 = %+v, want it left untouched rather than parked", got)
	}
	if finalGhState(t, path).Issues["1"].Open {
		t.Error("issue 1 should have closed once the drain carried on past the gate")
	}

	out := buf.String()
	if want := "This shift's session usage is at 95%, at or over its -max-session-usage of 40%"; !strings.Contains(out, want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, out)
	}
	if strings.Contains(out, "stopping here") {
		t.Errorf("the gate stopped the shift instead of waiting\ngot:\n%s", out)
	}
}

// usageGateWait decides how long the gate waits: a readable, still-future
// reset is slept off in one go with slack; anything else — no clause, or a
// clause already in the past while the meter still reads over — falls back to
// one poll and another look. The parsed-clock branch is exercised here rather
// than end to end for the same reason limitReset's is (see
// TestDrainWaitsOutASessionLimitThenShips): a real sleep would drag the suite
// into wall time.
func TestUsageGateWait(t *testing.T) {
	t.Parallel()
	const poll = 5 * time.Minute

	future := time.Now().Add(2 * time.Hour)
	wait, reason := usageGateWait("session", "-max-session-usage", 85,
		usagePool{name: "session", percent: 95, reset: future, hasReset: true}, poll)
	if wait < 2*time.Hour || wait > 2*time.Hour+2*time.Minute {
		t.Errorf("wait = %s, want ~2h plus a little slack", wait)
	}
	for _, want := range []string{"waiting", "then carrying on where this left off"} {
		if !strings.Contains(reason, want) {
			t.Errorf("reason = %q, missing %q", reason, want)
		}
	}

	wait, reason = usageGateWait("week", "-max-week-usage", 70,
		usagePool{name: "week", percent: 80}, poll)
	if wait != poll {
		t.Errorf("wait = %s, want one poll %s when there is no reset clause", wait, poll)
	}
	if !strings.Contains(reason, "re-checking every") {
		t.Errorf("reason = %q, want the re-check wording", reason)
	}

	past := time.Now().Add(-time.Hour)
	if wait, _ := usageGateWait("session", "-max-session-usage", 85,
		usagePool{name: "session", percent: 90, reset: past, hasReset: true}, poll); wait != poll {
		t.Errorf("wait = %s, want one poll when the named reset has already passed", wait)
	}
}

// Both flags default off, and the gate must cost an unconfigured shift
// nothing — not a stop, not a probe call, not a log line — even against a
// fake CLI that would happily answer /usage if asked.
func TestDrainUsageGateOffChangesNothing(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	// Restart safety: a PR already on the branch means no claude run at all,
	// so this is a clean merge with nothing about the run itself in play.
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		PRs:    map[string]*fakePR{"issue-1": {Number: 9, State: "MERGED"}},
	})
	setFakeEnv(&cfg, fakeUsageEnv, "sub")
	getArgs := watchClaudeArgs(t, &cfg)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	if got := finalGhState(t, path).Issues["1"]; got.Open {
		t.Error("issue 1 should have merged")
	}
	for _, argv := range getArgs() {
		if strings.Contains(argv, "/usage") {
			t.Errorf("a shift with neither usage flag set called the usage probe: %q", argv)
		}
	}
	if strings.Contains(buf.String(), "usage gate") || strings.Contains(buf.String(), "usage probe") {
		t.Errorf("a shift with neither usage flag set logged about usage\ngot:\n%s", buf.String())
	}
}

// A probe that cannot answer — an old CLI with no /usage, here — never stops
// a shift: the gate abstains, logs one line per attempt rather than a retry
// storm, and the issue is worked as if neither flag were set.
func TestDrainUsageGateAbstainsWhenTheProbeCannotAnswer(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		PRs:    map[string]*fakePR{"issue-1": {Number: 9, State: "MERGED"}},
	})
	cfg.maxWeekUsage = 50 // fakeUsageEnv is unset: the fake CLI has no /usage

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("a probe that cannot answer must not end the drain: %v", err)
	}

	if got := finalGhState(t, path).Issues["1"]; got.Open {
		t.Error("issue 1 should have merged — the gate must not have stopped it")
	}
	// Once before issue 1 is picked up and once more when the loop comes back
	// round to find the backlog empty — two gate checks, each abstaining with
	// its own single line rather than retrying.
	if got := strings.Count(buf.String(), "Usage gate: could not read the plan's usage"); got != 2 {
		t.Errorf("abstained %d times, want exactly 2 (one per gate check this drain made)\ngot:\n%s", got, buf.String())
	}
}

// The ledger's two samples — the plan's week usage as the issue was picked up
// and again as it reached a terminal state — land on the same terminal record
// the park reason and the PR enrichment already do.
func TestDrainRecordsUsageSamplesOnTheTerminalRecord(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, _ := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})
	setFakeEnv(&cfg, fakeUsageEnv, "sub") // week (all models): 52% used, both samples
	cfg.maxWeekUsage = 99                 // high enough that the gate never trips
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	recs := terminalRecords(t, records, cfg.repo)
	if len(recs) != 1 {
		t.Fatalf("wrote %d terminal records, want 1", len(recs))
	}
	if recs[0].WeekUsageAtPickup != 52 || recs[0].WeekUsageAtTerminal != 52 {
		t.Errorf("terminal record = %+v, want both usage samples at 52", recs[0])
	}
}
