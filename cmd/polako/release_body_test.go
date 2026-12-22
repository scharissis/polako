package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// workflowFunc lifts one shell function out of a workflow as it stands, so a
// test runs the workflow's own code rather than a copy that can drift. what
// says what the function is for, for the failure message.
func workflowFunc(t *testing.T, file, name, what string) string {
	t.Helper()
	content := readRepoFile(t, ".github", "workflows", file)
	const indent = "          "
	start := strings.Index(content, "\n"+indent+name+"() {\n")
	if start < 0 {
		t.Fatalf(".github/workflows/%s has no %s() function any more — %s", file, name, what)
	}
	rest := content[start+1:]
	end := strings.Index(rest, "\n"+indent+"}\n")
	if end < 0 {
		t.Fatalf("%s() in .github/workflows/%s has no closing brace at its own indent", name, file)
	}
	return rest[:end+len("\n"+indent+"}")]
}

// releaseGroupFunc lifts group() out of start-release.yml.
func releaseGroupFunc(t *testing.T) string {
	t.Helper()
	return workflowFunc(t, "start-release.yml", "group", "the release PR body's sections come from it")
}

// runShell runs script under bash with stdin, skipping where the release
// runner's bash and awk have no stand-in.
func runShell(t *testing.T, script, stdin string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("no stock bash on Windows; the Linux and macOS jobs run this")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash on PATH")
	}
	cmd := exec.Command(bash, "-c", script)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("running %q: %v", script, err)
	}
	return string(out)
}

// The publish PR names the PRs that changed each skill file, from the
// first-parent log between the two tags. Every shape of commit main gets
// has to come out as something GitHub links.
func TestPublishPRBodyNamesSkillPRs(t *testing.T) {
	t.Parallel()
	fn := workflowFunc(t, "release.yml", "prrefs", "the publish PR body names skill PRs with it")
	cases := []struct{ name, in, want string }{
		{"none", "", ""},
		{"merge commit", "da7696e Merge pull request #923 from scharissis/issue-896\n", "#923"},
		{
			"merges, a squash and a direct push, in order",
			"32742fb Merge pull request #915 from scharissis/issue-880\n" +
				"aaaaaaa feat: squash it (#930)\n" +
				"bbbbbbb fix: pushed straight to main\n" +
				"d34e7b3 Merge pull request #920 from scharissis/issue-895\n",
			"#915, #930, bbbbbbb, #920",
		},
	}
	for _, c := range cases {
		// Trimmed, as the workflow's $(...) trims it: GNU and BSD paste
		// differ on what empty input prints.
		if got := strings.TrimSpace(runShell(t, fn+"\nprrefs", c.in)); got != c.want {
			t.Errorf("%s: prrefs gave %q, want %q", c.name, got, c.want)
		}
	}
}

// The morning job rebuilds a release PR with the auto bump. That must never
// lower a version a person picked when they started the PR (issue #1081).
func TestReleaseRebuildKeepsTheOpenPRsVersion(t *testing.T) {
	t.Parallel()
	fn := workflowFunc(t, "start-release.yml", "keepVersion", "a rebuild keeps the open PR's version with it")
	cases := []struct{ open, auto, want string }{
		{"0.2.0", "0.1.1", "0.2.0"},   // a person's minor; auto says patch
		{"1.0.0", "0.2.0", "1.0.0"},   // a person's major
		{"0.1.1", "0.1.1", "0.1.1"},   // same version: rebuilt in place
		{"0.1.1", "0.2.0", "0.2.0"},   // a feat: merged since
		{"0.9.0", "0.10.0", "0.10.0"}, // by number, not lexically
	}
	for _, c := range cases {
		if got := strings.TrimSpace(runShell(t, fn+"\nkeepVersion "+c.open+" "+c.auto, "")); got != c.want {
			t.Errorf("keepVersion %s %s = %q, want %q", c.open, c.auto, got, c.want)
		}
	}
}

// Every shipped skill needs a verb in the publish PR body, or a release that
// changes it tells the reader nothing about how to try it. A new skill
// without one fails here, not on its first publish.
func TestPublishPRBodyNamesAVerbForEverySkill(t *testing.T) {
	t.Parallel()
	fn := workflowFunc(t, "release.yml", "tryverb", "the publish PR body names the verb to try each skill with")
	dirs, err := os.ReadDir(filepath.Join(repoRoot(), "skills"))
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		file := "skills/" + d.Name() + "/SKILL.md"
		got := strings.TrimSpace(runShell(t, fn+"\ntryverb "+file, ""))
		if !strings.HasPrefix(got, "polako ") {
			t.Errorf("tryverb %s gave %q; add the verb that runs %s to tryverb() in .github/workflows/release.yml", file, got, d.Name())
		}
	}
	// agents/spec-check.md is the spec-check skill's prompt and tool list, so
	// a release that changes only it still changed a skill.
	if got := strings.TrimSpace(runShell(t, fn+"\ntryverb agents/spec-check.md", "")); !strings.HasPrefix(got, "polako ") {
		t.Errorf("tryverb agents/spec-check.md gave %q; map it to the verb that runs spec-check", got)
	}
	for _, wf := range []string{"release.yml", "evals.yml"} {
		if !strings.Contains(readRepoFile(t, ".github", "workflows", wf), "-- skills agents ':(exclude)*_test.go'") {
			t.Errorf("%s no longer counts agents/ as skill files, so a change to a plugin agent alone runs no evals", wf)
		}
	}
	if got := runShell(t, fn+"\ntryverb skills/nope/SKILL.md", ""); got != "" {
		t.Errorf("tryverb on an unknown skill gave %q, want nothing", got)
	}
}

