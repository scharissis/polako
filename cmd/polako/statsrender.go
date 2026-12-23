package main

// The text report: `polako stats` with neither -json nor -html. Everything
// here turns a statsSummary (stats.go), and the dataset/[]*issueStats behind
// it, into aligned prose and tables on an io.Writer. It is one of three
// renderers over that same summary — statsjson.go and statshtml.go are the
// others — and like them it only formats: every figure is computed once in
// stats.go, so two renderers can differ on layout but never on a number.
//
// Split out of stats.go (issue #149's accretion debt) as verbatim movement;
// nothing here changed, since it is the same package.

import (
	"fmt"
	"io"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func render(w io.Writer, rpt report, ds dataset, issues []*issueStats, summary statsSummary, opt statsOptions) {
	if len(ds.runs) == 0 && len(ds.issues) == 0 {
		where := ds.dir
		if ds.statsRepo != nil {
			where += " or " + ds.statsRepo.name
		}
		fmt.Fprintf(w, "No run data in %s%s\n", where, scopeSuffix(opt, ds))
		if len(ds.unread) > 0 {
			fmt.Fprintf(w, "%s there could not be opened: %s\n",
				plural(len(ds.unread), "file"), strings.Join(ds.unread, ", "))
		} else if ds.files == 0 {
			fmt.Fprintln(w, "A work run records there automatically, unless it was run with -metrics off.")
		}
		// Only plan, health or design ran here: what they wrote is all there is.
		printPairs(w, rpt, "Written", writtenPairs(summary.written))
		printWrittenByVersion(w, rpt, ds, opt)
		return
	}

	fmt.Fprintf(w, "%s\n", rpt.bold(fmt.Sprintf("Run data from %s", ds.dir)))
	printPairs(w, rpt, "", sourcePairs(summary.source))
	printPairs(w, rpt, "Issues", issuePairs(summary.issues, summary.plan))
	printPairs(w, rpt, "Runs", runPairs(summary.runs))
	printPairs(w, rpt, "Cost", costPairs(summary.cost))
	printPairs(w, rpt, "Human latency", latencyPairs(summary.latency))
	printPairs(w, rpt, "Written", writtenPairs(summary.written))

	switch opt.by {
	case byIssue:
		printIssueTable(w, rpt, ds, issues)
	case byModel, byTag, byShift, byReason, byVersion, byRepo:
		printGroupTable(w, rpt, ds, issues, opt.by)
		printWrittenByVersion(w, rpt, ds, opt)
	}
	// Last, because it is the rawest view of the same rows every summary above
	// it was derived from.
	if opt.runs {
		printRunTable(w, rpt, ds)
	}
}

func printWrittenByVersion(w io.Writer, rpt report, ds dataset, opt statsOptions) {
	if rows := writtenVersionRows(ds); opt.by == byVersion && len(rows) > 0 {
		printTable(w, rpt, writtenVersionTitle, writtenVersionHeader, rows, writtenVersionLeft)
	}
}

func scopeSuffix(opt statsOptions, ds dataset) string {
	var parts []string
	if opt.repo != "" {
		parts = append(parts, "for "+opt.repo)
	}
	switch {
	case opt.window != "":
		// The header's own "window" line already gives the resolved bounds
		// and the progress through them; naming the window here too, without
		// repeating either, is what lets a report get to "filtered" without
		// backtracking to work out that -window is why.
		parts = append(parts, "for "+opt.window)
	case opt.since > 0:
		parts = append(parts, "in the last "+dur(opt.since))
	}
	// The resolved id, never the literal "last": a report that names the drain
	// it covered is one that still means the same thing tomorrow.
	if opt.shift != "" {
		parts = append(parts, "from shift "+ds.shift)
	}
	if len(parts) == 0 {
		return ""
	}
	return " " + strings.Join(parts, " ")
}

func sourcePairs(s sourceSummary) [][2]string {
	files := plural(s.files, "file")
	if s.statsRepo != nil {
		files += fmt.Sprintf(" (%d from %s)", s.statsRepo.files, s.statsRepo.name)
	}
	files += ", " + plural(s.records, "record")
	var skips []string
	if s.skipped > 0 {
		skips = append(skips, plural(s.skipped, "unreadable line")+" skipped")
	}
	if s.duplicates > 0 {
		skips = append(skips, plural(s.duplicates, "duplicate line")+" skipped")
	}
	if len(skips) > 0 {
		files += " (" + strings.Join(skips, ", ") + ")"
	}
	pairs := [][2]string{{"Read", files}}
	if len(s.unread) > 0 {
		pairs = append(pairs, [2]string{"Could not open",
			fmt.Sprintf("%s — %s", plural(len(s.unread), "file"), strings.Join(s.unread, ", "))})
	}
	switch {
	case s.reqWindow != "":
		pairs = append(pairs, [2]string{"Window", reqWindowLine(s)})
	case !s.windowFrom.IsZero():
		span := ""
		if d := s.windowTo.Sub(s.windowFrom); d > 0 {
			span = fmt.Sprintf(" (%s)", dur(d))
		}
		pairs = append(pairs, [2]string{"Window", fmt.Sprintf("%s → %s%s", stamp(s.windowFrom), stamp(s.windowTo), span)})
	}
	if s.scope != "" {
		pairs = append(pairs, [2]string{"Filtered", s.scope})
	}
	if len(s.repos) > 1 {
		pairs = append(pairs, [2]string{"Repos", strings.Join(s.repos, ", ")})
	}
	return pairs
}

// windowElapsed is the clamp both reqWindowLine (text) and
// statsDocWindowFrom (-json) apply to how far now falls into a resolved
// window — never negative (a window that hasn't started), never past the
// end (one already over) — computed once so the two renderers cannot drift
// apart on the rule.
func windowElapsed(from, to, now time.Time) (elapsed, total time.Duration) {
	total = to.Sub(from)
	elapsed = min(max(now.Sub(from), 0), total)
	return elapsed, total
}

// reqWindowLine renders the resolved -window bounds and how far through the
// window now falls: the progress a fixed -since has no equivalent of, since
// a calendar window has a known end and -since does not.
func reqWindowLine(s sourceSummary) string {
	elapsed, total := windowElapsed(s.reqFrom, s.reqTo, s.reqNow)
	remaining := total - elapsed
	label := s.reqWindow
	if s.reqAnchor != "" {
		label += " — anchor: " + s.reqAnchor
	}
	return fmt.Sprintf("%s → %s (%s; %s elapsed, %s left, %s through)",
		stamp(s.reqFrom), stamp(s.reqTo), label, dur(elapsed), dur(remaining),
		percent(int(elapsed.Seconds()), int(total.Seconds())))
}

func issuePairs(s issuesSummary, plan planCostSummary) [][2]string {
	if s.done == 0 {
		pairs := [][2]string{{"Terminal", "None yet — every issue in this window is still in flight"},
			{"In flight", strconv.Itoa(s.inFlight)}}
		return appendGitHubNote(pairs, s)
	}
	// The merge rate leads, with its percentage attached: it is the headline
	// number, and "merged 3, needs human 1" buries it in a list. Merges that
	// overturned a park say so beside it: they left needs human, and the
	// park rate is still worth reading off this line.
	merged := s.terminal[issueMerged]
	rate := percent(merged, s.done)
	if s.afterPark > 0 {
		rate += fmt.Sprintf(", %d after a park", s.afterPark)
	}
	terminal := fmt.Sprintf("%d — merged %d (%s)", s.done, merged, rate)
	rest := maps.Clone(s.terminal)
	delete(rest, issueMerged)
	if other := breakdown(rest, issueOutcomeOrder); other != "none" {
		terminal += ", " + other
	}
	// Said on the line itself, so nobody reads an outcome GitHub supplied as
	// one a drain recorded — see resolveFromGitHub.
	if s.fromGitHub > 0 {
		terminal += fmt.Sprintf(" (%d from GitHub)", s.fromGitHub)
	}

	pairs := [][2]string{{"Terminal", terminal}}
	// Every park, "needs human" above and any merged since — the most
	// actionable ranking in the report, because it says which half of the
	// tool the next change belongs in, and a park a human finished still
	// says it. Absent when nothing was parked, rather than a line of zeroes.
	if len(s.parkReasons) > 0 {
		pairs = append(pairs, [2]string{"Park reasons", breakdown(s.parkReasons, parkReasonOrder)})
	}
	pairs = appendGitHubNote(append(pairs, [2]string{"In flight", strconv.Itoa(s.inFlight)}), s)

	change := changePairsFrom(s.change)
	planPairs := planCostPairs(plan)
	if s.priced == 0 {
		pairs = append(pairs, [2]string{"Per issue",
			"Nothing to price — no terminal issue has runs in this window"})
		return append(append(pairs, change...), planPairs...)
	}

	// Say what the averages are over whenever that is not every terminal
	// issue, so a shrunken denominator can never pass for a cheap batch.
	over := ""
	if s.priced != s.done {
		over = fmt.Sprintf(" (over the %d with runs in this window)", s.priced)
	}
	pairs = append(pairs,
		// Mean and median both, because one pathological issue drags a mean
		// somewhere no real issue has ever been.
		[2]string{"Runs per issue", fmt.Sprintf("%s mean, %s median%s",
			trimZero(s.runsMean), trimZero(s.runsMedian), over)},
		[2]string{"Cost per issue", fmt.Sprintf("%s mean, %s median%s",
			usd(s.costMean), usd(s.costMedian), over)},
		[2]string{"Tokens per issue", fmt.Sprintf("%s mean, %s median (%s)",
			count(int64(s.tokensMean)), count(s.tokensMedian), split(s.tokensSplitSum, s.tokensSplitN))},
	)
	return append(append(pairs, change...), planPairs...)
}

// appendGitHubNote adds the line saying which repositories' in-flight and
// parked issues GitHub couldn't settle, right under the count it qualifies.
func appendGitHubNote(pairs [][2]string, s issuesSummary) [][2]string {
	if s.githubNote == "" {
		return pairs
	}
	return append(pairs, [2]string{"Note", s.githubNote})
}

// changePairsFrom formats what the work actually changed, from a
// *changeSummary built over the terminal issues carrying GitHub's answer
// about their PR — every issue that ended with a PR, abandoned ones
// included, which is the same set the lines above it count. nil means no
// terminal issue carries one, and there is nothing to print.
func changePairsFrom(c *changeSummary) [][2]string {
	if c == nil {
		return nil
	}
	line := fmt.Sprintf("+%d -%d across %s", c.addsMedian, c.delsMedian, plural(c.filesMedian, "file"))
	over := "medians over " + plural(c.n, "issue") + " with PR data"
	if c.hasReviews {
		line += ", " + plural(c.reviewsMedian, "review")
		// An issue whose size only GitHub gave has no review count, so the
		// review median can sit over fewer issues than the rest.
		if c.reviewsN != c.n {
			over += fmt.Sprintf(", reviews over %d", c.reviewsN)
		}
	}
	return [][2]string{{"Change per issue", fmt.Sprintf("%s (%s)", line, over)}}
}

// planCostPairs is the "plan cost per issue" line — absent entirely when no
// terminal issue in scope has a usable sample, exactly the treatment
// changePairsFrom already gives an empty "change per issue" (nil, not a line
// of zeroes standing in for "never measured"). When some but not all do, it
// names how many were left out, the same "(medians over N issues with PR
// data)" convention changePairsFrom uses for the same situation.
func planCostPairs(p planCostSummary) [][2]string {
	if p.n == 0 {
		return nil
	}
	line := fmt.Sprintf("%s mean, %s median of a week", pct1(p.mean), pct1(p.median))
	if p.median > 0 {
		line += fmt.Sprintf(" — about %d issues to a full week", int(math.Round(100/p.median)))
	}
	note := "upper bound: counts everything the account did meanwhile, not just this issue"
	if p.hasCrossCheck {
		note += fmt.Sprintf("; polako's own share was %d%% of the last %s", p.crossCheckPercent, crossCheckWindowLabel(p))
	}
	line += " (" + note + ")"
	if p.unsampled > 0 {
		line += fmt.Sprintf(" (%s of %s had no usable reading)", plural(p.unsampled, "issue"), plural(p.n+p.unsampled, "issue"))
	}
	return [][2]string{{"Plan cost per issue", line}}
}

// crossCheckWindowLabel names the probe attribution's own window ("24h"),
// falling back to a description when the CLI reported none — one fallback
// string, shared by the text line above and the HTML card (statshtml.go),
// rather than two independently-worded copies.
func crossCheckWindowLabel(p planCostSummary) string {
	if p.crossCheckWindow != "" {
		return p.crossCheckWindow
	}
	return "reported window"
}

func runPairs(s runsSummary) [][2]string {
	pairs := [][2]string{
		{"Total", fmt.Sprintf("%d — %s", s.total,
			breakdown(s.statuses, runStatusOrder))},
		{"Reasons", breakdown(s.reasons, []string{reasonImplement, reasonResume, reasonUnfinished,
			reasonAnswers, reasonRemediate, reasonChecks, reasonReview, reasonComment})},
		{"Outcomes", breakdown(s.outcomes, []string{outcomeOpenedPR, outcomeClosedIssue, outcomeQuestions, outcomeNothing, outcomeUnknown})},
		{"Work", fmt.Sprintf("%s, %s", plural(s.turns, "turn"), plural(s.tools, "tool use"))},
	}
	if s.approximated > 0 {
		// Crash, stall and interrupt never emit a result event. Their numbers
		// are the tally seen streaming past, and undercount by construction.
		pairs = append(pairs, [2]string{"Approximated",
			fmt.Sprintf("%d of %d runs priced from the streamed tally, not a result event",
				s.approximated, s.total)})
	}
	pairs = append(pairs, [2]string{"Ran on", ranOnLine(s.ranOn)})
	if len(s.models) > 0 {
		pairs = append(pairs, [2]string{"Models", modelsLine(s.models)})
	}
	return pairs
}

func costPairs(s costSummary) [][2]string {
	spend := usd(s.totalUSD)
	if days := s.windowTo.Sub(s.windowFrom).Hours() / 24; days >= 1.0/24 {
		spend += fmt.Sprintf(" over %s (%s/day)", dur(s.windowTo.Sub(s.windowFrom)), usd(s.totalUSD/days))
	}
	pairs := [][2]string{{"Total", spend}}
	if s.merged > 0 {
		// Everything spent in the window over what shipped from it — failed
		// runs included, because they are part of what a merged PR costs.
		pairs = append(pairs, [2]string{"Per merged PR",
			fmt.Sprintf("%s across %s", usd(s.totalUSD/float64(s.merged)), plural(s.merged, "merge"))})
	}
	pairs = append(pairs, [2]string{"Tokens", fmt.Sprintf("%s (%s)", count(s.tokens.total()), split(s.tokens, 1))})
	return pairs
}

func latencyPairs(s latencySummary) [][2]string {
	return [][2]string{
		{"Blocked on answers", spanSummary(s.blocked)},
		{"PR open to merge", spanSummary(s.toMerge) + confounded(s.toMerge)},
	}
}

func confounded(spans []time.Duration) string {
	if len(spans) == 0 {
		return ""
	}
	return " (human availability, not the tool)"
}

// --- tables ---

// issueHeader and issueRows are split out from the printing so the HTML report
// can lay out the very same cells. Two renderers deriving the same table twice
// is two chances to disagree about what a column means.
var issueHeader = []string{"Issue", "Outcome", "Runs", "Questions", "Cost", "Tokens", "Wall", "Fixed later"}

// issueLeft is how many of issueHeader's columns are names rather than numbers.
const issueLeft = 2

func issueRows(issues []*issueStats) [][]string {
	rows := make([][]string, 0, len(issues))
	for _, is := range issues {
		rows = append(rows, []string{
			fmt.Sprintf("%s#%d", is.key.repo, is.key.issue),
			label(is.outcome()),
			strconv.Itoa(len(is.runs)),
			strconv.Itoa(is.questions()),
			usd(is.cost),
			count(is.tokens.total()),
			dur(time.Duration(is.wallMS) * time.Millisecond),
			fateCell(is.fate),
		})
	}
	return rows
}

func printIssueTable(w io.Writer, rpt report, ds dataset, issues []*issueStats) {
	printTable(w, rpt, "By issue", issueHeader, issueRows(issues), issueLeft)
	if note := ds.fixed.note(); note != "" {
		fmt.Fprintf(w, "  %s\n", note)
	}
}

// noValue fills a table cell a record has nothing for — most often the session
// id, which older records carry none of and neither does a run that died before
// the CLI announced itself. A blank cell in a column of ids reads as a
// rendering bug rather than as a run there is nothing to reopen.
const noValue = "—"

// started renders a record's timestamp in the same self-describing UTC form
// the window line uses. A value that will not parse is shown as it was written
// rather than as the zero time, which would date a real run to year 1.
func started(ts string) string {
	if t := recTime(ts); !t.IsZero() {
		return stamp(t)
	}
	if ts == "" {
		return noValue
	}
	return ts
}

// printRunTable lists the runs themselves, newest last. Everything else in the
// report is a rollup; this is the ledger they were computed from, and its last
// text column is the handle that turns a row back into the whole transcript:
// `claude --resume <session>`.
//
// ds.runs arrives filtered by -repo, -since and -shift and already in
// timestamp order, so the table composes with every filter without asking.
//
// The title is "run log" rather than "runs" because the summary section above
// already owns that word, and a report with two sections of one name is one
// nobody can talk about.
// The nine text columns lead so that the numbers all right-align together — and
// so that a session of "—" sits at the left of its column rather than a UUID's
// width away from the row it belongs to.
var runHeader = []string{"Started", "Issue", "Reason", "Status", "Outcome", "Provider", "Model", "Effort",
	"Session", "Attempt", "Cost", "Tokens", "Wall"}

const runLeft = 9

func runRows(ds dataset) [][]string {
	rows := make([][]string, 0, len(ds.runs))
	for _, r := range ds.runs {
		session := r.Session
		if session == "" {
			session = noValue
		}
		provider, model, effort := ranOn(r)
		rows = append(rows, []string{
			started(r.TS),
			fmt.Sprintf("%s#%d", r.Repo, r.Issue),
			label(r.Reason),
			r.Status,
			label(r.Outcome),
			provider,
			model,
			effort,
			session,
			strconv.Itoa(r.Attempt),
			usd(r.CostUSD),
			count(r.Tokens.total()),
			dur(time.Duration(r.WallMS) * time.Millisecond),
		})
	}
	return rows
}

func printRunTable(w io.Writer, rpt report, ds dataset) {
	if len(ds.runs) == 0 {
		// Reached when a window kept issue records but clipped every run away.
		fmt.Fprintf(w, "\n%s\n  (No runs in this window)\n", rpt.bold("Run log"))
		return
	}
	printTable(w, rpt, "Run log", runHeader, runRows(ds), runLeft)
}

// --- plain aligned text ---

func printPairs(w io.Writer, rpt report, title string, pairs [][2]string) {
	if len(pairs) == 0 {
		return
	}
	if title != "" {
		fmt.Fprintf(w, "\n%s\n", title)
	}
	width := pairWidth(pairs)
	for _, p := range pairs {
		// Padded first, styled after: wrapping ANSI codes around the label
		// before %-*s pads it would make the escape bytes count toward the
		// width and misalign every row behind it.
		label := rpt.cell(fmt.Sprintf("%-*s", width, p[0]))
		fmt.Fprintf(w, "  %s  %s\n", label, rpt.cell(p[1]))
	}
}

// pairWidth is the label width printPairs aligns its rows to. Shared with
// preflight's startup settings block (main.go), so both column up the same
// way even though the block reaches the terminal through narrate rather than
// through this file's io.Writer-based rendering.
func pairWidth(pairs [][2]string) int {
	width := 0
	for _, p := range pairs {
		width = max(width, len(p[0]))
	}
	return width
}

// printTable aligns a header and its rows: the leading left columns name
// things, everything after them is a number, and a column of dollars only
// reads as a column when it is right-aligned.
func printTable(w io.Writer, rpt report, title string, header []string, rows [][]string, left int) {
	printTableWith(w, rpt, title, header, rows, left, nil)
}

// printTableWith is printTable with decorate applied to each body cell after
// padding and styling, for bytes that take no room on screen — an OSC 8 link
// around a number — and so must not count toward a column's width. Widths
// are runes, not bytes, because fmt pads by runes: a ✓ or a — counted as
// three bytes would leave its column short.
func printTableWith(w io.Writer, rpt report, title string, header []string, rows [][]string, left int,
	decorate func(row, col int, cell string) string) {
	fmt.Fprintf(w, "\n%s\n", rpt.bold(title))
	if len(rows) == 0 {
		fmt.Fprintln(w, "  (No runs in this window to break down)")
		return
	}
	widths := make([]int, len(header))
	for i, h := range header {
		widths[i] = utf8.RuneCountInString(h)
	}
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], utf8.RuneCountInString(cell))
		}
	}
	line := func(r int, cells []string, style func(string) string) {
		var b strings.Builder
		for i, cell := range cells {
			b.WriteString("  ")
			var padded string
			if i < left {
				padded = fmt.Sprintf("%-*s", widths[i], cell)
			} else {
				padded = fmt.Sprintf("%*s", widths[i], cell)
			}
			if i == len(cells)-1 {
				// Trimmed before styling, not after: a styled last cell ends
				// in a reset code, not a space, so trimming the assembled
				// line after the fact would miss padding a style wrapped.
				padded = strings.TrimRight(padded, " ")
			}
			styled := style(padded)
			if decorate != nil && r >= 0 {
				// Around the cell's text only where its padding shows, so
				// that padding isn't underlined as part of a link. A
				// coloured cell ends in a reset code and is wrapped whole.
				text := strings.TrimRight(styled, " ")
				styled = decorate(r, i, text) + styled[len(text):]
			}
			b.WriteString(styled)
		}
		fmt.Fprintln(w, b.String())
	}
	line(-1, header, rpt.dim)
	for r, row := range rows {
		line(r, row, rpt.cell)
	}
}

