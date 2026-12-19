package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// The detector has to catch the CLI's refusal and must not catch a run that
// merely quotes one — a live risk, not a hypothetical: issue #67 on this very
// repository carries the refusal verbatim in its body, and a run implementing
// it can end with a final message that repeats the text mid-sentence.
func TestLimitRefusalMatchesTheRefusalNotAQuote(t *testing.T) {
	t.Parallel()
	refusals := []string{
		"You've hit your session limit · resets 10:50am (Europe/London)",
		"You've hit your usage limit · resets 9pm (America/New_York)",
		"Session limit reached ∙ resets 6pm",
		"5-hour limit reached ∙ resets 3am",
		"Weekly limit reached ∙ resets Oct 14, 10am",
		"  **You've hit your session limit** · resets 10:50am", // markdown wrapping
		// Issue #912: the CLI names the limit inside the sentence now, and
		// this one matched none of the spellings above.
		"You've hit your 5-hour limit · resets 8:10pm (Europe/Zagreb)",
		"You've hit your weekly limit · resets Dec 23, 6pm (Europe/Zagreb)",
		"You've hit your Opus limit · resets 9pm",
		"You've hit your limit · resets 3am",
		"You\u2019ve hit your 5-hour limit", // a typographic apostrophe
	}
	for _, msg := range refusals {
		if !limitRefusal(msg) {
			t.Errorf("limitRefusal(%q) = false, want true", msg)
		}
	}
	quotes := []string{
		"The run failed after the CLI printed: You've hit your session limit",
		"Implemented the wait for \"session limit reached\" messages and opened a PR.",
		"",
		"exit status 1",
		"The resume said You've hit your 5-hour limit, so I stopped",
		"You've hit your context limit",      // no reset lifts a context window
		"You've hit your stride on this one", // no limit at all
	}
	for _, msg := range quotes {
		if limitRefusal(msg) {
			t.Errorf("limitRefusal(%q) = true: a quote must not put the drain to sleep", msg)
		}
	}
}

func mustZone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("loading %s (time/tzdata is imported, so this must work everywhere): %v", name, err)
	}
	return loc
}

func TestLimitResetReadsTheRefusalsClock(t *testing.T) {
	t.Parallel()
	london, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatalf("loading Europe/London (time/tzdata is imported, so this must work everywhere): %v", err)
	}
	// The morning issue #67 was reproduced on: 08:56 in London.
	now := time.Date(2026, 8, 27, 8, 56, 0, 0, london)
	at := func(y int, mo time.Month, d, h, min int) time.Time {
		return time.Date(y, mo, d, h, min, 0, 0, london)
	}
	cases := []struct {
		name string
		msg  string
		want time.Time
		ok   bool
	}{
		{"the observed refusal", "You've hit your session limit · resets 10:50am (Europe/London)",
			at(2026, 8, 27, 10, 50), true},
		{"pm converts", "You've hit your session limit · resets 9:10pm (Europe/London)",
			at(2026, 8, 27, 21, 10), true},
		{"no minutes", "Session limit reached ∙ resets 9pm (Europe/London)",
			at(2026, 8, 27, 21, 0), true},
		{"a time already behind the clock means tomorrow", "resets 8am (Europe/London)",
			at(2026, 8, 28, 8, 0), true},
		{"12pm is noon", "resets 12pm (Europe/London)", at(2026, 8, 27, 12, 0), true},
		{"12am is midnight", "resets 12am (Europe/London)", at(2026, 8, 28, 0, 0), true},
		{"no zone falls back to the caller's", "resets 9:10pm", at(2026, 8, 27, 21, 10), true},
		{"a zone this build cannot resolve", "resets 9pm (Atlantis/Lost)", time.Time{}, false},
		{"a weekly limit's dated reset", "Weekly limit reached ∙ resets Sep 2, 10am",
			at(2026, 9, 2, 10, 0), true},
		{"a dated reset in the probe's spelling", "You've hit your weekly limit · resets Sep 2 at 6:30pm (Europe/London)",
			at(2026, 9, 2, 18, 30), true},
		{"a dated reset already behind the clock is no reset", "resets Aug 20, 10am", time.Time{}, false},
		{"#912's refusal", "You've hit your 5-hour limit · resets 8:10pm (Europe/Zagreb)",
			time.Date(2026, 8, 27, 20, 10, 0, 0, mustZone(t, "Europe/Zagreb")), true},
		{"no clause at all", "You've hit your session limit", time.Time{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := limitReset(tc.msg, now)
			if ok != tc.ok {
				t.Fatalf("limitReset(%q) ok = %v, want %v", tc.msg, ok, tc.ok)
			}
			if ok && !got.Equal(tc.want) {
				t.Errorf("limitReset(%q) = %v, want %v", tc.msg, got, tc.want)
			}
		})
	}

	// The next occurrence is computed in the refusal's zone, not the caller's:
	// 23:00 UTC is 18:00 in New York, so "resets 11:30pm" there is still
	// today — half past four in the morning, UTC.
	utcNow := time.Date(2026, 1, 15, 23, 0, 0, 0, time.UTC)
	got, ok := limitReset("resets 11:30pm (America/New_York)", utcNow)
	want := time.Date(2026, 1, 16, 4, 30, 0, 0, time.UTC)
	if !ok || !got.Equal(want) {
		t.Errorf("limitReset across zones = %v, %v; want %v", got, ok, want)
	}
}

