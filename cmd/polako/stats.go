package main

// `polako stats` reads the run data back. This file is its entry point
// (runStats), the -window glue (statsReport), and the per-issue rollups; the
// typed summary every renderer formats from is statssummary.go, the record
// reader statsrecords.go, the text/JSON/HTML renderers their own files, and
// the shared formatters format.go.
//
// `stats` is one of the run data's three readers, beside proposalPricingLine
// and status's readLastShift — all human-facing rendering. The drain loop
// never opens these files, so telemetry stays telemetry rather than becoming
// state the supervisor depends on. It alone also reads the stats repo, every
// machine's records on GitHub, as more files of the same (statsremote.go), and
// sends it the local records it lacks (statsbackfill.go).
//
// Everything summable — cost per issue, runs per issue, question rounds, the
// human-latency spans — is derived here, at read time, from run records. That
// is what keeps the writing side free of rollup state it would have to carry
// across restarts and would get wrong when it didn't.
//
// One rule that had to be measured rather than reasoned out: a resumed run's
// row is summed like any other. A --resume'd result event reports that
// invocation and not the session it continued — issue #78 against real
// records, #258 by a deliberate resume — so the two halves of a resumed
// session do not overlap and nothing takes a per-session maximum. Reports used to carry a
// footnote hedging on that; they no longer need one.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/scharissis/polako/internal/quality"
)

// The -by groupings. Kept short: JSONL is already jq, DuckDB and spreadsheet
// food, so this command answers the questions worth a flag and leaves the long
// tail to those.
const (
	byIssue   = "issue"
	byModel   = "model"
	byTag     = "tag"
	byShift   = "shift"
	byReason  = "reason"
	byVersion = "version"
	byRepo    = "repo"
)

// byGroups is the whitelist and the order the error message lists them in.
var byGroups = []string{byIssue, byModel, byTag, byShift, byReason, byVersion, byRepo}

// The -window values. Each resolves to a from/periodEnd pair rather than a
// bare cutoff — the calendar boundary is what the header's progress line
// measures against, and what a script (statsDocWindow) wants over "-since
// happened to be 6h19m".
const (
	windowToday   = "today"
	windowWeek    = "week"
	windowMonth   = "month"
	windowSession = "session"
)

// statsWindows is the whitelist and the order the error message lists them
// in, the -window twin of byGroups.
var statsWindows = []string{windowToday, windowWeek, windowMonth, windowSession}

// sessionWindow is the plan's own session length, approximated: see
// resolveWindowBounds's windowSession case.
const sessionWindow = 5 * time.Hour

// shiftLast is the -drain value meaning "whichever drain wrote the newest
// record in scope". It is what makes the flag usable on a drain that is still
// running, without going back to the startup line for its id.
const shiftLast = "last"

// noneGroup labels records carrying no value for the field in hand — an
// untagged run, and every record written before drain ids existed. It is also
// what -drain accepts for that set, so a row of the -by table can be typed
// straight back in.
const noneGroup = "(none)"

// errFlagsReported marks a flag error the flag package has already printed,
// together with the usage text that explains it. Saying it a second time on
// the way out helps nobody.
var errFlagsReported = errors.New("invalid flags")

type statsOptions struct {
	repo   string
	since  time.Duration
	window string
	by     string
	shift  string
	runs   bool
	html   string
	json   bool
	// branchPrefix finds a PR no run recorded by its head branch — the
	// issue-N contract, the same flag status and tidy take.
	branchPrefix string
}

// runStats is the `stats` subcommand: parse its own flags, read the records,
// print one report. now is passed in so -since is testable; rpt is the
// styler stats/status share, TTY-detected on stdout at the dispatch in main.
// errOut is where the "-html" write confirmation goes under -json, so that
// stdout can carry exactly one JSON document and nothing else; in text mode
// the confirmation still goes to out, unchanged.
func runStats(args []string, out, errOut io.Writer, now time.Time, rpt report) error {
	// dir "." is the checkout the -by tables' "Fixed later" column reads.
	cfg := config{dir: ".", claudeBin: "claude", ghBin: "gh", usageTimeout: defaultUsageProbeTimeout}
	return runStatsWith(cfg, args, out, errOut, now, rpt)
}

