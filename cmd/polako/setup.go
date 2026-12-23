package main

// `polako setup` is a read-only readiness report: what a repository has for
// polako and what it is missing, one row per check, ending with the one
// command to run next (setup_next.go). `-apply` is the one thing
// that writes: it creates the labels the report found missing (issue #415),
// asks about the switches, and proposes the repo files it found missing
// through one PR (issue #416, setup_files.go) — each step a `[Y/n]`
// question on a terminal (or `-yes`, for a script), in a section of its own
// under the report (setupPrompt). Still no issue is ever touched, and no
// repo setting is changed.
//
// Every check degrades rather than fails the whole report: a tool missing
// from PATH, a gh too old for a field, a repository this gh cannot reach —
// each is its own row, "couldn't tell" where nothing here can honestly say
// more, so one broken probe never hides the rest of the picture.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

type setupOptions struct {
	dir          string
	repo         string
	label        string
	statsRepo    string
	apply        bool
	yes          bool
	policyLabels bool
}

// runSetup is the `setup` subcommand: parse its own flags, read what the
// checks below can tell, print the report, then — with -apply — write what
// it found missing. isTTY is whether in is a terminal: main passes
// isTerminal(os.Stdin); tests pass it directly, since a strings.Reader is
// never one.
func runSetup(ctx context.Context, args []string, in io.Reader, isTTY bool, out io.Writer, rpt report) error {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	fs.SetOutput(out)
	var opt setupOptions
	fs.StringVar(&opt.dir, "dir", ".", "path to the repository's main checkout, when -repo is not given")
	fs.StringVar(&opt.repo, "repo", "",
		"repository to check readiness for (owner/name), instead of whichever -dir is a checkout of")
	fs.StringVar(&opt.label, "label", "",
		"gate label polako work -label would use — checked as one more row, and named in the suggested command")
	fs.StringVar(&opt.statsRepo, "stats-repo", "", statsRepoHelp)
	fs.BoolVar(&opt.apply, "apply", false,
		"fix what the report found, asking first: missing labels, the switches, and one PR for repo files — "+
			"needs a terminal, or -yes")
	fs.BoolVar(&opt.yes, "yes", false,
		"with -apply, take the default answer for every step without asking — required when stdin isn't a terminal")
	fs.BoolVar(&opt.policyLabels, "policy-labels", false,
		"show the model:/effort: policy labels in the report too, and, with -apply, offer to create them "+
			"(tier aliases only) — see docs/behaviour.md")
	fs.Usage = verbUsageFunc(fs, "setup")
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
		return fmt.Errorf("unexpected argument %q — setup takes flags only", rest[0])
	}
	// Unattended means no prompts: -apply reads stdin, and a read that would
	// block forever with nobody there to answer it is exactly the failure
	// mode -yes exists to rule out. Checked before any gh call, the same as
	// every other flag-shape refusal here — errFlagsReported for the same
	// exit code, even though what follows is prose rather than usage.
	if setupApplyNeedsYes(opt.apply, opt.yes, isTTY) {
		fmt.Fprintln(out, "-apply is reading stdin that is not a terminal — pass -yes to take the "+
			"defaults for every step without asking, or run this where stdin is a terminal")
		return errFlagsReported
	}

	cfg, err := setupConfig(opt)
	if err != nil {
		return err
	}
	return runSetupChecks(ctx, cfg, opt, in, out, rpt)
}

