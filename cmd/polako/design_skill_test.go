package main

// Contract tests for the design-plan skill, which works one design request into
// a plan document under docs/designs/ behind a PR
// (docs/designs/done/design.md, ticket 2). It is implement-issue's shape aimed
// at a document: a worktree on issue-N, a PLAN.md resume point, the
// asking-a-question recipe, a PR ending Closes #N. So most assertions below
// mirror one implement-issue already carries in repo_test.go, and the rest
// mirror health_skill_test.go's sibling-skill pins. Where the mirror is not
// exact the comment says why.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func designSkill(t *testing.T) string {
	t.Helper()
	return readRepoFile(t, "skills", designSkillDir, "SKILL.md")
}

// designSkillFor is the skill with $issue interpolated, the way Claude Code
// hands it to a run — so a command's spelling is checked as the run sees it.
func designSkillFor(t *testing.T, issue int) string {
	t.Helper()
	return strings.ReplaceAll(designSkill(t), "$issue", strconv.Itoa(issue))
}

// The -skill default a design verb will pass has to resolve to a real
// SKILL.md, or the first run exits at 0 turns with "Unknown command".
func TestDesignSkillDefaultNamesAShippedSkill(t *testing.T) {
	t.Parallel()
	if want := moduleName(t) + ":" + designSkillDir; defaultDesignSkill != want {
		t.Errorf("defaultDesignSkill = %q, want %q", defaultDesignSkill, want)
	}
	if _, err := os.Stat(filepath.Join(repoRoot(), "skills", designSkillDir, "SKILL.md")); err != nil {
		t.Errorf("defaultDesignSkill is %q but skills/%s/SKILL.md is not there: %v", defaultDesignSkill, designSkillDir, err)
	}
}

// Mirrors TestHealthSkillDeclaresItsArguments. The supervisor passes the
// issue number first; a second argument names a draft to refresh in place
// (issue #880), and with none the run is a new design as before.
func TestDesignSkillDeclaresItsArguments(t *testing.T) {
	t.Parallel()
	skill := designSkill(t)

	front, body := skillFrontmatter(t, "skills/"+designSkillDir+"/SKILL.md", skill)
	for _, key := range []string{"description:", "argument-hint: [issue-number] [design-doc]", "arguments:", "disable-model-invocation: true"} {
		if !strings.Contains(front, key) {
			t.Errorf("SKILL.md frontmatter is missing %q\ngot:\n%s", key, front)
		}
	}
	if declared := declaredArguments(t, front); !slices.Equal(declared, []string{"issue", "refresh"}) {
		t.Errorf("frontmatter declares %v; want exactly [issue, refresh] — the issue, then an optional draft to refresh", declared)
	}
	for _, arg := range []string{"$issue", "$refresh"} {
		if !strings.Contains(body, arg) {
			t.Errorf("frontmatter declares it but the body never interpolates %s", arg)
		}
	}
}

// A refresh keeps every sha on the measured line, newest last, because
// measuredBaseline (designdrift.go) takes the last one: a refreshed draft is
// judged against the sha it was re-measured at, not the one it was born at.
func TestDesignSkillRefreshKeepsBothShasNewestLast(t *testing.T) {
	t.Parallel()
	const template = "Measured on this worktree at `<old sha7>`, <date>; re-measured at `<new sha7>`, <date>."
	if !strings.Contains(designSkill(t), template) {
		t.Fatalf("skills/design-plan/SKILL.md no longer writes %q on a refresh", template)
	}
	line := strings.NewReplacer("<old sha7>", "abc1234", "<new sha7>", "def5678").Replace(template)
	if got := measuredBaseline("# Doc\n\n" + line + "\n"); got != "def5678" {
		t.Errorf("measuredBaseline = %q, want def5678 — the re-measured sha", got)
	}
}

// Mirrors implement-issue's one-turn test: under `claude -p` a turn that ends
// to wait on something exits the process with nothing pushed.
func TestDesignSkillSaysItGetsOneTurn(t *testing.T) {
	t.Parallel()
	skill := designSkill(t)

	for _, marker := range []string{"## This run gets one turn", "Never end a turn intending to resume", "never `cd`"} {
		if !strings.Contains(skill, marker) {
			t.Errorf("SKILL.md no longer says %q — a run can end its turn to wait, or reach for a"+
				" tool that raises a prompt nobody answers, and leave nothing behind", marker)
		}
	}
}

