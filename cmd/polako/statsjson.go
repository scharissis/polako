package main

// `polako stats -json` prints the same facts as the text report, as one
// JSON document on stdout — the stats sibling of `status -json`.
//
// It is a second *view*, never a second *derivation*: every figure comes
// straight out of the statsSummary (stats.go) that sourcePairs, issuePairs,
// runPairs, costPairs and latencyPairs already format prose from. The two
// can disagree about layout; they cannot disagree about a number, because
// there is only one place each one is computed.
//
// The `-by` and `-runs` sections are the one part with no shared summary —
// they are typed straight out of dataset/[]*issueStats, the same rows
// issueRows/groupRows/runRows format into table cells, just kept as numbers
// instead of being stringified first.

import (
	"encoding/json"
	"fmt"
	"io"
	"time"
)

// statsDoc is the whole answer to `polako stats -json`, in explicit typed
// fields rather than map[string]any — reviewable and stable, the same
// promise statusDoc makes.
type statsDoc struct {
	Dir     string          `json:"dir"`
	Scope   statsDocScope   `json:"scope"`
	Source  statsDocSource  `json:"source"`
	Issues  statsDocIssues  `json:"issues"`
	Runs    statsDocRuns    `json:"runs"`
	Cost    statsDocCost    `json:"cost"`
	Latency statsDocLatency `json:"latency"`
	// Epochs is the text report's `models` line: always present, [] when
	// inherited runs resolved to fewer than two models.
	Epochs []statsDocEpoch `json:"epochs"`
	// Window is the resolved -window bounds, present only when the flag was
	// given — the typed twin of the text report's "window" header line.
	Window *statsDocWindow `json:"window,omitempty"`
	// Plan is what a terminal issue cost the plan, present only when at
	// least one has a usable sample — see statsDocPlan.
	Plan *statsDocPlan `json:"plan,omitempty"`
	// Written is the text report's Written section, absent when no record in
	// scope carries a word count.
	Written []statsDocWritten `json:"written,omitempty"`
	By      *statsDocBy       `json:"by,omitempty"`
	RunLog  []statsDocRun     `json:"run_log,omitempty"`
}

// statsDocWindow is -window's resolved bounds: the calendar period it named,
// how far now falls through it, and — for "week" alone — which anchor won,
// "monday" or "the plan's reset".
type statsDocWindow struct {
	Kind             string  `json:"kind"`
	From             string  `json:"from"`
	PeriodEnd        string  `json:"period_end"`
	Anchor           string  `json:"anchor,omitempty"`
	ElapsedSeconds   float64 `json:"elapsed_seconds"`
	RemainingSeconds float64 `json:"remaining_seconds"`
}

// statsDocPlan is planCostPairs's typed twin. CrossCheckPercent and
// CrossCheckWindow are absent together when the probe never answered — the
// same "no cross-check figure" state the text line simply omits the
// parenthetical for.
type statsDocPlan struct {
	MeanPercent       float64 `json:"mean_percent_of_week"`
	MedianPercent     float64 `json:"median_percent_of_week"`
	SampledIssues     int     `json:"sampled_issues"`
	UnsampledIssues   int     `json:"unsampled_issues"`
	CrossCheckPercent *int    `json:"cross_check_percent,omitempty"`
	CrossCheckWindow  string  `json:"cross_check_window,omitempty"`
}

// statsDocScope names what was asked for. SinceSeconds is a pointer because
// "no -since given" and "-since 0s" are different questions nobody would
// actually ask, but the distinction is free and a pointer says so plainly.
// Shift is the *resolved* id — ds.shift — never the literal "last".
type statsDocScope struct {
	Repo         string `json:"repo,omitempty"`
	SinceSeconds *int64 `json:"since_seconds,omitempty"`
	Shift        string `json:"shift,omitempty"`
}

