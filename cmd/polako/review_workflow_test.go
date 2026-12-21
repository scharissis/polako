package main

// .github/workflows/review.yml reviews a PR that didn't come from a polako
// run. Its branch filter is the whole decision of who pays for a review, so
// it runs here under bash, lifted out of the workflow as it stands.

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestReviewWorkflowPicksHandMadePRs(t *testing.T) {
	t.Parallel()
	fn := workflowFunc(t, "review.yml", "reviewable", "it decides which PRs get a review")
	cases := []struct {
		branch string
		review bool
	}{
		{"issue-1014", false},
		{"issue-7", false},
		{"publish-0.56.0", false},
		{"release-0.56.0", false},
		{"dependabot/github_actions/actions/checkout-7.0.2", false},
		{"dependabot/go_modules/golang.org/x/tools-0.30.0", false},
		// A hand session's branches. Names that only start like a polako
		// run's still get reviewed: the contract is issue-<number> exactly.
		{"claude/hardcoded-backlog-message-15fe38", true},
		{"fix-status-column", true},
		{"issue-1014-followup", true},
		{"issue-", true},
		{"my-issue-12", true},
		{"release-notes", true},
		{"publish-docs", true},
		{"polako-setup", true},
	}
	for _, c := range cases {
		// The exit status rides on the last line, since runShell fails a
		// non-zero script.
		got := strings.TrimSpace(runShell(t, fn+"\nif reviewable '"+c.branch+"'; then echo ok; else echo no; fi", ""))
		lines := strings.Split(got, "\n")
		decision, status := lines[0], lines[len(lines)-1]
		if want := map[bool]string{true: "ok", false: "no"}[c.review]; status != want || len(lines) != 2 {
			t.Errorf("reviewable %s printed %q, want one decision line then %s", c.branch, got, want)
			continue
		}
		prefix := map[bool]string{true: "review: ", false: "skip: "}[c.review]
		if !strings.HasPrefix(decision, prefix) || !strings.Contains(decision, c.branch) {
			t.Errorf("reviewable %s decided %q, want it to start %q and name the branch", c.branch, decision, prefix)
		}
	}
}

// The review level follows the implement-issue gate's bands, so a hand-made
// PR is reviewed as hard as a run's PR of the same size.
func TestReviewWorkflowSizesTheReview(t *testing.T) {
	t.Parallel()
	fn := workflowFunc(t, "review.yml", "reviewlevel", "it picks the /code-review level")
	for _, c := range []struct {
		changed, want string
	}{
		{"0", "low"}, {"29", "low"}, {"30", "medium"}, {"299", "medium"}, {"300", "high"}, {"4000", "high"},
	} {
		if got := strings.TrimSpace(runShell(t, fn+"\nreviewlevel "+c.changed, "")); got != c.want {
			t.Errorf("reviewlevel %s gave %q, want %q", c.changed, got, c.want)
		}
	}
}

// The decide step as a whole: what it echoes on the PR, and the outputs the
// review step keys off.
func TestReviewWorkflowDecideStep(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("no stock bash on Windows; the Linux and macOS jobs run this")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash on PATH")
	}
	content := readRepoFile(t, ".github", "workflows", "review.yml")
	const indent = "          "
	start := strings.Index(content, "\n"+indent+"reviewable() {\n")
	end := strings.Index(content, "\n"+indent+`} >> "$GITHUB_OUTPUT"`)
	if start < 0 || end < start {
		t.Fatal(".github/workflows/review.yml's decide step no longer runs from reviewable() to writing $GITHUB_OUTPUT")
	}
	script := content[start+1 : end+len("\n"+indent+`} >> "$GITHUB_OUTPUT"`)]
	cases := []struct {
		head, add, del, token string
		wantEcho, wantOut     string
	}{
		{"issue-1014", "10", "2", "true",
			"skip: issue-1014 is a polako run's branch, and its review gate already ran\n", "go=false\nlevel=low\n"},
		{"fix-thing", "200", "150", "true",
			"review: fix-thing isn't a polako run, a release or Dependabot; /code-review high for 350 changed lines\n", "go=true\nlevel=high\n"},
		{"fix-thing", "20", "10", "true",
			"review: fix-thing isn't a polako run, a release or Dependabot; /code-review medium for 30 changed lines\n", "go=true\nlevel=medium\n"},
		{"fix-thing", "5", "1", "false",
			"::warning::no Claude secret, so no review ran\nskip: this repo has no CLAUDE_CODE_OAUTH_TOKEN or ANTHROPIC_API_KEY secret\n", "go=false\nlevel=low\n"},
	}
	for _, c := range cases {
		out := filepath.Join(t.TempDir(), "output")
		// -e, as GitHub's default bash shell runs a step.
		cmd := exec.Command(bash, "-e", "-c", script)
		cmd.Env = append(os.Environ(), "HEAD_REF="+c.head, "ADDITIONS="+c.add, "DELETIONS="+c.del,
			"HAS_TOKEN="+c.token, "GITHUB_OUTPUT="+out)
		echo, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: the decide step failed: %v", c.head, err)
		}
		written, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		if string(echo) != c.wantEcho || string(written) != c.wantOut {
			t.Errorf("%s +%s -%s token=%s: echoed %q and wrote %q, want %q and %q",
				c.head, c.add, c.del, c.token, echo, written, c.wantEcho, c.wantOut)
		}
	}
}

