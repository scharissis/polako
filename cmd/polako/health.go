package main

// `polako health` runs the review-health skill unattended, the way `polako
// plan` runs plan-backlog: point it at a repository (via -dir, like every
// other verb) and it measures that repo's own shape — file and function
// sizes, duplicated helpers, abstractions nothing uses — and files what it
// finds as `proposed` issues, the same curation gate and sizing contract
// plan-backlog uses. Where plan-backlog needs a design document to plan
// from, review-health needs nothing but the repository in front of it — so
// this verb differs from `plan` only in which skill it runs, what it passes
// that skill, and that it attaches no milestone.
//
// The run is one claude invocation through execClaude, bracketed by the same
// two enforcement mechanisms plan.go's comment describes and labelpass.go
// defines: the -max-issues cap, and the label pass that normalises every
// issue this account created since the run started to carry *exactly* the
// `proposed` label.
//
// When it ends, whatever its status, it leaves the two traces every other
// run leaves: one `kind:"health"` run-data record (metrics.go), and — when
// it created proposals — one `proposed` notification (notify.go).

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
)

// healthSkillDir is the intake-side skill under skills/, the twin of
// planSkillDir. It lived in health_skill_test.go while the binary had no verb
// to run it; the verb is here now, so the constant is too.
const healthSkillDir = "review-health"

// defaultHealthSkill is the -skill default: the plugin-namespaced slash
// command, the same shape defaultPlanSkill has.
const defaultHealthSkill = "polako:" + healthSkillDir

// healthTools is the --allowedTools for an unattended health run: review-health's
// SKILL.md bounds its own `gh` surface to exactly three call shapes — the two
// `issue list` reads (open backlog, recently-closed) and the one `issue
// create` — so the allowlist grants only those, plus the repo-reading and
// scratch-file tools a measuring pass needs. No `gh issue view` or `gh search
// issues`: review-health never spells either.
//
// Skill(claude-api) is for Phase 1b's prompt audit, which runs Claude Code's
// bundled `/claude-api prompt-audit` recipe instead of keeping a copy. It is
// scoped because, unlike most skills, claude-api is denied under -p without a
// grant. Probed by hand on CLI 2.1.280: with it granted, python3, curl and
// WebFetch are still refused, so loading the skill adds no tool this list
// doesn't name. git blame is the recipe's provenance step.
const healthTools = "Bash(git log:*),Bash(git show:*),Bash(git status:*),Bash(git branch:*),Bash(git blame:*)," +
	"Bash(gh issue list:*),Bash(gh issue create:*)," +
	"Read,Glob,Grep,TodoWrite,Write,Skill(claude-api)"

// healthVerb is the per-verb wording and defaults registerIntakeFlags takes for
// `polako health`. healthOptions itself is the bare shared set — see intake.go.
var healthVerb = intakeVerb{
	name:          "health",
	skillDefault:  defaultHealthSkill,
	toolsDefault:  healthTools,
	dirHelp:       "path to the repository to audit",
	focusExample:  "only cmd/polako",
	modelCadence:  "happens periodically",
	dryRunSubject: "the repository",
}

// runHealth is the `health` subcommand: parse its own flags, preflight, then
// either print the invocation a run would make (-dry-run) or make it —
// snapshot the backlog, spawn the skill through execClaude, and run the label
// pass over whatever it created. Its config is built the lightweight way
// plan's is, not work's heavier preflight.
func runHealth(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("health", flag.ContinueOnError)
	fs.SetOutput(out)
	var opt healthOptions
	registerIntakeFlags(fs, &opt, healthVerb)
	fs.Usage = verbUsageFunc(fs, "health")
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
		return fmt.Errorf("unexpected argument %q — health takes flags only", rest[0])
	}

	cfg, err := healthConfig(&opt)
	if err != nil {
		return err
	}
	hierarchical, err := healthPreflight(ctx, &cfg, &opt)
	if err != nil {
		return err
	}
	if opt.dryRun {
		return healthDryRun(ctx, cfg, opt, hierarchical, out)
	}
	return healthRun(ctx, cfg, opt, out)
}

