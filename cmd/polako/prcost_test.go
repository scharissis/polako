package main

import (
	"context"
	"strings"
	"testing"
)

// A shift rewrites its own line and keeps everyone else's, so a restarted
// supervisor adds a line rather than claiming the whole PR; two lines earn a
// total. A line nobody can parse stays, verbatim.
func TestSpliceCostKeepsEachShiftsLine(t *testing.T) {
	t.Parallel()
	first := issueTally{runs: 1, costUSD: 1.92, tokens: tokenCounts{CacheRead: 3_100_000}, wallMS: 170_000}
	body := spliceCost("Summary.\n\nCloses #7\n", "aaaa1111", first)
	if !strings.HasSuffix(body, costEnd+"\n\nCloses #7\n") {
		t.Errorf("the block isn't above the trailers:\n%s", body)
	}
	if strings.Contains(body, costTotal) {
		t.Errorf("one shift got a total:\n%s", body)
	}
	if again := spliceCost(body, "aaaa1111", first); again != body {
		t.Errorf("a second splice with nothing new changed the body:\n got %q\nwant %q", again, body)
	}
	body = strings.Replace(body, costHeading+"\n\n", costHeading+"\n\na hand edit\n", 1)
	more := issueTally{runs: 2, costUSD: 2.08, tokens: tokenCounts{CacheRead: 2_900_000}, wallMS: 430_000, approximated: 1}
	body = spliceCost(body, "bbbb2222", more)
	for _, want := range []string{
		"- Shift aaaa1111: 1 run · $1.92 · 3.1M tokens · 2m50s of run time <!--",
		"a hand edit",
		"- Shift bbbb2222: 2 runs · $2.08 · 2.9M tokens · 7m10s of run time (1 reported no cost, so that is an undercount) <!--",
		costTotal + "3 runs · $4.00 · 6M tokens · 10m of run time (1 reported no cost, so that is an undercount)",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body is missing %q:\n%s", want, body)
		}
	}
	// The second shift runs again: its line changes, the first's doesn't.
	more.runs, more.costUSD = 3, 3.08
	body = spliceCost(body, "bbbb2222", more)
	if strings.Count(body, "Shift bbbb2222") != 1 || !strings.Contains(body, costTotal+"4 runs · $5.00") {
		t.Errorf("the second shift's line wasn't replaced in place:\n%s", body)
	}
}

// Both blocks go in one edit, and splicing both again changes nothing.
func TestCostBlockSitsBesideRanOn(t *testing.T) {
	t.Parallel()
	ranOn := []prRanOn{{combo: "anthropic · m · effort high", reasons: []string{"implement"}}}
	tally := issueTally{runs: 1, costUSD: 1, wallMS: 60_000}
	both := func(b string) string { return spliceCost(spliceRanOn(b, ranOn), "s1", tally) }
	body := both("Summary.\n\nCloses #7\n\n🤖 Generated with Claude Code\n")
	if r, c, cl := strings.Index(body, ranOnBegin), strings.Index(body, costBegin), strings.Index(body, "Closes #7"); r < 0 || r > c || c > cl {
		t.Errorf("want ran-on, then cost, then the trailers:\n%s", body)
	}
	if again := both(body); again != body {
		t.Errorf("a second write changed the body:\n got %q\nwant %q", again, body)
	}
}

// The cost block is -post-summary's: off, writeRanOn writes the ran-on block
// alone; on, both; and never on a Dependabot PR (issue 0), whose runs share
// one tally.
func TestWriteRanOnAddsCostOnlyUnderPostSummary(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		post  bool
		issue int
		want  bool
	}{
		{"off", false, 7, false},
		{"on", true, 7, true},
		{"dependabot", true, 0, false},
	} {
		captureLog(t)
		cfg, path := drainConfig(t, "stream", &ghState{PRs: map[string]*fakePR{"issue-1": {Number: 42, Body: "Closes #1\n"}}})
		cfg.postSummary = tc.post
		st := &issueState{ranOn: []prRanOn{{combo: "c", reasons: []string{"implement"}}},
			tally: issueTally{runs: 1, costUSD: 1.5, wallMS: 60_000}}
		writeRanOn(context.Background(), cfg, tc.issue, 42, st)
		body := finalGhState(t, path).PRs["issue-1"].Body
		if !strings.Contains(body, "- c (implement)") {
			t.Errorf("%s: the ran-on block is missing:\n%s", tc.name, body)
		}
		if got := strings.Contains(body, costBegin); got != tc.want {
			t.Errorf("%s: cost block written = %v, want %v:\n%s", tc.name, got, tc.want, body)
		}
	}
}
