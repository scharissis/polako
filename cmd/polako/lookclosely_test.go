package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/scharissis/polako/internal/quality"
)

// lookRepo is a scratch checkout of squash merges a day apart:
//
//	#1–#4 feat  b.go
//	#5    feat  a.go
//	#6    fix   a.go
//	#7    fix   a.go
//
// so over 90 days a.go's PRs were fixes 2 of 3 times against 2 of 7
// repo-wide — twice the rate and more — and b.go's never.
func lookRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	day := 0
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "commit.gpgsign=false"}, args...)...)
		when := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC).AddDate(0, 0, day).Format(time.RFC3339)
		cmd.Env = append(os.Environ(), append(gitIdentity, "GIT_AUTHOR_DATE="+when, "GIT_COMMITTER_DATE="+when)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	squash := func(file, title string) {
		t.Helper()
		day++
		if err := os.WriteFile(filepath.Join(dir, file), []byte(title+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", "-A")
		run("commit", "-q", "-m", title)
	}
	run("init", "-q", "-b", "main")
	squash("a.go", "init")
	squash("b.go", "init b")
	for n := 1; n <= 4; n++ {
		squash("b.go", "feat: b"+strconv.Itoa(n)+" (#"+strconv.Itoa(n)+")")
	}
	squash("a.go", "feat: a (#5)")
	squash("a.go", "fix: a (#6)")
	squash("a.go", "fix: a again (#7)")
	return dir
}

// Spelled out rather than built from the code's constants: the box is what a
// reviewer sees, and GitHub only draws it for this exact first line.
const lookAll = `<!-- polako:look-closely -->
> [!WARNING]
> **Look closely before you merge**
> - The spec check raised this, and the run chose not to fix it:
>   - tests pin it — missing — not fixed — the capture shows it
> - ` + "`a.go`" + ` is a fix hotspot: 2 of 3 PRs in 90 days were fixes, against 29% repo-wide
> - Changes ` + "`skills/s/SKILL.md`" + `
> - Repairs #6, itself a fix
<!-- /polako:look-closely -->`

// lookBox is the box holding these bullets, each without its "> - ".
func lookBox(bullets ...string) string {
	s := lookBegin + "\n> [!WARNING]\n> **Look closely before you merge**\n"
	for _, b := range bullets {
		s += "> - " + b + "\n"
	}
	return s + lookEnd
}

const dismissedPlan = "# Plan\n\n## Review\nReviewed through: abc\n- off-by-one — fixed\n" +
	"Spec check: done\n- Ask: tests pin it — missing — not fixed — the capture shows it\n" +
	"Edge probe: done\n"

// lookCase runs the binary's half on PR #42 for issue 1, with the scratch
// repo above as the checkout, and returns the body it leaves.
func lookCase(t *testing.T, files []string, body, plan string) string {
	t.Helper()
	repo := lookRepo(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		PRs: map[string]*fakePR{"issue-1": {Number: 42, Files: files, Body: body}},
	})
	cfg.dir = repo
	if plan != "" {
		wt := filepath.Join(repo, ".worktrees", "issue-1")
		gitAt(t, repo, "worktree", "add", "-q", "-b", "issue-1", wt)
		if err := os.WriteFile(filepath.Join(wt, planFile), []byte(plan), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	st := &issueState{}
	noteLookClosely(context.Background(), cfg, 1, 42, st)
	writeRanOn(context.Background(), cfg, 1, 42, st)
	return finalGhState(t, path).PRs["issue-1"].Body
}

// Every reason holds, and each one is named, in one box at the top.
func TestLookCloselyNamesEveryReason(t *testing.T) {
	t.Parallel()
	got := lookCase(t, []string{"a.go", "b.go", "skills/s/SKILL.md"},
		"Summary. Introduced in #6, itself a fix.\n\nCloses #1\n", dismissedPlan)
	if want := lookAll + "\n\nSummary. Introduced in #6, itself a fix.\n\nCloses #1\n"; got != want {
		t.Errorf("body =\n%s\nwant\n%s", got, want)
	}
}

// Each reason on its own, so none hides behind another.
func TestLookCloselyEachReasonAlone(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		files      []string
		body, plan string
		want       string
	}{
		"hotspot": {files: []string{"a.go"}, body: "x\n",
			want: "`a.go` is a fix hotspot: 2 of 3 PRs in 90 days were fixes, against 29% repo-wide"},
		"skill": {files: []string{"skills/s/SKILL.md"}, body: "x\n",
			want: "Changes `skills/s/SKILL.md`"},
		"fix of a fix": {files: []string{"b.go"}, body: "Introduced in #7, itself a fix.\n",
			want: "Repairs #7, itself a fix"},
		"spec check": {files: []string{"b.go"}, body: "x\n", plan: dismissedPlan,
			want: "The spec check raised this, and the run chose not to fix it:\n" +
				">   - tests pin it — missing — not fixed — the capture shows it"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := lookCase(t, tc.files, tc.body, tc.plan)
			if want := lookBox(tc.want) + "\n\n" + tc.body; got != want {
				t.Errorf("body =\n%s\nwant\n%s", got, want)
			}
		})
	}
}

// No reason, no box: a quiet file, a repair of a feature, a spec check whose
// findings were fixed or shown another way.
func TestLookCloselyWritesNothingWhenNoneHolds(t *testing.T) {
	t.Parallel()
	body := "Summary. Introduced in #5.\n\nCloses #1\n"
	plan := "# Plan\n\n## Review\nSpec check: done\n- Ask: x — fixed\n- Ask: check.sh passes. shown — ./scripts/check.sh, which exits 0\n"
	if got := lookCase(t, []string{"b.go"}, body, plan); got != body {
		t.Errorf("body = %q, want it untouched", got)
	}
}

// A block whose reasons have gone — a remediation dropped the SKILL.md — is
// taken out, and one that changed is rebuilt where it stands.
func TestSpliceLookRebuildsAndRemoves(t *testing.T) {
	t.Parallel()
	old := lookBox("Changes `x/SKILL.md`")
	for _, tc := range []struct{ body, want string }{
		{old + "\n\nSummary.\n", "Summary.\n"},
		{"Summary.\n\n" + old + "\n\nCloses #1\n", "Summary.\n\nCloses #1\n"},
		{"Summary.\n\n" + old + "\n", "Summary.\n"},
	} {
		if got := spliceLook(tc.body, lookFacts{}); got != tc.want {
			t.Errorf("spliceLook(%q) = %q, want %q", tc.body, got, tc.want)
		}
	}
	f := lookFacts{skills: []string{"y/SKILL.md"}}
	got := spliceLook("Summary.\n\n"+old+"\n\nCloses #1\n", f)
	want := "Summary.\n\n" + lookBox("Changes `y/SKILL.md`") + "\n\nCloses #1\n"
	if got != want {
		t.Errorf("rebuilt = %q, want %q", got, want)
	}
	if again := spliceLook(got, f); again != got {
		t.Errorf("a second splice changed the body: %q", again)
	}
}

// A source that won't read isn't proof its reason went away. A restarted
// shift with no history and no worktree keeps what the block says for those,
// while the file list it can read still updates the SKILL.md reason. The box
// gives back its own lines, and the one-line block from before it gets the box.
func TestLookCloselyKeepsReasonsWhoseSourceWontRead(t *testing.T) {
	t.Parallel()
	hot := "`a.go` is a fix hotspot: 2 of 3 PRs in 90 days were fixes, against 29% repo-wide"
	// The second finding holds the hotspot's words, and must not count as one.
	spec := "The spec check raised these, and the run chose not to fix them:\n" +
		">   - one \\`x\\` — not fixed — why\n>   - b is a fix hotspot: no — not fixed — why"
	skill, repair := "Changes `skills/s/SKILL.md`", "Repairs #6, itself a fix"
	for name, tc := range map[string]struct{ block, spec string }{
		"box":      {lookBox(spec, hot, skill, repair), spec},
		"box crlf": {strings.ReplaceAll(lookBox(spec, hot, skill, repair), "\n", "\r\n"), spec},
		"one line": {lookBegin + "\n**Look closely:** " + hot + "; changes `skills/s/SKILL.md`; repairs #6, itself a fix; " +
			"the spec check dismissed a finding.\n" + lookEnd,
			"The spec check raised a finding, and the run chose not to fix it. Look for it under Verification."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := lookWithNoSources(t, tc.block+"\n\nSummary. Introduced in #6.\n")
			want := lookBox(tc.spec, hot, "Changes `skills/t/SKILL.md`", repair) + "\n\nSummary. Introduced in #6.\n"
			if got != want {
				t.Errorf("body =\n%s\nwant\n%s", got, want)
			}
			if again := lookWithNoSources(t, got); again != got {
				t.Errorf("a second write changed the body:\n%s", again)
			}
		})
	}
}