// The grouping runs on the release runner's bash and awk, not in Go, so this
// runs it there too where it can. Windows has no stock bash to stand in for
// ubuntu-latest's; the Linux and macOS jobs cover it.
func TestReleasePRBodyGroupsByType(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("no stock bash and awk on Windows; the Linux and macOS jobs run this")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash on PATH")
	}
	fn := releaseGroupFunc(t)
	cases := []struct{ name, in, want string }{
		{
			// The 0.45.0 to 0.47.0 bullets, author stripped the way the step
			// strips them.
			name: "v0.44.0 to v0.47.0",
			in: `* docs: make Dependabot support a per-repo switch, on by default https://github.com/scharissis/polako/pull/833
* feat: retire finished design docs with no human step https://github.com/scharissis/polako/pull/835 (closes #834)
* feat: act on a /polako comment on the PR polako is watching https://github.com/scharissis/polako/pull/826 (closes #819)
* fix: clearer refusal note and needs-you block in status https://github.com/scharissis/polako/pull/827
* docs: design should-we-add-dependabot-support-to https://github.com/scharissis/polako/pull/828 (closes #820)
* feat: let a work shift resume a design a design run started https://github.com/scharissis/polako/pull/829
* fix: name the exact plan command after a design merges https://github.com/scharissis/polako/pull/830
* Distinguish Ctrl+C interrupts from real failures in report verbs https://github.com/scharissis/polako/pull/821
* fix: name the right verb in the no-verb hint, and take a bare idea in design https://github.com/scharissis/polako/pull/822
* feat: give design briefs a real title and summary https://github.com/scharissis/polako/pull/823
`,
			want: `### Features

* retire finished design docs with no human step https://github.com/scharissis/polako/pull/835 (closes #834)
* act on a /polako comment on the PR polako is watching https://github.com/scharissis/polako/pull/826 (closes #819)
* let a work shift resume a design a design run started https://github.com/scharissis/polako/pull/829
* give design briefs a real title and summary https://github.com/scharissis/polako/pull/823

### Fixes

* clearer refusal note and needs-you block in status https://github.com/scharissis/polako/pull/827
* name the exact plan command after a design merges https://github.com/scharissis/polako/pull/830
* name the right verb in the no-verb hint, and take a bare idea in design https://github.com/scharissis/polako/pull/822

### Docs

* make Dependabot support a per-repo switch, on by default https://github.com/scharissis/polako/pull/833
* design should-we-add-dependabot-support-to https://github.com/scharissis/polako/pull/828 (closes #820)

### Other

* Distinguish Ctrl+C interrupts from real failures in report verbs https://github.com/scharissis/polako/pull/821
`,
		},
		{
			name: "every section, scopes and breaking",
			in: `* chore(deps): bump actions/checkout https://x/pull/1
* feat(plan-backlog): x https://x/pull/2
* feat!: drop -old https://x/pull/3
* refactor(ui): split the renderer https://x/pull/4
* fix(status)!: rename a column https://x/pull/5
* test: cover y https://x/pull/6
* fix(update): z https://x/pull/7
* docs(teams): w https://x/pull/8
* feature: not a type https://x/pull/9
`,
			want: `### Breaking changes

* feat!: drop -old https://x/pull/3
* fix(status)!: rename a column https://x/pull/5

### Features

* plan-backlog: x https://x/pull/2

### Fixes

* update: z https://x/pull/7

### Docs

* teams: w https://x/pull/8

### Refactors

* ui: split the renderer https://x/pull/4

### Other

* chore(deps): bump actions/checkout https://x/pull/1
* test: cover y https://x/pull/6
* feature: not a type https://x/pull/9
`,
		},
	}
	for _, c := range cases {
		cmd := exec.Command(bash, "-c", fn+"\ngroup")
		cmd.Stdin = strings.NewReader(c.in)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: group() failed: %v", c.name, err)
		}
		t.Logf("%s:\n%s", c.name, out)
		if string(out) != c.want {
			t.Errorf("%s: release PR body sections\ngot:\n%s\nwant:\n%s", c.name, out, c.want)
		}
	}
}
