package main

// Drain tests for picking a run's model and effort: labels, the estimate
// line, and what an epic passes down.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// An exported CLAUDE_CODE_EFFORT_LEVEL beats --effort, so an effort: label it
// disagrees with does nothing: the pickup says so once, not once per dispatch.
// One that agrees says nothing.
func TestDrainWarnsOnceWhenTheEnvOverridesAnEffortLabel(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		env  string
		warn bool
	}{{"max", true}, {"low", false}} {
		t.Run(tc.env, func(t *testing.T) {
			t.Parallel()
			buf := captureLog(t)
			cfg, _ := drainConfig(t, "implementmerged", &ghState{
				Issues: map[string]*fakeIssue{"1": {Open: true, Labels: []string{"effort:low"}}},
			})
			setFakeEnv(&cfg, effortEnv, tc.env)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := drain(ctx, cfg); err != nil {
				t.Fatalf("drain: %v", err)
			}
			got := strings.Count(buf.String(), "effort:low label will not take")
			if want := map[bool]int{true: 1, false: 0}[tc.warn]; got != want {
				t.Errorf("with %s=%s the override warning appeared %d times, want %d:\n%s",
					effortEnv, tc.env, got, want, buf.String())
			}
		})
	}
}

// A model:/effort: label on the issue (#363) is read once at pickup and beats
// the -model/-effort flags: the implement run's argv carries the label's
// values and its record names them as sourceLabel.
func TestDrainHonoursModelAndEffortLabels(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, path := drainConfig(t, "implementmerged", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true, Labels: []string{"effort:low", "model:sonnet"}}},
	})
	getArgs := watchClaudeArgs(t, &cfg)
	cfg.model, cfg.effort = "opus", "high" // the flags the label must beat
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if finalGhState(t, path).Issues["1"].Open {
		t.Error("issue 1 should have closed behind its merged PR")
	}

	argv := getArgs()
	if len(argv) != 1 {
		t.Fatalf("claude ran %d times, want 1:\n%s", len(argv), strings.Join(argv, "\n"))
	}
	for _, want := range []string{"--effort low", "--model sonnet"} {
		if !strings.Contains(argv[0], want) {
			t.Errorf("the implement run's argv is missing %q: %s", want, argv[0])
		}
	}
	if strings.Contains(argv[0], "--effort high") || strings.Contains(argv[0], "--model opus") {
		t.Errorf("the implement run carried a flag value the label should have beaten: %s", argv[0])
	}

	for _, line := range readRecords(t, records, cfg.repo) {
		var rec runRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("record is not JSON: %v\n%s", err, line)
		}
		if rec.Reason != reasonImplement {
			continue
		}
		if rec.ModelSource != sourceLabel || rec.RequestedModel != "sonnet" ||
			rec.EffortSource != sourceLabel || rec.RequestedEffort != "low" {
			t.Errorf("implement record = model %q (%s) / effort %q (%s), want sonnet/label and low/label",
				rec.RequestedModel, rec.ModelSource, rec.RequestedEffort, rec.EffortSource)
		}
	}
}

// -effort-by-size (#366) keys the implement run's effort off the issue body's
// Estimate: line: an S issue dispatches at the S cell, the run record names
// the source as size, and the terminal issue record carries the size letter.
func TestDrainEffortBySizeFromTheEstimateLine(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, path := drainConfig(t, "implementmerged", &ghState{
		Issues: map[string]*fakeIssue{"1": {
			Open: true,
			Body: "## Summary\n\nDo the thing.\n\nEstimate: S — likely one run\n",
		}},
	})
	getArgs := watchClaudeArgs(t, &cfg)
	cfg.effort = "high" // the flag the S cell must beat
	cfg.effortBySize = "S=medium,L=max"
	cfg.sizeEffort = map[string]string{"S": "medium", "L": "max"}
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if finalGhState(t, path).Issues["1"].Open {
		t.Error("issue 1 should have closed behind its merged PR")
	}

	argv := getArgs()
	if len(argv) != 1 {
		t.Fatalf("claude ran %d times, want 1:\n%s", len(argv), strings.Join(argv, "\n"))
	}
	if !strings.Contains(argv[0], "--effort medium") || strings.Contains(argv[0], "--effort high") {
		t.Errorf("the implement run should have dispatched at the S cell's effort: %s", argv[0])
	}

	for _, line := range readRecords(t, records, cfg.repo) {
		var rec runRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("record is not JSON: %v\n%s", err, line)
		}
		if rec.Reason == reasonImplement &&
			(rec.EffortSource != sourceSize || rec.RequestedEffort != "medium") {
			t.Errorf("implement record = effort %q (%s), want medium (size)", rec.RequestedEffort, rec.EffortSource)
		}
	}
	recs := terminalRecords(t, records, cfg.repo)
	if len(recs) != 1 || recs[0].Size != "S" {
		t.Errorf("terminal record = %+v, want size S", recs)
	}
}