// runStatsWith is runStats with the binaries it reaches for passed in — the
// seam a test uses to leave gh out (an empty ghBin resolves nothing) or
// point it at the fake.
func runStatsWith(cfg config, args []string, out, errOut io.Writer, now time.Time, rpt report) error {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	fs.SetOutput(out)
	var opt statsOptions
	var metrics string
	fs.StringVar(&metrics, "metrics", "",
		"directory holding the run-data records (default ~/.polako/metrics)")
	fs.StringVar(&cfg.statsRepoSpec, "stats-repo", "", statsRepoHelp)
	fs.StringVar(&opt.repo, "repo", "", "only count records for this repository (owner/name)")
	fs.DurationVar(&opt.since, "since", 0, "only count records newer than this ago (e.g. 168h)")
	fs.StringVar(&opt.window, "window", "",
		"report a calendar-aligned window instead of -since: "+orList(statsWindows))
	fs.StringVar(&opt.shift, "shift", "",
		`only count records from this shift's id, or "`+shiftLast+`" for the newest shift in scope`)
	fs.StringVar(&opt.by, "by", "", "also break the numbers down by "+orList(byGroups))
	// No backquotes in this text: the flag package reads the first backquoted
	// word as the argument's name, and a bool flag has no argument to name.
	fs.BoolVar(&opt.runs, "runs", false,
		"also list the individual runs, with the session id that reopens each one")
	fs.StringVar(&opt.html, "html", "",
		"also write the report to this `path`, as one self-contained HTML file")
	fs.BoolVar(&opt.json, "json", false,
		"print one JSON document to stdout instead of the text report — see docs/run-data.md for the schema")
	fs.StringVar(&opt.branchPrefix, "branch-prefix", "issue-",
		"branch name prefix the skill uses — how a PR no run recorded is matched back to its issue")
	fs.Usage = verbUsageFunc(fs, "stats")
	// The same environment defaults the drain honours, which is what lets one
	// POLAKO_METRICS point both halves at the same directory.
	if err := applyEnvDefaults(fs); err != nil {
		return err
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil // -h is how a person finds the flags, not a failure
		}
		return errFlagsReported
	}
	if rest := fs.Args(); len(rest) > 0 {
		return fmt.Errorf("unexpected argument %q — stats takes flags only", rest[0])
	}
	if opt.since < 0 {
		// Silently ignoring it would report all of time to someone who asked
		// for a window, with no line in the output to correct them.
		return fmt.Errorf("-since %s is negative — it is how far back to look, e.g. -since 168h", opt.since)
	}
	// flagWasSet rather than a zero check: -since 0s is a real (if odd)
	// explicit value, and only an explicit -since should collide with an
	// explicit -window. Neither silently wins over the other.
	sinceSet, windowSet := flagWasSet(fs, "since"), flagWasSet(fs, "window")
	if sinceSet && windowSet {
		return fmt.Errorf("-since and -window both name a window to report — pass one, not both")
	}
	// An explicit argument beats a POLAKO_SINCE/POLAKO_WINDOW default the
	// same way applyEnvDefaults already promises for every flag on its own
	// — but that promise is per-flag, so it says nothing about the other
	// flag in this pair. Without this, an explicit -since with no -window
	// argument would still be silently overridden below by a -window
	// picked up from the environment, and "arguments win" would be false
	// for exactly the one flag pair that checks it.
	if sinceSet {
		opt.window = ""
	} else if windowSet {
		opt.since = 0
	}
	opt.window = strings.TrimSpace(opt.window)
	if opt.window != "" && !slices.Contains(statsWindows, opt.window) {
		return fmt.Errorf("-window %q: choose one of %s", opt.window, orList(statsWindows))
	}
	if opt.by != "" && !slices.Contains(byGroups, opt.by) {
		return fmt.Errorf("-by %q: choose one of %s", opt.by, orList(byGroups))
	}
	opt.shift = strings.TrimSpace(opt.shift)
	opt.html = strings.TrimSpace(opt.html)
	cfg.branchPrefix = opt.branchPrefix

	dir, err := statsDir(metrics)
	if err != nil {
		return err
	}
	// context.Background() rather than a param this function would have to
	// grow: the five things here that reach outside the process,
	// resolveStatsRepo, readStatsRepo, probeUsage, resolveFromGitHub and
	// backfillStats, are best-effort and bounded by their own timeouts, so
	// nothing downstream needs external cancellation the way a long-running
	// drain does. With no handler, Ctrl+C ends stats on the
	// spot, so endReport's "interrupted" line never prints for it.
	ctx := context.Background()
	cfg.statsRepo, _ = resolveStatsRepo(ctx, cfg, cfg.statsRepoSpec)
	ds, issues, summary, err := statsReport(ctx, cfg, opt, dir, now)
	if err != nil {
		return err
	}

	// The confirmation below moves to errOut under -json, so stdout carries
	// exactly the one document a script piping it into jq expects — never in
	// text mode, where it is part of the same report as everything above it.
	confirm := out
	if opt.json {
		if err := renderStatsJSON(out, ds, issues, summary, opt); err != nil {
			return err
		}
		confirm = errOut
	} else {
		render(out, rpt, ds, issues, summary, opt)
	}
	// A second view of the report just printed, never a replacement for it: an
	// operator who asked for a file still wants to see what went into it, and a
	// command that printed nothing would look like one that did nothing.
	if opt.html != "" {
		if err := writeHTMLReport(opt.html, ds, issues, summary, opt, now); err != nil {
			return err
		}
		fmt.Fprintf(confirm, "\nWrote the HTML report to %s\n", opt.html)
	}
	// Last, so a slow upload never holds the report back. A typed -metrics can
	// be a folder of other people's records, which aren't this operator's to
	// send; POLAKO_METRICS is where this machine's own shifts write.
	if ds.statsRepo != nil && !flagWasSet(fs, "metrics") {
		if sent := backfillStats(ctx, cfg, dir, ds.statsRepo); sent > 0 {
			fmt.Fprintf(confirm, "\nSent %s to %s\n", plural(sent, "record"), ds.statsRepo.name)
		}
	}
	return nil
}