type statsDocSource struct {
	Files int `json:"files"`
	// StatsRepo is how many of Files came from the stats repo, absent when
	// none was read: there isn't one, or it couldn't be downloaded.
	StatsRepo  *statsDocRepo `json:"stats_repo,omitempty"`
	Records    int           `json:"records"`
	Skipped    int           `json:"skipped"`
	Duplicates int           `json:"duplicates"`
	Unread     []string      `json:"unread"`
	WindowFrom string        `json:"window_from,omitempty"`
	WindowTo   string        `json:"window_to,omitempty"`
	Repos      []string      `json:"repos"`
}

type statsDocRepo struct {
	Name  string `json:"name"`
	Files int    `json:"files"`
}

// statsDocMeanMedian is mean and median together, because one pathological
// issue drags a mean somewhere no real issue has ever been — the same reason
// the text report always shows both.
type statsDocMeanMedian struct {
	Mean   float64 `json:"mean"`
	Median float64 `json:"median"`
}

// tokenSplitDoc is a token count's four components. Used both for a total
// (cost.tokens) and a per-issue mean (issues.tokens_per_issue_split).
type tokenSplitDoc struct {
	In         int64 `json:"in"`
	Out        int64 `json:"out"`
	CacheRead  int64 `json:"cache_read"`
	CacheWrite int64 `json:"cache_write"`
}

func tokenSplitDocFrom(t tokenCounts) tokenSplitDoc {
	return tokenSplitDoc(t)
}

// statsDocIssues mirrors issuePairs. RunsPerIssue, CostPerIssueUSD,
// TokensPerIssue and TokensPerIssueSplit are nil together whenever no
// terminal issue has runs in scope to price — the same "nothing to price"
// state the text report's "per issue" line names in words. ParkReasons and
// ChangePerIssue are nil when the text report omits their line entirely,
// never a map or struct of zeroes standing in for "not applicable".
type statsDocIssues struct {
	Terminal            map[string]int      `json:"terminal"`
	Done                int                 `json:"done"`
	InFlight            int                 `json:"in_flight"`
	FromGitHub          int                 `json:"from_github"`
	MergedAfterPark     int                 `json:"merged_after_park"`
	GitHubNote          string              `json:"github_note,omitempty"`
	ParkReasons         map[string]int      `json:"park_reasons,omitempty"`
	Priced              int                 `json:"priced"`
	RunsPerIssue        *statsDocMeanMedian `json:"runs_per_issue,omitempty"`
	CostPerIssueUSD     *statsDocMeanMedian `json:"cost_per_issue_usd,omitempty"`
	TokensPerIssue      *statsDocMeanMedian `json:"tokens_per_issue,omitempty"`
	TokensPerIssueSplit *tokenSplitDoc      `json:"tokens_per_issue_split,omitempty"`
	ChangePerIssue      *statsDocChange     `json:"change_per_issue,omitempty"`
}

// ReviewsMedian is a pointer, not a plain int with omitempty: hasReviews
// false and a true median of 0 reviews (some issues reviewed, the middle one
// not) are both real states, and omitempty would drop the second exactly
// like the first — dropping a fact the text report still prints as "0
// reviews". ReviewsIssues is the count that median is over, present exactly
// when it is: an issue whose size only GitHub gave has no review count.
type statsDocChange struct {
	AdditionsMedian int  `json:"additions_median"`
	DeletionsMedian int  `json:"deletions_median"`
	FilesMedian     int  `json:"files_median"`
	ReviewsMedian   *int `json:"reviews_median,omitempty"`
	ReviewsIssues   int  `json:"reviews_issues,omitempty"`
	Issues          int  `json:"issues"`
}

type statsDocRuns struct {
	Total        int            `json:"total"`
	Statuses     map[string]int `json:"statuses"`
	Reasons      map[string]int `json:"reasons"`
	Outcomes     map[string]int `json:"outcomes"`
	Turns        int            `json:"turns"`
	ToolUses     int            `json:"tool_uses"`
	Approximated int            `json:"approximated"`
	// RanOn is the text report's `ran on` line: always present, [] only when
	// no run is in scope.
	RanOn []statsDocRanOn `json:"ran_on"`
}

