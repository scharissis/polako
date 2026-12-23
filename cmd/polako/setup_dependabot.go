package main

// setup's dependabot row and its two -apply questions — see
// dependabot_switch.go for the switch itself. Apart from setup_apply.go's
// label loop for the reason claims are: neither label is in labelTable, and
// the second question is asked only after a yes to the first.

import (
	"context"
	"fmt"
	"strings"
)

const dependabotRowName = "dependabot"

// setupDependabotRow is the switch as setup reports it. Never required: off is
// a choice, and a repo with the pass off is ready.
func setupDependabotRow(ctx context.Context, cfg config, repoGap string) setupRow {
	if repoGap != "" {
		return setupRow{name: dependabotRowName, status: setupUnknown, detail: repoGap, optional: true}
	}
	s, err := readDependabotSwitch(ctx, cfg)
	if err != nil {
		return setupRow{name: dependabotRowName, status: setupUnknown, detail: err.Error(), optional: true}
	}
	return dependabotRow(ctx, cfg, s)
}

// dependabotRow renders a switch already read. Auto reads one more thing,
// whether the repo allows auto-merge: without it GitHub refuses the merge
// polako would arm.
func dependabotRow(ctx context.Context, cfg config, s dependabotSwitch) setupRow {
	row := setupRow{name: dependabotRowName, status: setupOK, optional: true}
	switch s.mode() {
	case dependabotOff:
		row.detail = "off"
		if note := switchNote(dependabotLabel, s.dependabot); note != "" {
			row.detail += " — " + note
			row.warn = true
		}
	case dependabotManual:
		row.detail = "manual — polako never merges"
		if note := switchNote(automergeLabel, s.automerge); note != "" {
			row.detail += "; " + note
			row.warn = true
		}
	case dependabotAuto:
		row.detail = "auto — GitHub merges green minor and patch bumps"
		r, err := readMergeSettings(ctx, cfg)
		switch {
		case err != nil:
			row.detail += fmt.Sprintf(" — couldn't read whether %s allows auto-merge (%v)", cfg.repo, err)
			row.warn = true
		case !*r.Auto:
			row.detail = fmt.Sprintf("auto, but %s doesn't allow auto-merge — "+
				"turn on \"Allow auto-merge\" in its settings, or bumps wait for a human", cfg.repo)
			row.warn = true
		}
	}
	return row
}

// switchNote is why a switch label that exists isn't on, or "".
func switchNote(name string, m switchMark) string {
	switch m {
	case switchUnmarked:
		return "a " + name + " label exists, not marked as the switch"
	case switchGateNamed:
		return "the " + name + " label is the gate label; rename it to use this switch"
	}
	return ""
}

// applyDependabot is -apply's two questions. The first defaults to yes, so
// -yes turns the pass on; the second, auto-merge, defaults to no and is asked
// only once the first is on — a yes now, or an earlier run's. A no to the
// first leaves both labels as they are.
func applyDependabot(ctx context.Context, prompt *setupPrompt, cfg config, rows []setupRow) []setupRow {
	i := rowIndex(rows, dependabotRowName)
	if i < 0 || rows[i].status != setupOK {
		return rows
	}
	// Read again rather than parsed back out of the row's wording.
	s, err := readDependabotSwitch(ctx, cfg)
	if err != nil || s.dependabot == switchGateNamed {
		return rows
	}
	leftover := false
	if s.dependabot != switchMarked {
		if !prompt.askSwitch(ctx, "Let polako look after Dependabot PRs here?", true) {
			return rows
		}
		if s.automerge, err = readSwitchMark(ctx, cfg, automergeLabel, automergeLabelDescription); err != nil {
			if ctx.Err() == nil {
				prompt.fail(fmt.Sprintf("Could not read the %q label (%v), so left the Dependabot pass off — rerun to try again", automergeLabel, err))
			}
			return rows
		}
		// Left over from a pass someone turned off. It did nothing alone, but
		// with the pass back on it would make the repo auto without the
		// default-no question below ever getting a yes. So it goes off before
		// the pass goes on: Ctrl+C at that question then leaves manual.
		if leftover = s.automerge == switchMarked; leftover {
			if _, err := gh(ctx, cfg, "label", "edit", automergeLabel, "--description", automergeOffDescription); err != nil {
				if ctx.Err() == nil {
					prompt.fail(fmt.Sprintf("Could not turn %q off, so left the Dependabot pass off — "+
						"get write access to %s, then rerun `polako setup -apply`", automergeLabel, cfg.repo))
				}
				return rows
			}
			s.automerge = switchUnmarked
		}
		if !setSwitch(ctx, prompt, cfg, dependabotLabel, dependabotLabelColor, dependabotLabelDescription,
			s.dependabot == switchUnmarked, "turn the Dependabot pass on") {
			return rows
		}
		s.dependabot = switchMarked
		prompt.switched = true
		prompt.done(fmt.Sprintf("Turned the Dependabot pass on (the %q label)", dependabotLabel))
	}
	switch {
	case s.automerge == switchGateNamed:
	case s.automerge != switchMarked &&
		prompt.askSwitch(ctx, "Let GitHub auto-merge green minor and patch bumps?", false) &&
		setSwitch(ctx, prompt, cfg, automergeLabel, automergeLabelColor, automergeLabelDescription,
			s.automerge == switchUnmarked, "turn auto-merge on"):
		s.automerge = switchMarked
		prompt.switched = true
		prompt.done(fmt.Sprintf("Turned auto-merge on (the %q label)", automergeLabel))
		warnAutoMergeOff(ctx, prompt, cfg)
	case leftover && ctx.Err() == nil:
		prompt.done(fmt.Sprintf("Left auto-merge off — unmarked the leftover %q label", automergeLabel))
	}
	rows[i] = dependabotRow(ctx, cfg, s)
	return rows
}

// warnAutoMergeOff says so when the answer that just made the repo auto
// can't take effect yet: GitHub refuses `gh pr merge --auto` on a repo that
// doesn't allow auto-merge, and the pass then runs as manual. The row says
// it too, but the row was printed before the question.
func warnAutoMergeOff(ctx context.Context, prompt *setupPrompt, cfg config) {
	r, err := readMergeSettings(ctx, cfg)
	if err != nil || *r.Auto {
		return
	}
	where := "in its settings"
	if cfg.repoURL != "" {
		where = "at " + strings.TrimSuffix(cfg.repoURL, "/") + "/settings"
	}
	prompt.warn(fmt.Sprintf("%s doesn't allow auto-merge yet, so bumps still wait for you. "+
		"Turn on \"Allow auto-merge\" %s", cfg.repo, where))
}

// setSwitch creates a switch label, or marks one that exists unmarked. A
// failure is said here, as "could not <what>", except Ctrl+C, which runSetup
// reports. Claims (setup_claims.go) shares it.
func setSwitch(ctx context.Context, prompt *setupPrompt, cfg config, name, color, marker string, exists bool, what string) bool {
	var err error
	if exists {
		_, err = gh(ctx, cfg, "label", "edit", name, "--description", marker)
	} else {
		err = ensureLabel(ctx, cfg, name, color, marker)
	}
	if err == nil {
		return true
	}
	if ctx.Err() == nil {
		prompt.fail(fmt.Sprintf("Could not %s — needs write access to %s. "+
			"Get it, then rerun `polako setup -apply`", what, cfg.repo))
	}
	return false
}

// rowIndex is the index of the row named name, or -1.
func rowIndex(rows []setupRow, name string) int {
	for i, r := range rows {
		if r.name == name {
			return i
		}
	}
	return -1
}
