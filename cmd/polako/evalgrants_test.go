package main

// The eval suite's tool grant (evals/lib/grants.sh) and the refusal grader it
// exists for. A case run under plain Bash never meets the refusals a real run
// meets, so the grant copies production's, and these tests keep the copy from
// drifting off the Go it came from.

import (
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// evalGrants reads the eval_grants array out of evals/lib/grants.sh: one
// single-quoted entry per line, with comments and blank lines between.
func evalGrants(t *testing.T) []string {
	t.Helper()
	src := readRepoFile(t, "evals", "lib", "grants.sh")
	_, body, ok := strings.Cut(src, "\neval_grants=(\n")
	if !ok {
		t.Fatal("evals/lib/grants.sh has no `eval_grants=(` line opening a multi-line array")
	}
	body, _, ok = strings.Cut(body, "\n)")
	if !ok {
		t.Fatal("evals/lib/grants.sh's eval_grants array has no closing `)` on a line of its own")
	}
	var out []string
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if len(line) < 2 || line[0] != '\'' || line[len(line)-1] != '\'' {
			t.Fatalf("evals/lib/grants.sh entry %s is not one single-quoted entry on a line of its own", line)
		}
		out = append(out, line[1:len(line)-1])
	}
	return out
}

// evalUngated is grade.py's UNGATED: tools a case names in its own
// allowed_tools, which reach the run without the operator granting them.
var evalUngated = []string{"Read", "Glob", "Grep", "NotebookRead", "Skill", "AskUserQuestion",
	"TaskCreate", "TaskGet", "TaskList", "TaskUpdate", "TaskStop", "Agent", "TodoWrite"}

// acceptEditsCommands is the CLI's own list of the Bash commands acceptEdits
// lets through, read from 2.1.283. It's polako's -permission-mode default, and
// the CLI runs every eval case under dontAsk instead, so grants.sh names them.
var acceptEditsCommands = []string{"mkdir", "touch", "rm", "rmdir", "mv", "cp", "sed"}

// evalFixtureScripts are the scratch repo's own scripts that a case's run
// executes, relative to evals/. No defaultTools prefix covers a repo's own
// script, so an operator grants one with -add-tools, and grants.sh does too.
var evalFixtureScripts = []string{"lib/fixture/greet.sh", "lib/fixture/test.sh", "one-turn/bench.sh",
	"report-evidence/triage.sh"}

// bashPrefix is the command a `Bash(<command>:*)` entry grants, or "" for any
// other shape.
func bashPrefix(entry string) string {
	if inner, ok := strings.CutPrefix(entry, "Bash("); ok {
		if cmd, ok := strings.CutSuffix(inner, ":*)"); ok {
			return cmd
		}
	}
	return ""
}

// grantCovers reports whether entry adds nothing to have: it is already there,
// or a Bash prefix in have is a word-wise prefix of it, the way `Bash(git:*)`
// covers `Bash(git log:*)`.
func grantCovers(have []string, entry string) bool {
	cmd := bashPrefix(entry)
	return slices.ContainsFunc(have, func(h string) bool {
		if h == entry {
			return true
		}
		hc := bashPrefix(h)
		return cmd != "" && hc != "" && strings.HasPrefix(cmd, hc+" ")
	})
}

// wantEvalGrants is what grants.sh must hold: every verb's grant at once,
// since the CLI takes one grant per invocation, minus the ungated tools a case
// names itself and anything a wider entry already covers — plus the three
// groups grants.sh documents as standing in for what a production run has
// without a grant. defaultTools goes first, so its wide `Bash(git:*)` covers
// the narrower git entries planTools and healthTools spell.
func wantEvalGrants(t *testing.T) []string {
	t.Helper()
	var want []string
	add := func(entry string) {
		if entry == "" || slices.Contains(evalUngated, entry) || grantCovers(want, entry) {
			return
		}
		want = append(want, entry)
	}
	for _, grant := range []string{
		defaultTools, issueLabelTools(1), issueCloseTool(1), designTools, planTools, healthTools,
	} {
		for _, entry := range strings.Split(grant, ",") {
			add(strings.TrimSpace(entry))
		}
	}
	for _, cmd := range acceptEditsCommands {
		add("Bash(" + cmd + ":*)")
	}
	for _, script := range evalFixtureScripts {
		if _, err := os.Stat(filepath.Join(repoRoot(), "evals", filepath.FromSlash(script))); err != nil {
			t.Errorf("evals/%s is gone (%v): drop or rename its entry here and in evals/lib/grants.sh", script, err)
		}
		add("Bash(*/" + filepath.Base(filepath.FromSlash(script)) + "*)")
	}
	add("ListAgents")
	return want
}