// runSetupChecks is runSetup past its flags: the report, then, with
// -apply, its Changes section, then the one line saying what to run next.
// With -apply that line waits for the answers, since they change it (a
// gate label just named, a row just fixed), and comes once, at the very
// end: printed before the questions too, it came twice, and the first copy
// could name a command the answers made wrong.
func runSetupChecks(ctx context.Context, cfg config, opt setupOptions, in io.Reader, out io.Writer, rpt report) error {
	cfg, rows, defs := readSetup(ctx, cfg, opt.policyLabels)
	// After Ctrl+C every check still to run fails on the cancelled context,
	// and a report of those rows would read as a repo missing half its
	// setup. Print nothing rather than that.
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !opt.apply {
		renderSetup(out, rpt, cfg, rows, setupNextStep(ctx, cfg, rows, setupRerunLine(opt, cfg)))
		return setupVerdict(rows)
	}
	renderSetup(out, rpt, cfg, rows, "")
	// One prompt for every write pass below — see answers for why a run has
	// only one.
	prompt := newSetupPrompt(in, out, opt.yes)
	prompt.rpt = rpt
	var gateLabel string
	rows, gateLabel = applySetup(ctx, prompt, cfg, rows, defs)
	if gateLabel != "" {
		cfg.label = gateLabel
	}
	if ctx.Err() != nil {
		return ctx.Err() // a step cut short isn't a failed check
	}
	rows = applyClaims(ctx, prompt, cfg, rows)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	rows = applyDependabot(ctx, prompt, cfg, rows)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	rows = applyHealth(ctx, prompt, cfg, rows)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	rows = applySetupFiles(ctx, prompt, cfg, rows)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	prompt.switchesNote(setupLabelsURL(cfg))
	writeSetupNext(out, rpt, setupNextStep(ctx, cfg, rows, setupRerunLine(opt, cfg)))
	return setupVerdict(rows)
}

// setupVerdict is the exit code the rows earn: errSetupNotReady when a
// required one is missing.
func setupVerdict(rows []setupRow) error {
	if setupFailed(rows) {
		return errSetupNotReady
	}
	return nil
}

// setupLabelsURL is the repo's labels page, where its switches can be seen
// and deleted, or "" when gh didn't say where the repo lives.
func setupLabelsURL(cfg config) string {
	if cfg.repoURL == "" {
		return ""
	}
	return strings.TrimSuffix(cfg.repoURL, "/") + "/labels"
}

// errSetupNotReady marks a report that found a required row missing, so
// dispatchVerb's runReport exits nonzero. The report itself already said
// which row and what to do about it, so nothing more needs saying here.
var errSetupNotReady = errors.New("one or more required checks failed — see the rows above")

// setupApplyNeedsYes reports whether -apply would have to read a stdin
// nobody is there to answer: not -yes, and not a terminal either. Pulled out
// of runSetup so it can be tested as a pure function, without the flag-shape
// check needing an actual gh or claude on PATH to prove it lets a run past.
func setupApplyNeedsYes(apply, yes, isTTY bool) bool {
	return apply && !yes && !isTTY
}

// setupConfig resolves -dir and, when named, validates -repo's shape. Unlike
// tidyConfig and statusConfig it makes no gh call and requires no binary on
// PATH: every one of those is itself a row this report renders, not a reason
// to refuse before it can say so.
func setupConfig(opt setupOptions) (config, error) {
	cfg := config{
		ghBin:         "gh",
		claudeBin:     "claude",
		ghRetryWait:   ghRetryDelay,
		skill:         defaultSkill,
		label:         opt.label,
		statsRepoSpec: opt.statsRepo,
		// setup has no -branch-prefix; the claims row's hint looks for PRs on
		// the default one.
		branchPrefix: "issue-",
	}
	abs, err := filepath.Abs(opt.dir)
	if err != nil {
		return cfg, fmt.Errorf("resolving -dir: %w", err)
	}
	cfg.dir = abs

	repo, err := parseRepoFlag(opt.repo)
	if err != nil {
		return cfg, err
	}
	if repo != "" {
		cfg.repo, cfg.ghRepo = repo, repo
	}
	return cfg, nil
}

// --- reading ---

// setupRow is one line of the report: a name, a status ("ok", "missing" or
// "couldn't tell"), and the detail a human reads to act on it. required marks
// a row whose "missing" state fails the whole report — see setupFailed.
// optional marks one a ready repo can go without on purpose; the rest are
// recommended. Both only pick the checklist group (setup_render.go). isLabel
// marks a label's row, whose name is the label itself. warn marks an ok row
// whose detail still needs acting on, so the checklist marks it ! rather
// than ✓. detailAsIs marks a detail that opens with a name (a login), which
// sentence case would misspell.
type setupRow struct {
	name       string
	status     string
	detail     string
	required   bool
	optional   bool
	isLabel    bool
	warn       bool
	detailAsIs bool
}