// statsReport is runStats's testable core: resolve -window (probing the
// plan's own usage when it might answer either the week anchor or the
// plan-cost cross-check below), load the records it resolved to, the stats
// repo's beside the local ones, and build
// the one summary every renderer — text, -json, -html — formats from. Split
// out so a test can hand it a cfg whose claudeBin points at a fake CLI, the
// same seam readStatus already gives status's own tests.
func statsReport(ctx context.Context, cfg config, opt statsOptions, dir string, now time.Time) (dataset, []*issueStats, statsSummary, error) {
	sources, err := localSources(dir)
	if err != nil {
		return dataset{}, nil, statsSummary{}, err
	}
	// After the local files, so the duplicates counted are the repo's copies.
	remote, remoteRead := readStatsRepo(ctx, cfg)
	sources = append(sources, remote...)

	var bounds windowBounds
	var probe *usageSnapshot
	if opt.window != "" {
		bounds, probe, err = resolveWindowBounds(ctx, cfg, opt, sources, now)
		if err != nil {
			return dataset{}, nil, statsSummary{}, err
		}
		// Reuses the existing -since cutoff machinery in loadRecords rather
		// than teaching it a second kind of bound: since = now - from is the
		// exact inverse of the cutoff computation there (cutoff = now -
		// since), so this round-trips to the same instant regardless of DST
		// — time.Time subtraction and addition both work in absolute time,
		// never wall-clock arithmetic.
		opt.since = now.Sub(bounds.from)
	}

	ds := loadRecords(sources, opt, now)
	ds.dir = dir
	if remoteRead {
		ds.statsRepo = &statsRepoRead{name: cfg.statsRepo, files: len(remote), sources: remote}
	}
	issues := rollUpIssues(ds)
	// -shift reports that shift's verdict, not the issue's fate: another
	// shift's terminal record was filtered out on purpose, and asking GitHub
	// would fill it back in — counting one merge under both shifts.
	var resolution prResolution
	if opt.shift == "" {
		resolution = resolveFromGitHub(ctx, cfg, issues)
	}
	// After the resolution, which is what turns a PR GitHub merged into a
	// merged issue. Only behind -by or -html: the blame is the slow part,
	// and only their tables show it.
	if opt.by != "" || opt.html != "" {
		ds.fixed = readFixedLater(ctx, cfg, issues)
	}

	// The plan-cost cross-check needs the same probe attribution -window
	// week may already have fetched above, reused here rather than asked
	// twice; failing that, one attempt iff there is a sample this report
	// would otherwise show with no cross-check at all. -window week always
	// attempts probeUsage once in resolveWindowBounds above regardless of
	// whether it succeeds, so probe == nil there means "already tried and
	// failed," not "never asked" — a second attempt against the same
	// unreachable CLI would only double the cost, never the odds.
	if probe == nil && opt.window != windowWeek && issuesHaveUsageSamples(issues) {
		if snap, ok := probeUsage(ctx, cfg); ok {
			probe = &snap
		}
	}

	summary := buildStatsSummary(ds, issues, opt, now, bounds, probe)
	summary.issues.fromGitHub, summary.issues.githubNote = resolution.resolved, resolution.note()
	summary.issues.afterPark = resolution.afterPark
	return ds, issues, summary, nil
}