type statsDocCost struct {
	TotalUSD     float64       `json:"total_usd"`
	PerDayUSD    *float64      `json:"per_day_usd,omitempty"`
	Merged       int           `json:"merged"`
	PerMergedUSD *float64      `json:"per_merged_usd,omitempty"`
	Tokens       tokenSplitDoc `json:"tokens"`
	TotalTokens  int64         `json:"total_tokens"`
}

type statsDocLatency struct {
	BlockedOnAnswers statsDocSpans `json:"blocked_on_answers"`
	PRToMerge        statsDocSpans `json:"pr_to_merge"`
}

// statsDocSpans is spanSummary's numbers. MedianSeconds and MaxSeconds are
// nil together when there are no spans in the window — Count 0 already says
// that; a duration nobody measured is not zero seconds.
type statsDocSpans struct {
	Count         int      `json:"count"`
	MedianSeconds *float64 `json:"median_seconds,omitempty"`
	MaxSeconds    *float64 `json:"max_seconds,omitempty"`
}

// statsDocBy is the `-by` breakdown, present only when the flag was given.
// Kind names which one; exactly one of Issues or Groups is populated.
type statsDocBy struct {
	Kind     string             `json:"kind"`
	Issues   []statsDocIssueRow `json:"issues,omitempty"`
	Groups   []statsDocGroupRow `json:"groups,omitempty"`
	Spanning int                `json:"spanning,omitempty"`
	// ModelMoved is the text table's model note, -by tag only: each request
	// inside a tag that ran on more than one model.
	ModelMoved []statsDocTagMove `json:"model_moved,omitempty"`
	// Written is the "Written, by version" table, -by version only.
	Written []statsDocWritten `json:"written,omitempty"`
	// FixedLaterRef is the commit the "fixed later" numbers were traced at;
	// FixedLaterSkipped says why they weren't. Both absent when nothing in
	// scope merged, or stats ran with no checkout to read.
	FixedLaterRef     string `json:"fixed_later_ref,omitempty"`
	FixedLaterSkipped string `json:"fixed_later_skipped,omitempty"`
}

// statsDocFixed is a group's "Fixed later" cell as numbers: Fixed of Of
// merged PRs 30 days old or more needed a fix PR within 30 days. Share is
// absent when Of is 0, the cell's "-".
type statsDocFixed struct {
	Fixed     int      `json:"fixed"`
	Of        int      `json:"of"`
	TooRecent int      `json:"too_recent"`
	Share     *float64 `json:"share,omitempty"`
}

func statsDocFixedFrom(t fixedTally) *statsDocFixed {
	doc := &statsDocFixed{Fixed: t.fixed, Of: t.of, TooRecent: t.recent}
	if t.of > 0 {
		share := float64(t.fixed) / float64(t.of)
		doc.Share = &share
	}
	return doc
}

// statsDocIssueRow is `-by issue`'s row, the typed source issueRows formats
// into table cells. Outcome is the raw record value ("opened_pr", not
// "opened pr") — the documented on-disk vocabulary, and what a script wants
// to compare against.
type statsDocIssueRow struct {
	Repo        string  `json:"repo"`
	Issue       int     `json:"issue"`
	Outcome     string  `json:"outcome"`
	Runs        int     `json:"runs"`
	Questions   int     `json:"questions"`
	CostUSD     float64 `json:"cost_usd"`
	Tokens      int64   `json:"tokens"`
	WallSeconds int64   `json:"wall_seconds"`
	// FixedLater is "fixed", "clean" or "too_recent" for a merged PR the
	// checkout traced, absent otherwise.
	FixedLater string `json:"fixed_later,omitempty"`
}

// statsDocGroupRow is one row of `-by model`, `-by tag`, `-by shift` or
// `-by reason`. FixedLater is absent when nothing was traced.
type statsDocGroupRow struct {
	Name         string         `json:"name"`
	Issues       int            `json:"issues"`
	Merged       int            `json:"merged"`
	Runs         int            `json:"runs"`
	CostUSD      float64        `json:"cost_usd"`
	PerMergedUSD *float64       `json:"per_merged_usd,omitempty"`
	Tokens       int64          `json:"tokens"`
	FixedLater   *statsDocFixed `json:"fixed_later,omitempty"`
}

