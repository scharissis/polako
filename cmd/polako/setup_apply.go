package main

// -apply's own half of `polako setup`: which labels a run is offering
// (setupLabelDefs, policyLabelDefs), how each is checked (checkLabelDef,
// shared with the read-only report's setupLabelRows), and the write pass
// itself (setupPrompt, applySetup) — split out of setup.go so that file stays
// closer to the repo's own median length as this grows; see setup.go for the
// read-only report these functions extend.

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
)

// setupLabelDefs is every label this run cares about: the fixed table,
// -label's own, and, with policyLabels, the tier-alias set -policy-labels
// offers to -apply. Shared by setupLabelRows (the read path) and applySetup
// (the write path), so both agree on exactly which labels are in scope for
// one invocation.
func setupLabelDefs(cfg config, policyLabels bool) []labelDef {
	defs := slices.Clone(labelTable)
	if cfg.label != "" {
		defs = append(defs, labelDef{name: cfg.label, color: "ededed",
			description: gateLabelDescription, required: true, isGateLabel: true})
	}
	if policyLabels {
		defs = append(defs, policyLabelDefs()...)
	}
	return dedupeLabelDefs(defs)
}

// dedupeLabelDefs drops a later entry that repeats an earlier one's name.
// -label can name anything, including a name labelTable or the policy set
// already carries — -label model:opus is a real, if odd, invocation — so the
// three sources above can produce the same name twice. Keeps the first
// occurrence; required is promoted to true if any duplicate asked for it, so
// a required -label colliding with an optional policy label stays required.
// Without this, applySetup would offer to create the same label twice in one
// run: the second attempt fails "already exists" right after the first
// attempt's own success.
func dedupeLabelDefs(defs []labelDef) []labelDef {
	out := make([]labelDef, 0, len(defs))
	for _, d := range defs {
		if i := slices.IndexFunc(out, func(o labelDef) bool { return o.name == d.name }); i >= 0 {
			out[i].required = out[i].required || d.required
			continue
		}
		out = append(out, d)
	}
	return out
}

// policyLabelDefs is what -policy-labels adds: the model: family, tier
// aliases only (no model:best, no raw id — those aren't policy this binary
// ever creates), and one effort: label per effortLevels. Reversing
// docs/behaviour.md's "polako never creates these labels" is opt-in and
// tier-alias-only on purpose — see that doc.
func policyLabelDefs() []labelDef {
	const color = "5319E7"
	defs := []labelDef{
		{name: "model:opus", color: color, description: "run this issue on the opus tier"},
		{name: "model:sonnet", color: color, description: "run this issue on the sonnet tier"},
		{name: "model:haiku", color: color, description: "run this issue on the haiku tier"},
		{name: "model:default", color: color, description: "run this issue on the account's default model"},
	}
	for _, e := range effortLevels {
		defs = append(defs, labelDef{name: "effort:" + e, color: color, description: "run this issue at " + e + " effort"})
	}
	for i := range defs {
		defs[i].optional = true
	}
	return defs
}

// claimsNameTakenDetail is checkLabelDef's row for a gate label named like
// the claims switch; applySetup reads it back to leave that label alone.
// switchNameTakenDetail is the same for the Dependabot and health switches.
const claimsNameTakenDetail = "`" + claimsLabel + "` is the claims switch's name — pick another gate label"

func switchNameTakenDetail(name string) string {
	return "`" + name + "` is a polako switch's name — pick another gate label"
}

// nameTakenDetail is the row detail for a gate label named like a switch
// label, or "" for any other name. Case-blind, as GitHub's label names are:
// `Polako` is the claims label.
func nameTakenDetail(name string) string {
	switch strings.ToLower(name) {
	case claimsLabel:
		return claimsNameTakenDetail
	case dependabotLabel, automergeLabel, healthLabel:
		return switchNameTakenDetail(strings.ToLower(name))
	}
	return ""
}

// unmarkedGateLabelDetail is checkLabelDef's row detail for a gate label
// that exists but predates setup's own marker — an operator's own -label
// value, hand-created before this feature, or one made outside `polako
// setup` entirely. applySetup reads this same string back to decide which
// rows to offer marking for; a test holds both to the same wording.
const unmarkedGateLabelDetail = "exists, not marked as the gate label"

