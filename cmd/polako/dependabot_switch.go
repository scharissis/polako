package main

// The Dependabot switches (docs/designs/should-we-add-dependabot-support-to.md,
// ticket 2): whether polako looks after a repo's Dependabot PRs, and whether
// GitHub may auto-merge the green minor and patch bumps. Two marked labels,
// the claims precedent (claims.go): the switch lives in GitHub, so it is the
// same for every teammate, and the marker, not the name, is what turns it on.
// Only `setup -apply` creates them (setup_dependabot.go). Looking after the
// PRs defaults to yes; auto-merge defaults to no, since it bends *nothing
// merges itself*.

import "context"

const (
	dependabotLabel            = "polako-dependabot"
	dependabotLabelColor       = "0366D6"
	dependabotLabelDescription = "polako looks after this repo's Dependabot PRs (`polako setup`)"

	automergeLabel            = "polako-automerge"
	automergeLabelColor       = "B60205"
	automergeLabelDescription = "GitHub auto-merges green Dependabot minor and patch bumps (`polako setup`)"
	// automergeOffDescription unmarks a leftover polako-automerge, so it
	// reads as not set (setup_dependabot.go).
	automergeOffDescription = "auto-merge is off — `polako setup -apply` turns it on"
)

type dependabotMode int

const (
	dependabotOff dependabotMode = iota
	// dependabotManual looks after the PRs and never merges one.
	dependabotManual
	// dependabotAuto has GitHub auto-merge green minor and patch bumps.
	dependabotAuto
)

func (m dependabotMode) String() string {
	switch m {
	case dependabotManual:
		return "manual"
	case dependabotAuto:
		return "auto"
	}
	return "off"
}

// switchMark is what one label lookup says about a switch label.
type switchMark int

const (
	switchAbsent switchMark = iota
	// switchUnmarked is a label of the switch's name without its marker: not
	// set, but setup offers to mark it.
	switchUnmarked
	switchMarked
	// switchGateNamed carries the gate-label marker. Not set, and never
	// offered the switch's marker, which would wipe the gate's.
	switchGateNamed
)

// dependabotSwitch is both labels' marks. automerge is switchAbsent, unread,
// whenever dependabot isn't marked: it means nothing on its own.
type dependabotSwitch struct {
	dependabot, automerge switchMark
}

func (s dependabotSwitch) mode() dependabotMode {
	switch {
	case s.dependabot != switchMarked:
		return dependabotOff
	case s.automerge == switchMarked:
		return dependabotAuto
	default:
		return dependabotManual
	}
}

// readSwitchMark is one label lookup, read against marker.
func readSwitchMark(ctx context.Context, cfg config, name, marker string) (switchMark, error) {
	desc, exists, err := labelDescription(ctx, cfg, name)
	switch {
	case err != nil:
		return switchAbsent, err
	case !exists:
		return switchAbsent, nil
	case desc == gateLabelDescription:
		return switchGateNamed, nil
	case desc != marker:
		return switchUnmarked, nil
	default:
		return switchMarked, nil
	}
}

// readDependabotSwitch reads polako-dependabot, and polako-automerge only
// when the first is on, so a repo with the pass off pays one lookup.
func readDependabotSwitch(ctx context.Context, cfg config) (dependabotSwitch, error) {
	var s dependabotSwitch
	var err error
	if s.dependabot, err = readSwitchMark(ctx, cfg, dependabotLabel, dependabotLabelDescription); err != nil {
		return dependabotSwitch{}, err
	}
	if s.dependabot != switchMarked {
		return s, nil
	}
	if s.automerge, err = readSwitchMark(ctx, cfg, automergeLabel, automergeLabelDescription); err != nil {
		return dependabotSwitch{}, err
	}
	return s, nil
}

// readDependabot is the switch as off, manual or auto.
func readDependabot(ctx context.Context, cfg config) (dependabotMode, error) {
	s, err := readDependabotSwitch(ctx, cfg)
	return s.mode(), err
}
