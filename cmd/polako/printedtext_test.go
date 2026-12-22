package main

// Issue #1034: 4 of 15 repo-tooling fixes were a script deciding something by
// matching a command's printed text — #73 (tag resolution read off `gh api`'s
// output), #537, #630, #961 (smoke grepping a phrase case-sensitively).
// Printed text changes for good reasons, and the script breaks quietly. So a
// script reads `-json`, `--jq` or an exit code, and this test refuses a new
// text match in the scripts, workflows and eval harness unless a list below
// names it with a reason.
//
// It sees pattern matches only — grep, Select-String, -match, -like, =~,
// sed -n — not
// an equality test on a command's output, and not Go or Python: grade.py
// already reads claude's JSON, and its regexes parse case files and judge a
// run's prose, which is a grader's job.

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// `sed -n` prints only what its address or substitution matched, so it is a
// match too. awk and `case` patterns stay out of sight: awk's addresses span
// lines a line scan can't tie back to it, and nearly every `case` here reads
// a flag or a path. The comment exception is a whole-line one: a trailing
// `# ...` after code still counts as code.
var textMatcher = regexp.MustCompile(`(?i)\b[ef]?grep\b|\bSelect-String\b|\s-[ci]?(?:not)?(?:match|like)\b|=~|\bsed\s+(?:-\w+\s+)*-n\b`)

type textMatch struct {
	file, has, why string
}

// printedTextMatches is the allowlist: matches on polako's, gh's, claude's or
// go's printed text, each with why no structured form is used. It only
// shrinks — printedTextCeiling holds it, and a stale entry fails, so moving a
// match onto JSON or an exit code takes its entry out.
var printedTextMatches = []textMatch{
	{"scripts/smoke.sh", "a real run would refuse", "`work -dry-run` has no -json; smoke_test.go holds the phrase to what preflight logs"},
	{"scripts/smoke.ps1", "a real run would refuse", "as smoke.sh"},
	{"scripts/smoke.sh", "version skew", "`work -dry-run` has no -json; smoke_test.go holds the phrase to the warning"},
	{"scripts/smoke.ps1", "version skew", "as smoke.sh"},
	{"scripts/smoke.sh", `grep -qF "$repo"`, "naming the repo is the dry run's only sign it reached it; `work` has no -json"},
	{"scripts/smoke.ps1", `[regex]::Escape($repo)`, "as smoke.sh"},
	{"scripts/smoke.sh", `<<<"$inventory"`, "`claude plugin details` has no structured form; the check reads only its inventory section"},
	{"scripts/smoke.sh", "Component inventory", "cuts `claude plugin details` down to that section, for the same reason"},
	{"scripts/smoke.ps1", "Component inventory", "as smoke.sh"},
	{"scripts/smoke.ps1", `$inventory -match`, "as smoke.sh"},
	{"scripts/smoke.sh", `"slash_commands"`, "claude's stream-json init line, matched as text: smoke needs no jq"},
	{"scripts/smoke.sh", `"\"$name:$skill\""`, "the same init line"},
	{"scripts/smoke.ps1", `"slash_commands"`, "as smoke.sh"},
	{"scripts/smoke.ps1", `"""${name}:$skill"""`, "as smoke.sh"},
	{"scripts/release.sh", "unknown command", "an old claude's refusal has no structured form; the match only picks the hint, and both paths stop with no tag pushed"},
	{"scripts/release.ps1", "unknown command", "as release.sh"},
	{".github/workflows/ci.yml", `grep '^Fuzz'`, "`go test -list` prints one name per line and has no structured form; the grep drops go's trailing ok line"},
	{".github/workflows/evals.yml", "s/^results: //p", "run.sh's one way to name its results directory, which a run the job timeout cut off leaves too; TestEvalsReadsRunShResultsLine holds both sides"},
	{".github/workflows/evals.yml", "s/^results: //p", "the same line, reread when the run step never set its output"},
}

// Always len(printedTextMatches). Raising it is a change a reviewer should
// see argued for, not slipped in.
const printedTextCeiling = 19

