package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fixedRepo builds a checkout of o/r whose history holds three PRs worth
// asking about: #1, a feature #2 fixed two days later; #3, a feature nothing
// fixed in the 40 days to the tip; and #4, merged at the tip, too recent.
func fixedRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	day0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	git := func(at int, args ...string) {
		t.Helper()
		fixedGit(t, day0.AddDate(0, 0, at), append([]string{"-C", dir}, args...)...)
	}
	write := func(name string, lines ...string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pr := func(at, n int, title string, edit func()) {
		t.Helper()
		branch := "issue-" + strconv.Itoa(n)
		git(at, "checkout", "-q", "-b", branch, "main")
		edit()
		git(at, "add", "-A")
		git(at, "commit", "-q", "-m", title)
		git(at, "checkout", "-q", "main")
		git(at, "merge", "-q", "--no-ff", "-m", "Merge pull request #"+strconv.Itoa(n)+" from o/"+branch, "-m", title, branch)
	}
	git(0, "init", "-q", "-b", "main")
	git(0, "remote", "add", "origin", "https://github.com/o/r.git")
	write("a.go", "a1")
	write("b.go", "b1")
	write("c.go", "c1")
	git(0, "add", "-A")
	git(0, "commit", "-q", "-m", "init")
	pr(1, 1, "feat: one", func() { write("a.go", "a1", "one") })
	pr(3, 2, "fix: two", func() { write("a.go", "a1", "two") })
	pr(5, 3, "feat: three", func() { write("b.go", "b1", "three") })
	pr(45, 4, "feat: four", func() { write("c.go", "c1", "four") })
	// What a clone has after a fetch: origin's default branch, and
	// origin/HEAD pointing at it.
	git(45, "update-ref", "refs/remotes/origin/main", "main")
	git(45, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	return dir
}

// fixedGit runs git dated at when, with no user or system config: a user's
// commit.gpgsign or init.defaultBranch would otherwise change the fixture.
func fixedGit(t *testing.T, when time.Time, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	stamp := when.Format(time.RFC3339)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_DATE="+stamp, "GIT_COMMITTER_DATE="+stamp)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// Issues 1 and 3 ran under tag base, 4 under tag next, all merged; 9 is on
// another repo and isn't counted.
const fixedRecords = `{"v":1,"kind":"run","ts":"2026-01-02T09:00:00Z","repo":"o/r","issue":1,"pr":1,"reason":"implement","status":"ok","outcome":"opened_pr","cost_usd":1,"tag":"base"}
{"v":1,"kind":"issue","ts":"2026-01-02T10:00:00Z","repo":"o/r","issue":1,"pr":1,"outcome":"merged","tag":"base"}
{"v":1,"kind":"run","ts":"2026-01-06T09:00:00Z","repo":"o/r","issue":3,"pr":3,"reason":"implement","status":"ok","outcome":"opened_pr","cost_usd":1,"tag":"base"}
{"v":1,"kind":"issue","ts":"2026-01-06T10:00:00Z","repo":"o/r","issue":3,"pr":3,"outcome":"merged","tag":"base"}
{"v":1,"kind":"run","ts":"2026-02-15T09:00:00Z","repo":"o/r","issue":4,"pr":4,"reason":"implement","status":"ok","outcome":"opened_pr","cost_usd":1,"tag":"next"}
{"v":1,"kind":"issue","ts":"2026-02-15T10:00:00Z","repo":"o/r","issue":4,"pr":4,"outcome":"merged","tag":"next"}
{"v":1,"kind":"run","ts":"2026-02-15T09:00:00Z","repo":"o/other","issue":9,"pr":9,"reason":"implement","status":"ok","outcome":"opened_pr","cost_usd":1,"tag":"next"}
{"v":1,"kind":"issue","ts":"2026-02-15T10:00:00Z","repo":"o/other","issue":9,"pr":9,"outcome":"merged","tag":"next"}
`

func statsIn(t *testing.T, checkout string, args ...string) string {
	t.Helper()
	cfg := offlineStats
	cfg.dir = checkout
	var out bytes.Buffer
	if err := runStatsWith(cfg, args, &out, io.Discard, fixtureNow, report{}); err != nil {
		t.Fatalf("stats %v: %v", args, err)
	}
	return out.String()
}

func TestStatsFixedLaterColumn(t *testing.T) {
	t.Parallel()
	checkout := fixedRepo(t)
	dir := writeRecords(t, fixedRecords)

	out := statsIn(t, checkout, "-metrics", dir, "-by", "tag")
	for _, want := range []string{
		"base 2 2 2 $2.00 $1.00 0 1/2 50%",
		"next 2 2 2 $2.00 $1.00 0 " + noValue,
		"1 PR too recent to tell, 1 PR on other repos not counted.",
	} {
		if !hasLine(out, want) {
			t.Errorf("-by tag lacks %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "traced in o/r's origin/main at ") {
		t.Errorf("-by tag doesn't say which checkout it traced:\n%s", out)
	}

	out = statsIn(t, checkout, "-metrics", dir, "-by", "issue")
	for _, want := range []string{"o/r#1 merged 1 0 $1.00 0 0s fixed", "o/r#3 merged 1 0 $1.00 0 0s clean",
		"o/r#4 merged 1 0 $1.00 0 0s too recent", "o/other#9 merged 1 0 $1.00 0 0s " + noValue} {
		if !hasLine(out, want) {
			t.Errorf("-by issue lacks %q:\n%s", want, out)
		}
	}

	var doc statsDoc
	if err := json.Unmarshal([]byte(statsIn(t, checkout, "-metrics", dir, "-by", "tag", "-json")), &doc); err != nil {
		t.Fatal(err)
	}
	base := doc.By.Groups[0]
	if base.Name != "base" || base.FixedLater == nil || base.FixedLater.Fixed != 1 || base.FixedLater.Of != 2 ||
		base.FixedLater.Share == nil || *base.FixedLater.Share != 0.5 {
		t.Errorf("base row's fixed_later = %+v, want 1 of 2, share 0.5", base.FixedLater)
	}
	next := doc.By.Groups[1]
	if next.FixedLater == nil || next.FixedLater.Of != 0 || next.FixedLater.TooRecent != 1 || next.FixedLater.Share != nil {
		t.Errorf("next row's fixed_later = %+v, want none old enough, 1 too recent, no share", next.FixedLater)
	}
	if len(doc.By.FixedLaterRef) != 40 || doc.By.FixedLaterSkipped != "" {
		t.Errorf("by.fixed_later_ref = %q, skipped = %q; want the tip sha and no skip", doc.By.FixedLaterRef, doc.By.FixedLaterSkipped)
	}
}

// Run from a branch cut before #2 landed, with work of its own 60 days on,
// HEAD's line lacks the fix: #1 would read clean. Tracing origin's default
// branch still finds it.
func TestStatsFixedLaterTracesTheDefaultBranch(t *testing.T) {
	t.Parallel()
	checkout := fixedRepo(t)
	dir := writeRecords(t, fixedRecords)
	day0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	fixedGit(t, day0, "-C", checkout, "checkout", "-q", "-b", "work", "main~3")
	if err := os.WriteFile(filepath.Join(checkout, "d.go"), []byte("d\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fixedGit(t, day0.AddDate(0, 0, 60), "-C", checkout, "add", "-A")
	fixedGit(t, day0.AddDate(0, 0, 60), "-C", checkout, "commit", "-q", "-m", "wip")

	out := statsIn(t, checkout, "-metrics", dir, "-by", "issue")
	if !hasLine(out, "o/r#1 merged 1 0 $1.00 0 0s fixed") {
		t.Errorf("from a branch cut before the fix, #1 should still read fixed:\n%s", out)
	}
	if !strings.Contains(out, "traced in o/r's origin/main at ") {
		t.Errorf("the note should name the ref it traced:\n%s", out)
	}
}

// A shallow clone, or a folder that isn't one, says why in the note and
// leaves every cell empty; with no checkout at all, nothing is said.
func TestStatsFixedLaterSkips(t *testing.T) {
	t.Parallel()
	checkout := fixedRepo(t)
	dir := writeRecords(t, fixedRecords)
	shallow := filepath.Join(t.TempDir(), "shallow")
	now := time.Now()
	fixedGit(t, now, "clone", "-q", "--depth", "1", "file://"+filepath.ToSlash(checkout), shallow)
	fixedGit(t, now, "-C", shallow, "remote", "set-url", "origin", "https://github.com/o/r.git")
	for _, tc := range []struct{ name, checkout, want string }{
		{"shallow", shallow, "Fixed later: skipped — this is a shallow clone"},
		{"not a clone", t.TempDir(), "Fixed later: skipped — this folder isn't a clone with a GitHub origin"},
	} {
		out := statsIn(t, tc.checkout, "-metrics", dir, "-by", "tag")
		if !strings.Contains(out, tc.want) || !hasLine(out, "base 2 2 2 $2.00 $1.00 0 "+noValue) {
			t.Errorf("%s: want %q and an empty cell:\n%s", tc.name, tc.want, out)
		}
	}
	if out := statsIn(t, "", "-metrics", dir, "-by", "tag"); strings.Contains(out, "Fixed later:") {
		t.Errorf("no checkout: want no note:\n%s", out)
	}
}
