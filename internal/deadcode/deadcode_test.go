package deadcode

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var (
	linux   = Target{"linux", "amd64"}
	windows = Target{"windows", "amd64"}
)

// Each file's build: shared.go everywhere, win.go only on windows.
func fakeBuilds(t Target, file string) bool {
	return file != "cmd/polako/win.go" || t == windows
}

func names(fs []Finding) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Name)
	}
	return out
}

func TestUnreached(t *testing.T) {
	shared := func(name string) Finding { return Finding{File: "cmd/polako/shared.go", Line: 1, Name: name} }
	win := Finding{File: "cmd/polako/win.go", Line: 1, Name: "winOnly"}
	reports := map[Target][]Finding{
		// onlyWindowsCalls is reached from win.go, so only linux reports it.
		linux:   {shared("onlyWindowsCalls"), shared("deadEverywhere")},
		windows: {shared("deadEverywhere"), win},
	}
	got := names(Unreached(reports, fakeBuilds))
	want := []string{"deadEverywhere", "winOnly"}
	if !slices.Equal(got, want) {
		t.Errorf("Unreached = %v, want %v: a function one build reaches passes, and dead code in a tagged file still counts", got, want)
	}
}

func TestParse(t *testing.T) {
	// Native absolute paths: /repo has no drive letter, so on Windows it
	// isn't absolute and Parse rightly leaves it alone.
	root := t.TempDir()
	inside := filepath.Join(root, "cmd", "polako", "a.go")
	outside := filepath.Join(t.TempDir(), "b.go")
	raw := fmt.Appendf(nil, `[{"Name":"main","Path":"x/cmd/polako","Funcs":[
		{"Name":"T.m","Position":{"File":%s,"Line":7,"Col":2}},
		{"Name":"out","Position":{"File":%s,"Line":1,"Col":1}}]}]`, quote(t, inside), quote(t, outside))
	fs, err := Parse(raw, root)
	if err != nil {
		t.Fatal(err)
	}
	want := []Finding{
		{File: "cmd/polako/a.go", Line: 7, Col: 2, Name: "T.m", Pkg: "x/cmd/polako", PkgName: "main"},
		{File: filepath.ToSlash(outside), Line: 1, Col: 1, Name: "out", Pkg: "x/cmd/polako", PkgName: "main"},
	}
	if !slices.Equal(fs, want) {
		t.Errorf("Parse = %+v\nwant %+v", fs, want)
	}
	for _, empty := range []string{"[]", "null"} {
		if fs, err := Parse([]byte(empty), "/repo"); err != nil || len(fs) != 0 {
			t.Errorf("Parse(%s) = %v, %v; want nothing found", empty, fs, err)
		}
	}
	if _, err := Parse([]byte("deadcode: oops"), "/repo"); err == nil {
		t.Error("output that isn't JSON must be an error, not a clean run")
	}
}

// quote JSON-encodes s, so a Windows path's backslashes survive.
func quote(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestVersion(t *testing.T) {
	if v := Version(); !strings.HasPrefix(v, "v") || strings.Contains(Pkg, "@latest") {
		t.Errorf("Pkg %q must pin a version, got %q", Pkg, v)
	}
}

// A GOOS release.yml builds but this list lacks would let that GOOS's
// tagged files go unchecked.
func TestTargets(t *testing.T) {
	raw, err := os.ReadFile("../../.github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	var built []string
	for _, line := range strings.Split(string(raw), "\n") {
		_, rest, ok := strings.Cut(line, "for target in ")
		if !ok {
			continue
		}
		list, _, _ := strings.Cut(rest, ";")
		built = strings.Fields(list)
		break
	}
	if built == nil {
		t.Fatal("no `for target in` line in release.yml; update this test to find the release targets")
	}
	var goos []string
	for _, b := range built {
		g, _, _ := strings.Cut(b, "/")
		if !slices.Contains(goos, g) {
			goos = append(goos, g)
		}
	}
	for _, g := range goos {
		if !slices.ContainsFunc(Targets, func(t Target) bool { return t.GOOS == g }) {
			t.Errorf("release.yml builds %s, but Targets has no %s target", g, g)
		}
	}
	for _, rt := range Targets {
		if !slices.Contains(built, rt.String()) {
			t.Errorf("Targets has %s, which release.yml doesn't build", rt)
		}
	}
}

func TestBuildsReadsConstraints(t *testing.T) {
	// Real files in this repo, named relative to its root.
	builds := Builds("../..")
	cases := []struct {
		file string
		t    Target
		want bool
	}{
		{"cmd/polako/ui_windows.go", windows, true},
		{"cmd/polako/ui_windows.go", linux, false},
		{"cmd/polako/ui_notwindows.go", linux, true},
		{"cmd/polako/ui_notwindows.go", windows, false},
		{"cmd/polako/queuelock_flock.go", Target{"darwin", "arm64"}, true},
	}
	for _, c := range cases {
		if got := builds(c.t, c.file); got != c.want {
			t.Errorf("builds(%s, %s) = %v, want %v", c.t, c.file, got, c.want)
		}
	}
}
