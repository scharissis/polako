package main

// Tests for the drain's exit summary.

import (
	"strings"
	"testing"
	"time"
)

func TestDrainSummaryReportsEveryOutcome(t *testing.T) {
	t.Parallel()
	got := summarize([]issueResult{
		{issue: 1, parked: true, reason: "no PR and no questions"},
		{issue: 2},
		{issue: 5},
		{issue: 3, awaiting: true},
		{issue: 4, closedNoChange: true},
	}, nil, nil, nil, 90*time.Minute)

	for _, want := range []string{
		"Shift over: 3 issues resolved, 1 parked, 1h30m of wall clock",
		"#2 — merged",
		"#5 — merged",
		"#4 — closed with no change needed",
		"#3 — waiting on your answer",
		"#1 — parked: no PR and no questions",
		"Your turn",
		"Reply on #3",
		"Read the park on #1, then run polako unpark -apply 1",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("summary is missing %q\ngot:\n%s", want, got)
		}
	}
}

// Most drains have nothing waiting, and a bucket that reads "0 issues awaiting
// an answer" on every ordinary run is noise in the one line anybody reads.
func TestDrainSummaryOmitsAnEmptyWaitingBucket(t *testing.T) {
	t.Parallel()
	got := summarize([]issueResult{{issue: 2}}, nil, nil, nil, time.Minute)
	if want := "Shift over: 1 issue resolved, 1m of wall clock"; !strings.Contains(got, want) {
		t.Errorf("summary is missing %q\ngot:\n%s", want, got)
	}
	if strings.Contains(got, "waiting") || strings.Contains(got, "Your turn") {
		t.Errorf("nothing is waiting, so the summary should not mention it\ngot:\n%s", got)
	}
}

// A drain that never reached an issue has nothing to summarize, and "0 issues
// merged" on every empty backlog is noise.
func TestDrainSummaryIsSilentWithoutResults(t *testing.T) {
	t.Parallel()
	if got := drainSummary(nil, nil, "", nil, nil, nil, time.Minute); got != nil {
		t.Errorf("summary = %v, want nothing", got)
	}
}

// What a drained backlog cost, in total and issue by issue.
func TestDrainSummaryPricesTheDrainAndEachIssue(t *testing.T) {
	t.Parallel()
	got := summarize([]issueResult{
		{issue: 1, parked: true, reason: "no PR and no questions", cost: 2.5},
		{issue: 2, cost: 4},
		{issue: 3, awaiting: true, cost: 0.25},
	}, nil, nil, nil, 90*time.Minute)

	for _, want := range []string{
		"Shift over: 1 issue resolved, 1 parked, $6.75 spent, 1h30m of wall clock",
		"#2 — merged ($4.00)",
		"#3 — waiting on your answer ($0.25)",
		"#1 — parked: no PR and no questions ($2.50)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("summary is missing %q\ngot:\n%s", want, got)
		}
	}
}

// A run that crashed, stalled or was interrupted never reported a cost, so the
// total is a floor rather than the bill. Unqualified it would read as the
// whole of it — and the caps that read the same number would look broken
// rather than conservative.
func TestDrainSummarySaysWhenTheTotalUndercounts(t *testing.T) {
	t.Parallel()
	got := summarize([]issueResult{
		{issue: 1, cost: 4, approximated: 2},
	}, nil, nil, nil, time.Minute)

	if want := "$4.00 spent (2 runs reported none, so that is an undercount)"; !strings.Contains(got, want) {
		t.Errorf("summary is missing %q\ngot:\n%s", want, got)
	}
}

// The whole block for a shift stopped on an open PR: what was resolved, how
// many of its PRs needed no fix run, where the time went, and spend no line
// below stands for.
func TestDrainSummarySaysHowTheShiftWent(t *testing.T) {
	t.Parallel()
	got := summarize([]issueResult{
		{issue: 1, cost: 4, shiftCounts: shiftCounts{openedPR: true, worked: time.Hour, prWait: 2 * time.Hour}},
		{issue: 2, cost: 2, shiftCounts: shiftCounts{openedPR: true, fixRuns: 1, worked: time.Hour, prWait: 8*time.Hour + 25*time.Minute}},
		// An earlier shift opened this one, so First try leaves it out.
		{issue: 3, shiftCounts: shiftCounts{prWait: time.Minute}},
		{issue: 4, closedNoChange: true, cost: 1, shiftCounts: shiftCounts{worked: 5 * time.Minute}},
		{issue: 5, parked: true, reason: "kept crashing", shiftCounts: shiftCounts{openedPR: true, fixRuns: 3}},
		{issue: 6, unfinished: true, openPR: 94, cost: 3, shiftCounts: shiftCounts{openedPR: true, prWait: time.Hour}},
		{cost: 0.5},
	}, nil, nil, nil, 22*time.Hour)
	want := strings.Join([]string{
		"Shift over: 4 issues resolved, 1 parked, $10.50 spent, 22h of wall clock",
		"  First try  1 of 2 merged with no fix run",
		"  Time       2h5m working, 11h26m with a PR open (longest: #2, 8h25m)",
		"  Other runs $0.50 on Dependabot fixes or issues no longer in the queue",
		"#1 — merged ($4.00)",
		"#2 — merged ($2.00)",
		"#3 — merged ($0.00)",
		"#4 — closed with no change needed ($1.00)",
		"#5 — parked: kept crashing ($0.00)",
		"#6 — PR #94 is open ($3.00)",
		"Your turn",
		"Read the park on #5, then run polako unpark -apply 5",
	}, "\n")
	if got != want {
		t.Errorf("summary:\n%s\nwant:\n%s", got, want)
	}
}

