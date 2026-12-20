package main

import (
	"strings"
	"testing"
	"time"
)

// liveNow is the fixed clock every footer golden renders against. UTC, so
// the pause row's wall-clock time doesn't depend on the machine's zone.
var liveNow = time.Date(2026, 12, 19, 16, 48, 0, 0, time.UTC)

func liveModel(act activity) shiftNow {
	return shiftNow{
		issue: 14, pr: 61, prURL: "https://github.com/you/your-repo/pull/61", repo: "you/your-repo",
		shift: spendSoFar{4.90, 6_200_000}, own: spendSoFar{1.20, 2_100_000}, heartbeat: 5 * time.Minute, stall: 15 * time.Minute, act: act,
	}
}

func seenStages(stages ...stage) (seen [stageAsking + 1]bool) {
	for _, s := range stages {
		seen[s] = true
	}
	return seen
}

func ago(d time.Duration) time.Time { return liveNow.Add(-d) }

// footerWorkingFixture and footerMergeFixture are the two states the docs
// show (docsgen_test.go), and the goldens below pin.
func footerWorkingFixture() activity {
	return activity{kind: liveRun, start: ago(18 * time.Minute), last: ago(3 * time.Second), events: 4,
		tools: 41, phase: stageImplement, stepper: true,
		seen: seenStages(stageContext, stageStudy, stagePlan, stageImplement)}
}

func footerMergeFixture() activity {
	return activity{kind: liveMerge, since: ago(41 * time.Minute),
		next: liveNow.Add(3 * time.Minute), checks: "checks passing, no conflicts"}
}

// Every footer state, rendered plain: what a person reads at a glance, most
// important first on each row.
func TestFooterRowsGolden(t *testing.T) {
	t.Parallel()
	working := footerWorkingFixture()
	quiet := working
	quiet.last = ago(7*time.Minute + 20*time.Second)
	cases := []struct {
		name string
		n    shiftNow
		want []string
	}{
		{"idle", liveModel(activity{}), nil},
		{"working", liveModel(working), []string{"",
			"⠼ #14 implementing · 18m · 41 tool calls · active 3s ago",
			"  issue ✓  branch -  code ✓  plan ✓  build ●  review ·  PR ·    #14 $1.20 · 2.1M tokens    shift $4.90 · 6.2M tokens"}},
		{"quiet", liveModel(quiet), []string{"",
			"⠼ #14 implementing · 18m · 41 tool calls · quiet 7m — the stall limit restarts it at 15m",
			"  issue ✓  branch -  code ✓  plan ✓  build ●  review ·  PR ·    #14 $1.20 · 2.1M tokens    shift $4.90 · 6.2M tokens"}},
		{"starting", shiftNow{act: activity{kind: liveRun, start: liveNow, last: liveNow, stepper: true}}, []string{"",
			"⠋ starting · 0s · 0 tool calls · active just now",
			"  issue ·  branch ·  code ·  plan ·  build ·  review ·  PR ·"}},
		{"first run", shiftNow{issue: 14, act: activity{kind: liveRun, start: ago(2 * time.Minute), last: liveNow,
			tools: 3, phase: stageStudy, stepper: true, seen: seenStages(stageContext, stageStudy), tokens: 840_000}},
			[]string{"",
				"⠋ #14 reading the code · 2m · 3 tool calls · active just now",
				"  issue ✓  branch -  code ●  plan ·  build ·  review ·  PR ·    #14 840k tokens"}},
		{"later run", func() shiftNow {
			n := liveModel(footerWorkingFixture())
			n.act.tokens = 1_300_000
			return n
		}(), []string{"",
			"⠼ #14 implementing · 18m · 41 tool calls · active 3s ago",
			"  issue ✓  branch -  code ✓  plan ✓  build ●  review ·  PR ·    #14 $1.20 · 3.4M tokens    shift $4.90 · 7.5M tokens"}},
		{"design run", liveModel(activity{kind: liveRun, start: ago(4 * time.Minute), last: liveNow,
			tools: 1, phase: stageStudy}), []string{"",
			"⠋ #14 reading the code · 4m · 1 tool call · active just now",
			"  #14 $1.20 · 2.1M tokens    shift $4.90 · 6.2M tokens"}},
		{"fixing", liveModel(activity{kind: liveRun, start: ago(8 * time.Minute), last: ago(12 * time.Second),
			events: 3, tools: 14, phase: stageImplement, fix: "test-mac failed"}), []string{"",
			"⠸ #14 fixing PR #61 · test-mac failed · 8m · 14 tool calls · active 12s ago",
			"  https://github.com/you/your-repo/pull/61    #14 $1.20 · 2.1M tokens    shift $4.90 · 6.2M tokens"}},
		{"your merge", liveModel(footerMergeFixture()), []string{"",
			"→ Your turn: review and merge PR #61 · checks passing, no conflicts · waiting 41m",
			"  https://github.com/you/your-repo/pull/61    next check in 3m    #14 $1.20 · 2.1M tokens    shift $4.90 · 6.2M tokens"}},
		{"your answer", liveModel(activity{kind: liveAnswer, issues: []int{19}, since: ago(14 * time.Minute),
			next: liveNow.Add(5 * time.Minute)}), []string{"",
			"→ Your turn: answer the question on #19 · waiting 14m",
			"  https://github.com/you/your-repo/issues/19    next check in 5m"}},
		{"your answers", liveModel(activity{kind: liveAnswer, issues: []int{19, 23}, since: ago(2 * time.Minute),
			next: liveNow}), []string{"",
			"→ Your turn: reply on #19, #23 · waiting 2m",
			"  checking now"}},
		{"paused", liveModel(activity{kind: livePause, why: "plan usage is over its limit",
			until: liveNow.Add(72 * time.Minute)}), []string{"",
			"! Paused: plan usage is over its limit · resumes 18:00, in 1h12m"}},
	}
	for _, c := range cases {
		got := footerRows(c.n, liveNow, styler{})
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") || len(got) != len(c.want) {
			t.Errorf("%s:\ngot\n%s\nwant\n%s", c.name, strings.Join(got, "\n"), strings.Join(c.want, "\n"))
		}
	}
}

