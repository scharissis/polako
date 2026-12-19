package main

// `polako design -issue N` runs the design-plan skill on one design request
// and supervises its PR to merge, the way `work` does for implement-issue:
// restart safety, parks, the question hand-off, PR supervision and the sweep
// all come from processIssue, called once. What the verb adds is only what
// drain wraps around that call — the four exits — and a preflight that
// checks the one issue it was named rather than gating a queue it doesn't
// have (docs/designs/done/design.md, ticket 5).

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// designSkillDir is the skill under skills/ a design run invokes.
const designSkillDir = "design-plan"

// defaultDesignSkill is the plugin-namespaced slash command, the same shape
// defaultPlanSkill and defaultHealthSkill have.
const defaultDesignSkill = "polako:" + designSkillDir

// designTools is defaultTools plus the two backlog reads plan-backlog already
// holds: every plan document's "What exists today" cites the open backlog.
// The build and test tools stay because a design run measures what exists by
// running it. A narrowing, not a sandbox — the same caveat defaultTools has.
const designTools = defaultTools + ",Bash(gh issue list:*),Bash(gh search issues:*)"

// designModel is -model's default. One design run steers every ticket filed
// from its document, so it gets the strongest tier — the intake verbs'
// reasoning. A tier alias, never an id.
const designModel = "opus"

// designOptions are the four flags that are design's alone. Exactly one of
// issue, brief and refresh is set once parseDesignFlags returns.
type designOptions struct {
	issue   int
	brief   string
	refresh string
	wait    bool
}

// designTrailer ends every issue -brief files: it tells whoever opens the
// thread what the thread is for, since nobody wrote the issue by hand.
const designTrailer = "Filed by polako design — reply on this thread when the run asks something."

// designFlagSet registers design's flags: its own two, work's per-issue ones
// with work's help strings, and -model/-effort. The queue, session and policy
// flags are not registered — there is no queue to gate, skip or order, and
// one issue is not a session.
func designFlagSet(out io.Writer, cfg *config, opt *designOptions, local *localFlags) *flag.FlagSet {
	fs := flag.NewFlagSet("design", flag.ContinueOnError)
	fs.SetOutput(out)
	fs.IntVar(&opt.issue, "issue", 0, "the design request to work: an open issue number")
	fs.StringVar(&opt.brief, "brief", "",
		"inline request text: files it as a new design issue, then writes a design doc from it — exactly one of -issue / -brief / -refresh is required")
	fs.StringVar(&opt.refresh, "refresh", "",
		"a draft design doc to bring up to date, docs/designs/<name>.md: files a refresh request for it (or reuses the open one), then works it")
	fs.BoolVar(&opt.wait, "wait", false,
		"when the run asks a question, wait on the thread for a reply instead of exiting")
	registerIssueFlags(fs, cfg, defaultDesignSkill, designTools, local)
	registerModelFlags(fs, cfg, designModel)
	fs.BoolVar(&cfg.dryRun, "dry-run", false,
		"print the claude invocation -issue would get, or the issue -brief would file, and exit without running or writing anything")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "Usage: polako design (\"<idea>\" | -brief \"<idea>\" | -issue N | -refresh <doc>) [flags]\n\n"+
			"Work one design request into a design doc: run the design-plan skill on\n"+
			"issue N unattended and wait for its PR to merge — or park it for a human.\n"+
			"An idea, bare or as -brief, is filed as that issue first, labelled design,\n"+
			"then worked the same way. -refresh files a request to redo a draft.\n"+
			"A question on the thread exits 0; reply there and rerun. Nothing here merges.\n\n"+
			envUsage("POST_SUMMARY=1")+"\nFlags:\n")
		fs.PrintDefaults()
	}
	return fs
}