// checkLabelDef reads one label's row — ok, missing, or "couldn't tell" —
// shared by setupLabelRows and applySetup's own gate-label-name prompt, so
// the two can never disagree about what "missing" means for the same label.
// A gate-label def (isGateLabel) is checked against gateLabelDescription
// too, since an existing-but-unmarked one is exactly what `-apply`'s
// marking pass exists to fix, and reading it here means setupLabelRows (the
// read-only report) shows the same row `-apply` acts on.
func checkLabelDef(ctx context.Context, cfg config, repoGap string, l labelDef) setupRow {
	r := readLabelDef(ctx, cfg, repoGap, l)
	r.isLabel, r.optional = true, l.optional && !r.required
	return r
}

func readLabelDef(ctx context.Context, cfg config, repoGap string, l labelDef) setupRow {
	if repoGap != "" {
		return setupRow{name: l.name, status: setupUnknown, required: l.required, detail: repoGap}
	}
	if taken := nameTakenDetail(l.name); l.isGateLabel && taken != "" {
		// One label can't carry both markers: marking it as either would
		// silently undo the other.
		return setupRow{name: l.name, status: setupMissing, required: true, detail: taken}
	}
	// labelDescription over labelExists even for a non-gate def: it reads the
	// same endpoint and the description comes back either way, so the
	// err/missing cases below are the one pair of returns every def shares
	// rather than two copies that would otherwise drift apart.
	desc, exists, err := labelDescription(ctx, cfg, l.name)
	switch {
	case err != nil:
		return setupRow{name: l.name, status: setupUnknown, required: l.required, detail: err.Error()}
	case !exists:
		return setupRow{name: l.name, status: setupMissing, required: l.required,
			detail: fmt.Sprintf("gh label create %s --color %s --description %q", l.name, l.color, l.description)}
	case l.isGateLabel && desc != gateLabelDescription:
		return setupRow{name: l.name, status: setupOK, required: l.required, detail: unmarkedGateLabelDetail, warn: true}
	default:
		return setupRow{name: l.name, status: setupOK, required: l.required}
	}
}

// setupLabelRows is defs checked one by one — the queue gate the operator is
// about to point `polako work` at, plus whatever -policy-labels asked for.
// Takes defs rather than building it, so readSetup's one setupLabelDefs call
// is the only one — see readSetup's own comment for why that matters.
func setupLabelRows(ctx context.Context, cfg config, repoGap string, defs []labelDef) []setupRow {
	rows := make([]setupRow, len(defs))
	for i, l := range defs {
		rows[i] = checkLabelDef(ctx, cfg, repoGap, l)
	}
	return rows
}

// setupPrompt asks the questions -apply needs, all through the one answers a
// run may have. After Ctrl+C no question prints, and each returns at once;
// the caller tells that from a real answer by ctx.Err().
//
// confirmDefault is the plain question unpark shares. setup's own questions
// and their results go through ask, askName and the result methods below,
// which lay them out as one more section under the report — a heading, the
// question behind the → mark, each result marked under it — so the answers
// read like the checklist above them rather than a dump of lines.
type setupPrompt struct {
	term *answers
	out  io.Writer
	yes  bool
	// rpt styles setup's section; the zero value, unpark's, is plain.
	rpt report
	// begun is whether the section heading is out. It goes before the first
	// question or result, so an -apply with nothing to do prints nothing.
	begun bool
	// switched is whether a switch question was asked or a switch changed:
	// the cue for the note on where switches live (switchesNote).
	switched bool
}

func newSetupPrompt(in io.Reader, out io.Writer, yes bool) *setupPrompt {
	return &setupPrompt{term: newAnswers(in, out), out: out, yes: yes}
}

// setupChangesHeading heads -apply's section, the way Required and the rest
// head the report's.
const setupChangesHeading = "Changes"

// setupDefaultHint explains the one convention every question relies on.
// The capital differs on purpose: a question whose yes turns on something a
// solo repo shouldn't get by accident (claims, auto-merge, health, the
// scaffold) defaults to no, so -yes never says yes to it.
const setupDefaultHint = "Enter takes the default: the capital letter in [Y/n]."

// begin prints the section heading once, and, when questions are coming,
// the hint on what Enter does.
func (p *setupPrompt) begin() {
	if p.begun {
		return
	}
	p.begun = true
	fmt.Fprintf(p.out, "\n%s\n", p.rpt.bold(setupChangesHeading))
	if !p.yes {
		fmt.Fprintln(p.out, p.rpt.dim(markIndent+setupDefaultHint))
	}
}

// ask is setup's yes/no question: confirmDefault inside the section, behind
// the → mark, since the next move is the operator's.
func (p *setupPrompt) ask(ctx context.Context, step string, defaultYes bool) bool {
	if p.yes {
		return defaultYes
	}
	p.begin()
	return p.confirmDefault(ctx, markIndent+p.marked("\x1b[36m", markTurn, step), defaultYes)
}