// With a title in hand, the run and wait rows name the issue by it, after
// the number. The tab title stays numbers only.
func TestFooterRowsNameTheIssueByTitle(t *testing.T) {
	t.Parallel()
	titled := func(act activity) shiftNow {
		n := liveModel(act)
		n.titles = map[int]string{14: "Retry webhook sends on 5xx", 19: "Pick a cache size"}
		return n
	}
	cases := []struct {
		name string
		n    shiftNow
		want string
	}{
		{"working", titled(footerWorkingFixture()),
			"⠼ #14 Retry webhook sends on 5xx · implementing · 18m · 41 tool calls · active 3s ago"},
		{"your merge", titled(footerMergeFixture()),
			"→ Your turn: review and merge PR #61 Retry webhook sends on 5xx · checks passing, no conflicts · waiting 41m"},
		{"your answer", titled(activity{kind: liveAnswer, issues: []int{19}, since: ago(14 * time.Minute)}),
			"→ Your turn: answer the question on #19 Pick a cache size · waiting 14m"},
		{"your answers", titled(activity{kind: liveAnswer, issues: []int{14, 19}, since: ago(2 * time.Minute)}),
			"→ Your turn: reply on #14, #19 · waiting 2m"},
	}
	for _, c := range cases {
		if got := footerRows(c.n, liveNow, styler{})[1]; got != c.want {
			t.Errorf("%s:\ngot  %s\nwant %s", c.name, got, c.want)
		}
		if title := liveTitle(c.n, liveNow); strings.Contains(title, "Retry") || strings.Contains(title, "cache") {
			t.Errorf("%s: tab title %q carries an issue title", c.name, title)
		}
	}
}

// Colour carries the same meaning it does in the history: → cyan, a quiet
// run yellow, the stepper's ✓ green. The words never depend on it.
func TestFooterRowsStyled(t *testing.T) {
	t.Parallel()
	on := styler{on: true}
	quiet := liveModel(activity{kind: liveRun, start: liveNow.Add(-time.Hour), last: liveNow.Add(-6 * time.Minute),
		phase: stageStudy, stepper: true, seen: seenStages(stageContext, stageStudy)})
	rows := strings.Join(footerRows(quiet, liveNow, on), "\n")
	for _, want := range []string{"\x1b[33mquiet 6m — the stall limit restarts it at 15m\x1b[0m",
		"issue \x1b[32m✓\x1b[0m", "\x1b[1mcode\x1b[0m \x1b[33m●\x1b[0m"} {
		if !strings.Contains(rows, want) {
			t.Errorf("styled quiet run lacks %q:\n%q", want, rows)
		}
	}
	merge := strings.Join(footerRows(liveModel(activity{kind: liveMerge, since: liveNow}), liveNow, on), "\n")
	if !strings.Contains(merge, "\x1b[36m→\x1b[0m \x1b[1mYour turn") {
		t.Errorf("the merge wait's mark should be cyan, like the history's:\n%q", merge)
	}
}

func TestLiveTitle(t *testing.T) {
	t.Parallel()
	run := activity{kind: liveRun, start: liveNow.Add(-18 * time.Minute), phase: stageImplement}
	fix := run
	fix.fix = "merge conflicts"
	cases := []struct {
		n    shiftNow
		want string
	}{
		{liveModel(run), "polako · #14 build 18m"},
		{liveModel(fix), "polako · #14 fixing PR #61"},
		{liveModel(activity{kind: liveMerge}), "polako · Your turn: merge PR #61"},
		{liveModel(activity{kind: liveAnswer, issues: []int{19}}), "polako · Your turn: answer #19"},
		{liveModel(activity{kind: livePause}), "polako · Paused"},
		{liveModel(activity{}), "polako · #14"},
		{shiftNow{}, "polako"},
		{shiftNow{act: activity{kind: liveRun, start: liveNow.Add(-40 * time.Second)}}, "polako · starting"},
	}
	for _, c := range cases {
		if got := liveTitle(c.n, liveNow); got != c.want {
			t.Errorf("liveTitle = %q, want %q", got, c.want)
		}
	}
}

func TestCoarse(t *testing.T) {
	t.Parallel()
	for d, want := range map[time.Duration]string{
		-time.Second: "0s", 0: "0s", 59 * time.Second: "59s", 61 * time.Second: "1m",
		18*time.Minute + 59*time.Second: "18m", 72 * time.Minute: "1h12m", 3 * time.Hour: "3h",
	} {
		if got := coarse(d); got != want {
			t.Errorf("coarse(%s) = %q, want %q", d, got, want)
		}
	}
}
