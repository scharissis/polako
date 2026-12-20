package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// Every signal limited reads, and the runs it must not read as limited. The
// words went stale once (issue #912, "You've hit your 5-hour limit" matched no
// spelling), so the CLI's structured word has to work without them.
func TestLimitedReadsEverySignalOnlyOnAFailedRun(t *testing.T) {
	t.Parallel()
	reset := time.Date(2026, 12, 19, 19, 10, 0, 0, time.UTC)
	rejected := fmt.Sprintf(`{"type":"rate_limit_event","rate_limit_info":`+
		`{"status":"rejected","resetsAt":%d,"rateLimitType":"five_hour"}}`, reset.Unix())
	allowed := `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed"}}`
	errResult := func(text string) string {
		return fmt.Sprintf(`{"type":"result","subtype":"success","is_error":true,"num_turns":1,"result":%q}`, text)
	}
	okResult := `{"type":"result","subtype":"success","num_turns":4,"result":"Opened a PR."}`
	rateLimited := `{"type":"assistant","error":"rate_limit","message":{"content":[{"type":"text","text":"API Error: 429"}]}}`
	plain := `{"type":"assistant","message":{"content":[{"type":"text","text":"Carrying on."}]}}`

	cases := []struct {
		name        string
		lines       []string
		exit        int
		interrupted bool
		want        bool
		plan        bool
		resetAt     time.Time
	}{
		{name: "#912's first run: the event names the reset",
			lines: []string{rejected, errResult("You've hit your 5-hour limit · resets 8:10pm (Europe/Zagreb)")},
			exit:  1, want: true, plan: true, resetAt: reset},
		{name: "#912's resume: the words alone, on exit 0",
			lines: []string{errResult("You've hit your 5-hour limit")},
			want:  true, plan: true},
		{name: "words no list knows, with the event",
			lines: []string{rejected, errResult("Your plan paused this session")},
			exit:  1, want: true, plan: true, resetAt: reset},
		{name: "a bare 429: the error class, no result at all",
			lines: []string{rateLimited},
			exit:  1, want: true, plan: false},
		{name: "a limit the run got past",
			lines: []string{rejected, allowed, okResult},
			want:  false},
		{name: "a rejected event on a run that still ended well",
			lines: []string{rejected, okResult},
			want:  false},
		{name: "a 429 the run recovered from, then a crash",
			lines: []string{rateLimited, plain},
			exit:  1, want: false},
		{name: "a refusal quoted in a healthy run's last words",
			lines: []string{`{"type":"result","subtype":"success","num_turns":9,"result":"You've hit your 5-hour limit"}`},
			want:  false},
		{name: "Ctrl+C after a rejected event",
			lines: []string{rejected},
			exit:  1, interrupted: true, want: false},
		{name: "an event whose payload this build can't read",
			lines: []string{`{"type":"rate_limit_event","rate_limit_info":"rejected"}`, errResult("Something broke")},
			want:  false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rep := &runReport{turns: -1}
			for _, l := range tc.lines {
				ev, ok := parseEvent([]byte(l))
				if !ok {
					t.Fatalf("parseEvent rejected %s", l)
				}
				rep.observe(ev)
			}
			rep.exitCode, rep.interrupted = tc.exit, tc.interrupted
			if got := rep.limited(); got != tc.want {
				t.Fatalf("limited() = %v, want %v", got, tc.want)
			}
			if !tc.want {
				if rep.status() == "limit" {
					t.Errorf("status() = limit for a run limited() rejects")
				}
				return
			}
			if got := rep.status(); got != "limit" {
				t.Errorf("status() = %q, want limit", got)
			}
			err := rep.limitErr()
			if !errors.Is(err, errLimit) {
				t.Fatalf("limitErr() = %v, want it to be errLimit", err)
			}
			var le *limitError
			if !errors.As(err, &le) {
				t.Fatalf("limitErr() = %T, want *limitError", err)
			}
			if le.plan != tc.plan {
				t.Errorf("plan = %v, want %v", le.plan, tc.plan)
			}
			if !le.resetAt.Equal(tc.resetAt) {
				t.Errorf("resetAt = %v, want %v", le.resetAt, tc.resetAt)
			}
		})
	}
}

