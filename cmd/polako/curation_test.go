package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The gate label in these tests is "go", never "ready": the wording must come
// from the repo, not from setup's default name.
const curationTestGate = "go"

// markedGate is a repo whose one marked gate label is name.
func markedGate(names ...string) *ghState {
	st := &ghState{Labels: []string{proposedLabel}, LabelDescriptions: map[string]string{}}
	for _, n := range names {
		st.Labels = append(st.Labels, n)
		st.LabelDescriptions[n] = gateLabelDescription
	}
	return st
}

// noEnvLabel blanks POLAKO_LABEL for lookupEnv, so a developer's own export
// can't reach a test that never asked for one.
func noEnvLabel(cfg *config) {
	cfg.env = append(cfg.env, envVarName("label")+"=")
}

// lastVerbLine is the last line the run printed as itself ("plan: …"). The
// test's own -notify hook logs a line after it, which a run without -notify
// never prints.
func lastVerbLine(s, verb string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.Contains(lines[i], verb+": ") {
			return lines[i]
		}
	}
	return ""
}

func TestQueueHow(t *testing.T) {
	t.Parallel()
	if got, want := queueHow("go"), "remove the proposed label and add go to queue them"; got != want {
		t.Errorf("queueHow(go) = %q, want %q", got, want)
	}
	if got, want := queueHow(""),
		"remove the proposed label to queue them, and add your gate label if your shifts use one"; got != want {
		t.Errorf("queueHow(\"\") = %q, want %q", got, want)
	}
}

func TestCurationLabel(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		st   *ghState
		env  string
		want string
	}{
		{"one marked label", markedGate("go"), "", "go"},
		{"POLAKO_LABEL beats the marked label", markedGate("go"), "mine", "mine"},
		{"no marked label", markedGate(), "", ""},
		{"two marked labels", markedGate("go", "ship"), "", ""},
		{"a failed lookup", func() *ghState {
			st := markedGate("go")
			st.FailReads = map[string]int{"api labels": 100}
			return st
		}(), "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			cfg, _, _ := planTestConfig(t, c.st)
			cfg.repo, cfg.ghRepo = "example/repo", "example/repo"
			noEnvLabel(&cfg)
			if c.env != "" {
				setFakeEnv(&cfg, envVarName("label"), c.env)
			}
			if got := curationLabel(context.Background(), cfg); got != c.want {
				t.Errorf("curationLabel() = %q, want %q", got, c.want)
			}
		})
	}
}

// A repo whose shifts run with a gate label: the plan run's last line and its
// notification both say to add it, by its own name.
func TestPlanRunNamesTheGateLabel(t *testing.T) {
	t.Parallel()
	var term bytes.Buffer
	captureUI(t, &ui{terminal: &term, file: &bytes.Buffer{}})
	cfg, _ := planRunConfig(t, markedGate(curationTestGate), "plan")
	noEnvLabel(&cfg)
	told := notifyLog(t, &cfg)

	opt := planOptions{intakeOptions: intakeOptions{maxIssues: 10}, design: "VISION.md"}
	cfg.maxIssues = opt.maxIssues
	if err := planRun(context.Background(), cfg, opt, "VISION", io.Discard); err != nil {
		t.Fatalf("planRun: %v", err)
	}
	want := "remove the proposed label and add " + curationTestGate + " to queue them"
	if got := lastVerbLine(term.String(), "plan"); !strings.Contains(got, "plan: review them ") || !strings.HasSuffix(got, want) {
		t.Errorf("last line = %q, want the curation line ending %q", got, want)
	}
	got := told()
	if len(got) != 1 || !strings.Contains(got[0], want) {
		t.Errorf("notification = %v, want one containing %q", got, want)
	}
}

func TestHealthRunNamesTheGateLabel(t *testing.T) {
	t.Parallel()
	var term bytes.Buffer
	captureUI(t, &ui{terminal: &term, file: &bytes.Buffer{}})
	cfg, _ := healthRunConfig(t, markedGate(curationTestGate), "plan")
	noEnvLabel(&cfg)
	told := notifyLog(t, &cfg)

	opt := healthOptions{maxIssues: 10}
	cfg.maxIssues = opt.maxIssues
	if err := healthRun(context.Background(), cfg, opt, io.Discard); err != nil {
		t.Fatalf("healthRun: %v", err)
	}
	want := "remove the proposed label and add " + curationTestGate + " to queue them"
	if got := lastVerbLine(term.String(), "health"); !strings.Contains(got, "health: review them ") || !strings.HasSuffix(got, want) {
		t.Errorf("last line = %q, want the curation line ending %q", got, want)
	}
	got := told()
	if len(got) != 1 || !strings.Contains(got[0], want) {
		t.Errorf("notification = %v, want one containing %q", got, want)
	}
}

// A run that files nothing has nobody to tell how to queue anything, so it
// never asks GitHub for the gate label.
func TestPlanRunWithNoProposalsMakesNoLabelLookup(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, _ := planRunConfig(t, markedGate(curationTestGate), "planempty")
	noEnvLabel(&cfg)
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)

	opt := planOptions{intakeOptions: intakeOptions{maxIssues: 10}, design: "VISION.md"}
	cfg.maxIssues = opt.maxIssues
	if err := planRun(context.Background(), cfg, opt, "VISION", io.Discard); err != nil {
		t.Fatalf("planRun: %v", err)
	}
	argv, err := os.ReadFile(calls)
	if err != nil {
		t.Fatalf("reading the gh call log: %v", err)
	}
	if !strings.Contains(string(argv), "issue list") {
		t.Fatalf("the call log missed the backlog snapshot, so it proves nothing:\n%s", argv)
	}
	if strings.Contains(string(argv), "/labels?") {
		t.Errorf("a run that filed nothing looked up the gate label:\n%s", argv)
	}
}
