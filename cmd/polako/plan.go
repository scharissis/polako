package main

// `polako plan` runs the plan-backlog skill unattended, the way `polako work`
// runs implement-issue: point it at a design document (or an inline -brief) and
// it proposes a curated backlog — epics and one-PR issues — behind the
// `proposed` label a human lifts to queue the work.
//
// The run is one claude invocation through execClaude — the same entry `work`
// uses — bracketed by two enforcement mechanisms that make the curation gate
// structural rather than a thing the model has to remember, both shared with
// `polako health` and defined in labelpass.go:
//
//   - the cap. dispatchClaude counts `gh issue create` tool calls and kills the
//     run at -max-issues, the way it kills a stalled one.
//   - the label pass. runPlan snapshots the open backlog before the run and,
//     after it — always, even on a crash, a cap kill or a Ctrl+C — normalises
//     every issue this account created since to carry *exactly* the `proposed`
//     label, and attaches the batch milestone to any the skill missed. A
//     failure to label is reported loudly, never swallowed.
//
// When it ends, whatever its status, it leaves the two traces every other run
// leaves: one `kind:"plan"` run-data record (metrics.go), and — when it
// created proposals — one `proposed` notification (notify.go), the same quiet
// "the tool did the right thing and nobody is watching" moment `-notify`
// exists for.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// planSkillDir is the intake-side skill under skills/, the twin of skillDir.
// It lived in repo_test.go while the binary had no verb to run it; the verb
// is here now, so the constant is too.
const planSkillDir = "plan-backlog"

// defaultPlanSkill is the -skill default: the plugin-namespaced slash command,
// the same shape defaultSkill has for the drain.
const defaultPlanSkill = "polako:" + planSkillDir

// planTools is the --allowedTools for an unattended plan run: a fraction of the
// drain's defaultTools. A plan run reads a design document and an entire open
// backlog — attacker-editable on any repo that takes outside issues — and its
// whole write surface is creating labelled proposals. Repo reads, GitHub issue
// reads, Write for the scratch body file, and `gh issue create`. Nothing that
// commits, pushes, opens or merges a PR, edits a thread, or reaches `gh api`;
// the milestone `gh api` needs is the supervisor's to run, never the run's.
const planTools = "Bash(git log:*),Bash(git show:*),Bash(git status:*),Bash(git branch:*)," +
	"Bash(gh issue list:*),Bash(gh issue view:*),Bash(gh search issues:*),Bash(gh issue create:*)," +
	"Read,Glob,Grep,TodoWrite,Write"

// planBriefMax is where -h stops taking a -brief and starts advising a file: a
// design past a couple of thousand characters is a document, and belongs in one
// so the provenance footer can carry its sha.
const planBriefMax = 2000

// planOptions is the shared intake flag set plus the three flags that are
// plan's alone: the design document (or inline brief) to plan from, and the
// batch milestone the label pass attaches.
type planOptions struct {
	intakeOptions
	design    string
	brief     string
	retire    string // a design to file a retire issue for, no run (plan_retire.go)
	milestone string
	yes       bool // make a reconciliation's changes without asking
	// maxIssuesExplicit is whether -max-issues came from the flag or the
	// environment rather than its default. planReconcile can't see the
	// FlagSet, and only a defaulted cap follows the items (planItemsCap).
	maxIssuesExplicit bool
}

// maxIssuesExplicit reports whether -max-issues was given, on argv or as
// POLAKO_MAX_ISSUES, for a parsed fs. lookupEnv is os.LookupEnv in runPlan;
// a test passes its own, since t.Setenv would make it serial.
func maxIssuesExplicit(fs *flag.FlagSet, lookupEnv func(string) (string, bool)) bool {
	_, fromEnv := lookupEnv(envVarName("max-issues"))
	return flagWasSet(fs, "max-issues") || fromEnv
}

// planItemsCap is the cap a plan run on a doc with items runs under. The doc
// made the cut and the operator approved it, so a defaulted cap only splits a
// big doc into runs: it becomes the items to file plus the usual headroom,
// which an item that turns into an epic plus children eats into. An explicit
// -max-issues is used as is.
func planItemsCap(creates int, opt planOptions) int {
	if opt.maxIssuesExplicit {
		return opt.maxIssues
	}
	return creates + defaultMaxIssues
}

