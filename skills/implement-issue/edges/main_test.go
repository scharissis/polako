package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A real git repo with a real module: the helper's whole job is diffing one
// and running go test on it, and a fake can't say whether the overlay lands.
func scratchRepo(t *testing.T) (dir string, git func(...string), write func(name, body string)) {
	t.Helper()
	dir = t.TempDir()
	git = func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write = func(name, body string) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "main")
	return dir, git, write
}

func TestRunReportsSurvivingAndCaughtFlips(t *testing.T) {
	t.Parallel()
	dir, git, write := scratchRepo(t)
	write("go.mod", "module example.invalid/x\n\ngo 1.21\n")
	write("x.go", "package x\n")
	git("add", ".")
	git("commit", "-q", "-m", "base")
	git("checkout", "-q", "-b", "issue-1")
	// An operator's own diff settings mustn't hide every changed file.
	git("config", "diff.mnemonicPrefix", "true")
	// Over is tested at its boundary, Under is not.
	write("x.go", "package x\n\nfunc Over(n int) bool { return n > 10 }\n\nfunc Under(n int) bool { return n < 3 }\n")
	write("off.go", "//go:build never\n\npackage x\n\nfunc Off(n int) bool { return n > 1 }\n")
	write("x_test.go", `package x

import "testing"

func TestOver(t *testing.T) {
	if Over(10) || !Over(11) {
		t.Fatal("Over")
	}
}

func TestUnder(t *testing.T) {
	if !Under(0) || Under(5) {
		t.Fatal("Under")
	}
}
`)
	git("add", ".")
	git("commit", "-q", "-m", "change")

	var out strings.Builder
	if err := run(&out, dir, "main", defaultMax, time.Minute); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{
		"caught    x.go:3  n > 10  →  n >= 10",
		"survived  x.go:5  n < 3  →  n <= 3",
		"1 of 2 flips survived",
		"skipped   off.go: go test doesn't build it here", // its flip would survive untested
	} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "untried") {
		t.Errorf("nothing was left untried, but the report says so:\n%s", got)
	}
	if status, _ := exec.Command("git", "-C", dir, "status", "--porcelain").Output(); len(status) != 0 {
		t.Errorf("the probe edited the worktree:\n%s", status)
	}
}

func TestRunHonoursTheCap(t *testing.T) {
	t.Parallel()
	dir, git, write := scratchRepo(t)
	write("go.mod", "module example.invalid/x\n\ngo 1.21\n")
	write("x.go", "package x\n")
	write("x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestNothing(t *testing.T) {}\n")
	git("add", ".")
	git("commit", "-q", "-m", "base")
	write("x.go", "package x\n\nfunc A(n int) bool { return n < 1 || n > 9 || n >= 4 }\n")
	git("commit", "-qam", "change")

	for _, c := range []struct {
		limit int
		want  []string
	}{
		{2, []string{"3 comparisons on changed lines; trying 2", "1 more left untried", "2 of 2 flips survived"}},
		{0, []string{"trying 0", "3 more left untried"}},
	} {
		var out strings.Builder
		if err := run(&out, dir, "HEAD~1", c.limit, time.Minute); err != nil {
			t.Fatal(err)
		}
		for _, want := range c.want {
			if !strings.Contains(out.String(), want) {
				t.Errorf("-max %d: report lacks %q:\n%s", c.limit, want, out.String())
			}
		}
	}
}

func TestOneLineTruncatesPastSeventyRunes(t *testing.T) {
	t.Parallel()
	exact := strings.Repeat("é", 70)
	if got := oneLine(exact); got != exact {
		t.Errorf("a 70-rune comparison was cut: %q", got)
	}
	if got := oneLine(exact + "x"); got != strings.Repeat("é", 67)+"..." {
		t.Errorf("a 71-rune comparison = %q, want 67 runes and ...", got)
	}
}

func TestRunSkipsARepoWithoutGo(t *testing.T) {
	t.Parallel()
	dir, git, write := scratchRepo(t)
	write("a.py", "x = 1\n")
	git("add", ".")
	git("commit", "-q", "-m", "base")
	write("a.py", "x = 2 if y < 3 else 1\n")
	write("b_test.go", "package b\n\nfunc f(n int) bool { return n < 1 }\n")
	git("add", ".")
	git("commit", "-q", "-m", "change")

	var out strings.Builder
	if err := run(&out, dir, "HEAD~1", defaultMax, time.Minute); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "nothing to probe") || strings.Contains(got, "trying") {
		t.Errorf("a change with no non-test Go should skip the probe:\n%s", got)
	}
}

func TestFlipTimeoutFollowsTheBaseline(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ baseline, ceiling, want time.Duration }{
		{0, 5 * time.Minute, 30 * time.Second},
		{10 * time.Second, 5 * time.Minute, time.Minute},
		{2 * time.Minute, 5 * time.Minute, 5 * time.Minute},
	} {
		if got := flipTimeout(c.baseline, c.ceiling); got != c.want {
			t.Errorf("flipTimeout(%v, %v) = %v, want %v", c.baseline, c.ceiling, got, c.want)
		}
	}
}

// The diff numbers a file's real lines; a //line directive must not remap them.
func TestFindFlipsIgnoresLineDirectives(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "gen.go")
	src := "package x\n\n//line gen.y:100\nfunc f(n int) bool { return n < 3 }\n"
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := findFlips(p, "gen.go", map[int]bool{4: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].line != 4 {
		t.Errorf("findFlips = %+v, want one flip on line 4", got)
	}
}

func TestParseDiffKeepsNonTestGo(t *testing.T) {
	t.Parallel()
	diff := `diff --git a/a.go b/a.go
--- a/a.go
+++ b/a.go
@@ -3,0 +4,2 @@ func f() {
@@ -9 +11 @@ func g() {
+++ b/a_test.go
@@ -1 +1 @@
+++ b/vendor/v/v.go
@@ -1 +1 @@
+++ b/b.go
@@ -5,2 +5,0 @@
`
	got := parseDiff(diff)
	if len(got) != 2 || got[0].path != "a.go" || got[1].path != "b.go" {
		t.Fatalf("parseDiff = %+v, want a.go and b.go", got)
	}
	for _, l := range []int{4, 5, 11} {
		if !got[0].lines[l] {
			t.Errorf("a.go line %d not marked changed: %v", l, got[0].lines)
		}
	}
	if len(got[0].lines) != 3 || len(got[1].lines) != 0 {
		t.Errorf("lines = %v and %v; a pure deletion adds none", got[0].lines, got[1].lines)
	}
}
