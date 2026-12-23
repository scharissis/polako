package main

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"
)

// String names a mode in these tests' failure messages.
func (m dependabotMode) String() string {
	switch m {
	case dependabotManual:
		return "manual"
	case dependabotAuto:
		return "auto"
	}
	return "off"
}

// --- the Dependabot switches ---

// dependabotState is a repo with the three required labels plus whatever
// switch labels descs names, each carrying its description.
func dependabotState(descs map[string]string) *ghState {
	st := &ghState{Labels: []string{needsHumanLabel, proposedLabel, awaitingAnswerLabel}, LabelDescriptions: map[string]string{}}
	for name, d := range descs {
		st.Labels = append(st.Labels, name)
		st.LabelDescriptions[name] = d
	}
	return st
}

func TestReadDependabotNeedsMarkedLabels(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		descs map[string]string
		want  dependabotMode
	}{
		"no labels":              {nil, dependabotOff},
		"dependabot marked":      {map[string]string{dependabotLabel: dependabotLabelDescription}, dependabotManual},
		"both marked":            {map[string]string{dependabotLabel: dependabotLabelDescription, automergeLabel: automergeLabelDescription}, dependabotAuto},
		"automerge alone":        {map[string]string{automergeLabel: automergeLabelDescription}, dependabotOff},
		"dependabot unmarked":    {map[string]string{dependabotLabel: "made by hand"}, dependabotOff},
		"automerge unmarked":     {map[string]string{dependabotLabel: dependabotLabelDescription, automergeLabel: ""}, dependabotManual},
		"dependabot is the gate": {map[string]string{dependabotLabel: gateLabelDescription}, dependabotOff},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg := setupCfg(t, dependabotState(c.descs), t.TempDir())
			if got, err := readDependabot(context.Background(), cfg); err != nil || got != c.want {
				t.Errorf("readDependabot = %v, %v; want %v", got, err, c.want)
			}
		})
	}
}

func TestSetupDependabotRow(t *testing.T) {
	t.Parallel()
	both := map[string]string{dependabotLabel: dependabotLabelDescription, automergeLabel: automergeLabelDescription}
	cases := map[string]struct {
		descs        map[string]string
		autoMergeOK  bool
		want         string
		wantWarn     bool
		wantRepoRead bool
	}{
		"off":                {nil, false, "off", false, false},
		"unmarked":           {map[string]string{dependabotLabel: ""}, false, "not marked as the switch", true, false},
		"manual":             {map[string]string{dependabotLabel: dependabotLabelDescription}, false, "manual", false, false},
		"auto":               {both, true, "auto — GitHub merges", false, true},
		"auto, repo says no": {both, false, "doesn't allow auto-merge", true, true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := dependabotState(c.descs)
			st.AutoMergeAllowed = c.autoMergeOK
			cfg := setupCfg(t, st, t.TempDir())
			logPath := filepath.Join(t.TempDir(), "gh.log")
			setFakeEnv(&cfg, fakeGhLogEnv, logPath)

			r := setupDependabotRow(context.Background(), cfg, "")
			if r.status != setupOK || !strings.Contains(r.detail, c.want) || r.warn != c.wantWarn || !r.optional {
				t.Errorf("row = %+v, want ok, optional, %q, warn %v", r, c.want, c.wantWarn)
			}
			if got := ghCalls(t, logPath, "api repos/{owner}/{repo}") > ghCalls(t, logPath, "api repos/{owner}/{repo}/"); got != c.wantRepoRead {
				t.Errorf("read the merge settings = %v, want %v", got, c.wantRepoRead)
			}
		})
	}
}

// -apply -yes takes each default: the pass on, auto-merge left off.
func TestSetupApplyYesTurnsOnManualOnly(t *testing.T) {
	t.Parallel()
	cfg := setupCfg(t, dependabotState(nil), t.TempDir())
	logPath := filepath.Join(t.TempDir(), "gh.log")
	setFakeEnv(&cfg, fakeGhLogEnv, logPath)

	rows := []setupRow{setupDependabotRow(context.Background(), cfg, "")}
	var out strings.Builder
	rows = applyDependabot(context.Background(), newSetupPrompt(strings.NewReader(""), &out, true), cfg, rows)
	if mode, err := readDependabot(context.Background(), cfg); err != nil || mode != dependabotManual {
		t.Errorf("mode after -apply -yes = %v, %v; want manual", mode, err)
	}
	if got := ghCalls(t, logPath, "label create "+automergeLabel); got != 0 {
		t.Errorf("-apply -yes created %s", automergeLabel)
	}
	if r := findSetupRow(t, rows, dependabotRowName); !strings.HasPrefix(r.detail, "manual") {
		t.Errorf("row after -apply -yes = %+v, want manual", r)
	}
}