// notPrintedText are matches on something other than a command's prose: a
// file in the repo, `--jq` output, a git --format field, a branch name, a
// fixture program, or a line that only picks what to quote back.
var notPrintedText = []textMatch{
	{"scripts/release.sh", "CHANGELOG.md", "the repo's own changelog"},
	{"scripts/release.ps1", "CHANGELOG.md", "the repo's own changelog"},
	{".github/workflows/cut-release.yml", "CHANGELOG.md", "the repo's own changelog"},
	{".github/workflows/release.yml", "CHANGELOG.md", "the repo's own changelog"},
	{"scripts/smoke.sh", "CHANGELOG.md", "the repo's own changelog"},
	{"scripts/release.sh", `"version"`, "the repo's own plugin.json"},
	{"scripts/release.sh", `"ref"`, "the repo's own marketplace.json"},
	{"scripts/smoke.sh", `"version"`, "the repo's own plugin.json"},
	{"scripts/smoke.sh", `"ref"`, "the repo's own marketplace.json"},
	{"scripts/smoke.sh", `"name"`, "the repo's own marketplace.json"},
	{"scripts/smoke.ps1", "$line -match", "lines of the repo's own changelog: the section's heading"},
	{"scripts/smoke.ps1", "$line -match", "lines of the repo's own changelog: the next heading"},
	{"scripts/smoke.sh", `grep -v '^[[:space:]]*$'`, "picks the line to quote back; decides nothing"},
	{"scripts/smoke.sh", "version skew", "picks the skew line to quote back; decides nothing"},
	{"scripts/smoke.ps1", "version skew", "picks the skew line to quote back; decides nothing"},
	{".github/workflows/release.yml", "grep -qx smoke", "`--jq` output, one check name per line: the rulesets"},
	{".github/workflows/release.yml", "grep -qx smoke", "`--jq` output, one check name per line: classic protection"},
	{".github/workflows/release.yml", `grep -c '^\* '`, "bullets of the changelog section the release carries"},
	{".github/workflows/start-release.yml", `grep -Eq '^feat`, "commit subjects, git's --format=%s field"},
	{".github/workflows/start-release.yml", `grep -Eq '^[0-9]+`, "validates the version input"},
	{".github/workflows/start-release.yml", `grep -vE '^\* chore: publish`, "PR titles in the generated notes; drops this pipeline's own"},
	{".github/workflows/start-release.yml", `grep '^\* ' /tmp/section.md`, "bullets of the section this workflow just wrote"},
	{".github/workflows/evals.yml", "polako:evals-done", "polako's own marker in a PR body read with --jq"},
	{".github/workflows/review.yml", "=~ ^issue-", "a branch name"},
	{"evals/report-evidence/triage.sh", `grep -q '[^[:space:]]'`, "the fixture program a run works on"},
	{"evals/spec-check/seed.sh", "grep -c 'bug'", "the fixture program a run works on, in a heredoc"},
}

// textMatchLines returns each code line of one file that runs a text matcher.
func textMatchLines(text string) []string {
	var hits []string
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		if textMatcher.MatchString(line) {
			hits = append(hits, line)
		}
	}
	return hits
}

// textMatchProblems checks every file's matches against the lists. Each
// entry stands for one line: two lines sharing a substring take two entries,
// so a new match can't ride on an old one's. Every problem names the file and
// the fix.
func textMatchProblems(files map[string]string, lists ...[]textMatch) []string {
	type key struct{ file, has string }
	want := map[key]int{}
	var keys []key
	for _, list := range lists {
		for _, e := range list {
			k := key{e.file, e.has}
			if want[k] == 0 {
				keys = append(keys, k)
			}
			want[k]++
		}
	}
	var problems []string
	got := map[key]int{}
	for name, text := range files {
		for _, line := range textMatchLines(text) {
			covered := false
			for _, k := range keys {
				if k.file == name && strings.Contains(line, k.has) {
					covered = true
					got[k]++
				}
			}
			if !covered {
				problems = append(problems, name+": `"+strings.TrimSpace(line)+"` matches a command's text — read -json, --jq or the exit code instead, or add it to a list in printedtext_test.go with why")
			}
		}
	}
	for _, k := range keys {
		switch n := got[k]; {
		case n == 0:
			problems = append(problems, fmt.Sprintf("%s: no line matches %s any more — take its entry out of printedtext_test.go", k.file, k.has))
		case n != want[k]:
			problems = append(problems, fmt.Sprintf("%s: %d lines match %s but %d entries name it — give each line its own entry, with why", k.file, n, k.has, want[k]))
		}
	}
	return problems
}