// -model-by-size (#395) mirrors -effort-by-size: an S issue dispatches at the
// S cell's model, the run record names the source as size, and the terminal
// issue record carries the size letter.
func TestDrainModelBySizeFromTheEstimateLine(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, path := drainConfig(t, "implementmerged", &ghState{
		Issues: map[string]*fakeIssue{"1": {
			Open: true,
			Body: "## Summary\n\nDo the thing.\n\nEstimate: S — likely one run\n",
		}},
	})
	getArgs := watchClaudeArgs(t, &cfg)
	cfg.model = "opus" // the flag the S cell must beat
	cfg.modelBySize = "S=sonnet,L=opus"
	cfg.sizeModel = map[string]string{"S": "sonnet", "L": "opus"}
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if finalGhState(t, path).Issues["1"].Open {
		t.Error("issue 1 should have closed behind its merged PR")
	}

	argv := getArgs()
	if len(argv) != 1 {
		t.Fatalf("claude ran %d times, want 1:\n%s", len(argv), strings.Join(argv, "\n"))
	}
	if !strings.Contains(argv[0], "--model sonnet") || strings.Contains(argv[0], "--model opus") {
		t.Errorf("the implement run should have dispatched at the S cell's model: %s", argv[0])
	}

	for _, line := range readRecords(t, records, cfg.repo) {
		var rec runRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("record is not JSON: %v\n%s", err, line)
		}
		if rec.Reason == reasonImplement &&
			(rec.ModelSource != sourceSize || rec.RequestedModel != "sonnet") {
			t.Errorf("implement record = model %q (%s), want sonnet (size)", rec.RequestedModel, rec.ModelSource)
		}
	}
	recs := terminalRecords(t, records, cfg.repo)
	if len(recs) != 1 || recs[0].Size != "S" {
		t.Errorf("terminal record = %+v, want size S", recs)
	}
}

// Two labels of one family are a mistake, not a choice: the run warns and falls
// through to the flag rather than picking one.
func TestDrainFallsThroughOnDuplicateModelLabels(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "implementmerged", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true, Labels: []string{"model:opus", "model:sonnet"}}},
	})
	getArgs := watchClaudeArgs(t, &cfg)
	cfg.model = "haiku" // the flag the duplicate labels fall through to

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if finalGhState(t, path).Issues["1"].Open {
		t.Error("issue 1 should have closed behind its merged PR")
	}

	if !strings.Contains(buf.String(), "model: labels") {
		t.Errorf("the log should warn about the duplicate model: labels:\n%s", buf.String())
	}
	argv := getArgs()
	if len(argv) != 1 || !strings.Contains(argv[0], "--model haiku") {
		t.Errorf("the implement run should have used the -model flag: %v", argv)
	}
}

// An epic's model:/effort: label reaches a child that carries none of its own
// (#364): the implement run dispatches on the parent's model and its record
// names the source epic.
func TestDrainInheritsModelFromEpic(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, path := drainConfig(t, "implementmerged", &ghState{
		Issues: map[string]*fakeIssue{
			"1": {Open: true, Parent: 2},
			"2": {Open: true, SubIssues: 2, Labels: []string{"model:sonnet"}},
		},
	})
	getArgs := watchClaudeArgs(t, &cfg)
	cfg.model = "opus" // the flag the epic's label must beat
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if finalGhState(t, path).Issues["1"].Open {
		t.Error("issue 1 should have closed behind its merged PR")
	}

	argv := getArgs()
	if len(argv) != 1 {
		t.Fatalf("claude ran %d times, want 1:\n%s", len(argv), strings.Join(argv, "\n"))
	}
	if !strings.Contains(argv[0], "--model sonnet") || strings.Contains(argv[0], "--model opus") {
		t.Errorf("the implement run should have taken the epic's model: %s", argv[0])
	}
	if strings.Contains(argv[0], "--effort") {
		t.Errorf("the epic set no effort, so none should be passed: %s", argv[0])
	}

	for _, line := range readRecords(t, records, cfg.repo) {
		var rec runRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("record is not JSON: %v\n%s", err, line)
		}
		if rec.Reason != reasonImplement {
			continue
		}
		if rec.ModelSource != sourceEpic || rec.RequestedModel != "sonnet" {
			t.Errorf("implement record = model %q (%s), want sonnet/epic",
				rec.RequestedModel, rec.ModelSource)
		}
	}
}

