package main

// `status`'s text report: the snapshot readStatus (status.go) derived, turned
// into the rows, the PR table and the closing needs-you line. The JSON
// rendering (statusDoc and its second-renderer derivation) lives in
// statusjson.go, and calls nextLine, needsYouParts, statusPlanLine and the
// PR cell functions here — so their wording is `-json` output too.

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

func renderStatus(w io.Writer, rpt report, cfg config, snap statusSnapshot) {
	fmt.Fprintf(w, "%s\n", rpt.bold(fmt.Sprintf("%s%s", cfg.repo, statusScope(cfg, snap.labelSource))))
	if line := updateAvailableLine(snap.selfVersion, cfg.pluginVersion, snap.published); line != "" {
		fmt.Fprintf(w, "%s\n", line)
	}
	for _, note := range snap.notes {
		fmt.Fprintf(w, "%s\n", note)
	}
	text := newStatusText(rpt, snap)
	printQueueRows(w, rpt, text, queueRows(snap))
	printStatusPRs(w, rpt, text, snap)
	printDependabotPRs(w, rpt, text, snap.dependabot)
	printPlanDocs(w, rpt, snap.plans)
	printFootRows(w, rpt, snap)
	if block := formatNeedsYouText(needsYouParts(snap), text); block != "" {
		fmt.Fprintf(w, "\n%s\n", block)
	}
}

// printFootRows is what isn't backlog: the last shift this machine ran here,
// the plan's usage, what became of health's findings and the repo's health
// switch. Set apart and aligned, so none reads as a note under the design
// docs table. Not through rpt.cell: "0 parked" is a count, not a park to look
// at.
func printFootRows(w io.Writer, rpt report, snap statusSnapshot) {
	var rows [][2]string
	if ls := snap.runData.lastShift; ls != nil {
		rows = append(rows, [2]string{"Last shift here", lastShiftLine(rpt, ls)})
	}
	if snap.usage != nil {
		if s := usageSummary(*snap.usage); s != "" {
			rows = append(rows, [2]string{"Usage", sentence(s)})
		}
	}
	if snap.health != nil {
		// Room beside the widest label a row here can have.
		if lines := healthLedgerLines(*snap.health, statusWidth-len("Last shift here  ")); len(lines) > 0 {
			rows = append(rows, [2]string{"Health", strings.Join(lines, "\n")})
		}
	}
	if snap.healthSwitch != "" {
		rows = append(rows, [2]string{"Health switch", sentence(snap.healthSwitch)})
	}
	if len(rows) == 0 {
		return
	}
	fmt.Fprintln(w)
	width := pairWidth(rows)
	for _, r := range rows {
		value := strings.ReplaceAll(r[1], "\n", "\n"+strings.Repeat(" ", width+2))
		fmt.Fprintf(w, "%-*s  %s\n", width, r[0], value)
	}
}

// statusPlanLine is usageLine's row, shared by the text and JSON renderers
// rather than re-derived: the "second renderer, not a second pipeline" rule
// statusjson.go already applies to statusDocFrom.
func statusPlanLine(snap statusSnapshot) string {
	if snap.usage == nil {
		return ""
	}
	return usageLine(*snap.usage)
}

// statusScope names what narrowed or reordered the report, so a snapshot that
// covers less than the whole backlog cannot be read as one that covers all of
// it — the flags are settable from the environment, and one forgotten in a
// profile is otherwise invisible here. source is snap.labelSource: a label
// this run discovered itself (source == "github") is named as such, since
// that's a fact about the repository nobody typed on this invocation.
func statusScope(cfg config, source string) string {
	var parts []string
	if cfg.label != "" {
		label := "issues labelled " + cfg.label
		if source == "github" {
			label += " (gate label, read from GitHub)"
		}
		parts = append(parts, label)
	}
	if cfg.strictOrder {
		parts = append(parts, "-strict-order")
	}
	if len(parts) == 0 {
		return ""
	}
	return " — " + strings.Join(parts, ", ")
}