// statsDocRun is one row of the `-runs` run log — the same ledger runRows
// formats into table cells, kept as numbers.
type statsDocRun struct {
	Started     string  `json:"started,omitempty"`
	Repo        string  `json:"repo"`
	Issue       int     `json:"issue"`
	Reason      string  `json:"reason"`
	Status      string  `json:"status"`
	Outcome     string  `json:"outcome"`
	Provider    string  `json:"provider"`
	Model       string  `json:"model"`
	Effort      string  `json:"effort"`
	Session     string  `json:"session,omitempty"`
	Attempt     int     `json:"attempt"`
	CostUSD     float64 `json:"cost_usd"`
	Tokens      int64   `json:"tokens"`
	WallSeconds int64   `json:"wall_seconds"`
}

// renderStatsJSON writes statsDoc as the whole of stdout: one document, no
// header, no trailing prose, so `polako stats -json | jq` works.
func renderStatsJSON(w io.Writer, ds dataset, issues []*issueStats, summary statsSummary, opt statsOptions) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(statsDocFrom(ds, issues, summary, opt)); err != nil {
		return fmt.Errorf("could not encode the stats report as JSON (%w) — this is a bug in polako; "+
			"dropping -json still gets you the text report", err)
	}
	return nil
}

func statsDocFrom(ds dataset, issues []*issueStats, summary statsSummary, opt statsOptions) statsDoc {
	doc := statsDoc{
		Dir:     ds.dir,
		Scope:   statsDocScopeFrom(summary.source),
		Source:  statsDocSourceFrom(summary.source),
		Issues:  statsDocIssuesFrom(summary.issues),
		Runs:    statsDocRunsFrom(summary.runs),
		Cost:    statsDocCostFrom(summary.cost),
		Latency: statsDocLatencyFrom(summary.latency),
		Epochs:  statsDocEpochsFrom(summary.runs.models),
	}
	doc.Window = statsDocWindowFrom(summary.source)
	doc.Plan = statsDocPlanFrom(summary.plan)
	doc.Written = statsDocWrittenFrom(summary.written)
	if opt.by != "" {
		by := statsDocByFrom(ds, issues, opt.by)
		doc.By = &by
	}
	if opt.runs {
		doc.RunLog = statsDocRunsLogFrom(ds)
	}
	return doc
}

// statsDocWindowFrom reads the resolved bounds sourceSummary already carries
// — reqWindowLine's own typed source, so the text line and this document
// cannot disagree about a figure. nil when -window was not given.
func statsDocWindowFrom(s sourceSummary) *statsDocWindow {
	if s.reqWindow == "" {
		return nil
	}
	elapsed, total := windowElapsed(s.reqFrom, s.reqTo, s.reqNow)
	return &statsDocWindow{
		Kind:             s.reqWindow,
		From:             stamp(s.reqFrom),
		PeriodEnd:        stamp(s.reqTo),
		Anchor:           s.reqAnchor,
		ElapsedSeconds:   elapsed.Seconds(),
		RemainingSeconds: (total - elapsed).Seconds(),
	}
}

// statsDocPlanFrom is planCostSummary's typed twin. nil exactly when
// planCostPairs prints nothing at all — no terminal issue in scope carries a
// usable sample — so the two can never disagree about when there is nothing
// to show.
func statsDocPlanFrom(p planCostSummary) *statsDocPlan {
	if p.n == 0 {
		return nil
	}
	doc := &statsDocPlan{
		MeanPercent:     p.mean,
		MedianPercent:   p.median,
		SampledIssues:   p.n,
		UnsampledIssues: p.unsampled,
	}
	if p.hasCrossCheck {
		pct := p.crossCheckPercent
		doc.CrossCheckPercent = &pct
		doc.CrossCheckWindow = crossCheckWindowLabel(p)
	}
	return doc
}