func TestSetupApplyYesToBothTurnsOnAuto(t *testing.T) {
	t.Parallel()
	st := dependabotState(nil)
	st.AutoMergeAllowed = true
	cfg := setupCfg(t, st, t.TempDir())

	rows := []setupRow{setupDependabotRow(context.Background(), cfg, "")}
	var out strings.Builder
	rows = applyDependabot(context.Background(), newSetupPrompt(strings.NewReader("y\ny\n"), &out, false), cfg, rows)
	for _, want := range []string{"Let polako look after Dependabot PRs here? [Y/n]",
		"Let GitHub auto-merge green minor and patch bumps? [y/N]"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("prompts don't ask %q:\n%s", want, out.String())
		}
	}
	if mode, err := readDependabot(context.Background(), cfg); err != nil || mode != dependabotAuto {
		t.Errorf("mode = %v, %v; want auto", mode, err)
	}
	if r := findSetupRow(t, rows, dependabotRowName); !strings.HasPrefix(r.detail, "auto") {
		t.Errorf("row = %+v, want auto", r)
	}
}

// A no to the first question asks nothing more and writes nothing, even with
// a marked polako-automerge already there.
func TestSetupApplyNoLeavesBothLabels(t *testing.T) {
	t.Parallel()
	cfg := setupCfg(t, dependabotState(map[string]string{automergeLabel: automergeLabelDescription}), t.TempDir())
	logPath := filepath.Join(t.TempDir(), "gh.log")
	setFakeEnv(&cfg, fakeGhLogEnv, logPath)

	rows := []setupRow{setupDependabotRow(context.Background(), cfg, "")}
	var out strings.Builder
	applyDependabot(context.Background(), newSetupPrompt(strings.NewReader("n\ny\n"), &out, false), cfg, rows)
	if strings.Contains(out.String(), "auto-merge") {
		t.Errorf("asked about auto-merge after a no:\n%s", out.String())
	}
	if got := ghCalls(t, logPath, "label "); got != 0 {
		t.Errorf("label writes after a no = %d, want 0", got)
	}
}

// A marked polako-automerge left behind when the pass was turned off doesn't
// make -apply -yes turn auto-merge back on: the question is asked, and its
// default no unmarks the leftover.
func TestSetupApplyYesUnmarksALeftoverAutoMerge(t *testing.T) {
	t.Parallel()
	st := dependabotState(map[string]string{automergeLabel: automergeLabelDescription})
	st.AutoMergeAllowed = true
	cfg := setupCfg(t, st, t.TempDir())

	rows := []setupRow{setupDependabotRow(context.Background(), cfg, "")}
	var out strings.Builder
	rows = applyDependabot(context.Background(), newSetupPrompt(strings.NewReader(""), &out, true), cfg, rows)
	if mode, err := readDependabot(context.Background(), cfg); err != nil || mode != dependabotManual {
		t.Errorf("mode after -apply -yes = %v, %v; want manual", mode, err)
	}
	if r := findSetupRow(t, rows, dependabotRowName); !strings.HasPrefix(r.detail, "manual") {
		t.Errorf("row = %+v, want manual", r)
	}

	// Ctrl+C at the question is no yes either.
	st = dependabotState(map[string]string{automergeLabel: automergeLabelDescription})
	st.AutoMergeAllowed = true
	cfg = setupCfg(t, st, t.TempDir())
	rows = []setupRow{setupDependabotRow(context.Background(), cfg, "")}
	out.Reset()
	interruptAfter(t, "y\n", func(ctx context.Context, in io.Reader) error {
		applyDependabot(ctx, newSetupPrompt(in, &out, false), cfg, rows)
		return ctx.Err()
	})
	endsAtQuestion(t, out.String(), "auto-merge green minor and patch bumps? [y/N]")
	if mode, err := readDependabot(context.Background(), cfg); err != nil || mode != dependabotManual {
		t.Errorf("mode after Ctrl+C = %v, %v; want manual", mode, err)
	}

	// Answered yes, the repo is auto.
	st = dependabotState(map[string]string{automergeLabel: automergeLabelDescription})
	st.AutoMergeAllowed = true
	cfg = setupCfg(t, st, t.TempDir())
	rows = []setupRow{setupDependabotRow(context.Background(), cfg, "")}
	applyDependabot(context.Background(), newSetupPrompt(strings.NewReader("y\ny\n"), &out, false), cfg, rows)
	if mode, _ := readDependabot(context.Background(), cfg); mode != dependabotAuto {
		t.Errorf("mode after yes to both = %v, want auto", mode)
	}
}

