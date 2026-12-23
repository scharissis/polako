package main

// Command-line flags and the config they fill. parseFlags is the whole of the
// interface for `polako work`; each config field is documented at its
// declaration, and any flag's default can come from the environment — see
// applyEnvDefaults.

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type config struct {
	dir string
	// queueLock is work's held queue lock (queuelock.go), nil when none was
	// taken. run releases it; the process ending releases it too.
	queueLock *queueLock
	claudeBin string
	// ghBin is a test seam, not an interface: the suite is hermetic and never
	// calls a real gh, but the drain loop is mostly GitHub bookkeeping and is
	// worth covering end to end. No flag sets it — parseFlags pins it to "gh".
	ghBin string
	// ghRepo names the repository on every gh call, for a read that has to work
	// from a directory which is not a checkout of it. Empty — the drain's own
	// setting, always — lets gh resolve the repository from cfg.dir, which is
	// what every call here did before `status` existed. See gh().
	ghRepo string
	// ghRetryWait is how long retryRead waits between attempts at a GitHub read
	// that failed. A seam like ghBin rather than a flag: what it is really
	// waiting for is a network coming back after a wake, which is not a
	// preference anyone has, and the suite sets it low so a proved retry costs
	// no wall clock. parseFlags pins it to ghRetryDelay.
	ghRetryWait time.Duration
	// peek is the gap between the free conditional checks a wait makes between
	// full polls (peek.go). A seam like ghRetryWait, not a flag: pinConfig pins
	// it to defaultPeekInterval, and zero — every config a test builds by
	// hand — or anything at or above poll turns it off.
	peek time.Duration
	// resumeCeiling is the backstop below, and a seam for the same reason
	// ghRetryWait is: reaching it costs one process per resume, and the suite
	// proves the ceiling stops the loop rather than proving its size.
	// parseFlags pins it to defaultResumeCeiling.
	resumeCeiling int
	// env is extra "KEY=value" entries handed to every child this config
	// spawns — gh, git, claude, the notify hook — on top of the operator's
	// own environment, never instead of it. A test seam only: production
	// leaves it nil, so real runs inherit the environment byte-for-byte
	// (docs/hardening.md's HTTPS_PROXY passthrough depends on that). The
	// suite uses it to hand a child its fake-CLI handshake variables without
	// calling t.Setenv on the parent, which would bar the test from
	// t.Parallel(). See capture, dispatchClaude and notify.
	env []string
	// gitAuth is -git-auth: whether a shift's git signs in with gh's token
	// when origin is an SSH remote (gitauth.go).
	gitAuth string
	// gitEnv is the GIT_CONFIG_* entries signGitInWithGh settled on at
	// preflight, handed to every git and claude child on top of the
	// operator's own environment, never instead of it (gitChildEnv). nil
	// leaves git signing in however the operator set it up. gitHost is the
	// host it signs in to, for the fix an auth failure names.
	gitEnv  []string
	gitHost string
	// ui is where this config's work narrates — the process-wide sinks in
	// production (parseFlags leaves it nil and the wrappers below fall back
	// to sinks), a test's own capturing ui under the suite. Threaded rather
	// than global so parallel tests do not share one logger. See ui.go.
	ui *ui
	// verb is the supervisor verb driving this config: parseFlags sets "work",
	// designVerb marks a design run, and intake leaves it empty since its
	// records carry their own kinds. It only picks record kinds (recordKind)
	// and gates resumeHint's stats pointer, and names the verb in a
	// refusal's fix (polakoCmd) — never what a run does.
	verb         string
	skill        string
	branchPrefix string
	label        string
	// visibility is the repository's visibility as `gh repo view` last
	// reported it — set only by setup's own read (readSetup), for
	// applySetup's public-repo-no--label prompt. Every other verb reads
	// visibility off its own local repoView instead; this field exists so
	// that one read does not have to be threaded back out of readSetup by
	// hand.
	visibility string
	// ignoreSkew is consent to what versionSkewGate otherwise refuses:
	// starting a drain whose installed skill is an older release than this
	// binary, which is the #239 shape — a shift on a skill missing recent
	// cost fixes. The same override shape as ungated, for the same reason:
	// an operator testing a tip binary against an installed release is doing
	// something deliberate.
	ignoreSkew bool
	// ungated is consent to what queueGate otherwise refuses: working a public
	// repository's backlog with no label between "anyone opened an issue" and
	// "an unattended agent implements it".
	ungated        bool
	tools          string
	addTools       string
	permissionMode string
	model          string
	// effort is claude --effort — how hard a run thinks, one of the CLI's
	// closed set (effortLevels) or empty. Empty omits the flag and lets the
	// CLI resolve effort the way it would for a terminal session.
	effort string
	// remediationModel and remediationEffort point a remediation run — a
	// rebase, a red-check fix, a review reply against an open PR — somewhere
	// other than the -model/-effort cell. Empty (the default) means a
	// remediation run resolves exactly as an implementation run does, so
	// nothing about what any run dispatches changes today. See policy.go.
	remediationModel  string
	remediationEffort string
	// effortBySize is -effort-by-size verbatim — comma-separated SIZE=LEVEL
	// pairs — kept for the CLI-capability gate and -h. sizeEffort is it parsed
	// into size→level, what the policy reads. Both empty (the default) means
	// nothing reads an issue body and no run's effort changes. See policy.go.
	effortBySize string
	sizeEffort   map[string]string
	// modelBySize / sizeModel mirror effortBySize / sizeEffort for -model:
	// comma-separated SIZE=MODEL pairs, parsed into size→model. No
	// CLI-capability gate needed — unlike -effort, -model has always been a
	// plain claude flag. See policy.go.
	modelBySize string
	sizeModel   map[string]string
	poll        time.Duration
	retries     int
	retryWait   time.Duration
	stall       time.Duration
	// heartbeat is how long the terminal may stay quiet before a run says one
	// "still working" line, repeated every heartbeat of continued silence (0
	// disables). It watches the terminal, not the event stream: -stall samples
	// the stream and kills, this samples the terminal and speaks. For most of a
	// run the stream is busy and the terminal is quiet only because the sinks
	// filtered its events out. `polako plan` leaves it unset — the stage
	// recognizer the line names is an implement-issue thing.
	heartbeat time.Duration
	// The spend caps. maxCost and maxIssueTime bound one issue and park it
	// when it breaches; maxSessionCost bounds the whole drain and ends it
	// cleanly instead. They are what -stall is not: that watchdog catches
	// silence, and a run that loops productively but uselessly for hours
	// emits events the whole way.
	//
	// maxCost and maxSessionCost default to zero — off — unless an operator
	// asks for them. maxIssueTime does not: parseFlags pins it to
	// defaultMaxIssueTime (issue #256) — the #216 shift ($29.57, 90m30s on
	// one issue) is exactly what -stall cannot catch, and only a wall-clock
	// default needs no pricing, so it is the one cap on by default. `0` still
	// disables it.
	//
	// maxIssueTime counts the run time this drain spent on the issue, not the
	// wall clock since it was picked up: an issue spends most of its life
	// waiting for a person to merge its PR, and parking issues over how long
	// that took would punish nobody's slowness but the reviewer's.
	maxCost        float64
	maxIssueTime   time.Duration
	maxSessionCost float64
	// maxSessionUsage and maxWeekUsage are the plan's own limits rather than
	// this binary's arithmetic: percentages read off probeUsage's "session"
	// and "week (all models)" pools. Checked between issues exactly where
	// maxSessionCost is, for the same reason — ending a shift cleanly means
	// declining more work, not killing a run part-way — and like it, never a
	// park: nothing is wrong with the issue, so it stays in the queue for
	// whichever shift finds the pool reset. Both zero — off — unless an
	// operator sets one.
	maxSessionUsage int
	maxWeekUsage    int
	// maxIssues is `polako plan`'s and `polako health`'s ceiling on the issues
	// one run may create, epics included — shared by both the way maxCost
	// happens to be. Zero (the drain, always) disables the cap; dispatchClaude
	// counts `gh issue create` tool calls and kills the run the way the stall
	// watchdog does when the count reaches it. See errIssueCap and
	// runReport.issueCreates.
	maxIssues int
	skip      map[int]bool
	once      bool
	// strictOrder keeps the queue in strict ascending order, so an issue
	// waiting on a human answer holds up every issue behind it. Off by
	// default: the no-conflict guarantee comes from one issue being in flight
	// at a time, and an issue nobody is working is not in flight.
	strictOrder bool

	// dryRun resolves the next issue, says what it would do to it, and stops.
	// No claude process, no GitHub write, no run-data record — which is what
	// makes it safe to point at a repository nobody here has drained before.
	dryRun bool

	// Remote Control. A shift's runs are unattended by design and invisible
	// with it: while a run is in flight its output exists only in the terminal
	// that started it. remote asks for those runs to be watchable from
	// claude.ai/code or the mobile app instead.
	//
	// Re-armed on issue #471: the documented `--remote-control` flag never did
	// anything under -p (issue #82 — Claude Code accepted it, emitted a normal
	// init event, and never started the bridge), but the stream-json control
	// channel has a `remote_control` request that works headless, probed by
	// hand and undocumented. On, buildArgs and startClaude move the prompt
	// from argv to a stdin control_request plus a user message (see
	// remoteStdin) and add -n so the session list is legible; off keeps
	// today's argv byte for byte, no stdin at all. polako never waits on the
	// reply — a success logs the session URL once, an error logs the CLI's own
	// reason once, and no reply by the end of the run logs "stayed unwatched"
	// — so no reply shape, order or absence can hang, fail or re-dispatch a
	// run; the stall watchdog stays the only kill for a silent CLI.
	remote bool
	// remoteName is what one invocation is called in the operator's Remote
	// Control session list, set per run by issueRun and runRemediation —
	// polako <repo>#<issue> — the way addTools is: it names an issue, and the
	// recorder's own config must not change with every issue number.
	remoteName string
	// visualEvidence is the skill's own `evidence` argument, minted per run:
	// true (the default) sends nothing extra, so the prompt stays
	// byte-identical to before this flag existed; false appends `no-evidence`,
	// which SKILL.md reads as turning the whole evidence-ref channel off. It
	// also gates a review remediation's screenshot steps (reviewShoots). See
	// issueRun and docs/security.md's evidence-ref section.
	visualEvidence bool
	// dependabot lets this shift run the Dependabot pass (dependabot_pass.go)
	// once its queue empties. Only an off switch: the repo's own marked label
	// decides whether there is a pass at all.
	dependabot bool
	// designRefresh is the draft a design run refreshes, design-plan's
	// `$refresh` argument: issueRun appends it after the issue number. Set
	// per issue by designPreflight and issueConfig, never by a flag directly.
	designRefresh string
	// queue is what a shift learns about listing its own backlog and only wants
	// to find out — and say — once: that this gh is too old to see sub-issues,
	// and that there are proposals it is leaving behind the curation gate. A
	// pointer because config is passed by value everywhere: the drain lists the
	// backlog once per issue, so a bool would re-probe an old gh and re-log both
	// lines every time round the loop. Nil-safe because a config assembled
	// outside parseFlags — a test, mostly — carries no shared memo, and losing
	// it costs only the repetition. Nothing durable — a fact about this gh and
	// this shift, not orchestration state.
	queue *queueMemo
	// lostJobs is each finished Actions job already read, by id, and whether
	// it never started (jobNeverStarted), so a wait on a PR doesn't read it
	// again every poll. Nil just reads afresh. Like queue, never state.
	lostJobs map[string]bool
	// notifyCmd is run whenever the drain reaches a state a person has to move
	// past. Empty, the default, means no hook at all. See notify.go.
	notifyCmd string

	// Run-data capture. tag labels a batch of runs so configurations can be
	// compared later; rec is the sink: no local file when -metrics is off, no
	// upload without a stats repo.
	// postSummary is the one opt-in that shows those numbers to anybody else:
	// a numbers-only cost block in each PR's body (prcost.go).
	//
	// shiftID stamps every record this process writes, so `stats -shift` can
	// report on one drain rather than on whatever a time window happens to
	// catch. Generated per process and persisted nowhere but the records
	// themselves: nothing reads it back, so telemetry stays write-only.
	tag         string
	shiftID     string
	rec         *recorder
	postSummary bool
	// statsRepoSpec is -stats-repo as typed, and statsRepo the private repo it
	// resolved to at startup, empty for none (statsrepo.go).
	statsRepoSpec string
	statsRepo     string
	// statsRepoTimeout is a test seam over the lookup, each upload and stats'
	// download: zero, every real config, means each one's own timeout.
	statsRepoTimeout time.Duration

	// Where the per-shift log lives; empty means -log off. The file itself is
	// opened by preflight, which learns the repository it is named after.
	logDir  string
	verbose bool
	// live is -live: the footer under a shift on a capable terminal (live.go).
	// Presentation only — nothing a run does reads it.
	live bool
	// logPath is that file's full path, filled in by preflight once it is
	// opened (empty when -log is off or opening it failed). A park needs it
	// to point an operator back at the one place the exact refused tool call
	// survives — the reason posted to the issue thread cannot carry it, since
	// the tool detail can hold a local absolute path (see runReport.refusals).
	logPath string

	// repoURL is the repository's web address as gh reports it, filled in by
	// preflight beside repo: a park links its pushed branch with it, and the
	// host is whatever gh says, so a GitHub Enterprise repo links right too.
	// Never recorded.
	repoURL string

	// Filled in by preflight, recorded with every run: which repository this
	// is, which CLI produced its numbers, and which release of the skill it
	// drove. pluginVersion is empty when -skill names a hand-installed skill,
	// which has no plugin to report a version.
	repo          string
	claudeVersion string
	pluginVersion string
	// plugin is the installed plugin's own folder, which every run of a work
	// or design shift loads (pluginpin.go). Nil when there's none to name.
	plugin *pluginPin
	// resumeBase is the session total the last run on a resumed session
	// reported, set by dispatchRun on one run's own copy of config and nil
	// everywhere else. dispatchClaude hands it to ownSpend.
	resumeBase *runningTotal
	// provider is claudeProvider's answer, read once per shift beside
	// claudeVersion: anthropic, a third-party provider's own name, or empty.
	provider string
	// claims is whether the repository has claims on, as preflight read it
	// (claimsGate), and claimsViewer the account this shift claims issues as
	// — empty when claims are off, or on a dry run whose account couldn't be
	// read. See claims.go.
	claims       bool
	claimsViewer string
	// claimSettle is how long a claim waits before reading itself back
	// (claim.go). A seam like ghRetryWait: pinConfig pins it to
	// claimSettleDelay, and zero — a config a test builds by hand — waits not
	// at all.
	claimSettle time.Duration
	// handOverGrace is how long a new owner waits after its claim before the
	// first run on a branch already on origin (handoff.go). Same seam shape as
	// claimSettle: pinned to handOverGraceDelay, zero waits not at all.
	handOverGrace time.Duration
	// goBin is a test seam like ghBin: `polako update` is the one caller, for
	// `go env` and `go install`. No flag sets it — updateConfig pins it to
	// "go".
	goBin string
	// usage is the account's own plan, as of the one probe preflight (or
	// statusConfig) ran — nil when the probe never answered, never a zero
	// snapshot standing in for "could not tell". See usage.go.
	usage *usageSnapshot
	// usageTimeout bounds probeUsage's own exec, separate from execClaude's
	// stall watchdog — the probe never goes through execClaude. A seam like
	// ghRetryWait: parseFlags and statusConfig pin it to
	// defaultUsageProbeTimeout, and a test shrinks it to prove the timeout
	// path without waiting out the real one.
	usageTimeout time.Duration
}