const (
	setupOK      = "ok"
	setupMissing = "missing"
	setupUnknown = "couldn't tell"
)

// setupFailed reports whether any required row came back missing. A
// "couldn't tell" row never fails the report — a read gh cannot answer is
// exactly not a claim that something is wrong.
func setupFailed(rows []setupRow) bool {
	return slices.ContainsFunc(rows, func(r setupRow) bool { return r.status == setupMissing && r.required })
}

// readSetup runs every check in the order the report renders them: the three
// binaries first, since nothing past them can run without one; then what gh
// can say about the repository and whether Issues are on; then the
// independent git and claude checks; then sub-issue support, the tree checks
// issue #418 added (build tools, issue templates, CI workflow, branch
// protection, delete-branch-on-merge), and the labels, the last two of which
// need gh and the repository resolved. It hands back cfg too,
// with cfg.repo/cfg.ghRepo filled in when -repo was not given, and
// cfg.label when no -label was but a label carries the gate marker — the
// caller's own copy stops at whatever setupConfig resolved, and
// renderSetup's header and the last line need what this function
// discovered, not that earlier, possibly-empty copy. It also hands back
// the label defs it checked, so -apply (applySetup) works from the exact
// same list this read pass did rather than building its own second copy — two independent calls to setupLabelDefs would have to
// stay byte-for-byte in sync for applySetup's rows/defs correlation to hold.
func readSetup(ctx context.Context, cfg config, policyLabels bool) (config, []setupRow, []labelDef) {
	claudeOK := onPath(cfg.claudeBin)
	ghOK := onPath(cfg.ghBin)
	gitOK := onPath("git")
	rows := []setupRow{
		pathRow("claude", cfg.claudeBin, claudeOK),
		pathRow("gh", cfg.ghBin, ghOK),
		pathRow("git", "git", gitOK),
	}

	// The fix is said once, on the first row that needs what -dir lacks, and
	// every later row that needs it says why it can't tell — see
	// setup_checkout.go.
	gap := setupCheckoutGap(ctx, cfg, gitOK)
	noCheckout := gap.fix != "" && !gap.ghCanTry
	var repoGap string
	var permission *string
	fixShown := false
	switch {
	case !ghOK:
		rows = append(rows,
			setupRow{name: "gh repo view", status: setupUnknown, detail: "gh isn't on PATH"},
			setupRow{name: "issues enabled", status: setupUnknown, detail: "gh isn't on PATH"})
		repoGap = "the repository could not be read"
	case noCheckout && cfg.repo == "":
		rows = append(rows,
			setupRow{name: "gh repo view", status: setupMissing, required: true, detail: gap.fix},
			setupRow{name: "issues enabled", status: setupUnknown, detail: gap.why})
		repoGap, fixShown = gap.why, true
	default:
		result, err := retryRead(ctx, cfg, "gh repo view", func() (setupRepoViewResult, error) {
			return readSetupRepoView(ctx, cfg)
		})
		if err != nil {
			rows = append(rows,
				setupRow{name: "gh repo view", status: setupMissing, required: true,
					detail: fmt.Sprintf("could not read the repository (%v) — is gh authenticated, "+
						"and does -dir/-repo name a real repository?", err)},
				setupRow{name: "issues enabled", status: setupUnknown, detail: "the repository could not be read"})
			repoGap = "the repository could not be read"
		} else {
			cfg.repo, cfg.ghRepo = result.view.NameWithOwner, result.view.NameWithOwner
			cfg.visibility, cfg.repoURL = result.view.Visibility, result.view.URL
			if result.issuesKnown {
				// The full field set answered, viewerPermission included; an
				// empty one is GitHub saying no access, not an old gh.
				permission = &result.view.ViewerPermission
			}
			// No -label: the gate label is the one carrying setup's own
			// marker, the way status finds it, so a repo set up once isn't
			// told it has no gate label every time after. Unlike status, this
			// scopes nothing — it names the label in the rows and the last
			// line, since `work` still never scopes itself.
			var marked []string
			if cfg.label == "" {
				marked, _ = markedGateLabels(ctx, cfg)
				if len(marked) == 1 {
					cfg.label = marked[0]
				}
			}
			rows = append(rows, setupRepoOKRow(result.view, cfg.label, marked), setupIssuesEnabledRow(result))
		}
	}

	switch {
	case gap.fix != "" && !fixShown:
		// gh answered for -repo, or gh is missing, or the remote just isn't
		// called origin: origin/HEAD, the first row that needs the checkout,
		// carries the fix.
		rows = append(rows, setupRow{name: "origin/HEAD", status: setupMissing, required: true, detail: gap.fix})
	case noCheckout:
		rows = append(rows, setupRow{name: "origin/HEAD", status: setupUnknown, detail: gap.why})
	default:
		rows = append(rows, setupOriginHeadRow(ctx, cfg, gitOK))
	}
	if noCheckout {
		// These rows' fix is -apply's PR, which needs a repo to push to. Left
		// "missing", they would suggest it, and -apply would try it.
		for _, name := range []string{".gitignore", "CLAUDE.md", visionMdPath} {
			rows = append(rows, setupRow{name: name, status: setupUnknown, detail: gap.why,
				optional: name == visionMdPath})
		}
	} else {
		vision := setupVisionRow(cfg)
		vision.optional = true // plan-backlog is opt-in
		rows = append(rows, setupGitignoreRow(cfg), setupClaudeMdRow(cfg), vision)
	}
	rows = append(rows, setupPluginRow(ctx, cfg, claudeOK))
	rows = append(rows, setupSubIssueRow(ctx, cfg, repoGap))
	rows = append(rows, setupBuildToolsRow(cfg))
	rows = append(rows, setupTemplatesRow(cfg))
	rows = append(rows, setupCIWorkflowRow(cfg))
	if noCheckout {
		rows = append(rows, setupRow{name: "branch protection", status: setupUnknown, detail: gap.why})
	} else {
		rows = append(rows, setupBranchProtectionRow(ctx, cfg, repoGap, gitOK))
	}
	rows = append(rows, setupDeleteBranchOnMergeRow(ctx, cfg, repoGap))
	// Before the label rows: applyClaims, applyDependabot and applyHealth find
	// their rows as the first one named "claims", "dependabot" or "health", and
	// a -label of that name would otherwise come first. The stats repo's sits
	// with them, since it too is off until someone turns it on.
	claims := setupClaimsRows(ctx, cfg, repoGap, permission)
	claims[0].optional = true // a solo repo is ready without them
	rows = append(rows, claims...)
	rows = append(rows, setupDependabotRow(ctx, cfg, repoGap))
	rows = append(rows, setupHealthRow(ctx, cfg, repoGap))
	rows = append(rows, setupStatsRepoRow(ctx, cfg))
	// A check whose missing state is required is required when it passes
	// too, so the checklist keeps it under Required either way. setupFailed
	// still reads only missing rows.
	for i := range rows {
		if slices.Contains(setupRequiredChecks, rows[i].name) {
			rows[i].required = true
		}
	}
	defs := setupLabelDefs(cfg, policyLabels)
	rows = append(rows, setupLabelRows(ctx, cfg, repoGap, defs)...)
	return cfg, rows, defs
}

