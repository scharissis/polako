package main

// .github/workflows/retry-ci.yml asks GitHub to run a CI job again when
// GitHub never gave it a machine. Its verdict() decides that from the
// attempt's jobs, so it runs here under bash, lifted out of the workflow.

import (
	"os/exec"
	"strings"
	"testing"
)

func TestRetryWorkflowRerunsOnlyJobsThatNeverStarted(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("no jq on PATH; the CI runners have it")
	}
	fn := workflowFunc(t, "retry-ci.yml", "verdict", "it decides which CI runs are run again")

	// The shapes GitHub's jobs API gave for this repo's own runs.
	const (
		passed     = `{"conclusion":"success","runner_id":1000008970,"steps":[{"name":"go test"}]}`
		skipped    = `{"conclusion":"skipped","runner_id":0,"steps":[]}`
		lost       = `{"conclusion":"cancelled","runner_id":0,"steps":[]}`
		testFailed = `{"conclusion":"failure","runner_id":1000008971,"steps":[{"name":"go test"}]}`
		// A spending limit stops a job before it starts too, and running it
		// again changes nothing.
		billing = `{"conclusion":"failure","runner_id":0,"steps":[]}`
		// Stopped part-way, by a person or a timeout: it had a machine.
		stopped = `{"conclusion":"cancelled","runner_id":1000008972,"steps":[{"name":"go test"}]}`
	)
	cases := []struct {
		name    string
		attempt string
		jobs    []string
		want    string
	}{
		{"one lost job", "1", []string{passed, passed, lost, skipped}, "rerun"},
		{"lost again on a later attempt", "9", []string{passed, lost}, "rerun"},
		{"lost ten times", "10", []string{passed, lost}, "leave: 10 attempts and still no runner"},
		{"a real failure", "1", []string{passed, testFailed}, "leave: a job really failed"},
		{"a real failure beside a lost job", "1", []string{testFailed, lost}, "leave: a job really failed"},
		{"a billing limit", "1", []string{billing, billing}, "leave: a job really failed"},
		{"stopped part-way", "1", []string{passed, stopped}, "leave: a job really failed"},
		{"no jobs at all", "1", nil, "leave: no job failed"},
	}
	for _, c := range cases {
		in := `{"jobs":[` + strings.Join(c.jobs, ",") + `]}`
		if got := strings.TrimSpace(runShell(t, fn+"\nverdict "+c.attempt, in)); got != c.want {
			t.Errorf("%s: verdict said %q, want %q", c.name, got, c.want)
		}
	}
}

// The workflow finds CI by its name and its file. Rename either and it never
// runs, and nothing goes red to say so.
func TestRetryWorkflowWatchesCI(t *testing.T) {
	t.Parallel()
	retry := readRepoFile(t, ".github", "workflows", "retry-ci.yml")
	ci := readRepoFile(t, ".github", "workflows", "ci.yml")
	if !strings.HasPrefix(ci, "name: CI\n") || !strings.Contains(retry, "workflows: [CI]\n") {
		t.Error("retry-ci.yml has to watch ci.yml by its name, CI")
	}
	if !strings.Contains(retry, "/actions/workflows/ci.yml/runs") {
		t.Error("retry-ci.yml no longer looks up ci.yml's newest run, so it would run old commits again")
	}
	// Without pipefail a failed jobs lookup hands jq nothing, and the step
	// passes having re-run nothing.
	if !strings.Contains(retry, "        shell: bash\n") {
		t.Error("retry-ci.yml's step has to run under `shell: bash`, the one that sets pipefail")
	}
}