// defaultTools is the --allowedTools set for unattended runs: everything the
// implement-issue skill needs, plus the build/test entry points of the common
// ecosystems. Replace it with -tools, or extend it with -add-tools.
//
// gh is granted per subcommand rather than as Bash(gh:*). The run's input —
// issue bodies and comments — is attacker-controllable on any repository that
// accepts issues from outside the team, and a blanket grant hands it `gh api`,
// `gh secret set` and `gh repo delete`. Verb-level grants are not enough
// either: `gh pr:*` includes `gh pr merge`, which would let a run merge its
// own PR past the human check, and `gh issue:*` includes
// `gh issue edit --add-label`, which would let one labelled issue pull an
// unlabelled one into a -label-gated queue.
//
// The skill itself only needs issue view/comment and pr create. The read-only
// pr lookups are here because a resumed run orients itself before deciding
// what to do, and a gh call that raises a prompt hangs an unattended run
// silently — the one failure mode worse than being too narrow. The checks and
// run lookups are what a CI remediation diagnoses a red build with; they read
// and nothing else, which is why `gh run:*` is not granted — that would carry
// `gh run rerun`, `gh run cancel` and `gh run delete`. Nothing else that writes
// is granted; that is what -add-tools is for.
//
// The one label command the skill does need is not here either: it is minted
// per run and pinned to that run's issue number — see issueLabelTools.
//
// Bash(evals/run.sh:*) is here for the one repository that has such a script —
// polako itself, drained by polako. A run that changes a shipped SKILL.md runs
// the eval cases its change touches (CLAUDE.md, "The suite is the
// verification"); the grant is a fixed prefix because the skill invokes the
// main checkout's copy of the script from that checkout's cwd, passing
// --plugin-dir to aim it at the worktree. On every other repo the path does
// not exist, so the entry grants nothing. On polako itself it runs the eval
// suite — nested `claude` sessions and real spend, the same class as the
// Bash(go:*)/Bash(python:*) entries below. The skill passes run.sh with
// --max-cost, but a prefix grant does not force the argument, so treat this
// as narrowing the audit trail, not capping the blast radius.
const defaultTools = "Bash(git:*)," +
	"Bash(gh issue view:*),Bash(gh issue comment:*)," +
	"Bash(gh pr create:*),Bash(gh pr view:*),Bash(gh pr list:*),Bash(gh pr diff:*)," +
	"Bash(gh pr checks:*),Bash(gh run list:*),Bash(gh run view:*)," +
	"Read,Write,Edit,Glob,Grep,TodoWrite,Skill," +
	"Bash(npm:*),Bash(npx:*),Bash(pnpm:*),Bash(yarn:*)," +
	"Bash(go:*),Bash(cargo:*),Bash(make:*)," +
	"Bash(python:*),Bash(python3:*),Bash(pytest:*),Bash(uv:*)," +
	"Bash(dotnet:*),Bash(mvn:*),Bash(gradle:*)," +
	"Bash(evals/run.sh:*)"

