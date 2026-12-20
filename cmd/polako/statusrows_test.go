package main

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func quietRefs(from, to int, d time.Duration) []rowRef {
	var refs []rowRef
	for n := from; n <= to; n++ {
		refs = append(refs, rowRef{n: n, quiet: d, hasQuiet: true})
	}
	return refs
}

// A plan run's batch folds into a range, and the spans into the longest.
func TestShortRowFoldsABatch(t *testing.T) {
	t.Parallel()
	refs := append(quietRefs(1000, 1014, 2*time.Hour+25*time.Minute), quietRefs(1030, 1035, 20*time.Minute)...)
	if got, want := shortRefs(refs, 100), "21 issues, quiet up to 2h25m — #1000–#1014, #1030–#1035"; got != want {
		t.Errorf("shortRefs = %q, want %q", got, want)
	}
	// Seconds apart reads as one span, not "up to".
	refs = []rowRef{{n: 7, quiet: 3*24*time.Hour + time.Minute, hasQuiet: true}, {n: 8, quiet: 3 * 24 * time.Hour, hasQuiet: true}}
	if got, want := shortRefs(refs, 100), "2 issues, quiet 3d — #7–#8"; got != want {
		t.Errorf("shortRefs = %q, want %q", got, want)
	}
}

// Back-to-back issues fold only while their notes agree: a range must not
// claim every issue in it parked for the first one's reason.
func TestShortRowKeepsDifferentNotesApart(t *testing.T) {
	t.Parallel()
	refs := []rowRef{{n: 3, note: "budget"}, {n: 4, note: "budget"}, {n: 5, note: "retries"}, {n: 9}}
	if got, want := shortRefs(refs, 100), "4 issues — #3–#4 (budget), #5 (retries), #9"; got != want {
		t.Errorf("shortRefs = %q, want %q", got, want)
	}
}

// What won't fit is counted, and the count is right.
func TestShortRowCountsWhatWontFit(t *testing.T) {
	t.Parallel()
	var refs []rowRef
	for n := 1; n <= 80; n += 2 {
		refs = append(refs, rowRef{n: n})
	}
	got := shortRefs(refs, 60)
	if w := utf8.RuneCountInString(got); w > 60 {
		t.Errorf("shortRefs is %d wide, want at most 60: %q", w, got)
	}
	m := regexp.MustCompile(` and (\d+) more$`).FindStringSubmatch(got)
	if m == nil {
		t.Fatalf("shortRefs = %q, want it to end counting the rest", got)
	}
	shown := strings.Count(got, "#")
	if more, _ := strconv.Atoi(m[1]); shown+more != len(refs) {
		t.Errorf("shortRefs shows %d and counts %s more, want %d in all: %q", shown, m[1], len(refs), got)
	}
}

// A row of three, a few columns over, keeps all three: only a long row loses
// its tail.
func TestShortRowKeepsItsFirstParts(t *testing.T) {
	t.Parallel()
	refs := []rowRef{{n: 113, note: "6/6 closed — the next shift closes it"}, {n: 147, note: "1/5 closed"},
		{n: 150, note: "4/4 closed — yours to close"}}
	if got := shortRefs(refs, 60); strings.Contains(got, "more") || !strings.Contains(got, "#150 (4/4 closed — yours to close)") {
		t.Errorf("shortRefs = %q, want all three containers", got)
	}
}

// An ask naming more issues than one line holds lists them, titled, under a
// count; one that fits stays one line.
func TestNeedsYouListsALongAsk(t *testing.T) {
	t.Parallel()
	var issues []int
	text := statusText{titles: map[int]string{}, issues: map[int]string{}}
	for n := 1000; n <= 1020; n++ {
		issues = append(issues, n)
		text.titles[n] = fmt.Sprintf("feat: a proposal long enough that twenty-one of them can't share a line %d", n)
	}
	text.titles[7] = "Split config.go"
	got := formatNeedsYouText([]needsYouAsk{
		issuesAsk("curate ", issues, " (drop proposed, add ready)"),
		issuesAsk("reply on ", []int{7}, ""),
	}, text)
	lines := strings.Split(got, "\n")
	want := []string{
		"Needs you",
		"  - Curate 21 issues (drop proposed, add ready):",
		"      #1000 " + text.titles[1000],
	}
	for i, w := range want {
		if lines[i] != w {
			t.Errorf("line %d = %q, want %q", i, lines[i], w)
		}
	}
	if got, want := lines[len(lines)-2], "      and 12 more: #1009–#1020"; got != want {
		t.Errorf("closing line = %q, want %q", got, want)
	}
	if got, want := lines[len(lines)-1], "  - Reply on #7 Split config.go"; got != want {
		t.Errorf("short ask = %q, want %q", got, want)
	}
	if n := len(lines); n != 2+needsYouListed+1 {
		t.Errorf("block has %d lines, want the header, the ask, %d listed lines and the reply:\n%s", n, needsYouListed, got)
	}
}