// queueRows is the queue block. A row's label already says which hold it is,
// so no row repeats the label that holds it; the needs-you ask that lifts it
// names the label.
func queueRows(snap statusSnapshot) []statusRow {
	q := snap.queues
	next := statusRow{label: "next", value: nextLine(snap), short: func(int) string { return nextLine(snap) }}
	if len(q.open()) == 0 && !snap.gate.open() {
		return []statusRow{
			{label: "queue", value: "nothing open — a shift starting now would find the backlog cleared"},
			next,
		}
	}
	rows := []statusRow{{label: "ready", value: "no issue is workable right now"}}
	if len(q.ready) > 0 {
		refs := make([]rowRef, len(q.ready))
		for i, n := range q.ready {
			refs[i] = rowRef{n: n, note: q.policyNote(n)}
		}
		rows[0] = issuesRow("ready", refs, snap.runData.readySuffix(q.ready, snap.prs))
	}
	if len(q.heldBack) > 0 {
		refs := make([]rowRef, len(q.heldBack))
		for i, h := range q.heldBack {
			refs[i] = rowRef{n: h.number, note: heldBackNote(q, h)}
		}
		rows = append(rows, issuesRow("held back", refs, ""))
	}
	if len(q.blocked) > 0 {
		refs := make([]rowRef, len(q.blocked))
		for i, n := range q.blocked {
			d, ok := snap.quiet[n]
			refs[i] = rowRef{n: n, quiet: d, hasQuiet: ok}
		}
		rows = append(rows, issuesRow("awaiting you", refs, ""))
	}
	if len(q.parked) > 0 {
		refs := make([]rowRef, len(q.parked))
		for i, n := range q.parked {
			d, ok := snap.idle[n]
			refs[i] = rowRef{n: n, note: snap.runData.parkReason(n), quiet: d, hasQuiet: ok}
		}
		rows = append(rows, issuesRow("parked", refs, ""))
	}
	// The curation gate and the containers, said here rather than left to be
	// inferred from an issue's absence: a batch of proposals nobody has looked at
	// is exactly the thing a snapshot exists to surface.
	if len(q.proposed) > 0 {
		refs := make([]rowRef, len(q.proposed))
		for i, n := range q.proposed {
			d, ok := snap.idle[n]
			refs[i] = rowRef{n: n, quiet: d, hasQuiet: ok}
		}
		rows = append(rows, issuesRow("proposed", refs, ""))
	}
	if len(q.design) > 0 {
		refs := make([]rowRef, len(q.design))
		for i, d := range q.design {
			refs[i] = rowRef{n: d.number}
		}
		rows = append(rows, issuesRow("design", refs, ""))
	}
	if len(q.taken) > 0 {
		refs := make([]rowRef, len(q.taken))
		for i, t := range q.taken {
			refs[i] = rowRef{n: t.number, note: takenNote(t)}
		}
		rows = append(rows, issuesRow("taken", refs, ""))
	}
	if len(q.containers) > 0 {
		refs := make([]rowRef, len(q.containers))
		for i, c := range q.containers {
			refs[i] = rowRef{n: c.number, note: containerNote(c)}
		}
		rows = append(rows, issuesRow("containers", refs, ""))
	}
	if len(snap.gate.outside) > 0 {
		rows = append(rows, statusRow{label: "outside the gate", value: outsideGateLine(snap.gate.outside)})
	}
	// Last, because it is the answer the rest of the table is context for.
	return append(rows, next)
}

// containerRefs renders each container with its sub-issue rollup.
func containerRefs(containers []containerInfo) string {
	refs := make([]string, len(containers))
	for i, c := range containers {
		refs[i] = fmt.Sprintf("#%d (%s)", c.number, containerNote(c))
	}
	return strings.Join(refs, ", ")
}