// healthRun is a real `polako health`: the shared intakeRun body (snapshot,
// spawn, label pass, price, record, notify, exit ladder — all in intake.go)
// fed health's own pieces: the review-health prompt, no milestone, the
// "against <dir>" announce, and a healthFacts record. Mirrors planRun minus
// the milestone half.
func healthRun(ctx context.Context, cfg config, opt healthOptions, _ io.Writer) error {
	hist := readHealthHistory(cfg.dir)
	cfg.logf("%s", hist.line())
	history, cleanup := writeHealthHistory(cfg, hist)
	defer cleanup()
	dc := readHealthDeadcode(ctx, cfg)
	cfg.logf("%s", dc.line())
	dead, cleanupDead := writeHealthDeadcode(cfg, dc)
	defer cleanupDead()
	mem := readHealthMemory(ctx, cfg)
	cfg.logf("%s", mem.line())
	memory, cleanupMemory := writeHealthMemory(cfg, mem)
	defer cleanupMemory()
	return intakeRun(ctx, cfg, opt, intakeRunSpec{
		verb:           "health",
		milestone:      "",
		announceTarget: "against " + cfg.dir,
		prompt:         healthPrompt(cfg, opt, history, dead, memory),
		record: func(cfg config, rep runReport, pf proposalFacts, _ string) {
			cfg.rec.recordHealth(cfg, rep, healthFacts{proposalFacts: pf})
		},
	})
}

// healthConfig is a thin call to intakeConfig: unlike planConfig there is no
// design/brief pair to validate first, since review-health takes only -dir
// (already required by every verb) and an optional -focus.
func healthConfig(opt *healthOptions) (config, error) {
	return intakeConfig(opt)
}

// healthPreflight is a thin call to intakePreflight: unlike planPreflight there
// is no design-file check and no milestone half — review-health plans from the
// repository in front of it and attaches nothing.
func healthPreflight(ctx context.Context, cfg *config, opt *healthOptions) (hierarchical bool, err error) {
	return intakePreflight(ctx, cfg, opt, "health", true)
}

// healthDryRun narrates what a run would do — to the log, i.e. stderr — and
// prints the exact claude invocation to out. It declares no label and
// records nothing: pointing it at an unfamiliar repository leaves that
// repository exactly as it found it.
func healthDryRun(ctx context.Context, cfg config, opt healthOptions, hierarchical bool, out io.Writer) error {
	cfg.logf("Auditing %s", cfg.dir)
	if opt.focus != "" {
		cfg.logf("Focus: %s", opt.focus)
	}
	cfg.logf("Issue cap: %d, epics included", opt.maxIssues)
	if hierarchical {
		cfg.logf("Issue shape: hierarchical — epics with sub-issues")
	} else {
		cfg.logf("Issue shape: flat — this gh has no `gh issue create --parent`, so a tracking issue holds the design")
	}
	// The history, dead code and memory are read, since they change the
	// invocation, but their files aren't written: a dry run leaves the checkout
	// as it found it. The tool deadcode needs is installed outside it.
	hist := readHealthHistory(cfg.dir)
	cfg.logf("%s", hist.line())
	history := ""
	if hist.ok() {
		history = healthHistoryPath
	}
	dc := readHealthDeadcode(ctx, cfg)
	cfg.logf("%s", dc.line())
	dead := ""
	if dc.hand() {
		dead = healthDeadcodePath
	}
	mem := readHealthMemory(ctx, cfg)
	cfg.logf("%s", mem.line())
	memory := ""
	if mem.hand() {
		memory = healthMemoryPath
	}
	cfg.logf("Dry run — no proposed label, no run data, no history, dead-code or memory file; the invocation follows on stdout")

	_, err := fmt.Fprintln(out, commandLine(cfg.claudeBin, healthArgs(cfg, opt, history, dead, memory)))
	return err
}

// healthArgs is the headless health invocation, built through buildArgs so a
// dry run prints the exact argv healthRun's real dispatch makes.
func healthArgs(cfg config, opt healthOptions, files ...string) []string {
	return buildArgs(cfg, healthPrompt(cfg, opt, files...), "")
}

// healthPrompt is the -p string the skill is invoked with: the slash command
// and review-health's declared arguments: repo, focus, cap, then files, the
// paths it's handed. Those are the history (healthhistory.go) fourth, the dead
// code (healthdeadcode.go) fifth and the memory (healthmemory.go) sixth. The repo
// argument is always left empty — execClaude already runs the process with
// cwd set to cfg.dir (see dispatchClaude), and review-health's own SKILL.md
// says an empty $repo means "the repository the session is already in", so
// passing it explicitly would only repeat what -dir already established. An
// explicit "" placeholder holds that argument's position open, so $focus and
// $cap still bind to the second and third, and a file there's none of holds
// its own position the same way when a later one follows. The cap is there for
// the same reason planPrompt passes it.
func healthPrompt(cfg config, opt healthOptions, files ...string) string {
	p := "/" + cfg.skill + ` ""` + intakeTailArgs(opt)
	held := ""
	for _, f := range files {
		if f == "" {
			held += ` ""`
			continue
		}
		p += held + " " + planSlashArg(f)
		held = ""
	}
	return p
}