// defaultMaxIssueTime is -max-issue-time's default (issue #256). #239's two
// normal shifts ran 30m10s and 34m29s of run time; the #216 shift this ticket
// cites ran 90m30s and cost $29.57 on one issue with -stall powerless to
// catch it, since it kept emitting events the whole way. 45m sits above the
// normal range and at half of #216's length, so that shape parks with spend
// to spare rather than at the wire. `-max-issue-time 0` restores the old
// unbounded behaviour.
const defaultMaxIssueTime = 45 * time.Minute

// verbUsage is the bare invocation's answer: the one line of etymology that
// explains the name, then the verbs. It lists only verbs that exist, so the
// usage never advertises a verb that errors. Verbs are grouped by when you
// reach for them, each line saying what goes in and what comes out, because
// this is the first thing a returning user sees (issue #730). Under each
// verb, indented deeper, is its first -h example (issue #931). Group
// headings stay unindented so usageVerbs reads only the verb lines.
func verbUsage(w io.Writer) {
	ex := func(verb string) string { return "          " + verbHelps[verb].examples[0].cmd + "\n" }
	fmt.Fprint(w,
		"polako — Croatian for \"take it slow\": works a GitHub issue backlog to zero,\n"+
			"one issue at a time, with a human at every gate.\n\n"+
			"Usage: polako <verb> [flags]\n\n"+
			"New repo? Run polako setup.\n\n"+
			"Get ready\n"+
			"  setup   a repo → what polako still needs; -apply fixes what it can\n"+ex("setup")+"\n"+
			"Fill the backlog\n"+
			"  design  an idea → a design doc, in a PR you merge\n"+ex("design")+
			"  plan    a design doc or a -brief → proposed issues\n"+ex("plan")+
			"  health  the repo's code → proposed issues for what looks off\n"+ex("health")+"\n"+
			"Work it\n"+
			"  work    open issues → one PR at a time, each waiting on your merge\n"+ex("work")+"\n"+
			"Look after it\n"+
			"  status  GitHub → where the backlog stands and what waits on you\n"+ex("status")+
			"  stats   local run data → what runs cost and how they went\n"+ex("stats")+
			"  unpark  needs-human issues → why each parked; -apply asks to clear each\n"+ex("unpark")+
			"  tidy    finished issues → their worktrees and branches; -apply removes them\n"+ex("tidy")+
			"  update  installed plugin and binary → the published release\n"+ex("update")+"\n"+
			"design, plan, health and work start unattended Claude runs; the rest don't.\n"+
			"'polako <verb> -h' shows a verb's examples and main flags;\n"+
			"'polako help <verb>' shows every flag in full.\n")
}