// Issue #67's shape, fixed: the fresh run is refused over the session limit,
// and instead of burning resumes into a park the drain waits and then resumes
// the refused session, which finishes the job.
func TestDrainWaitsOutASessionLimitThenShips(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "limitedthenships", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("a session limit must not end the drain: %v", err)
	}

	st := finalGhState(t, path)
	if got := st.Issues["1"].Labels; slices.Contains(got, needsHumanLabel) {
		t.Errorf("issue 1 labels = %v: a limit is not the issue's fault, so it must not park", got)
	}
	if st.Issues["1"].Open {
		t.Error("issue 1 should have been closed after the resumed run's PR merged")
	}

	out := buf.String()
	// The fake's refusal deliberately names no reset time, so the drain has to
	// say it is polling — the parsed-clock wait cannot be exercised here
	// without sleeping the suite into real wall time, and limitReset's own
	// tests cover the parsing.
	if !strings.Contains(out, "over its usage limit") {
		t.Errorf("log never explains the wait:\n%s", out)
	}
	if !strings.Contains(out, "retrying every") {
		t.Errorf("log should say it is polling for the reset it could not read:\n%s", out)
	}
	if !strings.Contains(out, "--resume sess-limited") {
		t.Errorf("the refused session is the one that must be resumed:\n%s", out)
	}
}

// Issue #218: a Ctrl+C during the limit wait must leave the operator the id
// that reopens the refused session. It is dropped on exit otherwise, and the
// run that hit the limit had done real work — the park path prints this hint,
// the interrupt path did not. The refused run is also recorded as "unknown",
// not "nothing": the account cut it off, it did not decide to produce nothing.
func TestDrainInterruptedMidLimitWaitNamesTheResumableSession(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "limitedrepeatthenships", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})
	cfg.shiftID = "shift-218"
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	// Bounded, because the failure this guards against is a wait that never
	// ends; cancel() below is the Ctrl+C the test is really about.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// The fake refuses over the limit and records the invocation before it
	// emits anything, so ClaudeRuns >= 2 means the first run finished — its
	// session id captured — and the drain is back in the refuse-and-wait loop.
	go func() {
		for {
			if st, err := readGhState(path); err == nil && st.ClaudeRuns >= 2 {
				break
			}
			time.Sleep(time.Millisecond)
		}
		cancel()
	}()

	if err := drain(ctx, cfg); !errors.Is(err, context.Canceled) {
		t.Fatalf("drain err = %v, want context.Canceled", err)
	}

	out := buf.String()
	for _, want := range []string{
		"`claude --resume sess-limited` reopens #1's last run",
		"`polako stats -shift shift-218` reports on this shift alone",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("interrupt during a limit wait dropped %q\ngot:\n%s", want, out)
		}
	}

	var runOutcomes []string
	for _, line := range readRecords(t, records, cfg.repo) {
		var v struct{ Kind, Outcome string }
		if err := json.Unmarshal([]byte(line), &v); err != nil {
			t.Fatalf("record is not JSON: %v\n%s", err, line)
		}
		if v.Kind == "run" {
			runOutcomes = append(runOutcomes, v.Outcome)
		}
	}
	if len(runOutcomes) == 0 {
		t.Fatal("no run records written")
	}
	for _, got := range runOutcomes {
		if got != outcomeUnknown {
			t.Errorf("run outcomes = %v, want every one %s: a run the account refused did not 'produce nothing'",
				runOutcomes, outcomeUnknown)
			break
		}
	}
}

// Five refusals in a row exceed -retries, and would have exhausted it long
// before the reset on the old path. They are not crashes, so they spend
// neither that budget nor the resume ceiling: the sixth attempt ships.
func TestDrainDoesNotSpendRetriesOnASessionLimit(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, path := drainConfig(t, "limitedrepeatthenships", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})
	cfg.retries = 3

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("repeated limit refusals must not end the drain: %v", err)
	}

	st := finalGhState(t, path)
	if got := st.Issues["1"].Labels; slices.Contains(got, needsHumanLabel) {
		t.Errorf("issue 1 labels = %v: limit waits must not add up to a park", got)
	}
	if st.Issues["1"].Open {
		t.Error("issue 1 should have been closed after the sixth run's PR merged")
	}
	if st.ClaudeRuns != 6 {
		t.Errorf("claude ran %d times, want 6: five refusals waited out, one run that ships", st.ClaudeRuns)
	}
}