// setupRequiredChecks is every check above the labels whose missing row is
// required. The label rows carry their own, from labelDef.
var setupRequiredChecks = []string{"claude", "gh", "git", "gh repo view", "issues enabled", "origin/HEAD",
	"plugin", "issue templates", "can assign issues"}

func onPath(bin string) bool {
	_, err := exec.LookPath(bin)
	return err == nil
}

func pathRow(name, bin string, ok bool) setupRow {
	if ok {
		return setupRow{name: name, status: setupOK}
	}
	return setupRow{name: name, status: setupMissing, required: true,
		detail: fmt.Sprintf("%q not found on PATH", bin)}
}

// setupRepoView is the pair every other verb's own repo-view read already
// asks for (see repoView in main.go, tidyConfig, statusConfig), plus url,
// for the labels page the -apply section links to, and hasIssuesEnabled —
// asked for here alone, since a gh too old for it must not take the rest
// down with it. See readSetupRepoView.
type setupRepoView struct {
	NameWithOwner    string `json:"nameWithOwner"`
	Visibility       string `json:"visibility"`
	URL              string `json:"url"`
	HasIssuesEnabled *bool  `json:"hasIssuesEnabled"`
	// ViewerPermission is asked for beside hasIssuesEnabled, for the claims
	// rows (setupClaimsRows); the fallback read lacks it, and the rows then
	// read it themselves.
	ViewerPermission string `json:"viewerPermission"`
}