// planVerb is the per-verb wording and defaults registerIntakeFlags takes for
// `polako plan`.
var planVerb = intakeVerb{
	name:          "plan",
	skillDefault:  defaultPlanSkill,
	toolsDefault:  planTools,
	dirHelp:       "path to the repository's main checkout",
	focusExample:  "only the observability section",
	modelCadence:  "happens once per batch",
	dryRunSubject: "the document",
	maxIssuesHelp: fmt.Sprintf("; unset here and in POLAKO_MAX_ISSUES, a doc with items gets the items to file plus %d", defaultMaxIssues),
}

// runPlan is the `plan` subcommand: parse its own flags, preflight, then either
// print the invocation a run would make (-dry-run) or make it — snapshot the
// backlog, spawn the skill through execClaude, and run the label pass over
// whatever it created. Its config is built the lightweight way status's and
// tidy's are, not work's heavier preflight. A -design doc with items is
// reconciled against GitHub first (plan_reconcile.go), which is where stdin
// comes in: it asks before it writes. isTTY is isTerminal(os.Stdin), the
// seam runSetup and runUnpark take too.
func runPlan(ctx context.Context, args []string, in io.Reader, isTTY bool, out io.Writer) error {
	fs := flag.NewFlagSet("plan", flag.ContinueOnError)
	fs.SetOutput(out)
	var opt planOptions
	fs.StringVar(&opt.design, "design", "", "path (under -dir) to the design doc to plan from — docs/VISION.md counts")
	fs.StringVar(&opt.brief, "brief", "", "inline design text, in place of -design; the run files proposed issues from it — exactly one of -design, -brief and -retire is required")
	fs.StringVar(&opt.retire, "retire", "",
		"a design doc under docs/designs/ that's done: file the issue that moves it to done/, with no run — the next work shift does the move")
	fs.StringVar(&opt.milestone, "milestone", "",
		"batch milestone title, or \"off\" to skip it (default: the design file's name, or for a brief, a title the run picks; "+
			"for a doc with milestones, one per milestone)")
	fs.BoolVar(&opt.yes, "yes", false,
		"for a doc with items, make the reconciliation's changes without asking — guesses stay unconfirmed, so their items are neither marked nor filed")
	registerIntakeFlags(fs, &opt.intakeOptions, planVerb)
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "Usage: polako plan (-design <doc> | -brief \"<text>\" | -retire <doc>) [flags]\n\n"+
			"Propose a curated backlog from a design doc: run the plan-backlog skill\n"+
			"unattended, filing epics and one-PR issues behind the `proposed` label a human\n"+
			"lifts to queue the work. Every issue the run creates is normalised to carry\n"+
			"exactly that label before this exits, and the run is capped at -max-issues.\n\n"+
			"Already have a doc (a vision doc counts)? Run plan. Only an idea? Run\n"+
			"`polako design` first. A design that's done but won't retire on its own?\n"+
			"`polako plan -retire <doc>` files the issue that moves it.\n\n"+
			"`polako plan -dry-run` prints the invocation a run would make and touches nothing.\n\n"+envUsage("MAX_ISSUES=5")+"\nFlags:\n")
		fs.PrintDefaults()
	}
	if err := applyEnvDefaults(fs); err != nil {
		return err
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return errFlagsReported
	}
	if rest := fs.Args(); len(rest) > 0 {
		return fmt.Errorf("unexpected argument %q — plan takes flags only", rest[0])
	}
	opt.maxIssuesExplicit = maxIssuesExplicit(fs, os.LookupEnv)

	cfg, err := planConfig(&opt)
	if err != nil {
		return err
	}
	if opt.retire != "" {
		return planRetire(ctx, cfg, opt.retire, out)
	}
	reconciling, err := planDocHasItems(cfg, opt)
	if err != nil {
		return err
	}
	milestone, hierarchical, err := planPreflight(ctx, &cfg, &opt, reconciling)
	if err != nil {
		return err
	}
	if reconciling {
		return planReconcile(ctx, cfg, opt, in, isTTY, out)
	}
	if opt.dryRun {
		return planDryRun(cfg, opt, milestone, hierarchical, out)
	}
	return planRun(ctx, cfg, opt, milestone, out)
}