// The orders the text report and the HTML page both list these in. One copy
// each, so the two outputs can't drift apart.
var (
	issueOutcomeOrder = []string{issueMerged, issueClosedNoChange, issueClosed, issueNeedsHuman, issueHandedOff, inFlight}
	runStatusOrder    = []string{"ok", "error", "no-turns", "crash", "stalled",
		"interrupted", "no-skill", "auth", "limit", "budget"}
)

// orderedKeys is the non-zero keys of counts in a fixed order: the listed ones
// first, then the rest sorted, which is where a value written by a newer
// version ends up, then unrecorded ("") last.
func orderedKeys(counts map[string]int, order []string) []string {
	keys := make([]string, 0, len(counts))
	for _, k := range order {
		if k != "" && counts[k] > 0 {
			keys = append(keys, k)
		}
	}
	var rest []string
	for k, n := range counts {
		if n > 0 && k != "" && !slices.Contains(order, k) {
			rest = append(rest, k)
		}
	}
	slices.Sort(rest)
	keys = append(keys, rest...)
	if counts[""] > 0 {
		keys = append(keys, "")
	}
	return keys
}

// breakdown renders "merged 6, needs human 2" in orderedKeys' order, so the
// same data prints the same way twice.
func breakdown(counts map[string]int, order []string) string {
	var parts []string
	for _, k := range orderedKeys(counts, order) {
		name := label(k)
		if k == "" {
			name = "unrecorded"
		}
		parts = append(parts, fmt.Sprintf("%s %d", name, counts[k]))
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}