// verbHint is the bare-flags answer's guess at the verb, from the first flag.
// It suggests only a command that parses: `work` for work's flags, and for
// -design, plan when the value reads as a doc path and design when it reads
// as an idea — the slip an operator makes reaching for the design verb. Any
// other flag gets no guess, since a wrong one costs a second failed command.
// Arguments are shell-quoted, so the suggestion pastes back as typed.
func verbHint(args []string) string {
	name, value, hasValue := strings.Cut(strings.TrimLeft(args[0], "-"), "=")
	rest := args[1:]
	if !hasValue && len(rest) > 0 {
		value, rest = rest[0], rest[1:]
	}
	quoted := func(words []string) string {
		q := make([]string, len(words))
		for i, w := range words {
			q[i] = shellQuote(w)
		}
		return strings.Join(q, " ")
	}
	switch {
	case value == "" && (name == "design" || name == "brief"):
		// Nothing to read the intent from, so no guess.
	case name == "design":
		if !strings.ContainsAny(value, " \t\n") &&
			(strings.HasSuffix(value, ".md") || strings.Contains(value, "/")) {
			return fmt.Sprintf("did you mean `polako plan %s`?", quoted(args))
		}
		return fmt.Sprintf("did you mean `polako design %s`?", quoted(append([]string{value}, rest...)))
	case name == "brief":
		tail := quoted(append([]string{value}, rest...))
		return fmt.Sprintf("did you mean `polako design %s` (a design doc) or `polako plan -brief %s` (issues)?", tail, tail)
	}
	var cfg config
	var w workFlags
	var local localFlags
	fs := flag.NewFlagSet("work", flag.ContinueOnError)
	registerWorkFlags(fs, &cfg, &w, &local)
	if fs.Lookup(name) != nil {
		return fmt.Sprintf("did you mean `polako work %s`?", quoted(args))
	}
	return fmt.Sprintf("pick one below; 'polako <verb> -h' shows which verb takes -%s.", name)
}