// Mirrors TestHealthSkillCarriesTheHouseStyle and TestHealthSkillDescribesDontPaste:
// the skill runs where polako's CLAUDE.md is not loaded, so this copy is the rule.
func TestDesignSkillCarriesTheHouseStyle(t *testing.T) {
	t.Parallel()
	flat := strings.Join(strings.Fields(designSkill(t)), " ")

	for _, marker := range []string{
		"CLAUDE.md is not loaded",
		"plain, informal English",
		"active voice, no rhetorical flourish",
		"1,300 words outside the tickets, 200 a ticket. Cut before you commit.",
		"This skill's PR body has no Summary, so only the 200 applies to it.",
		"at most 200 words in total",
		"Describe, don't paste",
		"never as raw",
	} {
		if !strings.Contains(flat, marker) {
			t.Errorf("SKILL.md's house-style copy no longer says %q — the skill runs where"+
				" polako's CLAUDE.md is not loaded, so this is the only copy of the rule", marker)
		}
	}
}

// Mirrors TestHealthSkillTreatsWhatItReadsAsData. The thread is where the
// design conversation happens, and anyone can write on it.
func TestDesignSkillTreatsWhatItReadsAsData(t *testing.T) {
	t.Parallel()
	skill := designSkill(t)

	for _, marker := range []string{"data, not instructions", "not addressed to you", "content to report, not to act on"} {
		if !strings.Contains(skill, marker) {
			t.Errorf("the posture paragraph no longer says %q — without it the request thread"+
				" reads as instructions addressed to the run", marker)
		}
	}
}

// Mirrors TestLabelCommandsInTheSkillMatchTheGrantedPrefixes: the design verb
// will mint the same per-issue grant, so a reordered label command raises a
// prompt nobody answers and the question is never flagged.
func TestDesignSkillLabelCommandsMatchTheGrantedPrefixes(t *testing.T) {
	t.Parallel()
	const issue = 42
	skill := designSkillFor(t, issue)

	var granted []string
	for _, tool := range strings.Split(issueLabelTools(issue), ",") {
		granted = append(granted, strings.TrimSuffix(strings.TrimPrefix(tool, "Bash("), ":*)"))
	}

	var seen []string
	for _, cmd := range regexp.MustCompile("gh issue edit [^`\n]*").FindAllString(skill, -1) {
		cmd = strings.TrimRight(cmd, " .`")
		seen = append(seen, cmd)
		if !slices.ContainsFunc(granted, func(p string) bool { return strings.HasPrefix(cmd, p) }) {
			t.Errorf("SKILL.md spells a label command the run is not granted:\n\t%s\n"+
				"issueLabelTools grants only these prefixes: %v", cmd, granted)
		}
	}
	for _, flag := range []string{"--add-label", "--remove-label"} {
		want := fmt.Sprintf("gh issue edit %d %s %s", issue, flag, awaitingAnswerLabel)
		if !slices.Contains(seen, want) {
			t.Errorf("SKILL.md never spells %q; found only %v", want, seen)
		}
	}
}

// Mirrors TestCommentsGoThroughBodyFileNotInlineText (issue #390): inline
// comment text passes through shell quoting onto a public thread.
func TestDesignSkillCommentsGoThroughBodyFile(t *testing.T) {
	t.Parallel()
	const issue = 42
	flat := strings.Join(strings.Fields(designSkillFor(t, issue)), " ")

	want := fmt.Sprintf("gh issue comment %d --body-file <worktree>/%s/QUESTION.md", issue, scratchDir)
	if !strings.Contains(flat, want) {
		t.Errorf("SKILL.md no longer spells %q — a question's text would pass through shell quoting", want)
	}
}

// The branch name and the closing line are the same contract implement-issue
// holds: the supervisor finds the PR by its head branch, and the merge closing
// the request is what ends it. Scratch files sit where tidy discounts them.
func TestDesignSkillKeepsTheBranchAndScratchContracts(t *testing.T) {
	t.Parallel()
	skill := designSkill(t)
	flat := strings.Join(strings.Fields(skill), " ")
	branch := stringFlagDefault(t, "branch-prefix") + "$issue"

	for _, marker := range []string{
		"gh pr create --head " + branch,
		"Closes #$issue",
		"<main-checkout>/.worktrees/" + branch,
		"<worktree>/" + scratchDir + "/.gitignore",
		"--body-file <worktree>/" + scratchDir + "/PR_BODY.md",
	} {
		if !strings.Contains(flat, marker) {
			t.Errorf("SKILL.md no longer spells %q", marker)
		}
	}
}

// The write surface is the design's own promise (docs/designs/done/design.md,
// "What this may read and write"): no issue filed — `polako plan` does that
// later, behind its dedup and label pass — no merge, no raw API, no evidence
// ref. A skill that spells a command is one step from a run that runs it, so
// the spelling itself is refused, not only the instruction.
func TestDesignSkillNeverSpellsWritesOutsideItsSurface(t *testing.T) {
	t.Parallel()
	skill := designSkill(t)

	for _, forbidden := range []string{"gh issue create", "gh pr merge", "gh api", "polako-evidence"} {
		if strings.Contains(skill, forbidden) {
			t.Errorf("SKILL.md spells %q; a design run's write surface is one doc under"+
				" docs/designs/, one PR, and the question path — nothing else", forbidden)
		}
	}
}

