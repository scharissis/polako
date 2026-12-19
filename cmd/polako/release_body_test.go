package main

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

// releaseGroupFunc lifts group() out of start-release.yml as it stands, so
// the test runs the workflow's own awk rather than a copy that can drift.
func releaseGroupFunc(t *testing.T) string {
	t.Helper()
	content := readRepoFile(t, ".github", "workflows", "start-release.yml")
	const indent = "          "
	start := strings.Index(content, "\n"+indent+"group() {\n")
	if start < 0 {
		t.Fatal(".github/workflows/start-release.yml has no group() function any more — the release PR body's sections come from it")
	}
	rest := content[start+1:]
	end := strings.Index(rest, "\n"+indent+"}\n")
	if end < 0 {
		t.Fatal("group() in .github/workflows/start-release.yml has no closing brace at its own indent")
	}
	return rest[:end+len("\n"+indent+"}")]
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