// askSwitch is ask for a switch's question, which earns the closing note on
// where the answer is kept.
func (p *setupPrompt) askSwitch(ctx context.Context, step string, defaultYes bool) bool {
	if !p.yes {
		p.switched = true
	}
	return p.ask(ctx, step, defaultYes)
}

// askName is name inside the section.
func (p *setupPrompt) askName(ctx context.Context, question, suggestion string) string {
	if p.yes {
		return suggestion
	}
	p.begin()
	return p.name(ctx, markIndent+p.marked("\x1b[36m", markTurn, question), suggestion)
}

// done, warn and fail print one result of the step just asked, marked the
// way the report marks its rows. Indented under the question when there was
// one; under -yes there wasn't, so a result lines up with the heading's rows.
func (p *setupPrompt) done(s string) { p.result("\x1b[32m", markSuccess, s) }
func (p *setupPrompt) warn(s string) { p.result("\x1b[33m", markWarning, s) }
func (p *setupPrompt) fail(s string) { p.result("\x1b[31m", markError, s) }

func (p *setupPrompt) result(code, mark, s string) {
	p.begin()
	indent := markIndent
	if !p.yes {
		indent += markIndent
	}
	fmt.Fprintln(p.out, indent+p.marked(code, mark, setupCommands(p.rpt, capitalFirst(s))))
}

// marked is s behind a coloured mark on a terminal, and s alone in a pipe —
// report.mark's rule, with the colour the mark carries everywhere else.
func (p *setupPrompt) marked(code, mark, s string) string {
	if !p.rpt.tty {
		return s
	}
	return p.rpt.style.wrap(code, mark) + " " + s
}

// switchesNote closes the section once a switch came up: where the answer
// went, since nothing on screen says, and how to undo it. Not a file: every
// switch is a marked label on the repo, so it holds for every teammate and
// machine at once. labelsURL is the repo's labels page, or "" when gh didn't
// say where the repo lives.
func (p *setupPrompt) switchesNote(labelsURL string) {
	if !p.switched {
		return
	}
	where := "`gh label list` shows them"
	if labelsURL != "" {
		where = "See them at " + labelsURL
	}
	fmt.Fprintln(p.out)
	for _, line := range []string{
		"Switches are labels on GitHub, not a file, so everyone who runs polako here shares them.",
		where + ". Deleting one turns it off.",
	} {
		fmt.Fprintln(p.out, p.rpt.dim(markIndent+line))
	}
}

// confirmDefault asks "step [Y/n] " or "step [y/N] " and reads one line.
// -yes means "take the default answer for every step without asking" — not
// "answer yes to everything" — so a defaultYes-false step (the scaffold
// prompt) has to decline under -yes, the same as an operator hitting enter
// on it would. An EOF is not the same as an empty line either way: it means
// stdin closed — an operator's Ctrl-D meant to back out, or a terminal that
// died mid-run — so it declines rather than accepting the default, and every
// later confirmDefault() in the same run declines too, since answers stays
// ended once its reader is exhausted. -apply's own preflight
// already refused a non-terminal stdin without -yes, so this path is never
// reached by -yes itself; only a live terminal reaches it.
func (p *setupPrompt) confirmDefault(ctx context.Context, step string, defaultYes bool) bool {
	if p.yes {
		return defaultYes
	}
	hint := "[Y/n]"
	if !defaultYes {
		hint = "[y/N]"
	}
	answer, ok := p.term.ask(ctx, fmt.Sprintf("%s %s ", step, hint))
	if !ok {
		return false
	}
	a := strings.ToLower(strings.TrimSpace(answer))
	if a == "" {
		return defaultYes
	}
	return a == "y" || a == "yes"
}

// name asks question, offering suggestion as the default an empty answer (or
// -yes, or EOF) takes. The one free-text prompt this run has, for the gate
// label's own name.
func (p *setupPrompt) name(ctx context.Context, question, suggestion string) string {
	if p.yes {
		return suggestion
	}
	answer, _ := p.term.ask(ctx, fmt.Sprintf("%s [%s] ", question, suggestion))
	if v := strings.TrimSpace(answer); v != "" {
		return v
	}
	return suggestion
}