// containerNote is a container's rollup, so a row tells a finished epic —
// every child closed — from one still in progress, and a finished one polako
// will close on its next pass from one a human has held open with
// needs-human or proposed.
func containerNote(c containerInfo) string {
	if c.closed {
		// Already closed — not a thing left for a shift or a human to
		// close, so none of the finished/held wording below applies.
		return "closed"
	}
	note := fmt.Sprintf("%d/%d closed", c.completed, c.total)
	switch {
	case c.finished() && c.held:
		note += " — yours to close"
	case c.finished():
		note += " — the next shift closes it"
	}
	return note
}

// nextLine says what a drain starting now would do first. The cases are the
// drain's own, in the drain's own order: nothing to do at all, else restart
// safety — an existing PR means the skill is never re-run, whichever queue the
// issue came out of, and an open one goes first (pickNext) — else work the
// lowest ready issue, or, with none, run the lowest issue waiting on an answer
// to find out whether the reply is already on the thread.
//
// Restart safety comes before the awaiting-answer wording because processIssue
// puts it first: a flagged issue whose branch already carries a PR is
// supervised, not re-run.
func nextLine(snap statusSnapshot) string {
	if snap.next == 0 {
		// Which exclusion is holding the backlog matters, because each one is
		// released differently — and naming the wrong one sends an operator to
		// take off a label the issues do not carry.
		var held []string
		if len(snap.queues.heldBack) > 0 {
			held = append(held, "held back")
		}
		if len(snap.queues.parked) > 0 {
			held = append(held, "parked")
		}
		if len(snap.queues.proposed) > 0 {
			held = append(held, "awaiting curation")
		}
		if len(snap.queues.design) > 0 {
			held = append(held, "a design request")
		}
		if len(snap.queues.taken) > 0 {
			held = append(held, "claimed by someone else")
		}
		if len(snap.queues.containers) > 0 {
			held = append(held, "a tracking container")
		}
		if len(snap.gate.outside) > 0 || snap.gate.held > 0 {
			held = append(held, "outside the gate")
		}
		if len(held) == 0 {
			if snap.fillHint != "" {
				return "nothing — no open issue at all; " + snap.fillHint
			}
			return "nothing — no open issue at all"
		}
		return "nothing — every open issue is " + strings.Join(held, " or ")
	}
	if pr := findPR(snap, snap.next); pr != nil {
		return fmt.Sprintf("#%d — its branch already has PR #%d, so it would wait on that rather "+
			"than run the skill again", snap.next, pr.number)
	}
	if slices.Contains(snap.queues.blocked, snap.next) {
		why := "nothing else is workable"
		if snap.strictOrder {
			// It is not that nothing else is workable — issues behind it are.
			// -strict-order is why they wait.
			why = "-strict-order holds the queue behind it"
		}
		return fmt.Sprintf("#%d — %s, so it would re-run that issue "+
			"to see whether your reply is on the thread", snap.next, why)
	}
	return fmt.Sprintf("#%d", snap.next)
}

// findPR is the open PR a shift would wait on for an issue: never a fork's,
// the same as prForBranch.
func findPR(snap statusSnapshot, issue int) *statusPR {
	if i := slices.IndexFunc(snap.prs, func(p statusPR) bool { return p.issue == issue && !p.crossRepo }); i >= 0 {
		return &snap.prs[i]
	}
	return nil
}