// planRun is a real `polako plan`: the shared intakeRun body (snapshot, spawn,
// label pass, price, record, notify, exit ladder — all in intake.go) fed plan's
// own pieces: the plan-backlog prompt, the batch milestone, the "from <doc>"
// announce, and a planFacts record carrying what it planned from.
func planRun(ctx context.Context, cfg config, opt planOptions, milestone string, _ io.Writer) error {
	spec := intakeRunSpec{
		verb:           "plan",
		milestone:      milestone,
		announceTarget: "from " + planPromptLabel(opt),
		prompt:         planPrompt(cfg, opt),
		record: func(cfg config, rep runReport, pf proposalFacts, used string) {
			cfg.rec.recordPlan(cfg, rep, planFacts{
				proposalFacts: pf,
				design:        planDesignField(opt),
				milestone:     used,
			})
		},
	}
	if planRunNamesMilestone(&opt) {
		spec.nameMilestone = func(ctx context.Context, cfg config, rep runReport) string {
			return ensureRunMilestone(ctx, cfg, planRunMilestone(rep.lastResultText, milestone))
		}
	}
	return intakeRun(ctx, cfg, opt.intakeOptions, spec)
}

// planRunNamesMilestone reports whether the run, not preflight, picks the
// batch milestone's title: a -brief with no -milestone. A brief's first words
// make a poor title ("i dont like the location of the PR provider/model"), and
// only the run knows what the batch turned out to be (issue #674). A -design
// run keeps its file name, and an explicit -milestone is the operator's.
func planRunNamesMilestone(opt *planOptions) bool {
	return opt.design == "" && strings.TrimSpace(opt.milestone) == ""
}

// planRunMilestone is the title a brief run's milestone gets: the run's own
// `Milestone:` line, cleaned and capped the way a brief is, or fallback when
// the run wrote none. The line is run output from a session that read issue
// text anyone can write, so it is only ever a capped, quote-stripped label.
func planRunMilestone(resultText, fallback string) string {
	if t := briefTitle(cleanBrief(parseMilestoneLine(resultText))); t != "" {
		return t
	}
	return fallback
}

// ensureRunMilestone creates the milestone a brief run named, after the run —
// preflight could not, since the title did not exist yet. A failure here can't
// stop a run that has already filed its issues, so it warns and attaches
// nothing: the issues stay labelled, just unbatched.
func ensureRunMilestone(ctx context.Context, cfg config, title string) string {
	if title == "" {
		return ""
	}
	if err := ensureMilestone(ctx, cfg, title); err != nil {
		cfg.narrate(sevWarning, "plan: could not ensure the %q milestone (%v) — the batch is labelled but has no milestone", title, err)
		return ""
	}
	return title
}

// planPromptLabel names what a run is planning from, for the one log line that
// announces it — the document path, or that it is an inline brief.
func planPromptLabel(opt planOptions) string {
	if opt.design != "" {
		return opt.design
	}
	return "an inline brief"
}

// planDesignField is what the record's `design` carries: the -design path the
// operator typed, or the literal "(brief)" for an inline one. A path is an
// operator-chosen string and fair game; a brief can run to two thousand
// characters of roadmap prose, which is document content and has no place in a
// record — the standing recorder rule. (The batch `milestone` beside it is a
// bounded identifier, the name of a real GitHub object the run attaches to
// issues, so it is recorded as typed or derived.)
func planDesignField(opt planOptions) string {
	if opt.design != "" {
		return opt.design
	}
	return "(brief)"
}

