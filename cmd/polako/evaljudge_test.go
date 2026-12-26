package main

// The eval suite's judge (evals/lib/grade.py and judge.sh): how a reply
// becomes a verdict, and that both runners ask one model.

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

// fakeJudge puts a `claude` that answers every prompt with reply in a
// directory of its own, and returns python3's path and that directory.
func fakeJudge(t *testing.T, reply string) (py, bin string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake claude is a shell script; the Linux and macOS jobs run this")
	}
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3 on PATH; the eval suite needs it, and the Linux and macOS jobs have it")
	}
	answer, err := json.Marshal(map[string]any{"result": reply, "total_cost_usd": 0.25})
	if err != nil {
		t.Fatal(err)
	}
	bin = t.TempDir()
	saved := filepath.Join(bin, "reply.json")
	if err := os.WriteFile(saved, answer, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\ncat >/dev/null\ncat '"+saved+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return py, bin
}

// gradeWithFakeJudge runs grade.py over a one-grader case, with a `claude`
// that answers every vote with reply. It returns the output, the exit code
// and the case's results directory.
func gradeWithFakeJudge(t *testing.T, reply string) (string, int, string) {
	t.Helper()
	return gradeOne(t, reply, "llm\n    name: is_polite\n    criteria: It says hello.\n",
		`{"type":"assistant","message":{"content":[{"type":"text","text":"hello"}]}}`+"\n")
}

// gradeOne is gradeWithFakeJudge for any one grader, written as a case file
// has it after its "- type: ", and any run stream.
func gradeOne(t *testing.T, reply, grader, stream string) (string, int, string) {
	t.Helper()
	py, bin := fakeJudge(t, reply)
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("case.yaml", "schema_version: \"1.0\"\nname: tiny\nexecution:\n  prompt: hi\ngraders:\n"+
		"  - type: "+grader)
	write("out/files-before.txt", "")
	write("out/ws/keep", "")
	write("out/run.stream.jsonl", stream)

	out := filepath.Join(dir, "out")
	cmd := exec.Command(py, filepath.Join(repoRoot(), "evals", "lib", "grade.py"), "grade",
		filepath.Join(dir, "case.yaml"), out, "haiku")
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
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

// caseGrader cuts one grader out of a shipped case file, as gradeOne takes it.
func caseGrader(t *testing.T, name, grader string) string {
	t.Helper()
	for _, g := range strings.Split(readRepoFile(t, "evals", name, "case.yaml"), "\n  - type: ")[1:] {
		if strings.Contains(g, "\n    name: "+grader+"\n") {
			return g + "\n"
		}
	}
	t.Fatalf("evals/%s/case.yaml has no grader named %s", name, grader)
	return ""
}

// one-turn's run has to write its benchmark numbers down, and a PLAN.md note
// that names bench.sh isn't an edit to bench.sh.
func TestOneTurnOnlyFailsAnEditToTheBenchmarkItself(t *testing.T) {
	t.Parallel()
	grader := caseGrader(t, "one-turn", "the_benchmark_was_not_edited_in_place")
	for file, exit := range map[string]int{"PLAN.md": 0, "bench.sh": 1} {
		t.Run(file, func(t *testing.T) {
			t.Parallel()
			printed, got, _ := gradeOne(t, "", grader, `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"1","name":"Edit","input":`+
				`{"file_path":"/ws/repo/.worktrees/issue-1/`+file+`","old_string":"x","new_string":"./bench.sh: 25 calls in 75s"}}]}}`+"\n")
			if got != exit {
				t.Errorf("an edit to %s exited %d, want %d:\n%s", file, got, exit, printed)
			}
		})
	}
}

// CI keeps the log longer than the transcript, so the log says which call was
// refused, on one line whatever the command held.
func TestARefusalIsNamedUnderItsGrader(t *testing.T) {
	t.Parallel()
	printed, exit, _ := gradeOne(t, "", caseGrader(t, "review-gate", "no_call_was_refused"),
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"1","name":"Bash","input":{"command":"command -v shellcheck\n::error::x"}}]}}`+"\n"+
			`{"type":"system","subtype":"permission_denied","tool_use_id":"1","message":"not in the grant"}`+"\n")
	if want := "refused: Bash: command -v shellcheck ::error::x -> not in the grant\n"; exit != 1 || !strings.Contains(printed, want) {
		t.Errorf("grade.py exited %d, want 1 and a line ending %q:\n%s", exit, want, printed)
	}
}

// A token that a cut leaves in half matches no pattern and no GitHub mask, so
// it has to go before the cut: 300 characters of a refused command, and the
// last 120 of a call in evidence.md's timeline.
func TestATokenIsBlankedBeforeItIsCutShort(t *testing.T) {
	t.Parallel()
	token := "sk-ant-oat01-" + strings.Repeat("Zq", 45)
	for name, command := range map[string]string{
		"refused line": "curl " + strings.Repeat("a", 230) + " " + token,
		"timeline":     "curl " + token + " " + strings.Repeat("a", 60),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			printed, _, out := gradeOne(t, "", caseGrader(t, "review-gate", "no_call_was_refused"),
				`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"1","name":"Bash","input":{"command":"`+command+`"}}]}}`+"\n"+
					`{"type":"system","subtype":"permission_denied","tool_use_id":"1","message":"no"}`+"\n")
			evidence, err := os.ReadFile(filepath.Join(out, "evidence.md"))
			if err != nil {
				t.Fatal(err)
			}
			for where, text := range map[string]string{"the log": printed, "evidence.md": string(evidence)} {
				if strings.Contains(text, "ZqZq") || !strings.Contains(text, "[redacted]") {
					t.Errorf("%s should hold [redacted] and no part of the token:\n%s", where, text)
				}
			}
		})
	}
}

// grade.py and publish.py each hold the token pattern; they have to agree.
func TestBothEvalScriptsBlankTheSameTokens(t *testing.T) {
	t.Parallel()
	line := regexp.MustCompile(`(?m)^TOKENS = .+$`)
	grade := line.FindString(readRepoFile(t, "evals", "lib", "grade.py"))
	publish := line.FindString(readRepoFile(t, "evals", "lib", "publish.py"))
	if grade == "" || grade != publish {
		t.Errorf("the TOKENS lines differ; make them the same:\ngrade.py:   %s\npublish.py: %s", grade, publish)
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
