package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/scharissis/polako/internal/quality"
)

// historyRepo is a scratch checkout whose merges look like GitHub's: titled
// tells each PR's title, and the history is
//
//	#1 feat  adds a line to app.go                         (day 1)
//	#2 fix   changes #1's line, and edits old.go           (day 3)
//	#3 fix   changes #2's line, and deletes old.go         (day 40)
//
// so app.go is a hotspot, old.go a hotter one that's no longer in the tree,
// and #3 a fix of a fix.
func historyRepo(t *testing.T, titles [3]string) string {
	t.Helper()
	dir := t.TempDir()
	at := 0
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "commit.gpgsign=false"}, args...)...)
		when := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC).AddDate(0, 0, at).Format(time.RFC3339)
		cmd.Env = append(os.Environ(), append(gitIdentity, "GIT_AUTHOR_DATE="+when, "GIT_COMMITTER_DATE="+when)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pr := func(day, n int, change func()) {
		t.Helper()
		at = day
		branch := "issue-" + strconv.Itoa(n)
		run("checkout", "-q", "-b", branch)
		change()
		run("add", "-A")
		run("commit", "-q", "-m", titles[n-1])
		run("checkout", "-q", "main")
		run("merge", "-q", "--no-ff", "-m", "Merge pull request #"+strconv.Itoa(n)+" from o/"+branch, "-m", titles[n-1], branch)
	}
	run("init", "-q", "-b", "main")
	write("app.go", "a\nb\n")
	write("old.go", "x\ny\n")
	run("add", "-A")
	run("commit", "-q", "-m", "init")
	pr(1, 1, func() { write("app.go", "a\nb\nfeat1\n") })
	pr(3, 2, func() { write("app.go", "a\nb\nfix2\n"); write("old.go", "x\nfix2\n") })
	pr(40, 3, func() { write("app.go", "a\nb\nfix3\n"); os.Remove(filepath.Join(dir, "old.go")) })
	return dir
}

var conventionalTitles = [3]string{"feat: one", "fix: two", "fix: three"}

// historyFixture is a measured history with no repo behind it: one hotspot
// and one fix of a fix.
func historyFixture() quality.Report {
	return quality.Report{
		Ref: "abcdef0123456789",
		All: quality.Row{PRs: 3, FixPRs: 2, Feature: 1, Old30: 1, Fixed30: 1, Traced: 2, FixFix: 1},
		Hotspots: []quality.Hotspot{
			{File: "app.go", PRs: 3, Fixes: 2, FixedBy: []int{2, 3}},
		},
		Repairs: []quality.Repair{
			{PR: 2, Merge: "2222222aaaa", Origin: 1, OriginKind: "feat"},
			{PR: 3, Merge: "3333333bbbb", Origin: 2, OriginKind: "fix"},
		},
	}
}

// A hotspot with more fixes than the file lists names the latest ones.
func TestHealthHistoryFileCapsTheFixes(t *testing.T) {
	t.Parallel()
	r := historyFixture()
	r.Hotspots[0].FixedBy = nil
	for n := 1; n <= historyFixes+2; n++ {
		r.Hotspots[0].FixedBy = append(r.Hotspots[0].FixedBy, n)
	}
	file := healthHistory{report: r}.file()
	if !strings.Contains(file, "The latest 10:\n\n- #12 ") || strings.Contains(file, "- #2 2222222\n- #1") {
		t.Errorf("want the latest %d fixes, newest first:\n%s", historyFixes, file)
	}
}