// proposedNotifyReason is the one line of English the `proposed` hook receives:
// how many proposals await curation, how many are epics, and the one move that
// queues them. Numbers only, like every notification reason.
func proposedNotifyReason(created, epics int) string {
	verb := "await"
	if created == 1 {
		verb = "awaits"
	}
	s := plural(created, "proposal")
	if epics > 0 {
		s += fmt.Sprintf(" (%s)", plural(epics, "epic"))
	}
	return fmt.Sprintf("%s %s curation — remove the %s label to queue them", s, verb, proposedLabel)
}

// planConfig validates the design/brief pair, then hands off to intakeConfig
// for the config the gh helpers take. It never stats -design to decide whether
// it was given: a does-the-file-exist heuristic would turn a typo'd path into a
// silent "no document" instead of a loud failure. Preflight stats it once it is
// settled that a path was the intent.
func planConfig(opt *planOptions) (config, error) {
	haveDesign := strings.TrimSpace(opt.design) != ""
	haveBrief := strings.TrimSpace(opt.brief) != ""
	haveRetire := strings.TrimSpace(opt.retire) != ""
	switch {
	case haveRetire && (haveDesign || haveBrief):
		return config{}, errors.New("-retire files one issue and runs nothing — pass it alone, without -design or -brief")
	case haveRetire:
		opt.retire = cleanRefreshPath(opt.retire)
		if err := retireDocPath(opt.retire); err != nil {
			return config{}, err
		}
		return intakeConfig(&opt.intakeOptions)
	case haveDesign && haveBrief:
		return config{}, errors.New("-design and -brief are mutually exclusive — pass a document path or inline text, not both")
	case !haveDesign && !haveBrief:
		return config{}, errors.New("plan needs something to plan from — pass -design <doc> (a path under -dir) " +
			"or -brief \"<one sentence>\"")
	}
	if haveBrief && len(strings.TrimSpace(opt.brief)) > planBriefMax {
		return config{}, fmt.Errorf("-brief is %d characters — past %d that is a document: put it in a file and pass -design",
			len(strings.TrimSpace(opt.brief)), planBriefMax)
	}
	return intakeConfig(&opt.intakeOptions)
}

// planPreflight is intakePreflight plus the two checks that are plan's alone:
// the -design document resolves to a file under -dir, and — for a real run —
// the batch milestone is ensured — unless the run names it (planRunNamesMilestone),
// in which case the title returned is only the fallback and planRun ensures
// whichever title it ends up with. The -design stat runs first so a mistyped
// path fails before intakePreflight's real run declares the `proposed` label —
// a failed `polako plan` must not leave orchestration state on a repo the
// operator only pointed at. A dry run declares nothing: intakePreflight runs
// the `--parent` probe (a read) but creates no label, and this creates no
// milestone.
//
// A doc that reconciles first (reconciling) declares and ensures nothing
// here: it writes only once the operator approves, milestones included.
// Every path — run, dry run, reconcile — ends with the stale-draft warning.
func planPreflight(ctx context.Context, cfg *config, opt *planOptions, reconciling bool) (milestone string, hierarchical bool, err error) {
	if opt.design != "" {
		full := filepath.Join(cfg.dir, opt.design)
		info, statErr := os.Stat(full)
		if statErr != nil {
			return "", false, fmt.Errorf("-design %s does not resolve to a file under -dir (%s): %w — "+
				"check the path, or pass -brief for an inline design", opt.design, cfg.dir, statErr)
		}
		if info.IsDir() {
			return "", false, fmt.Errorf("-design %s is a directory, not a document", opt.design)
		}
	}

	hierarchical, err = intakePreflight(ctx, cfg, &opt.intakeOptions, "plan", !reconciling)
	if err != nil {
		return "", false, err
	}

	milestone = planMilestoneTitle(opt)
	if !opt.dryRun && !reconciling && milestone != "" && !planRunNamesMilestone(opt) {
		if err := ensureMilestone(ctx, *cfg, milestone); err != nil {
			return "", false, fmt.Errorf("could not ensure the %q milestone: %w — "+
				"pass -milestone off to skip it", milestone, err)
		}
	}
	if opt.design != "" {
		warnStaleDesign(ctx, *cfg, opt.design)
	}
	return milestone, hierarchical, nil
}