// statsDocScopeFrom reports SinceSeconds only for an operator-given -since:
// -window reuses sinceFilter internally to drive the same record cutoff, but
// that derived duration is not what -since means to a reader of this field —
// the resolved bounds for -window live in the doc's own Window section.
func statsDocScopeFrom(s sourceSummary) statsDocScope {
	scope := statsDocScope{Repo: s.repoFilter, Shift: s.shift}
	if s.reqWindow == "" && s.sinceFilter > 0 {
		secs := int64(s.sinceFilter.Seconds())
		scope.SinceSeconds = &secs
	}
	return scope
}

func statsDocSourceFrom(s sourceSummary) statsDocSource {
	doc := statsDocSource{
		Files:      s.files,
		Records:    s.records,
		Skipped:    s.skipped,
		Duplicates: s.duplicates,
		Unread:     nonNilSlice(s.unread),
		Repos:      nonNilSlice(s.repos),
	}
	if s.statsRepo != nil {
		doc.StatsRepo = &statsDocRepo{Name: s.statsRepo.name, Files: s.statsRepo.files}
	}
	if !s.windowFrom.IsZero() {
		doc.WindowFrom = stamp(s.windowFrom)
		doc.WindowTo = stamp(s.windowTo)
	}
	return doc
}

func statsDocIssuesFrom(s issuesSummary) statsDocIssues {
	doc := statsDocIssues{
		Terminal:        nonNilMap(s.terminal),
		Done:            s.done,
		InFlight:        s.inFlight,
		FromGitHub:      s.fromGitHub,
		MergedAfterPark: s.afterPark,
		GitHubNote:      s.githubNote,
		Priced:          s.priced,
	}
	if len(s.parkReasons) > 0 {
		doc.ParkReasons = unrecordedKeyed(s.parkReasons)
	}
	if s.change != nil {
		doc.ChangePerIssue = &statsDocChange{
			AdditionsMedian: s.change.addsMedian,
			DeletionsMedian: s.change.delsMedian,
			FilesMedian:     s.change.filesMedian,
			Issues:          s.change.n,
		}
		if s.change.hasReviews {
			reviews := s.change.reviewsMedian
			doc.ChangePerIssue.ReviewsMedian = &reviews
			doc.ChangePerIssue.ReviewsIssues = s.change.reviewsN
		}
	}
	if s.priced == 0 {
		return doc
	}
	doc.RunsPerIssue = &statsDocMeanMedian{Mean: s.runsMean, Median: s.runsMedian}
	doc.CostPerIssueUSD = &statsDocMeanMedian{Mean: s.costMean, Median: s.costMedian}
	doc.TokensPerIssue = &statsDocMeanMedian{Mean: s.tokensMean, Median: float64(s.tokensMedian)}
	split := tokenSplitDocFrom(divideTokens(s.tokensSplitSum, s.tokensSplitN))
	doc.TokensPerIssueSplit = &split
	return doc
}

func statsDocRunsFrom(s runsSummary) statsDocRuns {
	return statsDocRuns{
		Total:        s.total,
		Statuses:     nonNilMap(s.statuses),
		Reasons:      nonNilMap(s.reasons),
		Outcomes:     nonNilMap(s.outcomes),
		Turns:        s.turns,
		ToolUses:     s.tools,
		Approximated: s.approximated,
		RanOn:        statsDocRanOnFrom(s.ranOn),
	}
}

func statsDocCostFrom(s costSummary) statsDocCost {
	doc := statsDocCost{
		TotalUSD:    s.totalUSD,
		Merged:      s.merged,
		Tokens:      tokenSplitDocFrom(s.tokens),
		TotalTokens: s.tokens.total(),
	}
	if days := s.windowTo.Sub(s.windowFrom).Hours() / 24; days >= 1.0/24 {
		perDay := s.totalUSD / days
		doc.PerDayUSD = &perDay
	}
	if s.merged > 0 {
		perMerged := s.totalUSD / float64(s.merged)
		doc.PerMergedUSD = &perMerged
	}
	return doc
}

func statsDocLatencyFrom(s latencySummary) statsDocLatency {
	return statsDocLatency{
		BlockedOnAnswers: statsDocSpansFrom(s.blocked),
		PRToMerge:        statsDocSpansFrom(s.toMerge),
	}
}