// A shift that resolved nothing says no count of it, and a time part that is
// zero is left out along with the longest wait when there was only one.
func TestDrainSummaryLeavesOutWhatIsZero(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		result issueResult
		want   string
	}{
		"parked": {issueResult{issue: 1, parked: true, reason: "r", shiftCounts: shiftCounts{worked: time.Minute}},
			"Shift over: 1 issue parked, 1h of wall clock\n  Time       1m working\n#1"},
		"only waited": {issueResult{issue: 1, unfinished: true, openPR: 9, shiftCounts: shiftCounts{prWait: time.Hour}},
			"Shift over: 1h of wall clock\n  Time       1h with a PR open\n#1"},
		"no time": {issueResult{issue: 1, awaiting: true}, "Shift over: 1h of wall clock\n#1"},
	} {
		if got := summarize([]issueResult{tc.result}, nil, nil, nil, time.Hour); !strings.HasPrefix(got, tc.want) {
			t.Errorf("%s: summary:\n%s\nwant it to start:\n%s", name, got, tc.want)
		}
	}
}

// A drain that only waited on a PR an earlier process opened spent nothing,
// and "$0.00" reads as a free backlog rather than as an absent number.
func TestDrainSummaryOmitsDollarsItNeverSpent(t *testing.T) {
	t.Parallel()
	got := summarize([]issueResult{{issue: 2}}, nil, nil, nil, time.Minute)
	if strings.Contains(got, "$") {
		t.Errorf("an uncosted drain should print no dollars at all\ngot:\n%s", got)
	}
}

// A container this shift closed itself earns the "closed it" line, from the
// accumulator the drain carries across passes — a container closed mid-shift
// is gone from the next listing and can only be named from there.
func TestDrainSummaryNamesAContainerItClosed(t *testing.T) {
	t.Parallel()
	got := summarize([]issueResult{{issue: 2}}, nil,
		[]containerInfo{{number: 113, total: 6, completed: 6}}, nil, time.Minute)
	if want := "Epic    #113: all 6 sub-issues closed — closed it"; !strings.Contains(got, want) {
		t.Errorf("summary is missing %q\ngot:\n%s", want, got)
	}
}

// A finished container still in the last listing is one a human held with
// needs-human or proposed — polako closes the rest on sight — so it keeps the
// older "yours to close" mood.
func TestDrainSummaryNamesAHeldFinishedContainer(t *testing.T) {
	t.Parallel()
	got := summarize([]issueResult{{issue: 2}},
		[]containerInfo{{number: 113, total: 6, completed: 6, held: true}}, nil, nil, time.Minute)
	if want := "Epic    #113: all 6 sub-issues closed — close it when the design is satisfied"; !strings.Contains(got, want) {
		t.Errorf("summary is missing %q\ngot:\n%s", want, got)
	}
}

// A container closed just before a stop that skips the re-list is in both the
// accumulator and the stale last listing — it must be named once, from the
// accumulator.
func TestDrainSummaryNamesAJustClosedContainerOnce(t *testing.T) {
	t.Parallel()
	c := containerInfo{number: 113, total: 6, completed: 6}
	got := summarize([]issueResult{{issue: 2}},
		[]containerInfo{c}, []containerInfo{c}, nil, time.Minute)
	if n := strings.Count(got, "#113"); n != 1 {
		t.Errorf("epic #113 named %d times, want exactly 1\ngot:\n%s", n, got)
	}
	if want := "Epic    #113: all 6 sub-issues closed — closed it"; !strings.Contains(got, want) {
		t.Errorf("summary is missing %q\ngot:\n%s", want, got)
	}
}