// verbError is what a command line with no known verb gets. Plain, it is
// the sentence it has always been; the verb table prints after it either way.
func verbError(args []string) *fixError {
	help := []fixStep{{"See every verb", "polako help"}}
	if strings.HasPrefix(args[0], "-") {
		hint := verbHint(args)
		return &fixError{
			plain:    "polako needs a verb before any flags — " + hint,
			headline: "A verb goes before any flags",
			reason:   upperFirst(hint),
			fixes:    help,
		}
	}
	return &fixError{
		plain:    fmt.Sprintf("unknown verb %q", args[0]),
		headline: fmt.Sprintf("Unknown verb %q", args[0]),
		reason:   "polako takes a verb first, then that verb's flags.",
		fixes:    help,
	}
}

func parseFlags() config {
	var cfg config
	var w workFlags
	var local localFlags
	registerWorkFlags(flag.CommandLine, &cfg, &w, &local)
	// Before Parse, so an argument on the command line always wins over a
	// preference set in the environment.
	if err := applyEnvDefaults(flag.CommandLine); err != nil {
		sinks.fatal("%s", upperFirst(err.Error()))
	}
	flag.Parse()

	// Rejected here, before the process commits to anything: a bad policy
	// value would otherwise surface as a usage error an hour in, looking like
	// a crash. Same exit shape as an unparseable env default above.
	if err := validatePolicyFlags(&cfg); err != nil {
		sinks.fatal("%s", upperFirst(err.Error()))
	}

	// Answered before anything else a flag implies, so it stays usable on a
	// machine where -dir points nowhere: this is the flag an operator reaches
	// for when the startup warning says the two halves disagree.
	if w.version {
		fmt.Println(describeVersion())
		os.Exit(0)
	}

	if err := pinConfig(&cfg, local); err != nil {
		sinks.fatal("%s", upperFirst(err.Error()))
	}
	cfg.verb = "work"
	cfg.skip = parseSkip(w.skip)
	return cfg
}

// workFlags holds the two work flags no config field takes as typed. Fields
// for the same reason localFlags has them: declaredFlags scans for `&x.y`.
type workFlags struct {
	skip    string
	version bool
}

// registerWorkFlags registers work's flags and help on fs. main passes
// flag.CommandLine; help_test.go passes a fresh set, so it can run work's -h
// without touching the process-wide one.
func registerWorkFlags(fs *flag.FlagSet, cfg *config, w *workFlags, local *localFlags) {
	fs.BoolVar(&w.version, "version", false, "print the version of this binary and exit")
	registerIssueFlags(fs, cfg, defaultSkill, defaultTools, local)
	fs.StringVar(&cfg.label, "label", "", "only process issues carrying this label (empty = all)")
	fs.BoolVar(&cfg.ungated, "ungated", false,
		"work a public repository without a -label gate (anyone who can open an issue can feed the queue)")
	registerPolicyFlags(fs, cfg)
	fs.Float64Var(&cfg.maxSessionCost, "max-session-cost", 0,
		"end the shift between issues once its runs have cost this many dollars (0 disables)")
	fs.IntVar(&cfg.maxSessionUsage, "max-session-usage", 0,
		"pause the shift between issues while the plan's current-session usage is at or over this percent, waiting the pool's own reset out then carrying on (0 disables)")
	fs.IntVar(&cfg.maxWeekUsage, "max-week-usage", 0,
		"pause the shift between issues while the plan's current-week usage is at or over this percent, waited out the same way — a weekly reset can be days off (0 disables)")
	fs.StringVar(&w.skip, "skip", "", "comma-separated issue numbers to skip (head-of-line escape hatch)")
	fs.BoolVar(&cfg.once, "once", false,
		"process a single issue to a merge, a park or a question, then exit")
	fs.BoolVar(&cfg.strictOrder, "strict-order", false,
		"work issues in strict ascending order: wait on one that asked a question instead of moving past it")
	fs.BoolVar(&cfg.dryRun, "dry-run", false,
		"resolve the next issue, print the claude invocation it would get, and exit without running or writing anything")
	fs.BoolVar(&cfg.visualEvidence, "visual-evidence", true,
		"let the skill, and a review remediation asked for them, publish before/after screenshots to the polako-evidence ref (false appends no-evidence to the skill invocation and drops the review prompt's screenshot steps)")
	fs.BoolVar(&cfg.dependabot, "dependabot", true,
		"once the queue empties, ask Dependabot to rebase its open PRs and wait on their checks, where polako setup turned that on (false skips it this shift)")
	fs.Usage = verbUsageFunc(fs, "work")
}