// printStatusPRs is the PR table. With links on, the PR and issue numbers
// open on a click and the URL column, the widest by far, goes; everywhere
// else it stays, so a pipe still carries every URL.
func printStatusPRs(w io.Writer, rpt report, text statusText, snap statusSnapshot) {
	if len(snap.prs) == 0 {
		return
	}
	rows := make([][]string, 0, len(snap.prs))
	for _, p := range snap.prs {
		checks := checksCell(p)
		if p.detailed {
			if m := checksMark(p.view.checks); m != "" {
				checks = rpt.mark(m, checks)
			}
		}
		row := []string{
			"#" + strconv.Itoa(p.number), p.branch, "#" + strconv.Itoa(p.issue),
			mergeableCell(p), checks, reviewCell(p),
		}
		if !rpt.links {
			row = append(row, p.url)
		}
		rows = append(rows, row)
	}
	// Every column left-aligned: these are names and states, not figures, and a
	// right-aligned URL is a column nobody can scan.
	header := []string{"PR", "Branch", "Issue", "Mergeable", "Checks", "Review"}
	if !rpt.links {
		header = append(header, "URL")
	}
	link := func(r, col int, cell string) string {
		switch col {
		case 0:
			return text.link(snap.prs[r].url, cell)
		case 2:
			return text.link(text.issues[snap.prs[r].issue], cell)
		}
		return cell
	}
	printTableWith(w, rpt, "Open PRs on issue branches", header, rows, len(header), link)
	if len(snap.undetailed) > 0 {
		fmt.Fprintf(w, "  (%s past the first %d, listed without state: %s)\n",
			plural(len(snap.undetailed), "PR"), statusPRs, issueRefs(snap.undetailed))
	}
}

// unknownCell is what every column of a PR whose state was not read says. It is
// deliberately not "none" or "passing": nobody looked, and a snapshot must not
// invent the answer it went there for.
const unknownCell = "not read"

func mergeableCell(p statusPR) string {
	if !p.detailed {
		return unknownCell
	}
	if p.view.mergeable == "" {
		return "unknown"
	}
	return strings.ToLower(p.view.mergeable)
}

func checksCell(p statusPR) string {
	if !p.detailed {
		return unknownCell
	}
	return checksWords(p.view.checks, p.view.failing, p.view.missing, p.view.lost)
}

// checksWords is a verdict with the checks that earned it, where any did.
func checksWords(verdict string, failing, missing []string, lost []lostCheck) string {
	switch verdict {
	case checksFailing:
		return fmt.Sprintf("%s (%s)", verdict, strings.Join(failing, ", "))
	case checksMissing:
		return fmt.Sprintf("%s (%s)", verdict, strings.Join(missing, ", "))
	case checksLost:
		return fmt.Sprintf("%s (%s)", verdict, strings.Join(lostNames(lost), ", "))
	}
	return verdict
}

// reviewCell says where a PR's reviews stand, in every case — including the
// one prView.reviewNote leaves blank, because supervisePR is about to log a
// remediation for it and has somewhere else to say so. A snapshot has nowhere
// else.
func reviewCell(p statusPR) string {
	switch {
	case !p.detailed:
		return unknownCell
	case p.view.commandWaiting() && !p.view.reviewOutstanding():
		return commandWaitingNote
	case p.view.outsiderCommand && !p.view.changesRequested && !p.view.outsiderRequest:
		return outsiderCommandNote
	case !p.view.changesRequested && p.view.outsiderRequest:
		return outsiderNote
	case !p.view.changesRequested:
		return "clear"
	case p.view.reviewOutstanding():
		return "changes requested"
	case p.view.reviewedAt.IsZero():
		// reviewDecision said so and no individual review did, so there is no
		// date to hold the branch against — a block, without a claim about
		// whether anyone has answered it.
		return "changes requested"
	default:
		return "answered, awaiting re-review"
	}
}

// needsYouAsk is one thing only a person can move: what to do, and the
// shell lines that do it. A command sits on its own line rather than inside
// the sentence, so it reads as a command and a triple-click copies exactly
// it — no "run" before it, no "to ..." after it, and no "#5" that a shell
// would take for a comment.
type needsYouAsk struct {
	say string
	// cmds are whole shell lines, each runnable as printed, in the order
	// they're meant to run.
	cmds []string
	// issues are the issues an ask built by issuesAsk names, and list is its
	// say with them swapped for a count. The text report prints list with
	// the issues under it, one per line, when say won't fit statusWidth.
	issues []int
	list   string
}

// issuesAsk is an ask naming issues between before and after: "curate " and
// " (drop proposed to queue them)". Not a format string, since after can
// carry a label, and a label can carry a %.
func issuesAsk(before string, issues []int, after string) needsYouAsk {
	return needsYouAsk{say: before + issueRefs(issues) + after, issues: issues,
		list: before + plural(len(issues), "issue") + after}
}

