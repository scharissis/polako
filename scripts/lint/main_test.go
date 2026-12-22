package main

import (
	"os"
	"slices"
	"strings"
	"testing"
)

var (
	linux   = target{"linux", "amd64"}
	windows = target{"windows", "amd64"}
)

// Each file's build: shared.go everywhere, win.go only on windows.
func fakeBuilds(t target, file string) bool {
	return file != "cmd/polako/win.go" || t == windows
}

func names(fs []finding) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.name)
	}
	return out
}

func TestUnreached(t *testing.T) {
	shared := func(name string) finding { return finding{file: "cmd/polako/shared.go", line: 1, name: name} }
	win := finding{file: "cmd/polako/win.go", line: 1, name: "winOnly"}
	reports := map[target][]finding{
		// onlyWindowsCalls is reached from win.go, so only linux reports it.
		linux:   {shared("onlyWindowsCalls"), shared("deadEverywhere")},
		windows: {shared("deadEverywhere"), win},
	}
	got := names(unreached(reports, fakeBuilds))
	want := []string{"deadEverywhere", "winOnly"}
	if !slices.Equal(got, want) {
		t.Errorf("unreached = %v, want %v: a function one build reaches passes, and dead code in a tagged file still fails", got, want)
	}
}

func TestApplyAllowlist(t *testing.T) {
	fs := []finding{{file: "a.go", line: 3, name: "kept"}, {file: "a.go", line: 9, name: "dead"}}
	kept, stale := applyAllowlist(fs, map[string]string{"a.go: kept": "why", "b.go: gone": "why"})
	if got := names(kept); !slices.Equal(got, []string{"dead"}) {
		t.Errorf("kept = %v, want [dead]", got)
	}
	if !slices.Equal(stale, []string{"b.go: gone"}) {
		t.Errorf("stale = %v, want the entry that matched nothing", stale)
	}
}

func TestParseDeadcode(t *testing.T) {
	raw := []byte(`[{"Name":"main","Path":"x/cmd/polako","Funcs":[
		{"Name":"T.m","Position":{"File":"cmd/polako/a.go","Line":7,"Col":2}}]}]`)
	fs, err := parseDeadcode(raw, "/repo")
	if err != nil {
		t.Fatal(err)
	}
	if len(fs) != 1 || fs[0] != (finding{file: "cmd/polako/a.go", line: 7, col: 2, name: "T.m"}) {
		t.Errorf("parseDeadcode = %+v", fs)
	}
	for _, empty := range []string{"[]", "null"} {
		if fs, err := parseDeadcode([]byte(empty), "/repo"); err != nil || len(fs) != 0 {
			t.Errorf("parseDeadcode(%s) = %v, %v; want nothing found", empty, fs, err)
		}
	}
	if _, err := parseDeadcode([]byte("deadcode: oops"), "/repo"); err == nil {
		t.Error("output that isn't JSON must be an error, not a clean run")
	}
}

// A GOOS release.yml builds but this list lacks would let that GOOS's
// tagged files go unchecked.
func TestReleaseTargets(t *testing.T) {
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
		if !slices.ContainsFunc(releaseTargets, func(t target) bool { return t.goos == g }) {
			t.Errorf("release.yml builds %s, but releaseTargets has no %s target", g, g)
		}
	}
	for _, rt := range releaseTargets {
		if !slices.Contains(built, rt.String()) {
			t.Errorf("releaseTargets has %s, which release.yml doesn't build", rt)
		}
	}
}

func TestBuildsReadsConstraints(t *testing.T) {
	// Real files in this repo, read the way deadcode's paths name them.
	cases := []struct {
		file string
		t    target
		want bool
	}{
		{"../../cmd/polako/ui_windows.go", windows, true},
		{"../../cmd/polako/ui_windows.go", linux, false},
		{"../../cmd/polako/ui_notwindows.go", linux, true},
		{"../../cmd/polako/ui_notwindows.go", windows, false},
		{"../../cmd/polako/queuelock_flock.go", target{"darwin", "arm64"}, true},
	}
	for _, c := range cases {
		if got := builds(c.t, c.file); got != c.want {
			t.Errorf("builds(%s, %s) = %v, want %v", c.t, c.file, got, c.want)
		}
	}
}
