package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// installPlugin makes a plugin folder the way Claude Code's cache lays one
// out, one per version, and returns it.
func installPlugin(t *testing.T, version string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), version)
	if err := os.MkdirAll(filepath.Join(dir, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude-plugin", "plugin.json"), []byte(`{"name":"polako"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// pluginList is a `plugin list --json` reply with polako installed once.
func pluginList(t *testing.T, version, dir string) string {
	t.Helper()
	b, err := json.Marshal([]map[string]any{
		{"id": "some-other-plugin@elsewhere", "version": "9.9.9", "scope": "user", "installPath": "/elsewhere"},
		{"id": "polako@scharissis", "version": version, "scope": "user", "enabled": true, "installPath": dir},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// runArgs is the argv of each skill or fix run, leaving out the probes
// preflight makes on the same binary.
func runArgs(argv []string) []string {
	var runs []string
	for _, a := range argv {
		if strings.Contains(a, "stream-json") {
			runs = append(runs, a)
		}
	}
	return runs
}

// The plugin is updated after a shift starts. Every later run of that shift —
// fresh, resumed, a fix on an open PR, a resumed design — still loads the
// folder it started with, and says so in its record.
func TestAShiftKeepsThePluginVersionItStartedWith(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, mode string
		issue      fakeIssue
		runs       int
		second     string // in the last run's argv, so the case tests the run it names
	}{
		{name: "a fix run", mode: "implementthenrebase", issue: fakeIssue{Open: true}, runs: 2, second: "merge conflicts"},
		{name: "a resume", mode: "crashthenships", issue: fakeIssue{Open: true}, runs: 2, second: "--resume"},
		{name: "a design run", mode: "design", issue: fakeIssue{Open: true, Labels: []string{designLabel}, WasAsked: true},
			runs: 1, second: defaultDesignSkill},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, checkout := upstream(t)
			cfg, _ := drainConfig(t, tc.mode, &ghState{
				Issues: map[string]*fakeIssue{"1": &tc.issue},
				Labels: []string{designLabel, awaitingAnswerLabel},
			})
			cfg.dir, cfg.retries = checkout, 2
			records := t.TempDir()
			cfg.rec = newRecorder(records)
			started := installPlugin(t, "0.3.0")
			setFakeEnv(&cfg, fakePluginListEnv, pluginList(t, "0.3.0", started))
			args := watchClaudeArgs(t, &cfg)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := preflightShared(ctx, &cfg, nil); err != nil {
				t.Fatalf("preflight: %v", err)
			}
			setFakeEnv(&cfg, fakePluginListEnv, pluginList(t, "0.4.0", installPlugin(t, "0.4.0")))

			if err := drain(ctx, cfg); err != nil {
				t.Fatalf("drain: %v", err)
			}
			runs := runArgs(args())
			if len(runs) != tc.runs || !strings.Contains(runs[len(runs)-1], tc.second) {
				t.Fatalf("got %d runs, want %d with %q in the last:\n%s", len(runs), tc.runs, tc.second, strings.Join(runs, "\n"))
			}
			for i, r := range runs {
				if !strings.Contains(r, "--plugin-dir "+started+" ") {
					t.Errorf("run %d doesn't load the version the shift started with:\n%s", i+1, r)
				}
			}
			recorded := 0
			for _, line := range readRecords(t, records, cfg.repo) {
				var rec runRecord
				if err := json.Unmarshal([]byte(line), &rec); err != nil {
					t.Fatal(err)
				}
				if rec.Reason == "" {
					continue // the issue's own record
				}
				recorded++
				if rec.PluginVersion != "0.3.0" {
					t.Errorf("a run's record says plugin %q, want 0.3.0", rec.PluginVersion)
				}
			}
			if recorded != tc.runs {
				t.Errorf("%d run records, want %d", recorded, tc.runs)
			}
		})
	}
}

// -remote moves the prompt off argv, and a resume adds a flag before it.
// Neither may lose the folder.
func TestBuildArgsLoadsThePinnedPluginOnEveryShape(t *testing.T) {
	t.Parallel()
	for _, remote := range []bool{false, true} {
		for _, resume := range []string{"", "sess-1"} {
			cfg := config{tools: "Read", remote: remote}
			before := buildArgs(cfg, "p", resume)
			cfg.plugin = &pluginPin{dir: "/cache/polako/0.3.0"}
			got := strings.Join(buildArgs(cfg, "p", resume), " ")
			if !strings.Contains(got, "--plugin-dir /cache/polako/0.3.0 --allowedTools") {
				t.Errorf("remote %v, resume %q: no --plugin-dir in %s", remote, resume, got)
			}
			cfg.plugin.gone.Store(true)
			if after := buildArgs(cfg, "p", resume); !slices.Equal(after, before) {
				t.Errorf("remote %v, resume %q: a deleted folder should leave today's arguments, got %v", remote, resume, after)
			}
		}
	}
}

// Claude Code deletes an old version some days after an update. The runs
// after that load the installed plugin, the shift says so once, and their
// records claim no version. The folder coming back changes nothing.
func TestAShiftWhosePluginFolderIsDeletedWarnsOnce(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg := fakeClaudeConfig(t, "stream")
	dir := installPlugin(t, "0.3.0")
	cfg.pluginVersion = "0.3.0"
	cfg.plugin = newPluginPin(installedPlugin{ID: "polako@scharissis", Version: "0.3.0", Scope: "user", InstallPath: dir})
	args := watchClaudeArgs(t, &cfg)
	run := func() string {
		t.Helper()
		rep, err := runClaude(context.Background(), cfg, 7, "", reasonImplement, 0)
		if err != nil {
			t.Fatal(err)
		}
		return newRunRecord(cfg, runContext{issue: 7}, rep).PluginVersion
	}
	versions := []string{run()}
	moved := dir + ".gone"
	if err := os.Rename(dir, moved); err != nil {
		t.Fatal(err)
	}
	versions = append(versions, run(), run())
	if err := os.Rename(moved, dir); err != nil {
		t.Fatal(err)
	}
	versions = append(versions, run())

	if want := []string{"0.3.0", "", "", ""}; !slices.Equal(versions, want) {
		t.Errorf("recorded versions %q, want %q", versions, want)
	}
	for i, a := range runArgs(args()) {
		if got := strings.Contains(a, "--plugin-dir"); got != (i == 0) {
			t.Errorf("run %d: --plugin-dir passed = %v:\n%s", i+1, got, a)
		}
	}
	if n := strings.Count(buf.String(), "The plugin version this shift started with (0.3.0) has been deleted"); n != 1 {
		t.Errorf("warned %d times, want once:\n%s", n, buf.String())
	}
}

// With no one copy to name, a shift's arguments are what they were before
// there was a pin.
func TestNoPluginPinWithoutOneInstalledCopy(t *testing.T) {
	t.Parallel()
	entry := func(id, scope, dir string) string {
		b, err := json.Marshal(map[string]string{"id": id, "version": "0.3.0", "scope": scope, "installPath": dir})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	dir := installPlugin(t, "0.3.0")
	one := entry("polako@scharissis", "user", dir)
	for _, tc := range []struct {
		name, skill, list string
		pinned            bool
	}{
		{name: "one copy", skill: defaultSkill, list: "[" + one + "]", pinned: true},
		{name: "a disabled copy beside it", skill: defaultSkill, pinned: true,
			list: `[{"id":"polako@fork","version":"0.1.0","scope":"user","enabled":false,"installPath":"/elsewhere"},` + one + "]"},
		{name: "a hand-copied skill", skill: "implement-issue", list: "[" + one + "]"},
		{name: "two copies that agree", skill: defaultSkill, list: "[" + one + "," + entry("polako@fork", "user", dir) + "]"},
		{name: "one plugin at two scopes", skill: defaultSkill, list: "[" + one + "," + entry("polako@scharissis", "project", dir) + "]"},
		{name: "a session copy", skill: defaultSkill, list: "[" + one + "," + entry("polako@inline", "session", dir) + "]"},
		{name: "no installPath", skill: defaultSkill, list: `[{"id":"polako@scharissis","version":"0.3.0","scope":"user"}]`},
		{name: "a folder with no manifest", skill: defaultSkill, list: "[" + entry("polako@scharissis", "user", t.TempDir()) + "]"},
		{name: "a folder that isn't there", skill: defaultSkill,
			list: "[" + entry("polako@scharissis", "user", filepath.Join(t.TempDir(), "0.3.0")) + "]"},
		{name: "no list at all", skill: defaultSkill},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := fakeClaudeConfig(t, "stream")
			cfg.skill = tc.skill
			today := buildArgs(cfg, "p", "")
			setFakeEnv(&cfg, fakePluginListEnv, tc.list)
			cfg.plugin = newPluginPin(loadedPlugin(context.Background(), cfg))
			if pinned := !slices.Equal(buildArgs(cfg, "p", ""), today); pinned != tc.pinned {
				t.Errorf("pinned = %v, want %v", pinned, tc.pinned)
			}
		})
	}
}

func TestDryRunPrintsThePinnedPlugin(t *testing.T) {
	t.Parallel()
	cfg, _ := drainConfig(t, "stream", &ghState{Issues: map[string]*fakeIssue{"1": {Open: true}}})
	dir := installPlugin(t, "0.3.0")
	cfg.plugin = &pluginPin{dir: dir}
	var out strings.Builder
	if err := dryRun(context.Background(), cfg, &out); err != nil {
		t.Fatal(err)
	}
	if want := "--plugin-dir " + shellQuote(dir) + " "; !strings.Contains(out.String(), want) {
		t.Errorf("dry run lacks %q:\n%s", want, out.String())
	}
}