// planMilestoneTitle is the batch milestone's title: -milestone when set,
// "" when it is "off", and otherwise derived — the design file's base name
// without its extension, or the brief's first words. For a brief that last
// one is only the fallback: the run names the milestone (planRunMilestone).
func planMilestoneTitle(opt *planOptions) string {
	if m := strings.TrimSpace(opt.milestone); m != "" {
		if strings.EqualFold(m, "off") {
			return ""
		}
		return m
	}
	if opt.design != "" {
		base := filepath.Base(filepath.ToSlash(opt.design))
		if ext := filepath.Ext(base); ext != "" {
			base = strings.TrimSuffix(base, ext)
		}
		return base
	}
	return briefTitle(cleanBrief(opt.brief))
}

// cleanBrief readies a brief for use as a title: no leading list marker, and
// no `"` — a quote in the milestone title breaks the review link's search
// (GitHub's query syntax has no escape for one), and a 50-rune cut can leave
// one unpaired anyway.
func cleanBrief(s string) string {
	s = strings.TrimSpace(s)
	for _, marker := range []string{"- ", "* "} {
		s = strings.TrimPrefix(s, marker)
	}
	return strings.Join(strings.Fields(strings.ReplaceAll(s, `"`, "")), " ")
}

// briefTitleMax is the character cap on a brief-derived milestone title —
// long enough to read as a title, short enough to render on one line.
const briefTitleMax = 50

// briefTitle derives a milestone title from a brief, capped at briefTitleMax.
func briefTitle(s string) string { return capTitle(s, briefTitleMax) }

// capTitle is s unchanged if it fits in limit runes, otherwise cut at the last
// whole word inside limit and trimmed so the cut doesn't leave a dangling
// connective or stray punctuation at the end.
func capTitle(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	// Cut on runes, not bytes: a byte-index slice can split a multi-byte
	// character in two and leave invalid UTF-8 in the milestone title.
	cut := string(runes[:limit])
	if i := strings.LastIndexByte(cut, ' '); i >= 0 {
		cut = cut[:i]
	}
	return trimDangling(cut)
}

// danglingConnectives are the words most likely to be left stranded at the
// end of a brief cut off mid-sentence.
var danglingConnectives = map[string]bool{
	"and": true, "or": true, "with": true, "for": true, "to": true, "the": true,
}

// trimDangling strips trailing punctuation and a trailing connective word off
// s, repeating until neither applies — a comma can sit right after a
// connective ("horses, and,"), so one pass of each isn't always enough.
func trimDangling(s string) string {
	for {
		trimmed := strings.TrimRight(s, " ,.;:!?-")
		fields := strings.Fields(trimmed)
		if n := len(fields); n > 0 && danglingConnectives[strings.ToLower(fields[n-1])] {
			trimmed = strings.Join(fields[:n-1], " ")
		}
		if trimmed == s {
			return s
		}
		s = trimmed
	}
}

// ghCreatesSubIssues reports whether this gh can file a child issue in one
// command — `gh issue create --parent`. False means the run works flat, with a
// tracking issue holding the design instead of an epic.
func ghCreatesSubIssues(ctx context.Context, cfg config) bool {
	out, err := gh(ctx, cfg, "issue", "create", "--help")
	if err != nil {
		return false
	}
	return strings.Contains(string(out), "--parent")
}

// ensureMilestone makes the batch milestone the plan run attaches issues to.
// gh has no milestone verb, so this is the one place the REST API is reached
// for — the same find-or-create shape ensureLabel has for a label. Idempotent:
// a title that already exists is left exactly as it is, never re-created and
// never edited.
func ensureMilestone(ctx context.Context, cfg config, title string) error {
	raw, err := gh(ctx, cfg, "api", "--paginate", "repos/{owner}/{repo}/milestones?state=all")
	if err != nil {
		return fmt.Errorf("listing milestones: %w", err)
	}
	var existing []struct {
		Title string `json:"title"`
	}
	if err := json.Unmarshal(raw, &existing); err != nil {
		return fmt.Errorf("unreadable milestones list: %w", err)
	}
	want := strings.TrimSpace(title)
	for _, m := range existing {
		if strings.EqualFold(strings.TrimSpace(m.Title), want) {
			return nil // already there — nothing to do
		}
	}
	if _, err := gh(ctx, cfg, "api", "repos/{owner}/{repo}/milestones", "-f", "title="+title); err != nil {
		return fmt.Errorf("creating milestone %q: %w", title, err)
	}
	return nil
}

