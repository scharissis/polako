package main

import (
	"slices"
	"strings"
	"time"
)

// --- typed summary: the numbers, computed once ---
//
// Unlike status (a typed statusSnapshot the text report already formats
// from), stats's summary numbers used to be computed straight into formatted
// [][2]string pairs — there was nowhere for -json to read a figure from
// without recomputing it. statsSummary is that missing typed layer: built
// once from dataset + []*issueStats, it is what sourcePairs, issuePairs,
// runPairs, costPairs and latencyPairs now format prose from, and what
// statsDocFrom (statsjson.go) reads directly. The two can disagree about
// layout; they cannot disagree about a figure, because there is only one
// place each one is computed.
type statsSummary struct {
	source  sourceSummary
	issues  issuesSummary
	runs    runsSummary
	cost    costSummary
	latency latencySummary
	plan    planCostSummary
	written []writtenRow
}

func buildStatsSummary(ds dataset, issues []*issueStats, opt statsOptions, now time.Time, bounds windowBounds, probe *usageSnapshot) statsSummary {
	from, to := window(ds)
	return statsSummary{
		source:  buildSourceSummary(ds, opt, from, to, now, bounds),
		issues:  buildIssuesSummary(issues),
		runs:    buildRunsSummary(ds),
		cost:    buildCostSummary(ds, issues, from, to),
		latency: buildLatencySummary(issues),
		plan:    buildPlanCostSummary(issues, probe),
		written: buildWritten(ds.written),
	}
}

type sourceSummary struct {
	files       int            // the stats repo's included
	statsRepo   *statsRepoRead // nil when none was read
	records     int
	skipped     int
	duplicates  int
	unread      []string
	windowFrom  time.Time // the data's own extent — never the requested window, see window(ds)
	windowTo    time.Time
	scope       string // scopeSuffix(opt, ds), trimmed — the text report's own prose
	repos       []string
	repoFilter  string
	sinceFilter time.Duration
	shift       string // ds.shift: the resolved id, "" when -shift was not given

	// The following are set only when -window was given: the resolved
	// calendar bounds it named, which the printed "window" line and
	// statsDocWindow (-json) show in place of the data-extent pair above —
	// the requested window's own edges are what a person who asked for
	// "today" wants named, not wherever the data inside it happened to
	// start and stop.
	reqWindow string // "" unless -window was given: "today"/"week"/"month"/"session"
	reqFrom   time.Time
	reqTo     time.Time // the period's calendar end, not now — see windowBounds
	reqAnchor string    // "" except week ("the plan's reset"/"monday") and session ("approximate")
	reqNow    time.Time
}

func buildSourceSummary(ds dataset, opt statsOptions, from, to time.Time, now time.Time, bounds windowBounds) sourceSummary {
	s := sourceSummary{
		files:       ds.files,
		statsRepo:   ds.statsRepo,
		records:     len(ds.runs) + len(ds.issues),
		skipped:     ds.skipped,
		duplicates:  ds.duplicates,
		unread:      ds.unread,
		windowFrom:  from,
		windowTo:    to,
		scope:       strings.TrimSpace(scopeSuffix(opt, ds)),
		repos:       repoNames(ds),
		repoFilter:  opt.repo,
		sinceFilter: opt.since,
		shift:       ds.shift,
	}
	if opt.window != "" {
		s.reqWindow, s.reqFrom, s.reqTo, s.reqAnchor, s.reqNow = opt.window, bounds.from, bounds.periodEnd, bounds.anchor, now
	}
	return s
}

// issuesSummary holds the numbers issuePairs formats. done == 0 means
// "nothing terminal yet", the one state with no averages to report — priced,
// runsMean etc. are meaningless zero values in that case, never read.
type issuesSummary struct {
	done           int
	inFlight       int
	terminal       map[string]int // by outcome, merged included
	parkReasons    map[string]int // by park_reason; nil when nothing was parked
	priced         int
	runsMean       float64
	runsMedian     float64
	costMean       float64
	costMedian     float64
	tokensMean     float64
	tokensMedian   int64
	tokensSplitSum tokenCounts
	tokensSplitN   int64
	change         *changeSummary // nil when no terminal issue carries PR data
	fromGitHub     int            // terminal outcomes resolveFromGitHub supplied
	afterPark      int            // how many of those were merges that overturned a park
	githubNote     string         // why some couldn't be; "" when every lookup answered
}