// flat is the ask as one line, for -json's needs_you array: the sentence,
// then each command in backticks, so a reader can still tell which part to
// paste.
func (a needsYouAsk) flat() string {
	if len(a.cmds) == 0 {
		return a.say
	}
	quoted := make([]string, len(a.cmds))
	for i, c := range a.cmds {
		quoted[i] = "`" + c + "`"
	}
	return a.say + ": " + strings.Join(quoted, ", ")
}

// needsYouFlat is every ask's flat form, nil for none.
func needsYouFlat(asks []needsYouAsk) []string {
	var out []string
	for _, a := range asks {
		out = append(out, a.flat())
	}
	return out
}

// formatNeedsYouText lays out the closing block: the things on GitHub that
// only a person can move, in the order they are usually dealt with, one ask
// per line. One line joined with semicolons was tried first, and with three
// asks that each carry a command it read as one run-on sentence nobody could
// act on. Absent when there are none, because "needs you: nothing" on every
// healthy backlog is one an operator learns to skip past.
//
// The layout: a bullet per ask, and each command
// indented under it. The indent is only spaces, which a shell ignores, so a
// whole copied line still runs. Only the header is bold — a whole bold block
// is no louder than a bold header, just harder to read — and commands get
// their own colour on a terminal, so the eye finds what to paste. A
// terminal gets → for the bullet, the mark the shift's own "your turn"
// lines use; a pipe keeps "-". Each ask's words get their titles and
// sentence case here; its commands are never touched, so they still paste.
// An ask naming more issues than one line holds with their titles lists
// them under it instead (needsYouList).
func formatNeedsYouText(asks []needsYouAsk, text statusText) string {
	if len(asks) == 0 {
		return ""
	}
	rpt := text.rpt
	bullet := "-"
	if rpt.tty {
		bullet = rpt.style.wrap("\x1b[36m", markTurn)
	}
	var b strings.Builder
	b.WriteString(rpt.bold("Needs you"))
	for _, a := range asks {
		say := sentence(a.say)
		if len(a.issues) > 1 && text.width("  - "+say+":") > statusWidth {
			b.WriteString("\n  " + bullet + " " + text.refs(sentence(a.list)) + ":")
			needsYouList(&b, text, a.issues)
		} else {
			b.WriteString("\n  " + bullet + " " + text.refs(say))
			if len(a.cmds) > 0 {
				b.WriteString(":")
			}
		}
		for _, c := range a.cmds {
			b.WriteString("\n      " + rpt.command(c))
		}
	}
	return b.String()
}

// needsYouListed caps how many issues an ask lists one per line. A plan run
// can file thirty; the rest are named by number on one closing line.
const needsYouListed = 10

// needsYouList writes an ask's issues, one per line with its title, at the
// commands' indent.
func needsYouList(b *strings.Builder, text statusText, issues []int) {
	shown, rest := issues, []int(nil)
	if len(issues) > needsYouListed {
		shown, rest = issues[:needsYouListed-1], issues[needsYouListed-1:]
	}
	for _, n := range shown {
		b.WriteString("\n      " + text.listed(n, 6))
	}
	if len(rest) == 0 {
		return
	}
	more := fmt.Sprintf("and %d more", len(rest))
	if ranges := more + ": " + issueRanges(rest); utf8.RuneCountInString("      "+ranges) <= statusWidth {
		more = ranges
	}
	b.WriteString("\n      " + text.numbers(more))
}

