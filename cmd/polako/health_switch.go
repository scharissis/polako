package main

// The health switch (docs/designs/health-loop.md, ticket 8): whether a shift
// may start a health run nobody typed. A marked label like the Dependabot
// switches (dependabot_switch.go), so it holds for every teammate at once.
// Only `setup -apply` creates it, behind a default-no question, since such a
// run costs money and files issues.
//
// No shift reads it yet, so every line here says so rather than promise a
// pass that doesn't run.

import (
	"context"
	"fmt"
	"strings"
)

const (
	healthLabel      = "polako-health"
	healthLabelColor = "FBCA04"
	// healthLabelDescription is the marker, so rewording it turns the switch
	// off everywhere. "may" keeps it true with or without a shift that reads it.
	healthLabelDescription = "polako shifts may run health here on their own (`polako setup`)"

	healthRowName  = "health"
	healthOnDetail = "on — no shift reads this switch yet"
)

func readHealthSwitch(ctx context.Context, cfg config) (switchMark, error) {
	return readSwitchMark(ctx, cfg, healthLabel, healthLabelDescription)
}

// setupHealthRow is the switch as setup reports it. Never required: off is a
// choice.
func setupHealthRow(ctx context.Context, cfg config, repoGap string) setupRow {
	row := setupRow{name: healthRowName, status: setupUnknown, detail: repoGap, optional: true}
	if repoGap != "" {
		return row
	}
	mark, err := readHealthSwitch(ctx, cfg)
	if err != nil {
		row.detail = err.Error()
		return row
	}
	row.status, row.detail = setupOK, "off"
	if mark == switchMarked {
		row.detail = healthOnDetail
	} else if note := healthOffNote(mark); note != "" {
		row.detail += " — " + note
		row.warn = true
	}
	return row
}

// applyHealth is -apply's health question. Default no, so -yes never turns
// the switch on.
func applyHealth(ctx context.Context, prompt *setupPrompt, cfg config, rows []setupRow) []setupRow {
	i := rowIndex(rows, healthRowName)
	// A -label of this name is a gate label setup just refused; a yes here
	// would turn it into the switch.
	if i < 0 || rows[i].status != setupOK || strings.EqualFold(cfg.label, healthLabel) {
		return rows
	}
	// Read again rather than parsed back out of the row's wording.
	mark, err := readHealthSwitch(ctx, cfg)
	if err != nil || mark == switchMarked || mark == switchGateNamed {
		return rows
	}
	if !prompt.askSwitch(ctx, "Once a polako release can, may shifts run health here on their own?", false) {
		return rows
	}
	if !setSwitch(ctx, prompt, cfg, healthLabel, healthLabelColor, healthLabelDescription,
		mark == switchUnmarked, "turn the health switch on") {
		return rows
	}
	prompt.switched = true
	prompt.done(fmt.Sprintf("Turned the health switch on (the %q label). No shift reads it yet", healthLabel))
	rows[i].detail, rows[i].warn = healthOnDetail, false
	return rows
}

// healthSwitchLine is status's row: the switch, and the label it lives in.
func healthSwitchLine(mark switchMark) string {
	if mark == switchMarked {
		return "on — it's the " + healthLabel + " label on GitHub; no shift reads it yet"
	}
	if note := healthOffNote(mark); note != "" {
		return "off — " + note
	}
	return "off — it's a " + healthLabel + " label on GitHub, which `polako setup -apply` can add"
}

// healthOffNote is why a polako-health label that exists isn't the switch,
// and the command that fixes it, or "".
func healthOffNote(mark switchMark) string {
	note := switchNote(healthLabel, mark)
	switch mark {
	case switchUnmarked:
		note += "; `polako setup -apply` marks it"
	case switchGateNamed:
		note += ": `gh label edit " + healthLabel + " --name <new-name>`"
	}
	return note
}
