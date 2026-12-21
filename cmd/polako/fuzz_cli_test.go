package main

// Fuzz targets for the text the CLI writes and polako reads: its limit
// wording, its rate-limit payload and its stream events. fuzz_test.go has
// the ones for polako's own formats, and why.

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// fuzzLimitMessages are the CLI's refusals, and quotes of them, from
// limit_test.go.
var fuzzLimitMessages = []string{
	"You've hit your session limit · resets 10:50am (Europe/London)",
	"You've hit your usage limit · resets 9pm (America/New_York)",
	"Session limit reached ∙ resets 6pm",
	"Weekly limit reached ∙ resets Oct 14, 10am",
	"  **You've hit your session limit** · resets 10:50am",
	"You've hit your 5-hour limit · resets 8:10pm (Europe/Zagreb)",
	"You've hit your weekly limit · resets Sep 2 at 6:30pm (Europe/London)",
	"You\u2019ve hit your 5-hour limit",
	"You've hit your context limit",
	"The resume said You've hit your 5-hour limit, so I stopped",
	"resets 9pm (Atlantis/Lost)",
	"resets 12am (Europe/London)",
	"",
}

func FuzzLimitRefusal(f *testing.F) {
	for _, m := range fuzzLimitMessages {
		f.Add(m)
	}
	f.Fuzz(func(t *testing.T, msg string) {
		// A refusal is read off the head: the same words after a lowercase
		// word of prose are a quote, and must not put the drain to sleep.
		if limitRefusal(msg) && limitRefusal("quoting "+strings.TrimSpace(msg)) {
			t.Fatalf("limitRefusal reads %q as a refusal after a word of prose too", msg)
		}
	})
}

func FuzzLimitReset(f *testing.F) {
	for _, m := range fuzzLimitMessages {
		f.Add(m, time.Date(2026, 8, 27, 7, 56, 0, 0, time.UTC).Unix())
	}
	f.Fuzz(func(t *testing.T, msg string, unix int64) {
		// Years 1970 to about 2514: past that, the arithmetic is the time
		// package's business, not this parser's.
		now := time.Unix(unix&(1<<34-1), 0).UTC()
		reset, ok := limitReset(msg, now)
		if ok && !reset.After(now) {
			t.Fatalf("limitReset(%q, %v) = %v, not after now", msg, now, reset)
		}
	})
}

func FuzzParseRateLimitInfo(f *testing.F) {
	for _, raw := range []string{
		`{"status":"rejected","resetsAt":1798311000,"rateLimitType":"five_hour"}`,
		`{"status":"allowed"}`,
		`"rejected"`,
		`null`,
		``,
	} {
		f.Add([]byte(raw))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		if info, ok := parseRateLimitInfo(raw); ok && info.Status == "" {
			t.Fatalf("parseRateLimitInfo(%q) = ok with no status", raw)
		}
	})
}

func FuzzParseEvent(f *testing.F) {
	for _, line := range []string{
		`{"type":"system","subtype":"init","model":"opus","session_id":"0f8c1e22-6b4d-4a01-9c3e-2d5f77a1b0e9"}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Read","input":{"file_path":"a.go"}}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"gh issue create --title x"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"toolu_1","is_error":true,"content":"This command requires approval"}]}}`,
		`{"type":"system","subtype":"permission_denied","tool_name":"Bash","tool_use_id":"toolu_1","message":"A variable in this command can't be checked before it runs","session_id":"s"}`,
		`{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":1798311000,"rateLimitType":"five_hour"}}`,
		`{"type":"rate_limit_event","rate_limit_info":"rejected"}`,
		`{"type":"assistant","error":"rate_limit","message":{"content":[{"type":"text","text":"API Error: 429"}]}}`,
		`{"type":"assistant","parent_tool_use_id":"t9","message":{"id":"msg_sub","content":[{"type":"text","text":"Sub."}],"usage":{"input_tokens":70,"output_tokens":1,"cache_read_input_tokens":7000,"cache_creation_input_tokens":700}}}`,
		`{"type":"result","subtype":"success","is_error":true,"num_turns":1,"result":"You've hit your 5-hour limit"}`,
		`{"type":"user","message":null}`,
		`not json`,
	} {
		f.Add([]byte(line))
	}
	f.Fuzz(func(t *testing.T, line []byte) {
		ev, ok := parseEvent(line)
		if !ok {
			return
		}
		if !json.Valid(line) {
			t.Fatalf("parseEvent accepted %q, which is not JSON", line)
		}
		// Every parsed event is folded into a run's report next; a line that
		// parses must not be able to crash that either.
		var rep runReport
		rep.observe(ev)
		rep.observe(ev)
	})
}