// scriptFiles reads every file the rule covers: scripts/, the workflows and
// evals' shell, case fixtures included.
func scriptFiles(t *testing.T) map[string]string {
	t.Helper()
	files := map[string]string{}
	for _, dir := range []string{"scripts", ".github/workflows", "evals"} {
		root := filepath.Join(repoRoot(), filepath.FromSlash(dir))
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			switch filepath.Ext(path) {
			case ".sh", ".ps1", ".yml", ".yaml":
			default:
				return nil
			}
			// A case's yaml graders judge what a run wrote, which is their job.
			if dir == "evals" && filepath.Ext(path) != ".sh" {
				return nil
			}
			rel, err := filepath.Rel(repoRoot(), path)
			if err != nil {
				return err
			}
			files[filepath.ToSlash(rel)] = readRepoFile(t, rel)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(files) < 30 {
		t.Fatalf("found only %d scripts — the walk has gone stale", len(files))
	}
	return files
}

func TestScriptsReadStructuredOutput(t *testing.T) {
	t.Parallel()
	// Equal, not at most: a removal has to lower the ceiling in the same PR,
	// or a later PR could refill the slot with nobody seeing the number move.
	switch n := len(printedTextMatches); {
	case n > printedTextCeiling:
		t.Errorf("%d printed-text matches allowlisted, ceiling %d — move the new one onto -json, --jq or an exit code", n, printedTextCeiling)
	case n < printedTextCeiling:
		t.Errorf("%d printed-text matches allowlisted, ceiling %d — lower printedTextCeiling to %d", n, printedTextCeiling, n)
	}
	for _, p := range textMatchProblems(scriptFiles(t), printedTextMatches, notPrintedText) {
		t.Error(p)
	}
}

// evals.yml finds run.sh's results directory by the line run.sh prints. A
// reworded line would leave the verdicts step saying the evals didn't finish
// on a run that did, so the two sides are held together here.
func TestEvalsReadsRunShResultsLine(t *testing.T) {
	t.Parallel()
	if !strings.Contains(readRepoFile(t, "evals", "run.sh"), `echo "results: $results"`) {
		t.Error(`evals/run.sh no longer prints "results: <dir>" — evals.yml reads its results directory off that line; change both`)
	}
	if !strings.Contains(readRepoFile(t, ".github", "workflows", "evals.yml"), "s/^results: //p") {
		t.Error(`evals.yml no longer reads run.sh's "results: " line — update this test and printedtext_test.go's list with it`)
	}
}

// Seeded hits, so a matcher that stops matching fails here rather than
// passing quietly on the real scripts.
func TestTextMatchProblemsCatchesEachShape(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`if grep -qi "no run data" <<<"$out"; then`,
		`out=$(polako status | egrep ready)`,
		`if ($out -match 'no run data') {`,
		`if ($out -notmatch 'skew') {`,
		`if ($out -like '*ready*') {`,
		`$x = $out | Select-String 'ready'`,
		`if [[ "$out" =~ ready ]]; then`,
		`dir=$(sed -n 's/^results: //p' run.log)`,
	} {
		got := textMatchProblems(map[string]string{"x.sh": line})
		if len(got) != 1 || !strings.Contains(got[0], "read -json, --jq or the exit code") {
			t.Errorf("%q: got %q, want one problem", line, got)
		}
	}
	for _, text := range []string{
		"# grep -q in a comment",
		"  # a -match in an indented comment",
		`status=$(gh api x --jq .status)`,
	} {
		if got := textMatchProblems(map[string]string{"x.sh": text}); len(got) != 0 {
			t.Errorf("%q: want no problems, got %q", text, got)
		}
	}
	allow := []textMatch{{"x.sh", "no run data", "seeded"}}
	if got := textMatchProblems(map[string]string{"x.sh": `grep -qi "no run data" <<<"$out"`}, allow); len(got) != 0 {
		t.Errorf("an allowlisted match: want no problems, got %q", got)
	}
	if got := textMatchProblems(map[string]string{"x.sh": "true"}, allow); len(got) != 1 || !strings.Contains(got[0], "take its entry out") {
		t.Errorf("a stale entry: got %q, want one problem naming it", got)
	}
	riding := "grep -qi \"no run data\" <<<\"$out\"\ngrep -qi \"no run data\" <<<\"$(polako status)\""
	if got := textMatchProblems(map[string]string{"x.sh": riding}, allow); len(got) != 1 || !strings.Contains(got[0], "give each line its own entry") {
		t.Errorf("a second line riding on one entry: got %q, want one problem naming it", got)
	}
}