// The eval grant is production's, entry for entry, so a case meets the
// refusals a real run meets. It used to be plain Bash, which let every
// command through. This holds it to the Go constants it copies.
func TestEvalGrantsMatchTheVerbsGrants(t *testing.T) {
	t.Parallel()
	got, want := evalGrants(t), wantEvalGrants(t)
	for i, entry := range got {
		if slices.Contains(got[:i], entry) {
			t.Errorf("evals/lib/grants.sh lists %s twice", entry)
		}
	}
	for _, entry := range want {
		if !slices.Contains(got, entry) {
			t.Errorf("evals/lib/grants.sh is missing '%s', which the Go grants now hold — add it", entry)
		}
	}
	for _, entry := range got {
		if entry == "Bash" {
			t.Error("evals/lib/grants.sh grants plain Bash: every command gets through, so no case " +
				"can meet a refusal a real run would. Grant production's prefixes instead")
			continue
		}
		if !slices.Contains(want, entry) {
			t.Errorf("evals/lib/grants.sh grants '%s', which no Go grant holds and no stand-in group "+
				"here names — drop it, or add it to the group it stands in for", entry)
		}
	}
}

// grants.sh names acceptEdits' file commands because production runs under
// acceptEdits and the CLI runs cases under dontAsk. If polako's default mode
// changes, that group stops standing in for anything.
func TestEvalGrantsStandInForTheDefaultPermissionMode(t *testing.T) {
	t.Parallel()
	var cfg config
	var local localFlags
	issue := flag.NewFlagSet("work", flag.ContinueOnError)
	registerIssueFlags(issue, &cfg, defaultSkill, defaultTools, &local)
	var opt intakeOptions
	intake := flag.NewFlagSet("plan", flag.ContinueOnError)
	registerIntakeFlags(intake, &opt, planVerb)
	for _, fs := range []*flag.FlagSet{issue, intake} {
		if got := fs.Lookup("permission-mode").DefValue; got != "acceptEdits" {
			t.Errorf("%s's -permission-mode now defaults to %q, not acceptEdits: evals/lib/grants.sh's "+
				"acceptEdits group (and acceptEditsCommands here) no longer mirrors production — rework it",
				fs.Name(), got)
		}
	}
}

// evalRefusalPattern is the no_call_was_refused grader's regex, as the case
// files spell it in single quotes. The result event's permission_denials list
// is every refusal of the run; the permission_denied system event is the same
// refusal as it happens, a subagent's included.
const evalRefusalPattern = `'"permission_denials":\[\{|"subtype":"permission_denied"'`

// The eval cases, run under the grant, found four habits refused in every
// implement-issue case (2026-09-26), and two of them in design-plan's. Each
// skill names all four, beside the fix; this keeps a later edit from dropping
// one.
func TestSkillNamesTheHabitsTheGrantRefuses(t *testing.T) {
	t.Parallel()
	for _, dir := range []string{skillDir, "design-plan"} {
		skill := readRepoFile(t, "skills", dir, "SKILL.md")
		start := strings.Index(skill, "## No prompts, ever")
		end := strings.Index(skill, "## House style")
		if start < 0 || end < start {
			t.Errorf("%s/SKILL.md no longer has a `## No prompts, ever` section before `## House style`", dir)
			continue
		}
		flat := strings.Join(strings.Fields(skill[start:end]), " ")
		for _, want := range []struct{ text, why string }{
			{`echo "exit=$?"`, "a run tacks it on to see how a command went; the result's `Exit code N` already says"},
			{"starts `Exit code N`", "the fix for the `$?` habit is reading the result, and a run needs telling where"},
			{"in a shell variable", "a value carried in `$VAR` into the next command is refused"},
			{"`cd <dir> && git …`", "a cd chained to a git command is refused whatever the grant"},
			{"`gh --version`", "gh is granted per subcommand, so probing it is refused"},
		} {
			if !strings.Contains(flat, want.text) {
				t.Errorf("%s's \"No prompts, ever\" no longer says %q: %s", dir, want.text, want.why)
			}
		}
	}
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")
	if !strings.Contains(skill, "- Bash to write a file — `cat > <file> <<'EOF'`") {
		t.Error("implement-issue's \"No prompts, ever\" no longer rules out writing a file with `cat >`, which one-turn's run was refused for (2026-12-26)")
	}
	// The general rule didn't reach the step where a run checks its own
	// command's exit status by hand. Most of what was still refused after it
	// landed was there, so the step says it too.
	if !strings.Contains(strings.Join(strings.Fields(skill), " "), "Its exit status is in that result too") {
		t.Error("Phase 2's hand run of the changed command no longer says where its exit status is — " +
			"runs checking an exit code fall back to `; echo $?`, which the grant refuses")
	}
}

// evalSkills are the shipped skills whose eval cases run under the grant.
var evalSkills = []string{"implement-issue", "design-plan", "plan-backlog", "review-health", "spec-check"}

// plan-vision's and review-health's cases both reached for `gh repo view` to
// name the repository (2026-09-26), and neither verb grants it. Each skill
// says not to, and where the footer's values come from instead.
func TestIntakeSkillsRuleOutGhRepoView(t *testing.T) {
	t.Parallel()
	for _, dir := range []string{"plan-backlog", "review-health"} {
		flat := strings.Join(strings.Fields(readRepoFile(t, "skills", dir, "SKILL.md")), " ")
		for _, want := range []string{"or `gh repo view` to learn the repository's name", "log -1 --format=%h`"} {
			if !strings.Contains(flat, want) {
				t.Errorf("skills/%s/SKILL.md no longer says %q: `gh repo view` is in no verb's grant, so a run "+
					"that reaches for it is refused", dir, want)
			}
		}
	}
}