// setupRepoViewResult carries readSetupRepoView's answer through retryRead,
// which returns exactly one value: the view, and whether this gh answered
// hasIssuesEnabled at all.
type setupRepoViewResult struct {
	view        setupRepoView
	issuesKnown bool
}

// readSetupRepoView reads the repository, falling back to the smaller --json
// set every other verb already uses when a gh too old for hasIssuesEnabled
// rejects the whole call before it asks GitHub anything — the same shape
// listOpenIssues falls back through on an old gh's sub-issue fields.
func readSetupRepoView(ctx context.Context, cfg config) (setupRepoViewResult, error) {
	out, err := gh(ctx, cfg, "repo", "view", "--json", "nameWithOwner,visibility,url,hasIssuesEnabled,viewerPermission")
	issuesKnown := true
	if unknownJSONField(err) {
		issuesKnown = false
		out, err = gh(ctx, cfg, "repo", "view", "--json", "nameWithOwner,visibility,url")
	}
	if err != nil {
		return setupRepoViewResult{}, err
	}
	var v setupRepoView
	if err := json.Unmarshal(out, &v); err != nil {
		return setupRepoViewResult{}, fmt.Errorf("parsing repository view: %w", err)
	}
	return setupRepoViewResult{view: v, issuesKnown: issuesKnown}, nil
}

// setupRepoOKRow is what "gh repo view" reports once it has answered: the
// visibility, plus queueGate's own verdict — called rather than
// re-implemented, so this note can never drift from what a real `polako
// work` run would actually refuse on. Said here as advice: this report
// never refuses anything itself. marked is every label carrying the
// gate-label marker, read when no -label was given; more than one is why
// label is still empty.
func setupRepoOKRow(view setupRepoView, label string, marked []string) setupRow {
	detail := view.Visibility
	err := queueGate(view.Visibility, label, false, "")
	switch {
	case err != nil && len(marked) > 1:
		detail += fmt.Sprintf(" — more than one label is marked as the gate label (%s), "+
			"so pass -label to pick one", strings.Join(marked, ", "))
	case err != nil:
		detail += " — " + err.Error()
	case label != "":
		detail += " — gated by the " + label + " label"
	}
	return setupRow{name: "gh repo view", status: setupOK, detail: detail, warn: err != nil}
}

func setupIssuesEnabledRow(result setupRepoViewResult) setupRow {
	const name = "issues enabled"
	switch {
	case !result.issuesKnown:
		return setupRow{name: name, status: setupUnknown, detail: "this gh does not report hasIssuesEnabled"}
	case result.view.HasIssuesEnabled != nil && *result.view.HasIssuesEnabled:
		return setupRow{name: name, status: setupOK}
	default:
		return setupRow{name: name, status: setupMissing, required: true,
			detail: "enable Issues in the repository's settings"}
	}
}

// setupOriginHeadRow checks the one thing the skill assumes without asking:
// that `git symbolic-ref refs/remotes/origin/HEAD` resolves. A checkout made
// with `git init` plus `git remote add` has no such ref, and the first run
// would find out the hard way (issue #413).
//
// -dir not being a git checkout at all is a different problem from origin/
// HEAD merely being unset — `git remote set-head origin -a` fails with the
// same error a non-checkout gives `symbolic-ref`. readSetup catches that
// case first (setupCheckoutGap) and never calls this for it; the
// not-a-checkout branch below stays so the row is right on its own.
func setupOriginHeadRow(ctx context.Context, cfg config, gitOK bool) setupRow {
	const name = "origin/HEAD"
	if !gitOK {
		return setupRow{name: name, status: setupUnknown, detail: "git isn't on PATH"}
	}
	if _, notCheckout, err := originDefaultBranch(ctx, cfg); err != nil {
		if notCheckout {
			return setupRow{name: name, status: setupMissing, required: true,
				detail: fmt.Sprintf("-dir %s is not a git checkout", cfg.dir)}
		}
		return setupRow{name: name, status: setupMissing, required: true,
			detail: "run `git remote set-head origin -a`"}
	}
	return setupRow{name: name, status: setupOK}
}

