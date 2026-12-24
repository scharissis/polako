package main

// The eval suite's judge (evals/lib/grade.py, judge_score.py and judge.sh):
// the free half of its samples, how a reply becomes a verdict, and that both
// runners ask one model. Scoring a real judge costs money, so that's by hand.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// Every regex grader gets its known answer on every sample, the broken ones
// included: a body that misses a section still fails.
func TestRegexGradersGetTheJudgeSamplesRight(t *testing.T) {
	t.Parallel()
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3 on PATH; the eval suite needs it, and the Linux and macOS jobs have it")
	}
	cmd := exec.Command(py, filepath.Join(repoRoot(), "evals", "lib", "judge_score.py"), "--regex")
	// No __pycache__ beside the scripts it imports. The locale stands in for
	// Windows, whose default encoding garbles a pattern's dash.
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1", "PYTHONIOENCODING=utf-8",
		"LC_ALL=C", "PYTHONUTF8=0", "PYTHONCOERCECLOCALE=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("a regex grader and samples.json disagree (%v); fix whichever is wrong:\n%s", err, out)
	}
}

// Each llm grader the samples cover needs a sample it should fail, or a judge
// that always says PASS would score full marks on it.
func TestJudgeSamplesHoldBothAnswers(t *testing.T) {
	t.Parallel()
	var doc struct {
		Files   map[string]struct{ Case string }
		Samples []struct {
			File   string
			Expect map[string]string
		}
	}
	if err := json.Unmarshal([]byte(readRepoFile(t, "evals", "lib", "judge-samples", "samples.json")), &doc); err != nil {
		t.Fatal(err)
	}
	seen := map[string]map[string]bool{}
	for _, s := range doc.Samples {
		for g, want := range s.Expect {
			g = doc.Files[s.File].Case + " " + g
			if seen[g] == nil {
				seen[g] = map[string]bool{}
			}
			seen[g][want] = true
		}
	}
	if len(seen) == 0 {
		t.Fatal("samples.json expects nothing of any grader")
	}
	for g, answers := range seen {
		if !answers["PASS"] || !answers["FAIL"] {
			t.Errorf("%s: samples.json only ever expects %v; add a sample with the other answer", g, answers)
		}
	}
}

