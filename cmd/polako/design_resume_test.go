package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// A gated shift resumes a design request a design run started — here #5, once
// asked on and since answered — as a design run, past the gate label it lacks.
// A fresh request (#6) and a parked one (#7) are left alone: a shift never
// starts a design, and a human's hold still wins.
func TestDrainResumesAStartedDesign(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "design", &ghState{
		Issues: map[string]*fakeIssue{
			"5": {Open: true, Labels: []string{designLabel}, WasAsked: true},
			"6": {Open: true, Labels: []string{designLabel}},
			"7": {Open: true, Labels: []string{designLabel, needsHumanLabel}, WasAsked: true},
		},
		Labels: []string{designLabel, awaitingAnswerLabel, needsHumanLabel, "ready"},
	})
	cfg.label = "ready"
	metrics := t.TempDir()
	cfg.rec = newRecorder(metrics)
	cfg.shiftID = "shift-resume"
	args := watchClaudeArgs(t, &cfg)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}

	st := finalGhState(t, path)
	if st.Issues["5"].Open {
		t.Error("the started design request is still open — the shift did not resume it")
	}
	for _, n := range []string{"6", "7"} {
		if is := st.Issues[n]; !is.Open || is.Comments != 0 {
			t.Errorf("issue %s = %+v, want it untouched", n, is)
		}
	}
	got := args()
	if len(got) != 1 {
		t.Fatalf("claude ran %d times, want once, on #5: %v", len(got), got)
	}
	for _, want := range []string{"/" + defaultDesignSkill + " 5", "--model opus", "gh issue list"} {
		if !strings.Contains(got[0], want) {
			t.Errorf("the resumed run's argv is missing %q:\n%s", want, got[0])
		}
	}
	if strings.Contains(got[0], "no-evidence") {
		t.Errorf("a design run's prompt carries no evidence argument:\n%s", got[0])
	}
	kinds := map[string]bool{}
	for _, line := range readRecords(t, metrics, cfg.repo) {
		var rec struct {
			Kind string `json:"kind"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("record is not JSON: %v\n%s", err, line)
		}
		kinds[rec.Kind] = true
	}
	if !kinds["design-run"] || kinds["run"] {
		t.Errorf("record kinds = %v, want the resumed run recorded as design-run", kinds)
	}
	out := buf.String()
	for _, want := range []string{
		"Issue #5 is a design request a design run started — this shift resumes it as one",
		"polako plan -design",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
}

// Still waiting on its answer, a started design request is put down like any
// other question, never run before the reply; a fresh one is never asked
// about at all, and a teammate's is never touched.
func TestResumableDesignsSortsByAnswer(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, _ := drainConfig(t, "design", &ghState{
		Issues: map[string]*fakeIssue{
			"2": {Open: true, Labels: []string{designLabel, awaitingAnswerLabel}, WasAsked: true},
			"3": {Open: true, Labels: []string{designLabel}, WasAsked: true},
			"4": {Open: true, Labels: []string{designLabel}},
		},
	})
	s := newShift(cfg)
	q := issueQueues{design: []designInfo{
		{number: 2, awaiting: true}, {number: 3}, {number: 4}, {number: 9, taken: true},
	}}
	ready, blocked := s.resumableDesigns(context.Background(), q)
	if !slices.Equal(ready, []int{3}) || !slices.Equal(blocked, []int{2}) {
		t.Errorf("ready %v, blocked %v — want [3] and [2]", ready, blocked)
	}
	if c := s.issueConfig(3); c.verb != designVerb || c.skill != defaultDesignSkill || c.tools != designTools || c.model != designModel {
		t.Errorf("issueConfig(3) = verb %q skill %q model %q, want a design run's", c.verb, c.skill, c.model)
	}
	if c := s.issueConfig(4); c.verb == designVerb {
		t.Error("issueConfig gave a fresh design request a design config — the shift never starts one")
	}
	cfg.model = "sonnet"
	s.cfg = cfg
	if c := s.issueConfig(3); c.model != "sonnet" {
		t.Errorf("issueConfig(3).model = %q, want the operator's -model to win", c.model)
	}
}
