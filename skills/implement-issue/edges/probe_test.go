package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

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