// The child's own model:default is its deliberate escape from the epic: it
// stops resolution at inherit rather than taking the epic's model.
func TestDrainChildModelDefaultBeatsEpic(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, path := drainConfig(t, "implementmerged", &ghState{
		Issues: map[string]*fakeIssue{
			"1": {Open: true, Parent: 2, Labels: []string{"model:default"}},
			"2": {Open: true, SubIssues: 2, Labels: []string{"model:sonnet"}},
		},
	})
	getArgs := watchClaudeArgs(t, &cfg)
	cfg.model = "opus"

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if finalGhState(t, path).Issues["1"].Open {
		t.Error("issue 1 should have closed behind its merged PR")
	}

	argv := getArgs()
	if len(argv) != 1 || strings.Contains(argv[0], "--model") {
		t.Errorf("model:default should pass no --model at all: %v", argv)
	}
}

// A run that asked for sonnet and inited as the fake's opus id says so: the
// session line names the request, and one warning names both.
func TestDrainWarnsWhenAskedForTierRanAsAnother(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := drainConfig(t, "implementmerged", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true}},
	})
	cfg.model = "sonnet"

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "Session started (model claude-opus-5, asked for sonnet") {
		t.Errorf("session line should name the request\ngot:\n%s", out)
	}
	if got := strings.Count(out, "Asked for sonnet but the session runs claude-opus-5"); got != 1 {
		t.Errorf("want one tier warning, got %d\ngot:\n%s", got, out)
	}
}

// The two families resolve independently: a child with effort:high under a
// parent with model:sonnet gets both.
func TestDrainEpicAndChildLabelsResolveIndependently(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, path := drainConfig(t, "implementmerged", &ghState{
		Issues: map[string]*fakeIssue{
			"1": {Open: true, Parent: 2, Labels: []string{"effort:high"}},
			"2": {Open: true, SubIssues: 2, Labels: []string{"model:sonnet"}},
		},
	})
	getArgs := watchClaudeArgs(t, &cfg)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if finalGhState(t, path).Issues["1"].Open {
		t.Error("issue 1 should have closed behind its merged PR")
	}

	argv := getArgs()
	if len(argv) != 1 {
		t.Fatalf("claude ran %d times, want 1", len(argv))
	}
	for _, want := range []string{"--effort high", "--model sonnet"} {
		if !strings.Contains(argv[0], want) {
			t.Errorf("the implement run is missing %q: %s", want, argv[0])
		}
	}
}

// A gh that does not serve `parent` on `issue view` retries with `--json
// labels` alone: the child's own labels still resolve and the shift keeps
// working, an epic's labels just do not reach it.
func TestDrainSurvivesGhWithoutParentField(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, path := drainConfig(t, "implementmerged", &ghState{
		NoParentField: true,
		Issues: map[string]*fakeIssue{
			"1": {Open: true, Parent: 2},
			"2": {Open: true, SubIssues: 2, Labels: []string{"model:sonnet"}},
		},
	})
	getArgs := watchClaudeArgs(t, &cfg)
	cfg.model = "haiku" // the flag the child falls through to

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if finalGhState(t, path).Issues["1"].Open {
		t.Error("issue 1 should have closed behind its merged PR")
	}

	argv := getArgs()
	if len(argv) != 1 || !strings.Contains(argv[0], "--model haiku") {
		t.Errorf("without a readable parent the child should use the -model flag: %v", argv)
	}
}

// A parent read that fails outright warns and the child's unset families fall
// through to the flags rather than the shift ending.
func TestDrainParentLabelReadFailureFallsThrough(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "implementmerged", &ghState{
		Issues: map[string]*fakeIssue{
			// #99 is named as the parent but does not exist, so its view fails.
			"1": {Open: true, Parent: 99},
		},
	})
	getArgs := watchClaudeArgs(t, &cfg)
	cfg.model = "haiku"

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if finalGhState(t, path).Issues["1"].Open {
		t.Error("issue 1 should have closed behind its merged PR")
	}
	if !strings.Contains(buf.String(), "Could not read epic #99's labels") {
		t.Errorf("a failed parent read should warn:\n%s", buf.String())
	}
	argv := getArgs()
	if len(argv) != 1 || !strings.Contains(argv[0], "--model haiku") {
		t.Errorf("the child should fall through to the -model flag: %v", argv)
	}
}