// parkNeedsYouClause is the short "why it parked" phrase the needs-you line
// uses per park category (metrics.go) — distinct from parkNextStepTable
// (unpark_work.go), which is a "what to do" sentence for unpark's own
// single-issue view. The ask already carries unparkCommand, so it only has
// to say what happened. parkPermission's entry is used only when the park
// named no grantable entry — a granted one keeps needsYouParts's own
// existing "grant ..." wording instead. A category missing here is a bug:
// TestParkNeedsYouClauseCoversEveryCategory walks parkReasonOrder and fails
// if one turns up without a phrase.
var parkNeedsYouClause = map[string]string{
	parkBudget:     "hit its time or cost cap",
	parkRetries:    "kept crashing and ran out of retries",
	parkNothing:    "ran clean but left nothing behind",
	parkNoSkill:    "asked for a skill this install doesn't have",
	parkAuth:       "hit an API auth failure",
	parkPermission: "was refused a permission",
	parkConflicts:  "gave up resolving a merge conflict",
	parkChecks:     "gave up on a failing check",
	parkReview:     "gave up resolving review feedback",
	parkComment:    "gave up answering a /polako comment",
	parkPRState:    "left its PR in a state polako doesn't know",
	parkPRClosed:   "had its PR closed without merging",
	parkBranch:     "has a local branch from someone else's PR in the way",
	parkUnknown:    "parked for a reason polako couldn't name",
}