// What made status a wall of text twice: a row or an ask grows with the
// backlog. Whatever the backlog, no line runs past statusWidth — on a
// terminal with links, or a pipe.
func TestStatusLinesFitWhateverTheBacklog(t *testing.T) {
	t.Parallel()
	long := "a title long enough to fill the fifty columns a row allows and then some more"
	st := &ghState{Issues: map[string]*fakeIssue{}, PRs: map[string]*fakePR{}}
	add := func(from, to int, issue func(n int) *fakeIssue) {
		for n := from; n <= to; n++ {
			is := issue(n)
			is.Open, is.Title = true, fmt.Sprintf("%d %s", n, long)
			st.Issues[strconv.Itoa(n)] = is
		}
	}
	quiet := func(d time.Duration) string { return statusNow.Add(-d).Format(time.RFC3339) }
	// Ready, scattered so nothing folds, with labels on every other one.
	add(1, 1, func(int) *fakeIssue { return &fakeIssue{} })
	for n := 3; n <= 61; n += 2 {
		labels := []string{}
		if n%4 == 1 {
			labels = []string{"model:opus", "effort:high"}
		}
		add(n, n, func(int) *fakeIssue { return &fakeIssue{Labels: labels} })
	}
	add(100, 111, func(int) *fakeIssue { return &fakeIssue{BlockedBy: []int{1}} })
	add(200, 214, func(n int) *fakeIssue {
		return &fakeIssue{Labels: []string{awaitingAnswerLabel}, Comments: 1, CommentedAt: quiet(time.Duration(n) * time.Hour)}
	})
	add(300, 313, func(n int) *fakeIssue {
		return &fakeIssue{Labels: []string{needsHumanLabel}, UpdatedAt: quiet(time.Duration(n) * time.Minute)}
	})
	add(400, 420, func(int) *fakeIssue {
		return &fakeIssue{Labels: []string{proposedLabel}, UpdatedAt: quiet(3 * time.Hour)}
	})
	add(430, 445, func(int) *fakeIssue {
		return &fakeIssue{Labels: []string{proposedLabel}, UpdatedAt: quiet(20 * time.Minute)}
	})
	add(500, 507, func(int) *fakeIssue { return &fakeIssue{Labels: []string{designLabel}} })
	add(600, 605, func(n int) *fakeIssue { return &fakeIssue{SubIssues: 6, SubIssuesCompleted: n - 600} })
	st.PRs["issue-1"] = &fakePR{Number: 900, State: "OPEN", Mergeable: "MERGEABLE", Checks: []string{"SUCCESS"}}

	cfg, _ := statusConfigFor(t, st)
	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus: %v", err)
	}
	osc8 := regexp.MustCompile("\x1b]8;;[^\x1b]*\x1b\\\\")
	for _, rpt := range []report{{}, {style: styler{on: true}, tty: true, links: true}} {
		var out strings.Builder
		renderStatus(&out, rpt, cfg, snap)
		printed := stripANSI(osc8.ReplaceAllString(out.String(), ""))
		for _, line := range strings.Split(printed, "\n") {
			if w := utf8.RuneCountInString(line); w > statusWidth {
				t.Errorf("tty=%v: a line is %d wide, past statusWidth (%d):\n%s", rpt.tty, w, statusWidth, line)
			}
		}
		for _, want := range []string{"Proposed      37 issues, quiet up to 3h — #400–#420, #430–#445\n",
			"Curate 37 issues (drop proposed to queue them):\n"} {
			if !strings.Contains(printed, want) {
				t.Errorf("tty=%v: report is missing %q\ngot:\n%s", rpt.tty, want, printed)
			}
		}
	}
}
