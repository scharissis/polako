package main

// The eval judge's samples (evals/lib/judge-samples) and the script that
// scores a judge on them. Scoring a real judge costs money, so that's by hand:
// here the regex graders answer, or a fake judge does.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// judgeSampleAnswers counts the answers samples.json expects, by case and
// grader, then by PASS or FAIL.
func judgeSampleAnswers(t *testing.T) map[string]map[string]int {
	t.Helper()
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
	seen := map[string]map[string]int{}
	for _, s := range doc.Samples {
		for g, want := range s.Expect {
			g = doc.Files[s.File].Case + " " + g
			if seen[g] == nil {
				seen[g] = map[string]int{}
			}
			seen[g][want]++
		}
	}
	return seen
}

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

// Each grader the samples cover needs a sample it should fail, or a judge
// that always says PASS would score full marks on it.
func TestJudgeSamplesHoldBothAnswers(t *testing.T) {
	t.Parallel()
	seen := judgeSampleAnswers(t)
	if len(seen) == 0 {
		t.Fatal("samples.json expects nothing of any grader")
	}
	for g, answers := range seen {
		if answers["PASS"] == 0 || answers["FAIL"] == 0 {
			t.Errorf("%s: samples.json only ever expects %v; add a sample with the other answer", g, answers)
		}
	}
}

// A judge that says PASS to everything gets every broken sample wrong, and
// the score says so.
func TestJudgeScoreCountsTheWrongAnswers(t *testing.T) {
	t.Parallel()
	py, bin := fakeJudge(t, "Looks fine.\nVERDICT: PASS")
	cmd := exec.Command(py, filepath.Join(repoRoot(), "evals", "lib", "judge_score.py"), "--votes", "1", "haiku")
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1", "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	raw, _ := cmd.CombinedOutput()
	out := string(raw)

	llm := map[string]bool{}
	for _, c := range []string{"clear-issue", "design-plan", "plan-vision", "review-gate", "review-health"} {
		for _, g := range strings.Split(readRepoFile(t, "evals", c, "case.yaml"), "\n  - type: ")[1:] {
			if name, ok := strings.CutPrefix(g, "llm\n    name: "); ok {
				llm[c+" "+strings.SplitN(name, "\n", 2)[0]] = true
			}
		}
	}
	right, wrong := 0, 0
	for g, answers := range judgeSampleAnswers(t) {
		if llm[g] {
			right, wrong = right+answers["PASS"], wrong+answers["FAIL"]
		}
	}
	all := right + wrong
	want := fmt.Sprintf("haiku: %d of %d verdicts right, %d of %d votes, $%.2f\n", right, all, right, all, float64(all)*0.25)
	if cmd.ProcessState.ExitCode() != 1 || !strings.HasSuffix(out, want) || strings.Count(out, "  WRONG  ") != wrong {
		t.Errorf("judge_score.py exited %d, want 1, %d WRONG lines and a last line of %q:\n%s",
			cmd.ProcessState.ExitCode(), wrong, want, out)
	}
	if !strings.Contains(out, "Looks fine.") {
		t.Errorf("a wrong answer should print the judge's reason:\n%s", out)
	}
}