// windowBounds is what -window resolved to: the span used to filter records
// (from) and the calendar period a progress line is measured against
// (periodEnd) — always in the future relative to from, even when now has
// already passed it (a session block that ended is still worth showing as a
// completed period).
type windowBounds struct {
	from, periodEnd time.Time
	// anchor names how the window picked its start, for the header line and
	// -json's window.anchor. Empty for today and month, whose start is
	// simply the top of the calendar unit and needs no explanation.
	anchor string
}

// --- records ---

type issueKey struct {
	repo  string
	issue int
}

// dataset is everything the reader kept, after filtering.
type dataset struct {
	dir        string
	runs       []runRecord
	issues     []issueRecord // deduped latest-wins by (repo, issue)
	files      int
	skipped    int      // lines that were not usable JSON — a torn tail, or junk
	duplicates int      // lines an earlier file already held, byte for byte
	unread     []string // files that could not be opened at all
	// written is every count of what a run wrote for a person to read, from
	// the kinds above and the design, plan and health ones (statswritten.go).
	written []writtenRecord
	// statsRepo is the stats repo's share of files, nil when none was read.
	// Set by statsReport, as fixed is.
	statsRepo *statsRepoRead
	// drain is what -drain resolved to: an id, noneGroup for the records
	// written before ids existed, or empty when the flag was not given. The
	// report names this rather than what was typed, so a "last" run says which
	// drain it turned out to cover.
	shift string
	// fixed is what the -by tables' "Fixed later" column read from git. Set
	// by statsReport, not the reader: it is the checkout's, not the records'.
	fixed fixedLater
}

// statsRepoRead is a stats repo that was read, and how many record files it
// held: 0 for one with no uploads yet.
type statsRepoRead struct {
	name    string
	files   int
	sources []recordSource // for backfillStats, to tell what the repo lacks
}

// enriched reports whether GitHub's answer about the PR reached this record.
// Records written before the enrichment existed carry none, and neither does
// one whose lookup failed, so every number derived from it counts its own
// issues rather than assuming zeros.
func (r issueRecord) enriched() bool {
	return r.ChangedFiles > 0 || r.Additions > 0 || r.Deletions > 0 || r.PROpened != ""
}

// hasUsageSamples reports whether the usage gate's two week-usage samples
// reached this record — the same "either field nonzero" heuristic enriched
// uses above, and for the same reason: 0 and "never sampled" are
// indistinguishable on the wire (WeekUsageAtPickup/WeekUsageAtTerminal's own
// doc comment in metrics.go names this trade), so a record genuinely
// sampled at exactly 0% on both readings reads as unsampled too. That is the
// safe direction — it undercounts the plan-cost line's sample size rather
// than ever averaging in a delta that was never actually measured.
func (r issueRecord) hasUsageSamples() bool {
	return r.WeekUsageAtPickup > 0 || r.WeekUsageAtTerminal > 0
}

// endOf is when a run stopped, falling back to when it started: a record
// written by a path that never learned an end time is still worth a span.
func endOf(r runRecord) time.Time {
	if t := recTime(r.Ended); !t.IsZero() {
		return t
	}
	return recTime(r.TS)
}

// --- per-issue rollups, derived at read time ---

type issueStats struct {
	key      issueKey
	runs     []runRecord // timestamp order
	terminal *issueRecord
	// resolved marks a terminal synthesized from GitHub's answer rather
	// than read from a record — see resolveFromGitHub.
	resolved bool
	cost     float64
	tokens   tokenCounts
	wallMS   int64
	// park is the needs_human record a resolved merge overturned, nil for
	// any other issue. See written.
	park *issueRecord
	// fate is what became of its merged PR, "" until readFixedLater traced it.
	fate quality.Fate
}

func (is *issueStats) questions() int {
	n := 0
	for _, r := range is.runs {
		if r.Outcome == outcomeQuestions {
			n++
		}
	}
	return n
}

func (is *issueStats) outcome() string {
	if is.terminal == nil {
		return inFlight
	}
	return is.terminal.Outcome
}

// written is the terminal record a drain wrote for this issue, nil when none
// did. Everything read off a record's own fields — park reason, usage
// samples, and PR size where the drain got one — reads this, so GitHub's
// answer changes an issue's outcome and fills in only the size no drain
// recorded: an overturned park still counts as a park, and keeps the
// samples its drain took. See changeRecord.
func (is *issueStats) written() *issueRecord {
	switch {
	case is.park != nil:
		return is.park
	case is.resolved:
		return nil
	}
	return is.terminal
}