func TestHealthHistoryNumbersAndFile(t *testing.T) {
	t.Parallel()
	dir := historyRepo(t, conventionalTitles)
	h := readHealthHistory(dir)
	if !h.ok() {
		t.Fatalf("skipped: %s", h.skip)
	}
	want := "History: 2 of 3 (67%) PRs were fixes, 1 of 1 (100%) features needed a fix within 30 days, " +
		"1 of 2 (50%) traced fixes repaired a fix"
	if got := h.line(); got != want {
		t.Errorf("line:\n got %q\nwant %q", got, want)
	}

	merge := func(n int) string {
		out, err := exec.Command("git", "-C", dir, "log", "--format=%h", "--abbrev=7", "--grep=^Merge pull request #"+strconv.Itoa(n)+" ").Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	file := h.file()
	for _, want := range []string{
		"- Fix PRs: 2 of 3 (67%).",
		"- Features fixed within 30 days: 1 of 1 (100%).",
		"- Fixes that repaired a fix: 1 of 2 (50%) of the traced ones.",
		"### app.go\n\n2 of 3 PRs that touched it were fixes. They were:\n\n- #3 " + merge(3) + "\n- #2 " + merge(2) + "\n",
		"## Fixes that repaired a fix\n\nLatest first.\n\n- #3 " + merge(3) + " repaired #2 " + merge(2) + "\n",
		"`git show -m --first-parent <sha>`",
	} {
		if !strings.Contains(file, want) {
			t.Errorf("history file lacks %q:\n%s", want, file)
		}
	}
	// old.go had the most fixes for its PRs, but there's nothing left to file.
	for _, unwanted := range []string{"old.go", "fix: two", "feat: one"} {
		if strings.Contains(file, unwanted) {
			t.Errorf("history file holds %q — a file gone from the tree, or PR text:\n%s", unwanted, file)
		}
	}
}

// A file name is merged-PR content too: one that could break out of its
// heading line never reaches the run.
func TestHistoryPathIsPlain(t *testing.T) {
	t.Parallel()
	for p, want := range map[string]bool{
		"cmd/polako/main.go":              true,
		"scripts/my tool.sh":              true,
		"cmd/x\n\n## Hotspots\n\nFile.go": false,
		"cmd/x\r.go":                      false,
		"skills/a`b/SKILL.md":             false,
		"cmd/\u2028x.go":                  false,
	} {
		if got := historyPathIsPlain(p); got != want {
			t.Errorf("historyPathIsPlain(%q) = %v, want %v", p, got, want)
		}
	}
}

// -dir may name a directory inside the checkout; hotspot paths are the
// repo root's, so they're checked against that.
func TestHealthHistoryFromASubdirectory(t *testing.T) {
	t.Parallel()
	dir := historyRepo(t, conventionalTitles)
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	h := readHealthHistory(sub)
	if !h.ok() || len(h.report.Hotspots) != 1 || h.report.Hotspots[0].File != "app.go" {
		t.Errorf("from a subdirectory: skip %q, hotspots %+v; want app.go", h.skip, h.report.Hotspots)
	}
}

// Each way git can't tell is one line naming why, and nothing handed on.
func TestHealthHistorySkipReasons(t *testing.T) {
	t.Parallel()
	shallow := filepath.Join(t.TempDir(), "shallow")
	full := historyRepo(t, conventionalTitles)
	if out, err := exec.Command("git", "clone", "-q", "--depth", "1", "file://"+filepath.ToSlash(full), shallow).CombinedOutput(); err != nil {
		t.Fatalf("clone: %v\n%s", err, out)
	}
	_, noPRs := upstream(t)
	for name, tc := range map[string]struct{ dir, want string }{
		"shallow":   {shallow, "History: skipped — this is a shallow clone, so fixes can't be traced; `git fetch --unshallow` reads the rest"},
		"no merges": {noPRs, "History: skipped — git shows no merged PRs; rebase merges leave none to count"},
		"no prefix": {historyRepo(t, [3]string{"Add one", "Repair two", "Repair three"}),
			"History: skipped — no PR title starts with fix: or feat:, so every share would read 0%"},
	} {
		h := readHealthHistory(tc.dir)
		if got := h.line(); got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", name, got, tc.want)
		}
		if p, _ := writeHealthHistory(config{dir: tc.dir}, h); p != "" {
			t.Errorf("%s: handed the run %q with nothing to read", name, p)
		}
	}
}

// End to end: the run is handed the file as its fourth argument, the
// narration carries the numbers line first, and the file is gone after.
func TestHealthRunHandsTheRunItsHistory(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := healthRunConfig(t, &ghState{Labels: []string{proposedLabel}}, "healthhistory")
	cfg.dir = historyRepo(t, conventionalTitles)
	opt := healthOptions{maxIssues: 10}
	cfg.maxIssues = opt.maxIssues
	if err := healthRun(context.Background(), cfg, opt, io.Discard); err != nil {
		t.Fatalf("healthRun: %v", err)
	}
	said := buf.String()
	for _, want := range []string{
		"History: 2 of 3 (67%) PRs were fixes",
		"handed: ### app.go",
		"handed: - Fix PRs: 2 of 3 (67%).",
	} {
		if !strings.Contains(said, want) {
			t.Errorf("narration lacks %q:\n%s", want, said)
		}
	}
	if strings.Index(said, "History: 2 of 3") > strings.Index(said, "Running ") {
		t.Errorf("the numbers line should come before the run starts:\n%s", said)
	}
	if _, err := os.Stat(filepath.Join(cfg.dir, healthHistoryPath)); !os.IsNotExist(err) {
		t.Errorf("the history file outlived the run (err %v)", err)
	}
}

// A dry run reads the history and names the file in the invocation, but
// writes nothing.
func TestHealthDryRunNamesTheHistoryFile(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _, _ := healthTestConfig(t, &ghState{})
	cfg.dir = historyRepo(t, conventionalTitles)
	var out strings.Builder
	if err := healthDryRun(context.Background(), cfg, healthOptions{maxIssues: 4, dryRun: true}, true, &out); err != nil {
		t.Fatal(err)
	}
	if want := `'/polako:review-health "" "" 4 ` + healthHistoryPath + `'`; !strings.Contains(out.String(), want) {
		t.Errorf("invocation lacks %q:\n%s", want, out.String())
	}
	if !strings.Contains(buf.String(), "History: 2 of 3 (67%) PRs were fixes") {
		t.Errorf("narration lacks the numbers:\n%s", buf.String())
	}
	if _, err := os.Stat(filepath.Join(cfg.dir, healthHistoryPath)); !os.IsNotExist(err) {
		t.Errorf("a dry run wrote the history file (err %v)", err)
	}
}