// The reset comes from the best source that has one: the event's timestamp,
// then the words, then the plan's own /usage — and none of them is trusted
// past a week out, where a misread is likelier than a limit.
func TestLimitResetForPrefersTheEventThenTheWordsThenUsage(t *testing.T) {
	t.Parallel()
	now := time.Now()
	ctx := context.Background()
	noProbe := fakeClaudeConfig(t, "stream") // no fakeUsageEnv: /usage fails

	soon := now.Add(2 * time.Hour).Truncate(time.Second)
	if got, ok := limitResetFor(ctx, noProbe, &limitError{resetAt: soon, text: "resets 3am", plan: true}, now); !ok || !got.Equal(soon) {
		t.Errorf("event reset = %v, %v; want %v from the event, ahead of the words", got, ok, soon)
	}

	words := &limitError{resetAt: now.Add(-time.Minute), text: "You've hit your 5-hour limit · resets 8:10pm (UTC)"}
	want, _ := limitReset(words.text, now)
	if got, ok := limitResetFor(ctx, noProbe, words, now); !ok || !got.Equal(want) {
		t.Errorf("a stale event should fall back to the words: got %v, %v; want %v", got, ok, want)
	}

	far := &limitError{resetAt: now.Add(30 * 24 * time.Hour)}
	if _, ok := limitResetFor(ctx, noProbe, far, now); ok {
		t.Error("a reset a month out is a misread, not a wait")
	}

	full := fakeClaudeConfig(t, "stream")
	full.env = append(full.env, fakeUsageEnv+"=full")
	got, ok := limitResetFor(ctx, full, &limitError{text: "You've hit your 5-hour limit", plan: true}, now)
	if !ok || got.Sub(now.Add(2*time.Hour)).Abs() > 2*time.Minute {
		t.Errorf("the full pool's reset = %v, %v; want about two hours out", got, ok)
	}
	// A bare 429 names no plan, so /usage has nothing to say about it.
	if _, ok := limitResetFor(ctx, full, &limitError{text: "API Error: 429"}, now); ok {
		t.Error("a limit that isn't the plan's must not borrow a plan pool's reset")
	}
}

// Issue #912, end to end: the run cut off mid-issue is not a crash, the
// resume refused at the door and exiting 0 is not a clean exit, and neither
// spends a retry or a resume — the third run ships and nothing parks.
func TestDrainWaitsOutIssue912sLimitInsteadOfParking(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "limited912thenships", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("a usage limit must not end the drain: %v", err)
	}

	st := finalGhState(t, path)
	if got := st.Issues["1"].Labels; slices.Contains(got, needsHumanLabel) {
		t.Errorf("issue 1 labels = %v: a limit is not the issue's fault, so it must not park", got)
	}
	if st.Issues["1"].Open {
		t.Error("issue 1 should have closed once the third run's PR merged")
	}
	if st.ClaudeRuns != 3 {
		t.Errorf("claude ran %d times, want 3: two refusals waited out, one run that ships", st.ClaudeRuns)
	}

	out := buf.String()
	if got := strings.Count(out, "Claude is over its usage limit"); got != 2 {
		t.Errorf("explained %d limit waits, want 2\ngot:\n%s", got, out)
	}
	if got := strings.Count(out, "--resume sess-limited"); got != 2 {
		t.Errorf("resumed the refused session %d times, want 2\ngot:\n%s", got, out)
	}
	for _, wrong := range []string{"Trying again", "resuming it to finish", "Parked"} {
		if strings.Contains(out, wrong) {
			t.Errorf("a limit read as something else (%q in the log)\ngot:\n%s", wrong, out)
		}
	}
}

// A fix run the limit refuses gives its attempt back. With -retries 1 the
// red build's whole budget is one fix run, so before this the refusal alone
// parked the issue; now the same fix runs again once the limit lifts.
func TestDrainGivesAFixRunItsAttemptBackOnALimit(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "limitedthenfixci", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
		PRs: map[string]*fakePR{"issue-1": {
			Number: 9, State: "OPEN", Mergeable: "MERGEABLE",
			Head: "abc123", Checks: []string{"SUCCESS", "FAILURE"},
			MergeOnRead: 6,
		}},
	})
	cfg.retries = 1

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	st := finalGhState(t, path)
	if got := st.Issues["1"].Labels; slices.Contains(got, needsHumanLabel) {
		t.Errorf("issue 1 labels = %v: a fix run the limit refused must not park the issue", got)
	}
	if st.ClaudeRuns != 2 {
		t.Errorf("claude ran %d times, want 2: the refused fix run, then the same fix again", st.ClaudeRuns)
	}
	out := buf.String()
	if !strings.Contains(out, "then running the fix again") && !strings.Contains(out, "retrying every") {
		t.Errorf("log never explains the wait\ngot:\n%s", out)
	}
	if !strings.Contains(out, "Pushed a fix to PR #9") {
		t.Errorf("the second fix run should have pushed\ngot:\n%s", out)
	}
	if strings.Contains(out, "Fix run 1 of 1 for the checks failed") {
		t.Errorf("a limit was counted as a failed fix run\ngot:\n%s", out)
	}
}
