package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"
)

// The cost line reads the issue's tally the way the exit summary does, and
// never prints "$0.00" for a run that didn't price itself.
func TestIssueCostWords(t *testing.T) {
	t.Parallel()
	picked := liveNow.Add(-47 * time.Minute)
	two := issueTally{runs: 2, costUSD: 3.4, tokens: tokenCounts{In: 100_000, CacheRead: 5_000_000}, wallMS: 11 * 60_000}
	crashed := issueTally{runs: 1, approximated: 1, tokens: tokenCounts{CacheRead: 800_000}, wallMS: 90_000}
	cases := []struct {
		name string
		st   issueState
		done bool
		want string
	}{
		{"merged", issueState{tally: two, pickedUp: picked}, true,
			"Issue #14 cost: 2 runs · $3.40 · 5.1M tokens · 11m of run time · 47m since pickup"},
		{"waiting on an answer", issueState{tally: two, pickedUp: picked}, false,
			"Issue #14 so far: 2 runs · $3.40 · 5.1M tokens · 11m of run time · 47m since pickup"},
		{"unpriced run", issueState{tally: crashed, pickedUp: picked}, true,
			"Issue #14 cost: 1 run · 800k tokens · 1m30s of run time (1 reported no cost, so that is an undercount) · 47m since pickup"},
		{"only waited on a PR", issueState{pickedUp: picked}, true,
			"Issue #14 cost: no runs this shift · 47m since pickup"},
		{"no pickup time", issueState{tally: two}, true,
			"Issue #14 cost: 2 runs · $3.40 · 5.1M tokens · 11m of run time"},
	}
	for _, c := range cases {
		if got := issueCostWords(14, &c.st, c.done, liveNow); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// The running total shows only once the issue has had more than one run:
// after the first, the finish line above already says it all.
func TestNoteIssueRunningFromTheSecondRun(t *testing.T) {
	t.Parallel()
	var file bytes.Buffer
	cfg := config{ui: &ui{terminal: io.Discard, file: &file}}
	noteIssueRunning(cfg, 14, issueTally{runs: 1, costUSD: 1.92, wallMS: 170_000})
	if file.Len() != 0 {
		t.Errorf("after one run: %q, want nothing", file.String())
	}
	noteIssueRunning(cfg, 14, issueTally{runs: 2, costUSD: 3.4, tokens: tokenCounts{CacheRead: 5_100_000}, wallMS: 11 * 60_000})
	if got, want := file.String(), "Issue #14 so far: 2 runs · $3.40 · 5.1M tokens · 11m of run time"; !strings.Contains(got, want) {
		t.Errorf("after two runs: %q, want it to contain %q", got, want)
	}
}