// localFlags holds -metrics and -log as typed, until pinConfig turns them
// into the recorder and the shift log's directory. Fields rather than two
// bare pointers so the registrations keep the `&x.y` shape declaredFlags
// (notify_test.go) scans for.
type localFlags struct {
	metrics string
	log     string
}

// registerIssueFlags registers the flags that steer one issue's runs — every
// one processIssue reads — shared by work and design so the two verbs spell
// and explain each the same way. skill and tools are the only defaults that
// differ between them. -dry-run stays with each verb, since what it previews
// differs.
func registerIssueFlags(fs *flag.FlagSet, cfg *config, skill, tools string, local *localFlags) {
	fs.StringVar(&cfg.dir, "dir", ".", "path to the repository's main checkout")
	fs.StringVar(&cfg.claudeBin, "claude", "claude", "claude binary to invoke")
	fs.StringVar(&cfg.skill, "skill", skill, "skill to run per issue")
	fs.StringVar(&cfg.branchPrefix, "branch-prefix", "issue-", "branch name prefix the skill uses")
	fs.BoolVar(&cfg.ignoreSkew, "ignore-skew", false,
		"start even when the installed skill is an older release than this binary (default: refuse — see docs/install.md)")
	fs.StringVar(&cfg.tools, "tools", tools,
		"comma-separated --allowedTools for unattended runs")
	fs.StringVar(&cfg.addTools, "add-tools", "",
		"extra --allowedTools entries, appended to -tools instead of replacing it")
	fs.StringVar(&cfg.permissionMode, "permission-mode", "acceptEdits", "claude --permission-mode")
	fs.DurationVar(&cfg.poll, "poll", 5*time.Minute, "interval between full GitHub checks while waiting on a PR or a reply, with a free check every "+
		defaultPeekInterval.String()+" in between")
	fs.IntVar(&cfg.retries, "retries", 3, "resume attempts after a crashed claude run (nonzero exit)")
	fs.DurationVar(&cfg.retryWait, "retry-wait", 30*time.Second, "wait before each resume attempt")
	fs.DurationVar(&cfg.stall, "stall", 15*time.Minute, "kill and resume a run with no output events for this long (0 disables)")
	fs.DurationVar(&cfg.heartbeat, "heartbeat", 5*time.Minute,
		"say a one-line note while a run is quiet on the terminal, repeated every interval of continued silence (0 disables)")
	fs.Float64Var(&cfg.maxCost, "max-cost", 0,
		"park an issue once this shift's runs on it have cost this many dollars (0 disables)")
	fs.DurationVar(&cfg.maxIssueTime, "max-issue-time", defaultMaxIssueTime,
		"park an issue once this shift's runs on it have taken this much run time (0 disables)")
	fs.StringVar(&cfg.notifyCmd, "notify", "",
		"command to run when polako needs a human, with context in "+notifyPrefix+"* (see docs/reference.md)")
	fs.BoolVar(&cfg.remote, "remote", true,
		"register each run with Remote Control, watchable and typeable from claude.ai/code or the phone")
	fs.StringVar(&cfg.tag, "run-tag", "", "label recorded with every run, for comparing one batch against another")
	fs.BoolVar(&cfg.postSummary, "post-summary", false,
		"keep a cost block in each PR's body: runs, dollars, tokens and run time, one line per shift")
	fs.StringVar(&local.metrics, "metrics", "",
		`directory for run-data records, or "off" (default ~/.polako/metrics)`)
	fs.StringVar(&cfg.statsRepoSpec, "stats-repo", "", statsRepoHelp)
	fs.StringVar(&local.log, "log", "",
		`directory for the full per-shift log, or "off" (default ~/.polako/logs)`)
	fs.BoolVar(&cfg.verbose, "verbose", false,
		"mirror the full claude event stream and its stderr to the terminal, not only the shift log")
	fs.BoolVar(&cfg.live, "live", true,
		"on a terminal, keep a footer under the shift that says what it is doing now (off when piped)")
	fs.StringVar(&cfg.gitAuth, "git-auth", gitAuthAuto,
		"how git signs in when origin is an SSH remote: auto (gh's token, when it can push what the key can), gh (gh's token, scopes unread) or ssh (your key, as set up)")
}

