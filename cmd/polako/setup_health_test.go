package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// healthSwitchOn reads the switch back off the fake GitHub.
func healthSwitchOn(t *testing.T, cfg config) bool {
	t.Helper()
	mark, err := readHealthSwitch(context.Background(), cfg)
	if err != nil {
		t.Fatalf("readHealthSwitch: %v", err)
	}
	return mark == switchMarked
}

func TestSetupHealthRow(t *testing.T) {
	t.Parallel()
	const unmarked = "off — a polako-health label exists, not marked as the switch; `polako setup -apply` marks it"
	for name, c := range map[string]struct {
		descs    map[string]string
		want     string
		wantWarn bool
	}{
		"no label":        {nil, "off", false},
		"marked":          {map[string]string{healthLabel: healthLabelDescription}, "on — no shift reads this switch yet", false},
		"no marker":       {map[string]string{healthLabel: ""}, unmarked, true},
		"made by hand":    {map[string]string{healthLabel: "run health"}, unmarked, true},
		"the gate label":  {map[string]string{healthLabel: gateLabelDescription}, "off — the polako-health label is the gate label; rename it to use this switch: `gh label edit polako-health --name <new-name>`", true},
		"another's label": {map[string]string{dependabotLabel: dependabotLabelDescription}, "off", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg := setupCfg(t, dependabotState(c.descs), t.TempDir())
			r := setupHealthRow(context.Background(), cfg, "")
			if r.status != setupOK || r.detail != c.want || r.warn != c.wantWarn || !r.optional {
				t.Errorf("row = %+v, want ok, optional, %q, warn %v", r, c.want, c.wantWarn)
			}
		})
	}
	if r := setupHealthRow(context.Background(), config{}, "no repo yet"); r.status != setupUnknown || !r.optional {
		t.Errorf("row without a repo = %+v, want an optional couldn't tell", r)
	}
}

// Only a typed yes turns the switch on: Enter, a no and -yes all leave the
// repo as it was, unmarked label included.
func TestSetupApplyHealthNeedsAYes(t *testing.T) {
	t.Parallel()
	const question = "may shifts run health here on their own? [y/N]"
	unmarked := map[string]string{healthLabel: "made by hand"}
	for name, c := range map[string]struct {
		descs   map[string]string
		answer  string
		yes     bool
		wantOn  bool
		creates int
		edits   int
	}{
		"yes creates it":        {nil, "y\n", false, true, 1, 0},
		"yes marks a hand-made": {unmarked, "y\n", false, true, 0, 1},
		"enter":                 {nil, "\n", false, false, 0, 0},
		"no":                    {unmarked, "n\n", false, false, 0, 0},
		"-yes":                  {nil, "", true, false, 0, 0},
		"-yes, hand-made":       {unmarked, "", true, false, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg := setupCfg(t, dependabotState(c.descs), t.TempDir())
			logPath := filepath.Join(t.TempDir(), "gh.log")
			setFakeEnv(&cfg, fakeGhLogEnv, logPath)
			rows := []setupRow{setupHealthRow(context.Background(), cfg, "")}
			var out strings.Builder
			rows = applyHealth(context.Background(), newSetupPrompt(strings.NewReader(c.answer), &out, c.yes), cfg, rows)

			if asked := strings.Contains(out.String(), question); asked == c.yes {
				t.Errorf("asked = %v with -yes %v:\n%s", asked, c.yes, out.String())
			}
			if got := healthSwitchOn(t, cfg); got != c.wantOn {
				t.Errorf("switch on = %v, want %v", got, c.wantOn)
			}
			if got := ghCalls(t, logPath, "label create "+healthLabel); got != c.creates {
				t.Errorf("label creates = %d, want %d", got, c.creates)
			}
			if got := ghCalls(t, logPath, "label edit "+healthLabel); got != c.edits {
				t.Errorf("label edits = %d, want %d", got, c.edits)
			}
			if on := rows[0].detail == healthOnDetail && !rows[0].warn; on != c.wantOn {
				t.Errorf("row = %+v, want on %v", rows[0], c.wantOn)
			}
		})
	}
}

// Already on, or carrying the gate label's marker: nothing to ask, and a yes
// waiting on stdin writes nothing.
func TestSetupApplyHealthLeavesAMarkedLabelAlone(t *testing.T) {
	t.Parallel()
	for _, marker := range []string{healthLabelDescription, gateLabelDescription} {
		cfg := setupCfg(t, dependabotState(map[string]string{healthLabel: marker}), t.TempDir())
		logPath := filepath.Join(t.TempDir(), "gh.log")
		setFakeEnv(&cfg, fakeGhLogEnv, logPath)
		rows := []setupRow{setupHealthRow(context.Background(), cfg, "")}
		var out strings.Builder
		applyHealth(context.Background(), newSetupPrompt(strings.NewReader("y\n"), &out, false), cfg, rows)
		if out.String() != "" || ghCalls(t, logPath, "label ") != 0 {
			t.Errorf("marker %q: asked or wrote:\n%s", marker, out.String())
		}
	}
}