// changeRecord is the record an issue's PR size is read from: the one a
// drain wrote, when its lookup got an answer, else the one resolveFromGitHub
// synthesized. Only the first carries a review count — on the second, 0
// means "not asked", not "not reviewed".
func (is *issueStats) changeRecord() (rec *issueRecord, reviewed bool) {
	if w := is.written(); w != nil && w.enriched() {
		return w, true
	}
	if is.resolved && is.terminal.enriched() {
		return is.terminal, false
	}
	return nil, false
}

// rollUpIssues folds runs and terminal records into one entry per issue. An
// issue can appear with no runs (its runs fell outside the window) or with no
// terminal record (still in flight); both are real states worth showing.
func rollUpIssues(ds dataset) []*issueStats {
	index := map[issueKey]*issueStats{}
	get := func(key issueKey) *issueStats {
		if is, ok := index[key]; ok {
			return is
		}
		is := &issueStats{key: key}
		index[key] = is
		return is
	}
	for _, r := range ds.runs {
		// Issue 0 is a run on no issue — the Dependabot pass's fix run. Its
		// cost stays in the run totals; rolled up, it would read as one issue
		// that never settles, and stats would ask GitHub about branch issue-0.
		if r.Issue == 0 {
			continue
		}
		is := get(issueKey{r.Repo, r.Issue})
		is.runs = append(is.runs, r) // ds.runs is already in timestamp order
		is.cost += r.CostUSD
		is.tokens.addCounts(r.Tokens)
		is.wallMS += r.WallMS
	}
	for i := range ds.issues {
		is := get(issueKey{ds.issues[i].Repo, ds.issues[i].Issue})
		// A hand-over ends one shift's part, not the issue. Once someone has
		// worked it since, it's theirs, and in flight until their own record
		// or GitHub says how it ended.
		if n := len(is.runs); ds.issues[i].Outcome == issueHandedOff && n > 0 &&
			recTime(is.runs[n-1].TS).After(recTime(ds.issues[i].TS)) {
			continue
		}
		is.terminal = &ds.issues[i]
	}
	out := make([]*issueStats, 0, len(index))
	for _, is := range index {
		out = append(out, is)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].key.repo != out[j].key.repo {
			return out[i].key.repo < out[j].key.repo
		}
		return out[i].key.issue < out[j].key.issue
	})
	return out
}

// answerSpans is how long each round of questions waited for a human: from the
// run that posted them to the run that folded the reply back in. A run can do
// both — answer one round and ask another — so the close and the open are
// checked separately, in that order.
func answerSpans(is *issueStats) []time.Duration {
	var spans []time.Duration
	var asked time.Time
	for _, r := range is.runs {
		if r.Reason == reasonAnswers && !asked.IsZero() {
			if d := recTime(r.TS).Sub(asked); d > 0 {
				spans = append(spans, d)
			}
			asked = time.Time{}
		}
		if r.Outcome == outcomeQuestions {
			asked = endOf(r)
		}
	}
	return spans
}

// mergeSpan is PR-open-to-merge. Reported, but confounded by human
// availability in a way time-to-PR is not: nobody merges at 3am.
func mergeSpan(is *issueStats) (time.Duration, bool) {
	if is.terminal == nil || is.terminal.Outcome != issueMerged {
		return 0, false
	}
	// GitHub's own timestamps when the enrichment got them: they measure the
	// PR rather than the runs around it, and they are there even when the run
	// that opened it fell outside the window — or belonged to another drain,
	// on another machine.
	if opened, merged := recTime(is.terminal.PROpened), recTime(is.terminal.PRMerged); !opened.IsZero() && !merged.IsZero() {
		if d := merged.Sub(opened); d > 0 {
			return d, true
		}
	}
	var opened time.Time
	for _, r := range is.runs {
		if r.Outcome != outcomeOpenedPR {
			continue
		}
		if is.terminal.PR != 0 && r.PR != 0 && r.PR != is.terminal.PR {
			continue // a different PR for the same issue: an earlier, abandoned one
		}
		if t := endOf(r); !t.IsZero() && (opened.IsZero() || t.Before(opened)) {
			opened = t
		}
	}
	if opened.IsZero() {
		return 0, false
	}
	if d := recTime(is.terminal.TS).Sub(opened); d > 0 {
		return d, true
	}
	return 0, false
}