// applySetup is -apply's write pass: create every row readSetup found
// missing, asking first unless prompt.yes says to skip asking. A public
// repository with no gate label — none named, and none carrying the marker
// readSetup looks for — gets one more question before that loop: what to
// call the gate label, defaulting to "ready". Its row is appended after
// the loop's: the trailing len(defs) rows of rows line up positionally with
// defs one-for-one (matching by name instead could collide with an
// unrelated row that happens to share the label's name).
//
// prompt is built once by the caller (runSetup) and shared with
// applySetupFiles — see answers for why a run has only one.
//
// Mutates and returns rows so the caller's setupFailed check reflects what
// this pass actually created, without a second full read pass. gateLabel is
// the name chosen by the public-repo prompt below, or "" if that branch
// never ran — how the caller's last line learns which -label to name.
func applySetup(ctx context.Context, prompt *setupPrompt, cfg config, rows []setupRow, defs []labelDef) ([]setupRow, string) {
	var gateLabel string
	start := len(rows) - len(defs)
	// queueGate rather than a hand-rolled visibility check, the same reason
	// setup.go's setupRepoOKRow calls it instead of reimplementing it: this
	// question can never drift from what a real `polako work` run would
	// refuse on. With cfg.label empty, this is exactly "public, no gate
	// label, not -ungated". Its label is created right after it's named,
	// before the loop below, so the two questions about it sit together.
	if cfg.label == "" && queueGate(cfg.visibility, cfg.label, false, "") != nil {
		gateLabel = prompt.askName(ctx, "This repo is public: name the label that lets polako work an issue", "ready")
		if ctx.Err() != nil {
			return rows, ""
		}
		def := labelDef{name: gateLabel, color: "ededed", description: gateLabelDescription, required: true, isGateLabel: true}
		row := checkLabelDef(ctx, cfg, "", def)
		if row.status == setupOK && !row.warn {
			prompt.done(fmt.Sprintf("%q is already the gate label", gateLabel))
		}
		row, ok := applyLabelDef(ctx, prompt, cfg, def, row)
		rows = append(rows, row)
		if !ok {
			return rows, gateLabel
		}
	}
	for i, def := range defs {
		var ok bool
		if rows[start+i], ok = applyLabelDef(ctx, prompt, cfg, def, rows[start+i]); !ok {
			return rows, gateLabel
		}
	}
	return rows, gateLabel
}

// applyLabelDef creates one missing label, or marks an unmarked gate label,
// after asking, and returns its row as it now stands. The two cases are
// mutually exclusive per def — missing (needs creating) and existing but
// unmarked (needs marking) can never both be true of the same row. ok is
// false only after Ctrl+C, which isn't a missing permission: runSetup says
// so, and nothing more is asked.
func applyLabelDef(ctx context.Context, prompt *setupPrompt, cfg config, def labelDef, row setupRow) (setupRow, bool) {
	switch {
	case def.isGateLabel && nameTakenDetail(def.name) != "":
	case row.status == setupMissing:
		if !prompt.ask(ctx, fmt.Sprintf("Create the %q label?", def.name), true) {
			return row, ctx.Err() == nil
		}
		if err := ensureLabel(ctx, cfg, def.name, def.color, def.description); err != nil {
			if ctx.Err() != nil {
				return row, false
			}
			if isAlreadyExistsError(err) {
				// Someone else created it between the read pass and here —
				// a concurrent operator, or (with -policy-labels) an -label
				// that collided with a name dedupeLabelDefs let through
				// under a different required flag. Either way the label
				// exists now, which is what this step wanted.
				prompt.done(fmt.Sprintf("%q already exists", def.name))
				return setupRow{name: def.name, status: setupOK, required: def.required}, true
			}
			// Named rather than relayed: the likeliest cause by far is a
			// token without push access, and raw gh stderr for that is a
			// wall of JSON an operator has to decode to reach the same
			// conclusion.
			prompt.fail(fmt.Sprintf("Could not create %q — needs write access to %s", def.name, cfg.repo))
			return row, true
		}
		prompt.done(fmt.Sprintf("Created %q", def.name))
		return setupRow{name: def.name, status: setupOK, required: def.required}, true
	case def.isGateLabel && row.detail == unmarkedGateLabelDetail:
		if !prompt.ask(ctx, fmt.Sprintf("Mark %q as the gate label?", def.name), true) {
			return row, ctx.Err() == nil
		}
		if err := ensureLabelMarked(ctx, cfg, def.name); err != nil {
			if ctx.Err() != nil {
				return row, false
			}
			prompt.fail(fmt.Sprintf("Could not mark %q — needs write access to %s", def.name, cfg.repo))
			return row, true
		}
		prompt.done(fmt.Sprintf("Marked %q as the gate label", def.name))
		return setupRow{name: def.name, status: setupOK, required: def.required}, true
	}
	return row, true
}