// lookWithNoSources is one write on a PR changing a.go and a SKILL.md, by a
// shift with no history and no PLAN.md to read.
func lookWithNoSources(t *testing.T, body string) string {
	t.Helper()
	cfg, path := drainConfig(t, "stream", &ghState{
		PRs: map[string]*fakePR{"issue-1": {Number: 42, Files: []string{"a.go", "skills/t/SKILL.md"}, Body: body}},
	})
	// drainConfig's dir is no checkout: no history, no worktree list.
	st := &issueState{}
	noteLookClosely(context.Background(), cfg, 1, 42, st)
	writeRanOn(context.Background(), cfg, 1, 42, st)
	return finalGhState(t, path).PRs["issue-1"].Body
}

// A one-line block with its sources still there is rebuilt whole, and writing
// the same facts again changes nothing.
func TestSpliceLookUpgradesTheOldLine(t *testing.T) {
	t.Parallel()
	old := lookBegin + "\n**Look closely:** changes `s/SKILL.md`; the spec check dismissed a finding.\n" + lookEnd
	f := lookFacts{skills: []string{"s/SKILL.md"}, specDismissed: []string{"x — not fixed — y"}, planKnown: true, ratesKnown: true}
	got := spliceLook(old+"\n\nSummary.\n", f)
	want := lookBox("The spec check raised this, and the run chose not to fix it:\n>   - x — not fixed — y", "Changes `s/SKILL.md`") + "\n\nSummary.\n"
	if got != want {
		t.Errorf("body =\n%s\nwant\n%s", got, want)
	}
	if again := spliceLook(got, f); again != got {
		t.Errorf("a second splice changed the body:\n%s", again)
	}
}