// pinConfig fills in everything no flag sets, once the flags are parsed: the
// recorder and shift log, the shift id, and the seams tests override. Shared
// by work and design so a design run is given exactly what a work run is.
func pinConfig(cfg *config, local localFlags) error {
	metrics, logSpec := local.metrics, local.log
	// A dry run writes nothing, run data and shift log included. Both are
	// preferences an operator may well have set in their environment and
	// forgotten, and a record of a run that never happened is worse than no
	// record at all.
	if cfg.dryRun {
		metrics = metricsOff
		logSpec = metricsOff
	}
	cfg.rec = newRecorder(metrics)
	cfg.logDir = resolveLogDir(logSpec)
	cfg.shiftID = newShiftID()
	cfg.queue = new(queueMemo)
	cfg.lostJobs = map[string]bool{}
	cfg.ghBin = "gh"
	cfg.ghRetryWait = ghRetryDelay
	cfg.peek = defaultPeekInterval
	cfg.resumeCeiling = defaultResumeCeiling
	cfg.usageTimeout = defaultUsageProbeTimeout
	cfg.claimSettle = claimSettleDelay
	cfg.handOverGrace = handOverGraceDelay
	abs, err := filepath.Abs(cfg.dir)
	if err != nil {
		return fmt.Errorf("resolving -dir: %w", err)
	}
	cfg.dir = abs
	return nil
}

// registerModelFlags registers -model and -effort, the two dispatch knobs
// every verb that runs issues takes. The size and remediation policy flags
// in registerPolicyFlags are work's alone.
func registerModelFlags(fs *flag.FlagSet, cfg *config, modelDefault string) {
	// A non-empty default is printed by the flag package itself, so the
	// "empty =" clause is only true, and only said, when there is none.
	modelHelp := "claude --model for every run"
	if modelDefault == "" {
		modelHelp += " (empty = whatever the CLI defaults to)"
	}
	fs.StringVar(&cfg.model, "model", modelDefault, modelHelp)
	fs.StringVar(&cfg.effort, "effort", "",
		"claude --effort for every run — one of "+strings.Join(effortLevels, ", ")+" (empty = whatever the CLI defaults to)")
}

// registerPolicyFlags registers the six flags that steer which model and how
// much effort a run gets — split out of parseFlags to keep it under
// sizebudget_test.go's funcBudget. Called before applyEnvDefaults, which
// needs every flag already registered to set its default from the
// environment.
func registerPolicyFlags(fs *flag.FlagSet, cfg *config) {
	registerModelFlags(fs, cfg, "")
	fs.StringVar(&cfg.remediationModel, "remediation-model", "",
		"claude --model for remediation runs against an open PR — rebase, red-check fix, review reply (empty = the -model cell, then the CLI default)")
	fs.StringVar(&cfg.remediationEffort, "remediation-effort", "",
		"claude --effort for remediation runs against an open PR — one of "+strings.Join(effortLevels, ", ")+" (empty = the -effort cell, then the CLI default)")
	fs.StringVar(&cfg.effortBySize, "effort-by-size", "",
		"claude --effort by the issue's Estimate: line, e.g. S=medium,L=max — SIZE one of S,M,L, level one of "+strings.Join(effortLevels, ", ")+"; below an effort: label, above -effort; implementation runs only (empty = off, no body read)")
	fs.StringVar(&cfg.modelBySize, "model-by-size", "",
		"claude --model by the issue's Estimate: line, e.g. S=sonnet,L=opus — SIZE one of S,M,L; below a model: label, above -model; implementation runs only (empty = off, no body read)")
}

// validatePolicyFlags checks the six flags registerPolicyFlags registers,
// once Parse has filled cfg from the command line and the environment, and
// fills cfg.sizeEffort / cfg.sizeModel. Split out of parseFlags alongside
// registerPolicyFlags; the caller turns a non-nil error into sinks.fatal,
// before the process commits to anything else.
func validatePolicyFlags(cfg *config) error {
	if err := validateEffort("-effort", cfg.effort); err != nil {
		return err
	}
	if err := validateEffort("-remediation-effort", cfg.remediationEffort); err != nil {
		return err
	}
	if err := validateGitAuth(cfg.gitAuth); err != nil {
		return err
	}
	var err error
	if cfg.sizeEffort, err = parseEffortBySize(cfg.effortBySize); err != nil {
		return err
	}
	cfg.sizeModel, err = parseModelBySize(cfg.modelBySize)
	return err
}

// envPrefix namespaces the variables that set flag defaults: -post-summary
// reads POLAKO_POST_SUMMARY.
const envPrefix = "POLAKO_"

// envUsage is the one line of help that makes the mechanism discoverable. A
// default nobody knows how to set is a default nobody sets. example is
// FLAG=value for a flag the calling verb actually has — help_test.go holds
// each verb to that, since an example naming another verb's flag teaches a
// variable that does nothing there.
func envUsage(example string) string {
	return "Any flag can take its default from the environment:\n" +
		"POLAKO_<FLAG>, e.g. " + envPrefix + example + ". Arguments win.\n"
}

// envExempt are the flags the environment may not set. These are actions
// rather than preferences, and each one left in a profile turns every later
// run into something other than what its operator typed that day.
// POLAKO_VERSION is exactly the variable a Dockerfile or CI job pins an
// install with; POLAKO_DRY_RUN is the one an operator exports to preview an
// unfamiliar repository once and then forgets, after which the nightly drain
// reports success on a backlog nobody touched. POLAKO_APPLY is that risk
// mirrored onto `tidy`: a forgotten export would turn every future dry-run
// preview into a live worktree-and-branch deletion run, which is exactly the
// case -dry-run defaulting on is meant to prevent for the reason -apply
// exists at all. POLAKO_YES mirrors the same risk onto `setup -apply`: it is
// the flag that turns "ask before every write" into "write without asking",
// and a forgotten export would make every future setup run silent.
// POLAKO_ISSUE would be `design -issue` left in a profile: every later bare
// `polako design`, in any -dir, labels and runs opus on that one number
// instead of refusing for want of one. POLAKO_BRIEF is the same risk one
// step worse: a bare `polako design` would file a new issue every time.
// POLAKO_REFRESH is POLAKO_ISSUE again, by path.
var envExempt = map[string]bool{"version": true, "dry-run": true, "apply": true, "yes": true, "issue": true, "brief": true,
	"refresh": true, "retire": true}