// Most drains touch no epic at all, and a container list with nothing
// finished in it should read exactly like no container list.
func TestDrainSummaryOmitsContainersThatAreNotFinished(t *testing.T) {
	t.Parallel()
	got := summarize([]issueResult{{issue: 2}},
		[]containerInfo{{number: 113, total: 6, completed: 3}}, nil, nil, time.Minute)
	if strings.Contains(got, "epic") {
		t.Errorf("no container finished, so the summary should not mention one\ngot:\n%s", got)
	}
}

// A container with exactly one sub-issue is still a container — SubIssues.Total
// > 0 is the whole of the rule — so the singular has to read right too.
func TestDrainSummaryNamesAFinishedContainerOfOne(t *testing.T) {
	t.Parallel()
	got := summarize([]issueResult{{issue: 2}}, nil,
		[]containerInfo{{number: 113, total: 1, completed: 1}}, nil, time.Minute)
	if want := "Epic    #113: all 1 sub-issue closed — closed it"; !strings.Contains(got, want) {
		t.Errorf("summary is missing %q\ngot:\n%s", want, got)
	}
}

// A shift that touches no issue at all — the backlog's only open item was a
// container it closed — still has the one thing worth saying, without the
// "0 issues merged, 0 issues parked" header that would frame it as a no-op.
func TestDrainSummaryReportsAClosedContainerEvenWithNoIssueResults(t *testing.T) {
	t.Parallel()
	got := summarize(nil, nil,
		[]containerInfo{{number: 113, total: 6, completed: 6}}, nil, time.Minute)
	if want := "Epic    #113: all 6 sub-issues closed — closed it"; !strings.Contains(got, want) {
		t.Errorf("summary is missing %q\ngot:\n%s", want, got)
	}
	if strings.Contains(got, "merged") || strings.Contains(got, "parked") {
		t.Errorf("no issue was touched, so the summary should not claim 0 of either\ngot:\n%s", got)
	}
}

// Issue #433: a permission park's own
// paragraph already ran once, narrated when it happened and posted to the
// thread — so the exit summary's per-issue line shortens to the entries
// rather than repeating it.
func TestDrainSummaryShortensAParkedLineWithEntries(t *testing.T) {
	t.Parallel()
	got := summarize([]issueResult{
		{issue: 16, parked: true, reason: "the run was refused `Bash(echo:*)`. Rerun with " +
			`-add-tools "Bash(echo:*)", then remove needs-human, or fix the skill.`,
			parkEntries: []string{"Bash(echo:*)"}},
	}, nil, nil, nil, time.Minute)
	if want := "#16 — parked: refused `Bash(echo:*)`"; !strings.Contains(got, want) {
		t.Errorf("summary is missing %q\ngot:\n%s", want, got)
	}
	if strings.Contains(got, "Rerun with") {
		t.Errorf("the full reason paragraph should not repeat in the summary\ngot:\n%s", got)
	}
}

// A park with no entries — most parks, which are not permission refusals at
// all — keeps today's full-reason line untouched.
func TestDrainSummaryKeepsTheFullReasonWithNoEntries(t *testing.T) {
	t.Parallel()
	got := summarize([]issueResult{
		{issue: 16, parked: true, reason: "no PR and no questions"},
	}, nil, nil, nil, time.Minute)
	if want := "#16 — parked: no PR and no questions"; !strings.Contains(got, want) {
		t.Errorf("summary is missing %q\ngot:\n%s", want, got)
	}
	if strings.Contains(got, "grants") {
		t.Errorf("no park carried entries, so there is nothing to paste\ngot:\n%s", got)
	}
}

// Issue #433: one paste-ready block, the
// union of every park's entries with no duplicates, plus `polako unpark
// -apply` to clear whichever of them the operator approves (ticket 5, #434).
func TestDrainSummaryEndsWithAGrantsBlockUnioningEntries(t *testing.T) {
	t.Parallel()
	got := summarize([]issueResult{
		{issue: 16, parked: true, reason: "r1", parkEntries: []string{"Bash(echo:*)", "Bash(curl:*)"}},
		{issue: 3},
		{issue: 22, parked: true, reason: "r2", parkEntries: []string{"Bash(curl:*)"}},
	}, nil, nil, nil, time.Minute)

	for _, want := range []string{
		// "Bash(curl:*)" is deliberately named once per value line, not twice —
		// #22's own entry folded into #16's rather than appended again.
		`Grants  -add-tools "Bash(echo:*),Bash(curl:*)"`,
		"Grants  POLAKO_ADD_TOOLS=Bash(echo:*),Bash(curl:*)",
		"Grants  polako unpark -apply",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("summary is missing %q\ngot:\n%s", want, got)
		}
	}
}