// needsYouParts is the closing block's derivation on its own, one ask per item, so
// the JSON renderer can carry the same list structured rather than joined
// into prose — the "second renderer, not a second pipeline" rule applied to
// this line specifically.
func needsYouParts(snap statusSnapshot) []needsYouAsk {
	var parts []needsYouAsk
	// A teammate's question is still anyone's to answer, so a taken issue
	// awaiting one is listed with the rest.
	reply := slices.Clone(snap.queues.blocked)
	for _, t := range snap.queues.taken {
		if t.awaiting {
			reply = append(reply, t.number)
		}
	}
	slices.Sort(reply)
	if len(reply) > 0 {
		parts = append(parts, issuesAsk("reply on ", reply, ""))
	}
	var mergeable, stuck, byHand, forks []string
	// A PR with look-closely reasons gets its own ask, so its reasons sit
	// beside it rather than in a line about several PRs.
	var looked, missing, lost []needsYouAsk
	for _, p := range snap.prs {
		switch {
		case !p.detailed:
		case p.view.remediable() && p.crossRepo:
			forks = append(forks, "#"+strconv.Itoa(p.number))
		case p.view.remediable() && takenByHand(snap.queues.taken, p.issue):
			// Worked by hand, so no polako will fix it — it's whoever's on it.
			byHand = append(byHand, "#"+strconv.Itoa(p.number))
		case p.view.remediable():
			// A drain would dispatch a run at this, so it is not yours yet —
			// unless it has sat broken long enough that no shift is running
			// (snap.unattended, below).
		case p.view.checks == checksHuman:
			stuck = append(stuck, "#"+strconv.Itoa(p.number)+forkMark(p))
		case p.view.checks == checksLost:
			lost = append(lost, lostAsk(p.number, p.view.lost))
		case p.dropped:
			missing = append(missing, needsYouAsk{say: missingAsk(p.number, p.view.missing)})
		case len(p.view.missing) > 0, p.view.checks == unknownCell:
			// Too soon to say the check won't come, or the rules wouldn't
			// read: neither is ready to merge, and neither has an ask yet.
		case p.view.checks != checksPending && len(p.look) > 0:
			looked = append(looked, needsYouAsk{say: fmt.Sprintf("review and merge PR #%d%s — look closely: %s",
				p.number, forkMark(p), strings.Join(p.look, "; "))})
		case p.view.checks != checksPending:
			mergeable = append(mergeable, "#"+strconv.Itoa(p.number)+forkMark(p))
		}
	}
	// The one ask a Dependabot PR gets: the pass answers every other verdict,
	// or leaves the PR to be read in its own table.
	for _, p := range snap.dependabot {
		if p.checks == checksLost {
			lost = append(lost, lostAsk(p.number, p.lost))
		}
	}
	if len(mergeable) > 0 {
		parts = append(parts, needsYouAsk{say: "review and merge PR " + strings.Join(mergeable, ", ")})
	}
	parts = append(parts, looked...)
	parts = append(parts, missing...)
	parts = append(parts, lost...)
	if len(stuck) > 0 {
		parts = append(parts, needsYouAsk{say: "approve the checks waiting on you on PR " + strings.Join(stuck, ", ")})
	}
	if len(byHand) > 0 {
		parts = append(parts, needsYouAsk{say: "fix PR " + strings.Join(byHand, ", ") + " (worked by hand, so no polako will)"})
	}
	if len(forks) > 0 {
		parts = append(parts, needsYouAsk{say: "review or close PR " + strings.Join(forks, ", ") + " (from a fork, so no shift will fix it)"})
	}
	for _, u := range snap.unattended {
		parts = append(parts, unattendedClause(u, snap.next))
	}
	// A parked issue whose own park comment named entries a rerun could grant
	// gets its own clause naming them, whatever its category — including a
	// pre-#530 comment with a Refused: footer but no Park: one, category
	// "". Otherwise, a named category gets its parkNeedsYouClause phrase. A
	// park with no entries and no category — no comment of polako's own to
	// read, or a hand label — keeps today's batched clause. snap.parks is
	// nil (not just empty) when the read itself failed, and a nil map's
	// lookups all miss the same way an empty one's would, so every parked
	// issue falls back to the batched clause. One pass decides both lists,
	// so the two clauses can never classify the same issue two different
	// ways. A parked design request always gets its own clause
	// (parkedDesignClause), since dropping the label requeues nothing.
	var undecided []int
	var perIssue []needsYouAsk
	for _, issue := range snap.queues.parked {
		it, ok := snap.parks[issue]
		switch {
		case !ok:
			undecided = append(undecided, issue)
		case it.design:
			perIssue = append(perIssue, parkedDesignClause(it))
		case len(it.entries) > 0:
			perIssue = append(perIssue, needsYouAsk{say: it.grantClause() + ", then clear the park",
				cmds: []string{unparkCommand(issue)}})
		case it.category != "":
			if clause, ok := parkNeedsYouClause[it.category]; ok {
				perIssue = append(perIssue, needsYouAsk{say: fmt.Sprintf("#%d %s", issue, clause),
					cmds: []string{unparkCommand(issue)}})
			} else {
				// A category readStatus recognized (parseParkCategory only
				// returns one from parkReasonOrder) but this table hasn't
				// caught up with — the completeness test should catch this
				// first, but the batched clause is still a truthful fallback.
				undecided = append(undecided, issue)
			}
		default:
			undecided = append(undecided, issue)
		}
	}
	if len(undecided) > 0 {
		parts = append(parts, issuesAsk("decide what to do about ", undecided, " (drop "+needsHumanLabel+" to requeue)"))
	}
	parts = append(parts, perIssue...)
	// Curation is a person's job by construction — nothing else takes the label
	// off — so a backlog of proposals is one of the things only a person moves.
	parts = append(parts, curateClauses(snap)...)
	parts = append(parts, designClauses(snap.queues.design)...)
	parts = append(parts, heldEpicClauses(snap.queues.containers)...)
	return append(parts, planDocClauses(snap.plans)...)
}

// forkMark follows a fork's PR number in an ask to merge it or let its checks
// run: beside an issue-N title it would otherwise read as polako's own work.
func forkMark(p statusPR) string {
	if p.crossRepo {
		return " (from a fork)"
	}
	return ""
}

// heldEpicClauses is the ask for finished containers a human holds. One
// polako would close itself is not yours — but one held with needs-human or
// proposed it will not touch, and that one is the operator's to close.
func heldEpicClauses(containers []containerInfo) []needsYouAsk {
	var heldEpics []int
	for _, c := range containers {
		if c.finished() && c.held {
			heldEpics = append(heldEpics, c.number)
		}
	}
	if len(heldEpics) == 0 {
		return nil
	}
	return []needsYouAsk{issuesAsk("close ", heldEpics,
		" (every sub-issue closed; held open by "+needsHumanLabel+" or "+proposedLabel+")")}
}