// applyEnvDefaults lets an operator set a per-machine default for any flag, so
// a preference they always want lives in a shell profile instead of being
// typed on every invocation. Call it before Parse: the command line is read
// afterwards, so an argument always wins.
//
// A value the flag cannot parse stops the process rather than being skipped.
// Ignoring it would leave a preference that was set, looks set, and does
// nothing — which for an unattended run is the worst of the three outcomes.
func applyEnvDefaults(fs *flag.FlagSet) error {
	var err error
	fs.VisitAll(func(f *flag.Flag) {
		if err != nil || envExempt[f.Name] {
			return
		}
		name := envVarName(f.Name)
		v, ok := os.LookupEnv(name)
		if !ok {
			return
		}
		if serr := f.Value.Set(v); serr != nil {
			// flag's own parse errors are terse ("parse error"), and this one
			// stops a drain before it starts, so say what to do about it.
			err = fmt.Errorf("%s=%q is not a valid -%s (%w) — fix the value or unset the variable",
				name, v, f.Name, serr)
			return
		}
		// Keep -h honest: PrintDefaults reports DefValue, and the default in
		// force is now the one the environment set.
		f.DefValue = f.Value.String()
	})
	return err
}

// envVarName is the variable that sets one flag's default.
func envVarName(flagName string) string {
	return envPrefix + strings.ToUpper(strings.ReplaceAll(flagName, "-", "_"))
}

// flagWasSet reports whether name was typed on this invocation's argv —
// fs.Visit only reports flags Parse actually set from args, unlike
// applyEnvDefaults's f.Value.Set, which never touches that set. Shared by
// stats's -since/-window collision check and status's -label source, both of
// which need "was this flag typed" rather than "is its value non-zero" — an
// explicit zero-ish value (-since 0s) is a real, if odd, one to type.
func flagWasSet(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			set = true
		}
	})
	return set
}

// parseBySize reads one of the policy-by-size flags: comma-separated
// SIZE=VALUE pairs, SIZE one of S/M/L. example is a valid spec in that flag's
// own flavor, shown in the malformed-entry error — S=medium,L=max for
// -effort-by-size, S=sonnet,L=opus for -model-by-size, never the other
// flag's wording. validate checks VALUE against the flag's own closed set —
// effortLevels for -effort-by-size, modelLabelValue for -model-by-size.
// Empty yields a nil map — the off state the policy and the body read both
// key on. Unlike parseSkip a bad entry is fatal, not ignored: an unattended
// run must not discover the typo when the first S issue rejects a bad value
// an hour in.
func parseBySize(flagName, spec, example string, validate func(string) error) (map[string]string, error) {
	if strings.TrimSpace(spec) == "" {
		return nil, nil
	}
	m := map[string]string{}
	for _, pair := range strings.Split(spec, ",") {
		k, v, ok := strings.Cut(pair, "=")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if !ok || k == "" || v == "" {
			return nil, fmt.Errorf("-%s %q: each entry is SIZE=VALUE, e.g. %s", flagName, spec, example)
		}
		if k != "S" && k != "M" && k != "L" {
			return nil, fmt.Errorf("-%s %q: %q is not a size — use S, M or L", flagName, spec, k)
		}
		if err := validate(v); err != nil {
			return nil, fmt.Errorf("-%s %q: %s", flagName, spec, err)
		}
		if _, dup := m[k]; dup {
			return nil, fmt.Errorf("-%s %q: size %q set twice", flagName, spec, k)
		}
		m[k] = v
	}
	return m, nil
}

// parseEffortBySize reads -effort-by-size, validating each value against
// effortLevels. See parseBySize for the shared shape.
func parseEffortBySize(spec string) (map[string]string, error) {
	return parseBySize("effort-by-size", spec, "S=medium,L=max", func(v string) error {
		if slices.Contains(effortLevels, v) {
			return nil
		}
		return fmt.Errorf("%q is not a claude effort level — one of %s", v, strings.Join(effortLevels, ", "))
	})
}

// parseModelBySize reads -model-by-size, shape-checking each value the same
// way a model: label is checked (modelLabelValue, policy.go) — whether the
// name resolves is the CLI's business. See parseBySize for the shared shape.
func parseModelBySize(spec string) (map[string]string, error) {
	return parseBySize("model-by-size", spec, "S=sonnet,L=opus", func(v string) error {
		if modelLabelValue.MatchString(v) {
			return nil
		}
		return fmt.Errorf("%q is not a valid model name", v)
	})
}

// parseSkip reads a comma-separated issue list. Unparseable entries are
// ignored, so a stray comma or space can't stop a run.
func parseSkip(s string) map[int]bool {
	skip := map[int]bool{}
	for _, f := range strings.Split(s, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(f)); err == nil {
			skip[n] = true
		}
	}
	return skip
}

// resolveTools joins the base list with any -add-tools additions, dropping
// blanks and duplicates so trailing commas in either flag are harmless.
func resolveTools(tools, add string) string {
	var out []string
	for _, part := range strings.Split(tools+","+add, ",") {
		if p := strings.TrimSpace(part); p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return strings.Join(out, ",")
}
