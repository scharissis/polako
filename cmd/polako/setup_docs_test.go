package main

// The setup samples in docs/setup.md (docsgen_test.go). The report's two are
// rendered from rows built by hand, the way readSetup leaves them on a
// fresh public repo: a real read would bring the plugin row with it, and
// that row reads this binary's own version, so the sample would go stale
// at every release. The -apply one is a real run through the fake gh, from
// its Changes section on.

import (
	"context"
	"strings"
	"testing"
)

const docsSetupDir = "../my-project"

func docsSetupRows() []setupRow {
	ok := func(name string) setupRow { return setupRow{name: name, status: setupOK, required: true} }
	return []setupRow{
		ok("claude"), ok("gh"), ok("git"),
		{name: "gh repo view", status: setupOK, required: true, warn: true,
			detail: "PUBLIC — " + queueGate("PUBLIC", "", false, "").Error()},
		ok("issues enabled"), ok("origin/HEAD"),
		{name: ".gitignore", status: setupMissing,
			detail: "missing /.worktrees/, /PLAN.md, /.polako-scratch/ — `polako setup -apply` proposes it through a PR"},
		{name: "CLAUDE.md", status: setupMissing,
			detail: "the polako block is missing or out of date — `polako setup -apply` proposes it through a PR; " +
				"run `/init` for the rest of CLAUDE.md"},
		{name: visionMdPath, status: setupMissing, optional: true,
			detail: "missing docs/VISION.md, docs/designs/README.md — " + visionScaffoldable},
		{name: "plugin", status: setupOK, required: true, detail: "0.54.0"},
		{name: "sub-issue support", status: setupOK},
		{name: "build tools", status: setupMissing, detail: `not in the default allowlist — pass -add-tools "Bash(just:*)"`},
		ok("issue templates"),
		{name: "CI workflow", status: setupOK},
		{name: "branch protection", status: setupMissing, detail: "advice only — main has no branch protection rule; " +
			`consider one with "Require branches to be up to date"`},
		{name: "delete branches on merge", status: setupOK},
		{name: claimsRowName, status: setupOK, optional: true, detail: claimsOffDetail},
		{name: dependabotRowName, status: setupOK, optional: true, detail: "off"},
		{name: healthRowName, status: setupOK, optional: true, detail: "off"},
		{name: statsRepoRowName, status: setupMissing, optional: true, detail: statsRepoMissingDetail("example/" + statsRepoName)},
		{name: needsHumanLabel, status: setupMissing, required: true, isLabel: true,
			detail: `gh label create needs-human --color D93F0B --description "polako parked this issue for a human"`},
		{name: proposedLabel, status: setupOK, required: true, isLabel: true},
		{name: awaitingAnswerLabel, status: setupOK, required: true, isLabel: true},
		{name: designLabel, status: setupOK, isLabel: true},
	}
}

// setupSample is the report on docsSetupRows, on a terminal or in a pipe.
func setupSample(rpt report) string {
	rows := docsSetupRows()
	next := setupNextStep(context.Background(), config{}, rows, "polako setup -dir "+docsSetupDir)
	var out strings.Builder
	renderSetup(&out, rpt, config{repo: "example/my-project"}, rows, next)
	return trimLineEnds(out.String())
}

// setupApplySample is `polako setup -apply` answered by a person, run from
// the repo's own folder, from the Changes heading on.
func setupApplySample(t *testing.T) string {
	_, checkout := upstream(t)
	st := publicSetupState()
	st.Repo, st.URL = "example/my-project", "https://github.com/example/my-project"
	st.Issues = map[string]*fakeIssue{"12": {Open: true}}
	cfg := setupCfg(t, st, checkout)
	cfg.env = append(cfg.env, gitIdentity...) // the setup PR's commit
	var out strings.Builder
	in := &echoAnswers{out: &out, lines: []string{"", "", "", "", "y", "y", "", "", "", ""}}
	if err := runSetupChecks(context.Background(), cfg, setupOptions{apply: true}, in, &out, report{tty: true}); err != nil {
		t.Fatalf("runSetupChecks: %v", err)
	}
	_, section, ok := strings.Cut(out.String(), "\n"+setupChangesHeading+"\n")
	if !ok {
		t.Fatalf("no Changes section:\n%s", out.String())
	}
	section = strings.ReplaceAll(section, " -dir "+checkout, "")
	section = strings.ReplaceAll(section, "https://example.invalid/pr/1", st.URL+"/pull/1")
	return trimLineEnds(setupChangesHeading + "\n" + section)
}

func TestSetupSamplesShowTheirFixtures(t *testing.T) {
	t.Parallel()
	got := setupSample(report{tty: true})
	for _, want := range []string{"\nRequired\n", "  X needs-human label\n", "  - Dependabot  Off\n",
		"→ Next: fix the needs-human row, then rerun `polako setup -dir ../my-project`"} {
		if !strings.Contains(got, want) {
			t.Errorf("setup sample lacks %q:\n%s", want, got)
		}
	}
}