// Within a shift, a later read that fails reuses what the earlier one found.
func TestLookCloselyReusesThisShiftsFacts(t *testing.T) {
	t.Parallel()
	repo := lookRepo(t)
	cfg, _ := drainConfig(t, "stream", &ghState{
		PRs: map[string]*fakePR{"issue-1": {Number: 42, Files: []string{"a.go"}}},
	})
	cfg.dir = repo
	wt := filepath.Join(repo, ".worktrees", "issue-1")
	gitAt(t, repo, "worktree", "add", "-q", "-b", "issue-1", wt)
	if err := os.WriteFile(filepath.Join(wt, planFile), []byte(dismissedPlan), 0o644); err != nil {
		t.Fatal(err)
	}
	st := &issueState{}
	noteLookClosely(context.Background(), cfg, 1, 42, st)
	first := st.look.reasons("")
	cfg.dir = t.TempDir() // history and the worktree are both gone now
	noteLookClosely(context.Background(), cfg, 1, 42, st)
	if got := st.look.reasons(""); strings.Join(got, "|") != strings.Join(first, "|") || len(got) != 2 {
		t.Errorf("second read's reasons = %q, want the first's two, %q", got, first)
	}
}

// A path that could forge structure in the body is left out of it.
func TestLookCloselySkipsAPathThatIsNotPlain(t *testing.T) {
	t.Parallel()
	f := lookFactsFor([]string{"a`b/SKILL.md", "x\ny/SKILL.md", "ok/SKILL.md"}, readRatesOrFail(t, lookRepo(t)), true)
	if got := strings.Join(f.skills, ","); got != "ok/SKILL.md" {
		t.Errorf("skills = %q, want only the plain path", got)
	}
}

func readRatesOrFail(t *testing.T, dir string) quality.Rates {
	t.Helper()
	r, ok := readLookRates(dir)
	if !ok {
		t.Fatal("history didn't read")
	}
	return r
}

// status works the reasons out again from git and the PR's files, and puts
// them beside the PR in needs you; the PR with none stays in the batch.
func TestStatusNeedsYouShowsLookClosely(t *testing.T) {
	t.Parallel()
	cfg, _ := drainConfig(t, "stream", &ghState{PRs: map[string]*fakePR{
		"issue-1": {Number: 42, Files: []string{"a.go", "skills/s/SKILL.md"},
			Body: "Introduced in #6, itself a fix.\n"},
		"issue-2": {Number: 43, Files: []string{"b.go"}},
		"issue-3": {Number: 44, Files: []string{"a.go"}},
	}})
	cfg.dir = lookRepo(t)
	prs := []statusPR{
		{number: 42, issue: 1, detailed: true, view: prView{checks: checksPassing}},
		{number: 43, issue: 2, detailed: true, view: prView{checks: checksPassing}},
		// Still running checks, so not yours to merge yet: no reasons read.
		{number: 44, issue: 3, detailed: true, view: prView{checks: checksPending}},
	}
	if err := markLookClosely(context.Background(), cfg, prs); err != nil {
		t.Fatal(err)
	}
	if prs[2].look != nil {
		t.Errorf("a pending PR got reasons %q", prs[2].look)
	}
	got := needsYou(statusSnapshot{prs: prs})
	want := "Needs you\n" +
		"  - Review and merge PR #43\n" +
		"  - Review and merge PR #42 — look closely: a.go is a fix hotspot (2 of 3 PRs were fixes); changes skills/s/SKILL.md"
	if got != want {
		t.Errorf("needsYou =\n%s\nwant\n%s", got, want)
	}
}