// Every shipped skill's case fails a run that met a refusal, so a new case
// can't quietly go back to grading only what a run produced.
func TestSkillEvalCasesFailARefusedCall(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(filepath.Join(repoRoot(), "evals", "*", "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	prompt := regexp.MustCompile(`(?m)^\s+prompt: /polako:(` + strings.Join(evalSkills, "|") + `)\b`)
	checked := map[string]int{}
	for _, path := range files {
		if base := filepath.Base(path); base != "case.yaml" && base != "by-hand.yaml" {
			continue
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		m := prompt.FindStringSubmatch(src)
		if m == nil {
			continue
		}
		checked[m[1]]++
		rel, _ := filepath.Rel(repoRoot(), path)
		_, grader, ok := strings.Cut(src, "name: no_call_was_refused\n")
		if !ok {
			t.Errorf("%s has no no_call_was_refused grader: a run that met a refusal would still grade green", rel)
			continue
		}
		grader, _, _ = strings.Cut(grader, "- type:")
		for _, want := range []string{"target: trace", "pattern: " + evalRefusalPattern, "match: not_contains"} {
			if !strings.Contains(grader, want) {
				t.Errorf("%s's no_call_was_refused grader lacks %q", rel, want)
			}
		}
	}
	for _, skill := range evalSkills {
		if checked[skill] == 0 {
			t.Errorf("found no %s case under evals/ — the glob or the prompt pattern is wrong", skill)
		}
	}
}

// Naming `script -q` and `<&-` as refused didn't stop runs reaching for them:
// an issue about stdin needs the answer (four refusals across one-turn and
// review-gate, 2026-12-26). So the skill hands over a script that gets it
// through python3, which is granted, and takes any other odd input a run
// would batch into one refused line of shell. This runs it as printed.
func TestSkillProbeScriptWorksAsPrinted(t *testing.T) {
	t.Parallel()
	skill := readRepoFile(t, "skills", skillDir, "SKILL.md")
	_, after, ok := strings.Cut(skill, "`python3 <worktree>/.polako-scratch/probe.py`, alone on its line:\n\n")
	block, _, ended := strings.Cut(after, "\n\n")
	if !ok || !ended {
		t.Fatal("implement-issue/SKILL.md no longer hands a run the probe.py script, so a run that has to try " +
			"odd input is back to `script -q`, `<&-` and `$CMD`, which the grant refuses")
	}
	if !strings.Contains(defaultTools, "Bash(python3:*)") {
		t.Error("defaultTools no longer grants python3, so the skill's probe.py is refused too; give runs another way")
	}
	if runtime.GOOS == "windows" {
		t.Skip("python has no pty on Windows, and the skill says so; the Linux and macOS jobs run the script")
	}
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3 on PATH; the Linux and macOS jobs have it")
	}
	var lines []string
	for _, l := range strings.Split(block, "\n") {
		lines = append(lines, strings.TrimPrefix(l, "      "))
	}
	for name, tc := range map[string]struct {
		command                string
		crlf, terminal, closed []string
	}{
		"tells them apart": {"if [ -t 0 ]; then echo is-terminal; exit 3; fi\nif read -r x; then echo got-line; else echo no-input; fi\n",
			[]string{"returncode=0", "got-line"}, []string{"returncode=3", "is-terminal"}, []string{"returncode=0", "no-input"}},
		// A command that waits at a terminal is a result, not a crash, and the
		// closed stdin still gets its turn.
		"waits at a terminal": {"read -r x || { echo no-input; exit; }; echo \"$x\"\n",
			[]string{`stdout=b'a\r\n'`}, []string{"timed out"}, []string{"returncode=0", "no-input"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			cmd := filepath.Join(dir, "cmd.sh")
			if err := os.WriteFile(cmd, []byte("#!/bin/sh\n"+tc.command), 0o755); err != nil {
				t.Fatal(err)
			}
			script := filepath.Join(dir, "probe.py")
			body := strings.NewReplacer("<worktree>/<command>", cmd, "timeout=10", "timeout=2").Replace(strings.Join(lines, "\n"))
			if err := os.WriteFile(script, []byte(body+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			raw, err := exec.Command(py, script).CombinedOutput()
			if err != nil {
				t.Fatalf("the skill's probe.py failed: %v\n%s", err, raw)
			}
			got := strings.Split(strings.TrimSpace(string(raw)), "\n")
			if len(got) != 3 {
				t.Fatalf("want a line each for crlf, terminal and closed:\n%s", raw)
			}
			for i, want := range [][]string{append(tc.crlf, "crlf "), append(tc.terminal, "terminal "), append(tc.closed, "closed ")} {
				for _, w := range want {
					if !strings.Contains(got[i], w) {
						t.Errorf("no %q in %q", w, got[i])
					}
				}
			}
		})
	}
}