func statsDocSpansFrom(spans []time.Duration) statsDocSpans {
	s := summarizeSpans(spans)
	doc := statsDocSpans{Count: s.count}
	if s.count == 0 {
		return doc
	}
	med, max := s.median.Seconds(), s.max.Seconds()
	doc.MedianSeconds, doc.MaxSeconds = &med, &max
	return doc
}

func statsDocByFrom(ds dataset, issues []*issueStats, by string) statsDocBy {
	traced := ds.fixed.read && ds.fixed.skip == ""
	if by == byIssue {
		rows := make([]statsDocIssueRow, 0, len(issues))
		for _, is := range issues {
			rows = append(rows, statsDocIssueRow{
				Repo: is.key.repo, Issue: is.key.issue, Outcome: is.outcome(),
				Runs: len(is.runs), Questions: is.questions(),
				CostUSD: is.cost, Tokens: is.tokens.total(), WallSeconds: is.wallMS / 1000,
				FixedLater: string(is.fate),
			})
		}
		return withFixedLater(statsDocBy{Kind: by, Issues: rows}, ds.fixed, traced)
	}

	groups, order := groupTotals(ds, by)
	merged := mergedIssues(issues)
	rows := make([]statsDocGroupRow, 0, len(order))
	for _, name := range order {
		g := groups[name]
		wins := 0
		for key := range g.issues {
			if merged[key] {
				wins++
			}
		}
		row := statsDocGroupRow{Name: g.name, Issues: len(g.issues), Merged: wins, Runs: g.runs, CostUSD: g.cost, Tokens: g.tokens}
		if wins > 0 {
			perMerged := g.cost / float64(wins)
			row.PerMergedUSD = &perMerged
		}
		if traced {
			row.FixedLater = statsDocFixedFrom(tallyFixed(issues, g.issues))
		}
		rows = append(rows, row)
	}
	doc := statsDocBy{Kind: by, Groups: rows, Spanning: spanningCount(groups, order)}
	if by == byTag {
		doc.ModelMoved = statsDocTagMovesFrom(movedTags(ds))
	}
	if by == byVersion {
		for _, v := range writtenByVersion(ds) {
			for _, row := range statsDocWrittenFrom(v.rows) {
				row.Version = v.version
				doc.Written = append(doc.Written, row)
			}
		}
	}
	return withFixedLater(doc, ds.fixed, traced)
}

func withFixedLater(doc statsDocBy, fl fixedLater, traced bool) statsDocBy {
	if traced {
		doc.FixedLaterRef = fl.tip
	}
	doc.FixedLaterSkipped = fl.skip
	return doc
}

func statsDocRunsLogFrom(ds dataset) []statsDocRun {
	rows := make([]statsDocRun, 0, len(ds.runs))
	for _, r := range ds.runs {
		provider, model, effort := ranOn(r)
		rows = append(rows, statsDocRun{
			Started: r.TS, Repo: r.Repo, Issue: r.Issue, Reason: r.Reason, Status: r.Status,
			Outcome: r.Outcome, Provider: provider, Model: model, Effort: effort, Session: r.Session, Attempt: r.Attempt,
			CostUSD: r.CostUSD, Tokens: r.Tokens.total(), WallSeconds: r.WallMS / 1000,
		})
	}
	return rows
}

// nonNilSlice is statusjson.go's — reused here so both -json documents keep
// the same "empty array, never null" promise without two copies of the helper.

// nonNilMap is nonNilSlice's twin for the breakdown maps: `{}`, never `null`.
func nonNilMap[K comparable, V any](m map[K]V) map[K]V {
	if m == nil {
		return map[K]V{}
	}
	return m
}

// unrecordedKeyed renames the "" key breakdown() treats as "unrecorded" — a
// record written before the field it counts existed — to that word, since ""
// is not a usable JSON object key for a script to look up.
func unrecordedKeyed(counts map[string]int) map[string]int {
	if n, ok := counts[""]; ok {
		out := make(map[string]int, len(counts))
		for k, v := range counts {
			if k != "" {
				out[k] = v
			}
		}
		out["unrecorded"] = n
		return out
	}
	return counts
}