// A leftover that can't be unmarked keeps the pass off: on, the two would make
// the repo auto with nobody asked.
func TestSetupApplyKeepsThePassOffWhenALeftoverStays(t *testing.T) {
	t.Parallel()
	st := dependabotState(map[string]string{automergeLabel: automergeLabelDescription})
	st.FailWith = map[string]*fakeFailure{"label edit": {Times: 1, Stderr: "HTTP 403"}}
	cfg := setupCfg(t, st, t.TempDir())
	rows := []setupRow{setupDependabotRow(context.Background(), cfg, "")}
	var out strings.Builder
	applyDependabot(context.Background(), newSetupPrompt(strings.NewReader("y\ny\n"), &out, false), cfg, rows)
	if mode, err := readDependabot(context.Background(), cfg); err != nil || mode != dependabotOff {
		t.Errorf("mode = %v, %v; want off", mode, err)
	}
	if got := out.String(); !strings.Contains(got, "then rerun `polako setup -apply`") || strings.Contains(got, "auto-merge green") {
		t.Errorf("want the way out and no auto-merge question:\n%s", got)
	}
}

// Unmarked labels of either name are marked, not created, on a yes.
func TestSetupApplyMarksUnmarkedSwitchLabels(t *testing.T) {
	t.Parallel()
	cfg := setupCfg(t, dependabotState(map[string]string{dependabotLabel: "", automergeLabel: "mine"}), t.TempDir())
	logPath := filepath.Join(t.TempDir(), "gh.log")
	setFakeEnv(&cfg, fakeGhLogEnv, logPath)

	rows := []setupRow{setupDependabotRow(context.Background(), cfg, "")}
	var out strings.Builder
	applyDependabot(context.Background(), newSetupPrompt(strings.NewReader("\ny\n"), &out, false), cfg, rows)
	if mode, err := readDependabot(context.Background(), cfg); err != nil || mode != dependabotAuto {
		t.Errorf("mode = %v, %v; want auto", mode, err)
	}
	if got := ghCalls(t, logPath, "label edit "); got != 2 {
		t.Errorf("label edits = %d, want 2", got)
	}
	if got := ghCalls(t, logPath, "label create "); got != 0 {
		t.Errorf("label creates = %d, want 0", got)
	}
}

// Already manual: only the auto-merge question is asked.
func TestSetupApplyManualAsksOnlyAboutAutoMerge(t *testing.T) {
	t.Parallel()
	cfg := setupCfg(t, dependabotState(map[string]string{dependabotLabel: dependabotLabelDescription}), t.TempDir())

	rows := []setupRow{setupDependabotRow(context.Background(), cfg, "")}
	var out strings.Builder
	applyDependabot(context.Background(), newSetupPrompt(strings.NewReader("\n"), &out, false), cfg, rows)
	if strings.Contains(out.String(), "look after") || !strings.Contains(out.String(), "auto-merge") {
		t.Errorf("prompts = %q, want only the auto-merge question", out.String())
	}
	if mode, _ := readDependabot(context.Background(), cfg); mode != dependabotManual {
		t.Errorf("an empty answer turned auto-merge on: %v", mode)
	}
}

func TestNameTakenDetailIgnoresCase(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"polako", "Polako", "Polako-Dependabot", "POLAKO-AUTOMERGE"} {
		if nameTakenDetail(name) == "" {
			t.Errorf("nameTakenDetail(%q) = \"\", want it taken", name)
		}
	}
	if d := nameTakenDetail("ready"); d != "" {
		t.Errorf("nameTakenDetail(ready) = %q, want \"\"", d)
	}
}

// The full report carries the row, and a -label named like a switch fails it
// rather than marking one label twice.
func TestSetupReportHasDependabotRowAndRefusesASwitchAsGate(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	cfg := setupCfg(t, dependabotState(map[string]string{dependabotLabel: dependabotLabelDescription}), checkout)
	cfg.label = dependabotLabel
	logPath := filepath.Join(t.TempDir(), "gh.log")
	setFakeEnv(&cfg, fakeGhLogEnv, logPath)

	cfg, rows, defs := readSetup(context.Background(), cfg, false)
	if r := findSetupRow(t, rows, dependabotRowName); !strings.HasPrefix(r.detail, "manual") {
		t.Errorf("dependabot row = %+v, want manual", r)
	}
	if !setupFailed(rows) {
		t.Error("-label polako-dependabot should fail the report")
	}
	var out strings.Builder
	applySetup(context.Background(), newSetupPrompt(strings.NewReader(""), &out, true), cfg, rows, defs)
	if got := ghCalls(t, logPath, "label edit "+dependabotLabel); got != 0 {
		t.Errorf("label edit %s = %d, want 0", dependabotLabel, got)
	}
}
