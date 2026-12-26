package main

// evals/lib/publish.py, the eval suite's half of a publish PR
// (.github/workflows/evals.yml): which cases a release's changed skills get,
// and the section it writes into the PR body from run.sh's results.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runPublishPy(t *testing.T, args ...string) string {
	t.Helper()
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3 on PATH; the eval suite needs it, and the Linux and macOS jobs have it")
	}
	cmd := exec.Command(py, append([]string{filepath.Join(repoRoot(), "evals", "lib", "publish.py")}, args...)...)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("publish.py %s: %v", strings.Join(args, " "), err)
	}
	// Python on Windows writes text-mode stdout as CRLF; the workflow runs
	// it on Linux, where the body it writes has plain newlines.
	return strings.ReplaceAll(string(out), "\r\n", "\n")
}

// A release that changes a skill with no case gets no evals on its publish
// PR, silently. So every shipped skill needs a case.yaml that invokes it.
func TestEverySkillHasAnEvalForThePublishPR(t *testing.T) {
	t.Parallel()
	dirs, err := os.ReadDir(filepath.Join(repoRoot(), "skills"))
	if err != nil {
		t.Fatal(err)
	}
	evals := filepath.Join(repoRoot(), "evals")
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		got := strings.Fields(runPublishPy(t, "cases", evals, d.Name()))
		if len(got) == 0 {
			t.Errorf("no evals/*/case.yaml invokes /polako:%s, so a release that changes it runs no evals on its publish PR; add a case", d.Name())
		}
	}
	// by-hand cases need a browser the evals job doesn't install.
	for _, c := range strings.Fields(runPublishPy(t, "cases", evals, "implement-issue")) {
		if c == "visual-change" || c == "focus-change" {
			t.Errorf("publish.py cases picked by-hand case %s; the evals job can't run it", c)
		}
	}
}

func TestPublishPyReport(t *testing.T) {
	t.Parallel()
	results := t.TempDir()
	write := func(c, name, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(results, c), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(results, c, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("clear-issue", "verdict", "GREEN\n")
	// The judge's own sessions count towards a case's cost.
	write("clear-issue", "summary.json", `{"judge_cost_usd":0.1,"verdicts":[{"name":"a","verdict":"pass"},{"name":"b","verdict":"pass"}]}`)
	write("clear-issue", "run.stream.jsonl", `{"type":"system"}`+"\n"+`{"type":"result","total_cost_usd":0.87}`+"\n")
	write("review-health", "verdict", "TIMED-OUT\n")
	write("review-health", "summary.json", `{"verdicts":[{"name":"x","verdict":"FAIL"},{"name":"y","verdict":"pass"}]}`)
	write("review-health", "run.stream.jsonl", `{"type":"result","total_cost_usd":1.31}`+"\n")
	// A case whose scaffold died leaves a directory and no verdict.
	write("design-plan", "files-before.txt", "")

	got := runPublishPy(t, "report", results, "v1.2.0", "https://example.com/run",
		"clear-issue", "review-health", "design-plan", "review-gate")
	want := "**Evals on v1.2.0:** 1 of 4 cases green, $2.28 ([run](https://example.com/run)).\n" +
		"\n" +
		"| Case | Verdict | Graders passed | Cost |\n" +
		"| --- | --- | --- | --- |\n" +
		"| `clear-issue` | green | 2/2 | $0.97 |\n" +
		"| `review-health` | **red**, timed out | 1/2 | $1.31 |\n" +
		"| `design-plan` | harness error, not a skill verdict |  | $0.00 |\n" +
		"| `review-gate` | not run, the spend cap stopped the suite |  |  |\n" +
		"\n" +
		"Failed graders. A judge split can flip one, so read its transcript before you trust it. The run's page has it as an artifact for 30 days:\n" +
		"\n" +
		"- `review-health`: `x`\n"
	if got != want {
		t.Errorf("report\ngot:\n%q\nwant:\n%q", got, want)
	}
}

// An artifact on a public repo is public, and GitHub masks secrets in logs
// only. So what's kept is the red cases' files, with no token in them.
func TestPublishPyKeepsRedCasesWithoutTokens(t *testing.T) {
	t.Parallel()
	results, dest := t.TempDir(), filepath.Join(t.TempDir(), "kept")
	write := func(name, body string) {
		t.Helper()
		p := filepath.Join(results, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("clear-issue/verdict", "GREEN\n")
	write("clear-issue/run.stream.jsonl", `{"type":"system"}`+"\n")
	write("one-turn/verdict", "RED\n")
	write("one-turn/ws/repo/greet.sh", "echo hi\n")
	write("one-turn/judge/a.reply-1.txt", "VERDICT: FAIL")
	write("one-turn/run.stream.jsonl", `{"type":"rate_limit_event","rate_limit_info":{"utilization":0.9}}`+"\n"+
		`{"type":"user","text":"A=sk-ant-oat01-aB_c-9\nB=ghs_12.ab-C C=github_pat_1a_B AUTHORIZATION: basic eC1hY2Nlc3MtdG9rZW46Z2hz"}`+"\n")
	// A scaffold that died leaves no verdict, and that needs explaining too.
	write("design-plan/run.err", "boom\n")

	if got := runPublishPy(t, "keep", results, dest); !strings.HasSuffix(got, "for: design-plan, one-turn\n") {
		t.Errorf("keep printed %q, want it to name the two cases it kept", got)
	}
	var files []string
	if err := filepath.WalkDir(dest, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dest, p)
			files = append(files, filepath.ToSlash(rel))
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(files, " "), "design-plan/run.err one-turn/judge/a.reply-1.txt one-turn/run.stream.jsonl one-turn/verdict"; got != want {
		t.Errorf("kept %q, want %q", got, want)
	}
	raw, err := os.ReadFile(filepath.Join(dest, "one-turn", "run.stream.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"type":"user","text":"A=[redacted]\nB=[redacted] C=[redacted] AUTHORIZATION: basic [redacted]"}` + "\n"
	if got := strings.ReplaceAll(string(raw), "\r\n", "\n"); got != want {
		t.Errorf("transcript = %q, want %q", got, want)
	}
}

// run.sh writes the one-word verdict file publish.py reads; a rename on
// either side would report every case as a harness error.
func TestRunShWritesTheVerdictsPublishPyReads(t *testing.T) {
	t.Parallel()
	run := readRepoFile(t, "evals", "run.sh")
	py := readRepoFile(t, "evals", "lib", "publish.py")
	for _, v := range []string{"GREEN", "RED", "TIMED-OUT", "HARNESS-ERROR", "NEEDS-HUMAN"} {
		if !strings.Contains(run, "echo "+v+` > "$case_out/verdict"`) {
			t.Errorf("evals/run.sh no longer writes %s to $case_out/verdict", v)
		}
		if !strings.Contains(py, `"`+v+`":`) {
			t.Errorf("evals/lib/publish.py has no wording for verdict %s", v)
		}
	}
}