type changeSummary struct {
	addsMedian    int
	delsMedian    int
	filesMedian   int
	reviewsMedian int
	hasReviews    bool
	n             int
	reviewsN      int // n less the issues whose size only GitHub gave
}

func buildIssuesSummary(issues []*issueStats) issuesSummary {
	s := issuesSummary{terminal: map[string]int{}}
	var done []*issueStats
	for _, is := range issues {
		if is.terminal == nil {
			s.inFlight++
			continue
		}
		done = append(done, is)
		s.terminal[is.terminal.Outcome]++
	}
	s.done = len(done)
	if s.done == 0 {
		return s
	}
	if pr := buildParkReasons(done); len(pr) > 0 {
		s.parkReasons = pr
	}
	s.change = buildChangeSummary(done)

	var priced []*issueStats
	for _, is := range done {
		if len(is.runs) > 0 {
			priced = append(priced, is)
		}
	}
	s.priced = len(priced)
	if s.priced == 0 {
		return s
	}
	var runs, costs []float64
	var tokens []int64
	sum := tokenCounts{}
	for _, is := range priced {
		runs = append(runs, float64(len(is.runs)))
		costs = append(costs, is.cost)
		tokens = append(tokens, is.tokens.total())
		sum.addCounts(is.tokens)
	}
	s.runsMean, s.runsMedian = mean(runs), median(runs)
	s.costMean, s.costMedian = mean(costs), median(costs)
	s.tokensMean, s.tokensMedian = mean(tokens), median(tokens)
	s.tokensSplitSum, s.tokensSplitN = sum, int64(len(priced))
	return s
}

// buildParkReasons breaks the hand-backs down by why they happened — every
// park, including one GitHub saw merge since, which was still a hand-back. A
// record written before the field existed counts as unrecorded (key ""),
// never as unknown, which is the field's own value for a park path that
// could not say.
func buildParkReasons(done []*issueStats) map[string]int {
	counts := map[string]int{}
	for _, is := range done {
		if rec := is.written(); rec != nil && rec.Outcome == issueNeedsHuman {
			counts[rec.ParkReason]++
		}
	}
	return counts
}

// buildChangeSummary is what the work actually changed, from GitHub's
// answer about each PR: the enrichment a drain folded into its terminal
// record, or the size resolveFromGitHub asked for an issue no drain saw end.
// Without the second, the medians sampled only the merges a drain saw — 4
// files where every merged PR gave 5, on one operator's month of records.
// A record written before the enrichment existed carries none, and neither
// does one whose lookup failed, so this covers its own set of issues and
// says how many (n).
func buildChangeSummary(done []*issueStats) *changeSummary {
	var adds, dels, files, reviews []int
	for _, is := range done {
		rec, reviewed := is.changeRecord()
		if rec == nil {
			continue
		}
		adds = append(adds, rec.Additions)
		dels = append(dels, rec.Deletions)
		files = append(files, rec.ChangedFiles)
		if reviewed {
			reviews = append(reviews, rec.Reviews)
		}
	}
	if len(adds) == 0 {
		return nil
	}
	return &changeSummary{
		addsMedian:    median(adds),
		delsMedian:    median(dels),
		filesMedian:   median(files),
		reviewsMedian: median(reviews),
		// A repository whose PRs are merged without a formal review reports
		// zero every time, and a column of zeros is noise rather than a finding.
		hasReviews: len(reviews) > 0 && slices.Max(reviews) > 0,
		n:          len(adds),
		reviewsN:   len(reviews),
	}
}

type runsSummary struct {
	total        int
	statuses     map[string]int
	reasons      map[string]int
	outcomes     map[string]int
	approximated int
	turns        int
	tools        int
	models       []inheritedModel // nil unless inherited runs resolved to two or more models
	ranOn        []ranOnCombo
}

func buildRunsSummary(ds dataset) runsSummary {
	s := runsSummary{total: len(ds.runs), statuses: map[string]int{}, reasons: map[string]int{}, outcomes: map[string]int{},
		models: buildInheritedModels(ds), ranOn: buildRanOn(ds)}
	for _, r := range ds.runs {
		s.statuses[r.Status]++
		s.reasons[r.Reason]++
		s.outcomes[r.Outcome]++
		if r.UsageSource == usageObserved {
			s.approximated++
		}
		s.turns += max(r.Turns, 0)
		s.tools += r.ToolUses
	}
	return s
}

type costSummary struct {
	totalUSD   float64
	windowFrom time.Time
	windowTo   time.Time
	merged     int
	tokens     tokenCounts
}