// planDryRun narrates what a run would do — to the log, i.e. stderr — and
// prints the exact claude invocation to out, so it can be piped somewhere
// useful rather than fished out of a transcript. It declares no label, ensures
// no milestone and records nothing: pointing it at an unfamiliar repository
// leaves that repository exactly as it found it.
func planDryRun(cfg config, opt planOptions, milestone string, hierarchical bool, out io.Writer) error {
	if opt.design != "" {
		cfg.logf("Planning from %s", opt.design)
	} else {
		cfg.logf("Planning from an inline brief (%d characters)", len(strings.TrimSpace(opt.brief)))
	}
	if opt.focus != "" {
		cfg.logf("Focus: %s", opt.focus)
	}
	cfg.logf("Issue cap: %d, epics included", opt.maxIssues)
	switch {
	case milestone == "":
		cfg.logf("Milestone: off")
	case planRunNamesMilestone(&opt):
		cfg.logf("Milestone: named by the run once it has shaped the batch — %q if it names none", milestone)
	default:
		cfg.logf("Milestone: %q — a real run would create it at preflight", milestone)
	}
	if hierarchical {
		cfg.logf("Issue shape: hierarchical — epics with sub-issues")
	} else {
		cfg.logf("Issue shape: flat — this gh has no `gh issue create --parent`, so a tracking issue holds the design")
	}
	cfg.logf("Dry run — no proposed label, no milestone, no run data; the invocation follows on stdout")

	_, err := fmt.Fprintln(out, commandLine(cfg.claudeBin, planArgs(cfg, opt)))
	return err
}

// planArgs is the headless plan invocation, built through buildArgs so a dry
// run prints the exact argv planRun's real dispatch makes rather than a second
// rendering of it — the pair that drifts the first time either side changes.
func planArgs(cfg config, opt planOptions) []string {
	return buildArgs(cfg, planPrompt(cfg, opt), "")
}

// planPrompt is the -p string the skill is invoked with: the slash command and
// its three declared arguments, the document (or brief), the optional focus and
// the -max-issues cap. The cap is passed so the skill's proposal gate can pick
// which issues to keep; the supervisor's kill at the cap (errIssueCap) only
// stops a run, it can't choose, and a kill mid-epic leaves the epic missing
// children. The skill derives flat-vs-hierarchical from its own `gh issue
// create` error, and the batch milestone is attached binary-side by the label
// pass, so there is nothing more for the prompt to carry.
func planPrompt(cfg config, opt planOptions) string {
	return "/" + cfg.skill + " " + planSlashArg(planPromptSubject(opt)) + intakeTailArgs(opt.intakeOptions)
}

// planItemsPrompt is planPrompt with the items file as the fourth argument:
// a reconciled run files exactly what that file lists.
func planItemsPrompt(cfg config, opt planOptions) string {
	return planPrompt(cfg, opt) + " " + planSlashArg(itemsManifestPath)
}

// planPromptSubject is the skill's first argument: the document path, or the
// brief standing in its place.
func planPromptSubject(opt planOptions) string {
	if opt.design != "" {
		return opt.design
	}
	return strings.TrimSpace(opt.brief)
}

// planSlashArg wraps a slash-command argument in double quotes when it carries
// whitespace, so the skill sees one argument rather than several, escaping any
// embedded quote so the wrapping is not closed early. A design path or focus
// steer carrying a literal quote is the rare case the escaping hedges against.
func planSlashArg(s string) string {
	if !strings.ContainsAny(s, " \t\"") {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}

// proposalPricingLine, approxUSD and approxDur now live in labelpass.go,
// shared with `polako health` — the pricing line prices what history says
// implementing a batch of proposals costs, and has nothing plan-specific in
// it: it reads ordinary issue-run records, not the plan/health run's own.