// parseDesignFlags parses design's argv into a config ready for preflight.
// flag.ErrHelp means -h was asked for and already printed.
func parseDesignFlags(args []string, out io.Writer) (config, designOptions, error) {
	var cfg config
	var opt designOptions
	var local localFlags
	fs := designFlagSet(out, &cfg, &opt, &local)
	if err := applyEnvDefaults(fs); err != nil {
		return config{}, opt, err
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return config{}, opt, err
		}
		return config{}, opt, errFlagsReported
	}
	if err := takeBareBrief(fs, &opt); err != nil {
		return config{}, opt, err
	}
	if err := validateDesignSource(&opt); err != nil {
		return config{}, opt, err
	}
	if err := validateEffort("-effort", cfg.effort); err != nil {
		return config{}, opt, err
	}
	cfg, err := designConfig(cfg, opt, local)
	return cfg, opt, err
}

// takeBareBrief lets `polako design "an idea"` stand for -brief, because an
// idea is typed in a hurry and the verb already says what the text is for.
// The flag package stops at the first non-flag, so flags after the text are
// parsed in a second pass. Exactly one argument, and only in place of
// -brief/-issue: several bare words are usually an unquoted idea the shell
// has already split, and guessing how to rejoin them would file the wrong text.
func takeBareBrief(fs *flag.FlagSet, opt *designOptions) error {
	rest := fs.Args()
	if len(rest) == 0 {
		return nil
	}
	if opt.issue != 0 || opt.brief != "" || opt.refresh != "" {
		return fmt.Errorf("unexpected argument %q — an idea, -issue, -brief and -refresh are mutually exclusive; pass one of the four", rest[0])
	}
	if err := fs.Parse(rest[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return errFlagsReported
	}
	if more := fs.Args(); len(more) > 0 {
		return fmt.Errorf("unexpected argument %q — put the whole idea in one pair of quotes: polako design \"<idea>\"", more[0])
	}
	if opt.issue != 0 || opt.brief != "" || opt.refresh != "" {
		return errors.New("an idea, -issue, -brief and -refresh are mutually exclusive — pass one of the four")
	}
	opt.brief = rest[0]
	return nil
}

// validateDesignSource is planConfig's either/or on -issue, -brief and
// -refresh: exactly one, a brief short enough to be a request rather than a
// document, and a refresh path shaped like a draft. It trims the brief in
// place, so the filed body never starts or ends with the shell's stray
// whitespace, and cleans the path to the form footers use.
func validateDesignSource(opt *designOptions) error {
	opt.brief = strings.TrimSpace(opt.brief)
	if opt.refresh = strings.TrimSpace(opt.refresh); opt.refresh != "" {
		opt.refresh = cleanRefreshPath(opt.refresh)
	}
	n := 0
	for _, set := range []bool{opt.issue > 0, opt.brief != "", opt.refresh != ""} {
		if set {
			n++
		}
	}
	switch {
	case n > 1:
		return errors.New("-issue, -brief and -refresh are mutually exclusive — pass one of them")
	case n == 0:
		return errors.New("design needs something to design from — pass -issue N (an open issue), " +
			"-refresh docs/designs/<name>.md (a draft to redo), or the idea itself: polako design \"<one sentence>\"")
	case len(opt.brief) > planBriefMax:
		return fmt.Errorf("-brief is %d characters — past %d that is a design doc's worth: "+
			"put it in an issue and pass -issue", len(opt.brief), planBriefMax)
	case opt.refresh != "":
		return plainDesignPath(opt.refresh)
	case briefNamesAFile(opt.brief):
		return fmt.Errorf("-brief is the path of a file, not its text — pass the text: polako design -brief \"$(cat %s)\"", opt.brief)
	}
	return nil
}

// briefNamesAFile catches the operator who typed a path and forgot $(cat …)
// (issue #904): filed as is, the path became the request and leaked a home
// directory onto a public issue. It refuses rather than reads the file — a
// mistyped path could post a private file to a public thread. A quoted `~`
// never met the shell, so it is expanded here. A directory found by stat isn't
// refused: the $(cat) hint wouldn't fit it, and a one-word idea may share a
// name with one. One line, not one word: a path can hold a space ("My Notes"),
// and a stat of a one-line idea finds nothing. One word anchored like a path
// is refused even when nothing is there — a typo'd name leaks the home
// directory just the same, and no idea starts with `/` or `./`.
func briefNamesAFile(brief string) bool {
	if brief == "" || strings.ContainsAny(brief, "\r\n") {
		return false
	}
	if !strings.ContainsFunc(brief, unicode.IsSpace) && briefAnchoredLikeAPath(brief) {
		return true
	}
	p := brief
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		p = filepath.Join(home, rest)
	}
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func briefAnchoredLikeAPath(brief string) bool {
	if filepath.IsAbs(brief) {
		return true
	}
	for _, prefix := range []string{"/", "~/", "./", "../", `.\`, `..\`} {
		if strings.HasPrefix(brief, prefix) {
			return true
		}
	}
	return false
}

// designConfig pins what parseFlags pins for work, then the three things that
// make processIssue a design run.
func designConfig(cfg config, opt designOptions, local localFlags) (config, error) {
	if err := pinConfig(&cfg, local); err != nil {
		return config{}, err
	}
	// Record kinds: design-run and design-issue, which stats and the pricing
	// line skip, so a merged plan document never reads as a merged fix.
	cfg.verb = designVerb
	// Not a preference: issueRun appends `no-evidence` when this is false, and
	// design-plan declares no evidence argument. True keeps the prompt bare.
	cfg.visualEvidence = true
	// -wait rides on strictOrder because handOffQuestion is its one reader
	// inside processIssue: set, a question polls the thread instead of
	// returning deferredError. A second reader there would break this mapping.
	cfg.strictOrder = opt.wait
	return cfg, nil
}

// runDesignVerb is main's `design` arm: parse, take work's sinks — stamped,
// since a design run opens a shift log the same way — then run, exiting the
// way work does.
func runDesignVerb(args []string) {
	cfg, opt, err := parseDesignFlags(args, os.Stdout)
	switch {
	case errors.Is(err, flag.ErrHelp):
		return
	case errors.Is(err, errFlagsReported):
		os.Exit(2) // the usage is already on screen
	case err != nil:
		sinks.fatal("design: %v", err)
	}
	useWorkSinks(cfg)
	defer liveOffOnPanic()
	ctx, stop := signal.NotifyContext(context.Background(), shutdownSignals()...)
	defer stop()
	if err := runDesign(ctx, cfg, opt, os.Stdout); err != nil {
		exitOnRunError(err)
	}
	sinks.closeLive()
}

// runDesign is the verb after parsing: preflight, then either the dry-run
// invocation or the run itself. A dry run from a brief ends in preflight —
// there is no issue number to print an invocation for.
func runDesign(ctx context.Context, cfg config, opt designOptions, out io.Writer) error {
	issue, err := designPreflight(ctx, &cfg, opt)
	if err != nil || issue == 0 {
		return err
	}
	if cfg.dryRun {
		return printIssueInvocation(ctx, cfg, issue, out)
	}
	return designRun(ctx, cfg, issue)
}

// designPreflight is preflightShared with no queue gate — the operator named
// the issue on the command line, or wrote it in -brief, the same opt-in
// -label stands for — then the issue -brief or -refresh files, then the two
// labels a design run can write, then the one issue itself. It returns the
// issue the run works: -issue's, -refresh's open request, or the number just
// filed. 0 with a nil error is a dry run that would have filed one, and so has
// no issue to work.
func designPreflight(ctx context.Context, cfg *config, opt designOptions) (int, error) {
	if err := preflightShared(ctx, cfg, nil); err != nil {
		return 0, err
	}
	issue := opt.issue
	if opt.brief != "" {
		// Before the label declarations below: the create's own retry declares
		// the one label it needs, and a dry run declares nothing.
		if cfg.dryRun {
			cfg.logf("Would file an issue labelled %s and work it, titled by %s or else %q — nothing filed or asked on a dry run",
				designLabel, briefTitleModel, designIssueTitle(opt.brief, briefSummary{}, false))
			return 0, nil
		}
		n, err := fileDesignIssue(ctx, *cfg, opt.brief)
		if err != nil {
			return 0, fmt.Errorf("could not file the design issue: %w — open it by hand and pass -issue", err)
		}
		cfg.logf("Filed issue #%d for the brief, labelled %s — rerun with -issue %d if this run stops early", n, designLabel, n)
		issue = n
	}
	if opt.refresh != "" {
		n, err := refreshRequest(ctx, *cfg, opt.refresh)
		if err != nil || n == 0 {
			return 0, err
		}
		issue, cfg.designRefresh = n, opt.refresh
	}
	// The issue first, so a refusal leaves the repository as it found it.
	labelled, err := checkDesignIssue(ctx, *cfg, issue)
	if err != nil {
		return 0, err
	}
	if opt.issue != 0 && labelled {
		// Named by number, a refresh request still refreshes. Only a labelled
		// issue can be one: the binary files them with the label.
		if cfg.designRefresh, err = refreshPathFor(ctx, *cfg, issue, true); err != nil {
			return 0, err
		}
	}
	if err := designClaimRefusal(ctx, *cfg, issue); err != nil {
		return 0, err
	}
	if !labelled {
		// Unlabelled but already holding a PR on its branch means work opened
		// it, and restart safety would supervise that code PR as if it were the
		// design. Every design run labels its issue before it starts, so a
		// labelled issue's PR is safe to take over.
		pr, err := prForBranch(ctx, *cfg, fmt.Sprintf("%s%d", cfg.branchPrefix, issue))
		if err != nil {
			return 0, err
		}
		if pr != nil {
			return 0, fmt.Errorf("issue #%d already has PR #%d (%s) from a run without the %s label — "+
				"that's implementation work, not a design; open a separate issue for the design",
				issue, pr.Number, pr.State, designLabel)
		}
	}
	// Declared before the run for the reason workGates gives awaiting-answer:
	// the run that applies it holds no grant that could create it. Not on a
	// dry run, which declares nothing.
	if !cfg.dryRun {
		for _, name := range []string{awaitingAnswerLabel, designLabel} {
			l := labelByName(name)
			_ = ensureLabel(ctx, *cfg, l.name, l.color, l.description)
		}
	}
	if !labelled {
		labelDesignIssue(ctx, *cfg, issue)
	}
	cfg.logf("%s", startupHeader(polakoVersion(), cfg.repo, fmt.Sprintf("issue #%d", issue), cfg.skill, cfg.poll))
	settingsBlock(*cfg, designPairs(*cfg))
	return issue, nil
}

// designIssueTitle is the title -brief files under: the model's title when
// summarizeBrief gave one, else the brief's opening words, cut the way plan
// cuts a milestone title from one.
func designIssueTitle(brief string, s briefSummary, ok bool) string {
	if ok {
		return "design: " + s.Title
	}
	return "design: " + briefTitle(brief)
}

// fileDesignIssue files the request -brief carries as a design issue and
// returns its number — like a refresh request, never `proposed`:
// the operator authored it at the command line, and the design label already
// keeps work off it. Same shape as fileRetireIssue, retry included.
func fileDesignIssue(ctx context.Context, cfg config, brief string) (int, error) {
	sum, ok := summarizeBrief(ctx, cfg, brief)
	args := []string{"issue", "create", "--title", designIssueTitle(brief, sum, ok),
		"--body", designIssueBody(brief, sum, ok), "--label", designLabel}
	if cfg.claims && cfg.claimsViewer != "" {
		// Filed already claimed, so no other shift can take it in the gap
		// before this one's claim (claimIssue then finds it held).
		args = append(args, "--assignee", "@me", "--label", claimsLabel)
	}
	raw, err := gh(ctx, cfg, args...)
	if err != nil {
		// A repository that has never had a design run has no `design` label
		// yet, and GitHub refuses to attach one that doesn't exist. Declare it
		// and retry the one call that failed, as fileRetireIssue does.
		l := labelByName(designLabel)
		if cerr := ensureLabel(ctx, cfg, l.name, l.color, l.description); cerr == nil {
			raw, err = gh(ctx, cfg, args...)
		}
	}
	if err != nil {
		return 0, err
	}
	return issueNumberFromCreateOutput(raw)
}

// designIssueView is the one read designPreflight makes of the issue.
type designIssueView struct {
	State  string `json:"state"`
	Labels []struct {
		Name string `json:"name"`
	} `json:"labels"`
	SubIssuesSummary struct {
		Total int `json:"total"`
	} `json:"subIssuesSummary"`
}

// checkDesignIssue refuses an issue no design run should touch, each with the
// move that fixes it, and reports whether it already carries the design
// label. A read only. These refuse on -dry-run too: they're facts about the
// issue, not a policy gate a preview could look past.
func checkDesignIssue(ctx context.Context, cfg config, issue int) (labelled bool, err error) {
	n := strconv.Itoa(issue)
	out, err := gh(ctx, cfg, "issue", "view", n, "--json", "state,labels,"+subIssuesField)
	if unknownJSONField(err) {
		// A gh from before sub-issues. Losing the container check costs a
		// refusal that would otherwise have fired; the other three still do.
		out, err = gh(ctx, cfg, "issue", "view", n, "--json", "state,labels")
	}
	if err != nil {
		return false, fmt.Errorf("could not read issue #%d — check it exists in %s: %w", issue, cfg.repo, err)
	}
	var v designIssueView
	if err := json.Unmarshal(out, &v); err != nil {
		return false, fmt.Errorf("unreadable `gh issue view` reply for #%d (is gh current?): %w", issue, err)
	}
	var labels []string
	for _, l := range v.Labels {
		labels = append(labels, l.Name)
	}
	switch {
	case !strings.EqualFold(v.State, "OPEN"):
		return false, fmt.Errorf("issue #%d is closed — reopen it to design it", issue)
	case v.SubIssuesSummary.Total > 0:
		return false, fmt.Errorf("issue #%d has sub-issues, so it's a container — a design request has no sub-issues; "+
			"open a separate issue for the design", issue)
	case slices.Contains(labels, needsHumanLabel):
		return false, fmt.Errorf("issue #%d is parked (%s) — `polako unpark %d` says why; "+
			"clear it with `polako unpark -apply %d` first", issue, needsHumanLabel, issue, issue)
	case slices.Contains(labels, proposedLabel):
		return false, fmt.Errorf("issue #%d still carries %s — drop %s first; exclusion beats inclusion",
			issue, proposedLabel, proposedLabel)
	}
	return slices.Contains(labels, designLabel), nil
}

// labelDesignIssue puts the design label on an issue named without it.
// Naming the issue on the command line is the human act; the label's job
// from here on is keeping work off it. A failed add isn't fatal — the design
// run itself doesn't need it.
func labelDesignIssue(ctx context.Context, cfg config, issue int) {
	if cfg.dryRun {
		cfg.logf("Issue #%d has no %q label — a real run would add it", issue, designLabel)
		return
	}
	if _, err := gh(ctx, cfg, "issue", "edit", strconv.Itoa(issue), "--add-label", designLabel); err != nil {
		cfg.narrate(sevWarning, "Could not add the %q label to #%d (%v) — add it by hand, or polako work may pick the issue up",
			designLabel, issue, err)
		return
	}
	cfg.logf("Issue #%d: added the %q label, so polako work leaves it alone", issue, designLabel)
}

// designPairs is work's startup recap minus what doesn't apply to one named
// issue, plus -wait when it's on.
func designPairs(cfg config) [][2]string {
	var pairs [][2]string
	for _, p := range preflightPairs(cfg) {
		switch p[0] {
		case "Shift":
			// stats skips design kinds, so its -shift pointer would name an
			// empty report — resumeHint drops it for the same reason.
			continue
		case "Dry run":
			p[1] = "printing the invocation only — no claude run, no GitHub write, no run data"
		case "Notify":
			p[1] = cfg.notifyCmd + " — on park, question, early stop"
		}
		pairs = append(pairs, p)
	}
	if cfg.strictOrder {
		pairs = append(pairs, [2]string{"Wait", "on — a question waits on the thread for a reply instead of exiting"})
	}
	return pairs
}

// designRun is processIssue once, wrapped in the four exits drain gives it.
// Only the fatal one returns an error; a question or a park is this verb
// finishing, not failing. The summary and the stopped notification go
// through drain's own shift.finish, so an unfinished issue is left out of
// the summary here exactly as it is there.
func designRun(ctx context.Context, cfg config, issue int) error {
	s := newShift(cfg)
	// Before the pickup, as drain does: a design issue merged by hand since
	// the last run left a worktree nothing else revisits.
	tidySweep(ctx, cfg, 0)
	cfg.narrate(sevSection, "=== Issue #%d ===", issue)
	cfg.sink().liveIssue(issue, cfg.repo, 0)
	st := &issueState{}
	err := processIssue(ctx, cfg, issue, st)
	reason, parked := parkReason(err)
	if deferred, ok := deferReason(err); ok {
		// Held in states rather than results: finish reads it back through
		// stillWaiting, the same as a drain's put-down issue.
		st.awaiting, st.baseline = true, deferred.baseline
		s.states[issue] = st
		cfg.narrate(sevTurn, "Your turn: answer the question on #%d — the next polako work shift "+
			"picks it up, or rerun polako design -issue %d", issue, issue)
		err = nil
	} else if parked {
		s.results = append(s.results, spend(st, issueResult{
			issue: issue, parked: true, reason: reason, parkEntries: parkEntriesOf(err),
		}))
		parkAndMoveOn(ctx, cfg, issue, st, reason, err)
		err = nil
	} else if errors.Is(err, errHandedOff) {
		s.results = append(s.results, spend(st, issueResult{issue: issue, handedOff: true}))
		err = nil
	} else if err != nil {
		resumeHint(cfg, issue, st)
		err = fmt.Errorf("issue #%d: %w", issue, err)
	} else {
		s.results = append(s.results, spend(st, issueResult{issue: issue, closedNoChange: st.closedNoChange}))
		designHandOff(ctx, cfg, issue, st)
	}
	return s.finish(ctx, err)
}

// designHandOff is the success line: which PR landed the document, and the
// next command. The skill chose the document's path, so the command names
// the doc the merged PR added; if that read fails, it says where to find it
// rather than guessing. Printed, never run: merging is a human gate, and
// chaining plan onto it would turn the merge into a trigger.
func designHandOff(ctx context.Context, cfg config, issue int, st *issueState) {
	if st.closedNoChange {
		cfg.logf("Issue #%d was closed with no change needed — no design doc to hand off", issue)
		return
	}
	merged, doc := "its PR merged", ""
	if pr, err := prForBranch(ctx, cfg, fmt.Sprintf("%s%d", cfg.branchPrefix, issue)); err == nil && pr != nil {
		merged = fmt.Sprintf("PR #%d merged", pr.Number)
		doc = designDocOf(ctx, cfg, pr.Number)
	}
	if doc != "" {
		cfg.logf("Issue #%d: %s — next: `polako plan -design %s` proposes its tickets", issue, merged, doc)
		return
	}
	cfg.logf("Issue #%d: %s — `polako status` lists the new design doc as draft; "+
		"`polako plan -design <that doc>` proposes its tickets", issue, merged)
}

// designDocOf is the design doc a design PR added: its one file directly
// under docs/designs/. "" when the read fails or the PR holds no such file.
func designDocOf(ctx context.Context, cfg config, pr int) string {
	out, err := gh(ctx, cfg, "pr", "view", strconv.Itoa(pr), "--json", "files")
	if err != nil {
		return ""
	}
	var view struct {
		Files []struct {
			Path string `json:"path"`
		} `json:"files"`
	}
	if json.Unmarshal(out, &view) != nil {
		return ""
	}
	for _, f := range view.Files {
		dir, name := path.Split(f.Path)
		if dir == planDocsDir+"/" && strings.HasSuffix(name, ".md") && f.Path != designsReadmePath {
			return f.Path
		}
	}
	return ""
}