// The 👀 reaction step, run under bash with a fake gh: it posts one eyes
// reaction on the PR, and a gh that fails warns rather than failing the job,
// since the review behind it matters more than the reaction.
func TestReviewWorkflowReactsBeforeReviewing(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("no stock bash on Windows; the Linux and macOS jobs run this")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash on PATH")
	}
	content := readRepoFile(t, ".github", "workflows", "review.yml")
	step := strings.Index(content, "- name: react to show a review is running\n")
	review := strings.Index(content, "- uses: anthropics/claude-code-action@")
	if step < 0 || review < step {
		t.Fatal(".github/workflows/review.yml no longer reacts to the PR before the review step")
	}
	block := content[step:review]
	for _, want := range []string{
		"if: steps.decide.outputs.go == 'true'",
		"GH_TOKEN: ${{ github.token }}",
		"PR: ${{ github.event.pull_request.number }}",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("review.yml's reaction step no longer has %q", want)
		}
	}
	// The script is everything after `run: |`, up to the step's trailing
	// blank line.
	_, script, ok := strings.Cut(block, "run: |\n")
	if !ok {
		t.Fatal("review.yml's reaction step no longer runs a script")
	}
	script, _, _ = strings.Cut(script, "\n\n")
	if strings.Contains(script, "${{") {
		t.Error("review.yml's reaction step splices an expression into its script; pass it through env")
	}

	for _, fail := range []bool{false, true} {
		dir := t.TempDir()
		args := filepath.Join(dir, "args")
		status := "0"
		if fail {
			status = "1"
		}
		fakeGh := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + args + "\nexit " + status + "\n"
		if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(fakeGh), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bash, "-e", "-c", script)
		cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"),
			"GITHUB_REPOSITORY=owner/repo", "PR=42", "GH_TOKEN=x")
		echo, err := cmd.Output()
		if err != nil {
			t.Fatalf("fail=%v: the reaction step failed the job: %v", fail, err)
		}
		got, err := os.ReadFile(args)
		if err != nil {
			t.Fatal(err)
		}
		if want := "api\n--method\nPOST\nrepos/owner/repo/issues/42/reactions\n-f\ncontent=eyes\n--silent\n"; string(got) != want {
			t.Errorf("fail=%v: gh ran with %q, want %q", fail, got, want)
		}
		if gotWarn := strings.HasPrefix(string(echo), "::warning::"); gotWarn != fail {
			t.Errorf("fail=%v: the step echoed %q", fail, echo)
		}
	}
}

// The parts of review.yml a refactor could drop without any run failing: the
// fork guard keeps outside PRs off this repo's account, the secrets are
// evals.yml's, and the prompt is the review itself.
func TestReviewWorkflowGuards(t *testing.T) {
	t.Parallel()
	content := readRepoFile(t, ".github", "workflows", "review.yml")
	for _, want := range []string{
		"github.event.pull_request.head.repo.full_name == github.repository",
		"secrets.CLAUDE_CODE_OAUTH_TOKEN",
		"secrets.ANTHROPIC_API_KEY",
		"HEAD_REF: ${{ github.head_ref }}",
		`reviewable "$HEAD_REF"`,
		"/code-review ${{ steps.decide.outputs.level }} --comment ${{ github.event.pull_request.number }}",
		"persist-credentials: false",
		// reopened is how a PR gets a second review at its current head.
		"types: [opened, reopened, ready_for_review]",
	} {
		if !strings.Contains(content, want) {
			t.Errorf(".github/workflows/review.yml no longer has %q", want)
		}
	}
	// The diff can steer the model, and gh api with this job's token can
	// approve, edit or close a PR.
	if strings.Contains(content, "Bash(gh api") {
		t.Error("review.yml grants gh api; the review only needs to read the PR and comment on it")
	}
	if !strings.Contains(content, "--disallowedTools \"Bash(gh pr review:*),Bash(gh pr merge:*)") {
		t.Error("review.yml no longer denies the gh verbs that approve or merge a PR")
	}
	// The head ref is chosen by whoever pushed the branch; spliced into the
	// script it runs as shell. It goes in through env only.
	if strings.Contains(content, "reviewable \"${{") || strings.Contains(content, "reviewable ${{") {
		t.Error("review.yml splices github.head_ref into its script; pass it through env")
	}
}