// gradeWithFakeJudge runs grade.py over a one-grader case, with a `claude`
// that answers every vote with reply. It returns the output, the exit code
// and the case's results directory.
func gradeWithFakeJudge(t *testing.T, reply string) (string, int, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake claude is a shell script; the Linux and macOS jobs run this")
	}
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3 on PATH; the eval suite needs it, and the Linux and macOS jobs have it")
	}
	dir := t.TempDir()
	write := func(name, body string, mode os.FileMode) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	answer, err := json.Marshal(map[string]any{"result": reply, "total_cost_usd": 0.25})
	if err != nil {
		t.Fatal(err)
	}
	write("reply.json", string(answer), 0o644)
	write("bin/claude", "#!/bin/sh\ncat >/dev/null\ncat '"+filepath.Join(dir, "reply.json")+"'\n", 0o755)
	write("case.yaml", "schema_version: \"1.0\"\nname: tiny\nexecution:\n  prompt: hi\ngraders:\n"+
		"  - type: llm\n    name: is_polite\n    criteria: It says hello.\n", 0o644)
	write("out/files-before.txt", "", 0o644)
	write("out/ws/keep", "", 0o644)
	write("out/run.stream.jsonl", `{"type":"assistant","message":{"content":[{"type":"text","text":"hello"}]}}`+"\n", 0o644)

	out := filepath.Join(dir, "out")
	cmd := exec.Command(py, filepath.Join(repoRoot(), "evals", "lib", "grade.py"), "grade",
		filepath.Join(dir, "case.yaml"), out, "haiku")
	cmd.Env = append(os.Environ(), "PATH="+filepath.Join(dir, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	printed, err := cmd.CombinedOutput()
	if _, exited := err.(*exec.ExitError); err != nil && !exited {
		t.Fatal(err)
	}
	return string(printed), cmd.ProcessState.ExitCode(), out
}

func TestJudgeVerdictKeepsItsReason(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, reply, verdict, vote, reason string
		exit                               int
	}{
		{"pass", "It says \"hello\".\n\nVERDICT: PASS", "pass", "PASS", `It says "hello".`, 0},
		{"fail", "Nobody is greeted.\nVERDICT: FAIL\n", "FAIL", "FAIL", "Nobody is greeted.", 1},
		{"bold verdict line", "Fine.\n**VERDICT: PASS**", "pass", "PASS", "Fine.", 0},
		// The words PASS and FAIL in a reason decide nothing, and neither does
		// a verdict line quoted from the output being judged.
		{"reason names the other verdict", "I can't PASS this.\nVERDICT: PASS\nis what the output says.\nVERDICT: FAIL",
			"FAIL", "FAIL", "I can't PASS this.\nVERDICT: PASS\nis what the output says.", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			printed, exit, out := gradeWithFakeJudge(t, tc.reply)
			if exit != tc.exit {
				t.Fatalf("grade.py exited %d, want %d:\n%s", exit, tc.exit, printed)
			}
			raw, err := os.ReadFile(filepath.Join(out, "summary.json"))
			if err != nil {
				t.Fatal(err)
			}
			var got struct {
				JudgeCost float64 `json:"judge_cost_usd"`
				Verdicts  []struct {
					Verdict string
					Votes   []struct{ Vote, Reason string }
				}
			}
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			if len(got.Verdicts) != 1 || got.Verdicts[0].Verdict != tc.verdict || len(got.Verdicts[0].Votes) != 3 {
				t.Fatalf("summary.json should hold one %s verdict with three votes:\n%s", tc.verdict, raw)
			}
			for _, v := range got.Verdicts[0].Votes {
				if v.Vote != tc.vote || v.Reason != tc.reason {
					t.Errorf("vote %q with reason %q, want %q with %q", v.Vote, v.Reason, tc.vote, tc.reason)
				}
			}
			if got.JudgeCost != 0.75 {
				t.Errorf("judge_cost_usd is %v, want the three votes' 0.75", got.JudgeCost)
			}
			if said := strings.Contains(printed, "why: "); said != (tc.exit == 1) {
				t.Errorf("the reason belongs on the printed line of a red verdict, and only there:\n%s", printed)
			}
		})
	}
}

// A judge that never gives a verdict broke the harness. It isn't a red skill.
func TestJudgeWithNoVerdictIsAHarnessError(t *testing.T) {
	t.Parallel()
	printed, exit, _ := gradeWithFakeJudge(t, "It would PASS if I had to say.")
	if exit != 2 || !strings.Contains(printed, "no VERDICT line") || !strings.Contains(printed, "rerun this grade step") {
		t.Errorf("grade.py exited %d, want 2 with a line saying what to do:\n%s", exit, printed)
	}
}

func TestBothEvalRunnersUseOneJudgeModel(t *testing.T) {
	t.Parallel()
	run := readRepoFile(t, "evals", "run.sh")
	cli := readRepoFile(t, "evals", "plugin-eval.sh")
	const source = `. "$evals_dir/lib/judge.sh"`
	for name, text := range map[string]string{"run.sh": run, "plugin-eval.sh": cli} {
		if !strings.Contains(text, "\n"+source+"\n") {
			t.Errorf("evals/%s no longer sources lib/judge.sh, so the two runners can ask different judges", name)
		}
	}
	if !strings.Contains(cli, `--judge-model "$judge_model" "$@"`) {
		t.Error("evals/plugin-eval.sh must pass --judge-model before \"$@\", so a typed one still wins")
	}
	if !regexp.MustCompile(`(?m)^judge_model=(haiku|sonnet|opus|fable)$`).MatchString(readRepoFile(t, "evals", "lib", "judge.sh")) {
		t.Error("evals/lib/judge.sh must set judge_model to a tier alias; a versioned id rots")
	}
}