// A repo whose marked gate label is polako-health keeps that marker through a
// whole -apply with a yes to every question.
func TestSetupApplyKeepsAGateLabelNamedLikeTheHealthSwitch(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	st := publicSetupState()
	st.Labels = append(st.Labels, healthLabel)
	st.LabelDescriptions = map[string]string{healthLabel: gateLabelDescription}
	cfg := setupCfg(t, st, checkout)
	cfg.env = append(cfg.env, gitIdentity...)
	var out strings.Builder
	// The report fails, since the gate label needs another name.
	_ = runSetupChecks(context.Background(), cfg, setupOptions{apply: true},
		strings.NewReader(strings.Repeat("y\n", 20)), &out, report{})
	if !strings.Contains(out.String(), switchNameTakenDetail(healthLabel)) {
		t.Errorf("the report doesn't say the name is taken:\n%s", out.String())
	}
	if desc, _, err := labelDescription(context.Background(), cfg, healthLabel); err != nil || desc != gateLabelDescription {
		t.Errorf("gate label's description = %q, %v; want its marker kept", desc, err)
	}
}

// -label naming the switch, before that label carries any marker: setup has
// just said to pick another gate label, so it doesn't offer to take this one.
func TestSetupApplyHealthSkipsTheLabelNamedAsTheGate(t *testing.T) {
	t.Parallel()
	for name, descs := range map[string]map[string]string{"missing": nil, "unmarked": {healthLabel: "mine"}} {
		for _, label := range []string{healthLabel, "Polako-Health"} {
			cfg := setupCfg(t, dependabotState(descs), t.TempDir())
			cfg.label = label
			rows := []setupRow{setupHealthRow(context.Background(), cfg, "")}
			var out strings.Builder
			applyHealth(context.Background(), newSetupPrompt(strings.NewReader("y\n"), &out, false), cfg, rows)
			if out.String() != "" || healthSwitchOn(t, cfg) {
				t.Errorf("%s, -label %s: offered the gate label as the switch:\n%s", name, label, out.String())
			}
		}
	}
}

func TestSetupApplyHealthSaysWhenItCannotWrite(t *testing.T) {
	t.Parallel()
	st := dependabotState(nil)
	st.FailWith = map[string]*fakeFailure{"label create": {Times: 1, Stderr: "HTTP 403"}}
	cfg := setupCfg(t, st, t.TempDir())
	rows := []setupRow{setupHealthRow(context.Background(), cfg, "")}
	var out strings.Builder
	rows = applyHealth(context.Background(), newSetupPrompt(strings.NewReader("y\n"), &out, false), cfg, rows)
	if !strings.Contains(out.String(), "Could not turn the health switch on — needs write access to "+cfg.repo+". Get it, then rerun `polako setup -apply`\n") || rows[0].detail != "off" {
		t.Errorf("row = %+v, output:\n%s", rows[0], out.String())
	}
}

// status says where the switch lives in every state, and leaves the row out
// when the label won't read.
func TestStatusSaysWhereTheHealthSwitchLives(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		descs map[string]string
		want  string
	}{
		"absent":    {nil, "off — it's a polako-health label on GitHub, which `polako setup -apply` can add"},
		"marked":    {map[string]string{healthLabel: healthLabelDescription}, "on — it's the polako-health label on GitHub; no shift reads it yet"},
		"unmarked":  {map[string]string{healthLabel: ""}, "off — a polako-health label exists, not marked as the switch; `polako setup -apply` marks it"},
		"gate name": {map[string]string{healthLabel: gateLabelDescription}, "off — the polako-health label is the gate label; rename it to use this switch: `gh label edit polako-health --name <new-name>`"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg, _ := statusConfigFor(t, dependabotState(c.descs))
			snap, err := readStatus(context.Background(), cfg, statusNow)
			if err != nil {
				t.Fatalf("readStatus: %v", err)
			}
			var out strings.Builder
			renderStatus(&out, report{}, cfg, snap)
			if !strings.Contains(out.String(), "\nHealth switch  "+sentence(c.want)+"\n") {
				t.Errorf("report lacks %q:\n%s", c.want, out.String())
			}
			if got := statusDocFrom(cfg, snap).HealthSwitch; got != c.want {
				t.Errorf("health_switch = %q, want %q", got, c.want)
			}
		})
	}

	var out strings.Builder
	renderStatus(&out, report{}, config{}, statusSnapshot{})
	if strings.Contains(out.String(), "Health switch") {
		t.Errorf("an unread switch still got a row:\n%s", out.String())
	}
}