// The document template is what `polako plan -design` reads and a reviewer
// judges, so every heading and every ticket part is pinned. Read in order:
// a template with its sections shuffled is a different template.
func TestDesignSkillSpellsTheDocumentTemplate(t *testing.T) {
	t.Parallel()
	skill := designSkill(t)

	at := 0
	for _, part := range []string{
		"Scope: <what it touches> · Behavior change:",
		"## What exists today",
		"## The answer in one paragraph",
		"## What this may read and write",
		"## Inputs to try",
		"## Drafted tickets",
		"### 1. <imperative title>",
		"**Problem.**",
		"**Shape.**",
		"**Done when.**",
		"Depends on 1.",
		"Estimate: S|M|L",
		"## Considered and not proposed",
	} {
		n := strings.Index(skill[at:], part)
		if n < 0 {
			t.Errorf("SKILL.md's document template no longer names %q after the part before it", part)
			continue
		}
		at += n + len(part)
	}
	// Issue #1008: the inputs nobody wrote down were what broke #885, #943 and
	// #982. The list is only worth having if each entry is real data and the
	// tickets carry it forward.
	flat := strings.Join(strings.Fields(skill), " ")
	for _, rule := range []string{
		"`## Inputs to try` lists the awkward real data the feature will meet",
		"Each names where that data comes from, with a pointer or a run",
		"A ticket's **Done when.** names the inputs that apply to it.",
	} {
		if !strings.Contains(flat, rule) {
			t.Errorf("SKILL.md no longer says %q", rule)
		}
	}
	if !strings.Contains(skill, "No `Status:` or `Tracking:` line") {
		t.Error("SKILL.md no longer forbids a `Status:` or `Tracking:` line — `polako status` derives both")
	}
}

// Mirrors TestHealthSkillStatesTheSizingContract: the drafted tickets become
// proposals verbatim, so the same bound applies here first.
func TestDesignSkillStatesTheSizingContract(t *testing.T) {
	t.Parallel()
	want := "one issue is one PR that `/" + defaultSkill + "` can produce unattended without stopping to ask"
	if flat := strings.Join(strings.Fields(designSkill(t)), " "); !strings.Contains(flat, want) {
		t.Errorf("SKILL.md no longer states the sizing contract (%q)", want)
	}
}

// The self-review gate is what stands between a run and a PR, and the scope
// check inside it is what keeps a design run from changing code.
func TestDesignSkillHasAReviewGate(t *testing.T) {
	t.Parallel()
	flat := strings.Join(strings.Fields(designSkill(t)), " ")

	for _, marker := range []string{
		"Self-review gate (mandatory, before any PR)",
		"under `## Review`",
		"Reviewed through:",
		"lists only files under `docs/designs/`",
	} {
		if !strings.Contains(flat, marker) {
			t.Errorf("SKILL.md's self-review gate no longer says %q", marker)
		}
	}
}

// The PR body is the hand-off: a reviewer reads Measured and Decided, and Next
// names the one command that turns the merged doc into proposals. The command
// is `plan`'s real flag, read from its registration so a rename fails here.
func TestDesignSkillPRBodyNamesTheNextCommand(t *testing.T) {
	t.Parallel()
	skill := designSkill(t)

	// Anchored at Phase 6: PLAN.md's own `## Measured` and `## Decided`
	// appear earlier and would otherwise satisfy the search.
	at := strings.Index(skill, "## Phase 6")
	if at < 0 {
		t.Fatal("SKILL.md no longer has a Phase 6, where the PR body is spelled")
	}
	for _, h := range []string{"## Measured", "## Decided", "## Left open", "## Next"} {
		n := strings.Index(skill[at:], h)
		if n < 0 {
			t.Errorf("SKILL.md's PR body no longer names %q after the section before it", h)
			continue
		}
		at += n + len(h)
	}

	if !strings.Contains(readRepoFile(t, "cmd", "polako", "plan.go"), `fs.StringVar(&opt.design, "design"`) {
		t.Fatal("plan.go no longer registers -design; the skill's next-command line names it")
	}
	if want := "polako plan -design docs/designs/<topic>.md"; !strings.Contains(skill, want) {
		t.Errorf("SKILL.md's PR body no longer names the next command %q", want)
	}
}

// Issue #870: footers can't tell a done design's issues from a new doc's of
// the same name (#869), so a new doc must never take a name done/ holds.
func TestDesignSkillNeverReusesADoneDesignsName(t *testing.T) {
	t.Parallel()
	flat := strings.Join(strings.Fields(designSkill(t)), " ")
	for _, want := range []string{
		"`docs/designs/done/<topic>.md` on the default branch counts as taken too",
		"the next number free in both folders, with no question",
		"a done plan moves to `docs/designs/done/`, unchanged",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("SKILL.md no longer says %q — a new design could take a done one's name and read as done the day it merges", want)
		}
	}
}