// originDefaultBranch resolves origin's default branch name — stripped of
// its "origin/" prefix — via the same two git calls setupOriginHeadRow's own
// doc comment already draws a distinction between: notCheckout true means
// -dir isn't a git checkout at all, false with a non-nil err means it is,
// but origin/HEAD isn't set (`git remote set-head origin -a` fixes it).
// Shared with setupBranchProtectionRow (setup_advice.go), which needs the
// branch name itself, so the two rows don't each spawn their own git
// subprocess for the same question.
func originDefaultBranch(ctx context.Context, cfg config) (branch string, notCheckout bool, err error) {
	if _, err := git(ctx, cfg, "rev-parse", "--git-dir"); err != nil {
		return "", true, err
	}
	_, local, err := originHead(ctx, cfg)
	if err != nil {
		return "", false, err
	}
	return local, false, nil
}

// setupPluginRow reuses pluginVersion and skewComparison — the same reads
// preflight's own version-skew gate makes — so a repository is flagged here
// exactly when a real `polako work` run would warn or refuse over it.
func setupPluginRow(ctx context.Context, cfg config, claudeOK bool) setupRow {
	const name = "plugin"
	if !claudeOK {
		return setupRow{name: name, status: setupUnknown, detail: "claude isn't on PATH"}
	}
	cfg.pluginVersion, _, _ = pluginVersion(ctx, cfg)
	if cfg.pluginVersion == "" {
		return setupRow{name: name, status: setupUnknown,
			detail: fmt.Sprintf("couldn't read the installed %s plugin's version (`claude plugin list --json`)", pluginName)}
	}
	self, plugin, behind, ok := skewComparison(polakoVersion(), cfg)
	if ok && behind {
		return setupRow{name: name, status: setupMissing, required: true,
			detail: fmt.Sprintf("installed plugin (%s) is behind this binary (%s) — %s", plugin, self, skewRemedy())}
	}
	return setupRow{name: name, status: setupOK, detail: cfg.pluginVersion}
}

// setupSubIssueRow is advisory only: a gh that cannot file `--parent` still
// runs `polako work` and `polako plan` fine, epics filed flat instead — see
// ghCreatesSubIssues. repoGap, like every repo-scoped row's, is "" once the
// repository read fine, or else why it couldn't be — the row's detail.
func setupSubIssueRow(ctx context.Context, cfg config, repoGap string) setupRow {
	const name = "sub-issue support"
	if repoGap != "" {
		return setupRow{name: name, status: setupUnknown, detail: repoGap}
	}
	if ghCreatesSubIssues(ctx, cfg) {
		return setupRow{name: name, status: setupOK}
	}
	return setupRow{name: name, status: setupMissing,
		detail: "this gh can't file a child issue with `--parent` — epics work flat instead"}
}

// setupLabelDefs, policyLabelDefs, checkLabelDef, setupLabelRows and -apply's
// own write pass live in setup_apply.go — split out to keep this file closer
// to the repo's own median length.

// renderSetup and the checklist live in setup_render.go.

// suggestedWorkLine is the report's last line on a ready repo with open
// issues (see setupNextStep): the `polako work` invocation, -label included
// whenever one was named or found and -add-tools included whenever the
// build-tools row found something uncovered, so the suggestion matches what
// was actually checked.
func suggestedWorkLine(cfg config) string {
	cmd := "polako work" + setupDirFlag(cfg.dir)
	if cfg.label != "" {
		cmd += " -label " + cfg.label
	}
	cmd += setupStatsRepoFlag(cfg.statsRepoSpec)
	if tools, err := missingBuildTools(cfg); err == nil && len(tools) > 0 {
		cmd += " " + addToolsFlag(tools)
	}
	return cmd + " -dry-run"
}