func buildCostSummary(ds dataset, issues []*issueStats, from, to time.Time) costSummary {
	s := costSummary{windowFrom: from, windowTo: to}
	for _, r := range ds.runs {
		s.totalUSD += r.CostUSD
		s.tokens.addCounts(r.Tokens)
	}
	// Only merges with runs in scope belong here: one whose runs a -since
	// window clipped away contributes nothing to the total above, so counting
	// it here would price the tool below what it costs.
	for _, is := range issues {
		if is.terminal != nil && is.terminal.Outcome == issueMerged && len(is.runs) > 0 {
			s.merged++
		}
	}
	return s
}

type latencySummary struct {
	blocked []time.Duration
	toMerge []time.Duration
}

func buildLatencySummary(issues []*issueStats) latencySummary {
	var s latencySummary
	for _, is := range issues {
		s.blocked = append(s.blocked, answerSpans(is)...)
		if d, ok := mergeSpan(is); ok {
			s.toMerge = append(s.toMerge, d)
		}
	}
	return s
}

// window is the span the records actually cover, which is what a rate has to
// be divided by — never the wall clock, so the same file reports the same
// numbers tomorrow.
func window(ds dataset) (from, to time.Time) {
	note := func(t time.Time) {
		if t.IsZero() {
			return
		}
		if from.IsZero() || t.Before(from) {
			from = t
		}
		if t.After(to) {
			to = t
		}
	}
	for _, r := range ds.runs {
		note(recTime(r.TS))
		note(endOf(r))
	}
	for _, r := range ds.issues {
		note(recTime(r.TS))
	}
	return from, to
}

func repoNames(ds dataset) []string {
	var names []string
	for _, r := range ds.runs {
		if r.Repo != "" && !slices.Contains(names, r.Repo) {
			names = append(names, r.Repo)
		}
	}
	for _, r := range ds.issues {
		if r.Repo != "" && !slices.Contains(names, r.Repo) {
			names = append(names, r.Repo)
		}
	}
	slices.Sort(names)
	return names
}

// planCostSummary is what a terminal issue cost the plan: the delta between
// its two week-usage samples (#139's usage gate), as a percentage of a
// week. It is stated as the upper bound it is — the delta counts everything
// the account did during that span, including the operator's own
// interactive session on another machine — which is why crossCheckPercent,
// the probe's own attribution figure over a different, self-reported
// window, is carried beside it and never folded into it.
type planCostSummary struct {
	n            int // issues with a usable (non-negative) sample
	unsampled    int // terminal issues with no sample, or one a mid-issue reset invalidated
	mean, median float64

	hasCrossCheck     bool
	crossCheckPercent int
	crossCheckWindow  string
}

// buildPlanCostSummary reads the delta straight off each terminal record —
// nothing here is summed across runs, unlike every other per-issue figure,
// because the two samples are already cumulative account state rather than
// something this issue alone produced.
func buildPlanCostSummary(issues []*issueStats, probe *usageSnapshot) planCostSummary {
	var s planCostSummary
	var deltas []float64
	for _, is := range issues {
		// A terminal GitHub supplied was never a record, so it never had
		// a chance to be sampled — not the usage gate's miss to count.
		rec := is.written()
		if rec == nil {
			continue
		}
		if !rec.hasUsageSamples() {
			s.unsampled++
			continue
		}
		delta := float64(rec.WeekUsageAtTerminal - rec.WeekUsageAtPickup)
		if delta < 0 {
			// A reset landed mid-issue: the terminal reading belongs to a
			// fresh cycle, not a continuation of the pickup one, so
			// subtracting them means nothing — counted with the unsampled
			// issues rather than as a false near-zero.
			s.unsampled++
			continue
		}
		deltas = append(deltas, delta)
	}
	s.n = len(deltas)
	if s.n > 0 {
		s.mean, s.median = mean(deltas), median(deltas)
	}
	if probe != nil && probe.hasAttribution && probe.attribution.hasPluginPercent {
		s.hasCrossCheck = true
		s.crossCheckPercent = probe.attribution.pluginPercent
		s.crossCheckWindow = probe.attribution.windowLabel
	}
	return s
}

// issuesHaveUsageSamples reports whether probing for the plan-cost
// cross-check is worth the call at all — no point asking the CLI for its own
// attribution figure to sit beside a line the report is not going to print.
func issuesHaveUsageSamples(issues []*issueStats) bool {
	for _, is := range issues {
		if rec := is.written(); rec != nil && rec.hasUsageSamples() {
			return true
		}
	}
	return false
}
