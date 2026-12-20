package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestVerbUsageListsUpdate(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	verbUsage(&b)
	if !strings.Contains(b.String(), "\n  update ") {
		t.Errorf("verbUsage does not list `update`:\n%s", b.String())
	}
}

// The same flags-only contract every other verb's entry point holds to; see
// TestRunStatusRejectsAnArgument in main_test.go for the sibling this mirrors.
func TestRunUpdateRejectsAnArgument(t *testing.T) {
	t.Parallel()
	err := runUpdate(context.Background(), config{}, []string{"12"}, &strings.Builder{}, report{})
	if err == nil || !strings.Contains(err.Error(), "update takes flags only") {
		t.Errorf("err = %v, want a complaint about the argument", err)
	}
}

// --- publishedVersion / parseMarketplaceVersion ---

func TestParseMarketplaceVersion(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		raw     string
		want    string
		wantErr string
	}{{
		name: "the real shape",
		raw:  `{"name":"scharissis","plugins":[{"name":"polako","source":{"source":"github","repo":"scharissis/polako","ref":"polako--v0.23.0"}}]}`,
		want: "0.23.0",
	}, {
		name: "another plugin listed first is ignored",
		raw: `{"plugins":[{"name":"other","source":{"ref":"other--v9.9.9"}},` +
			`{"name":"polako","source":{"ref":"polako--v1.2.3"}}]}`,
		want: "1.2.3",
	}, {
		name:    "no polako entry at all",
		raw:     `{"plugins":[{"name":"other","source":{"ref":"other--v9.9.9"}}]}`,
		wantErr: `no "polako" entry`,
	}, {
		name:    "ref carries no polako--v prefix",
		raw:     `{"plugins":[{"name":"polako","source":{"ref":"v0.23.0"}}]}`,
		wantErr: "is not polako--v<version>",
	}, {
		name:    "ref prefix but not a release",
		raw:     `{"plugins":[{"name":"polako","source":{"ref":"polako--vnope"}}]}`,
		wantErr: "does not name a release",
	}, {
		name:    "not json at all",
		raw:     "not json",
		wantErr: "parsing the marketplace file",
	}} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseMarketplaceVersion([]byte(tc.raw))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want it to mention %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("parseMarketplaceVersion = %q, want %q", got, tc.want)
			}
		})
	}
}

func updateGhCfg(t *testing.T, st *ghState) config {
	t.Helper()
	if st.Repo == "" {
		st.Repo = "example/repo"
	}
	path := filepath.Join(t.TempDir(), "gh-state.json")
	if err := writeGhState(path, st); err != nil {
		t.Fatalf("writing fake gh state: %v", err)
	}
	return config{
		env:         fakeEnv(fakeGhEnv, path),
		dir:         t.TempDir(),
		ghBin:       fakeCLI(t),
		ghRetryWait: time.Millisecond,
	}
}

func TestPublishedVersionReadsTheMarketplaceFile(t *testing.T) {
	t.Parallel()
	cfg := updateGhCfg(t, &ghState{PublishedRef: "polako--v0.24.0"})
	got, err := publishedVersion(context.Background(), cfg)
	if err != nil {
		t.Fatalf("publishedVersion: %v", err)
	}
	if got != "0.24.0" {
		t.Errorf("publishedVersion = %q, want 0.24.0", got)
	}
}

func TestPublishedVersionIsARealErrorOnFailure(t *testing.T) {
	t.Parallel()
	// Empty PublishedRef is the fake's "could not read this" fixture — unlike
	// probeUsage, update's own explicit command must not swallow this.
	cfg := updateGhCfg(t, &ghState{})
	if _, err := publishedVersion(context.Background(), cfg); err == nil {
		t.Fatal("publishedVersion should report a real error, not go silent")
	}
}

func TestPublishedVersionQuietSilentOnFailure(t *testing.T) {
	t.Parallel()
	cfg := updateGhCfg(t, &ghState{})
	if _, ok := publishedVersionQuiet(context.Background(), cfg); ok {
		t.Error("publishedVersionQuiet should stay silent, not error, on a failed read")
	}
}

func TestPublishedVersionQuietReadsTheMarketplaceFile(t *testing.T) {
	t.Parallel()
	cfg := updateGhCfg(t, &ghState{PublishedRef: "polako--v0.24.0"})
	got, ok := publishedVersionQuiet(context.Background(), cfg)
	if !ok || got != "0.24.0" {
		t.Errorf("publishedVersionQuiet = %q, %v, want 0.24.0, true", got, ok)
	}
}

// --- the passive notice ---

func TestUpdateAvailableLine(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                string
		binary, plugin, pub string
		wantLine            bool
	}{
		{name: "both current", binary: "0.23.0", plugin: "0.23.0", pub: "0.23.0"},
		{name: "binary behind", binary: "0.23.0", plugin: "0.24.0", pub: "0.24.0", wantLine: true},
		{name: "plugin behind", binary: "0.24.0", plugin: "0.23.0", pub: "0.24.0", wantLine: true},
		{name: "both behind", binary: "0.23.0", plugin: "0.23.0", pub: "0.24.0", wantLine: true},
		{name: "module v prefix normalizes", binary: "v0.23.0", plugin: "0.23.0", pub: "0.23.0"},
		// A clone build reports a revision, not a release — not staleness,
		// an unreleased binary, the same rule skewComparison applies.
		{name: "unreleased binary", binary: "a1b2c3d4e5f6", plugin: "0.23.0", pub: "0.24.0"},
		{name: "no binary version at all", binary: "", plugin: "0.23.0", pub: "0.24.0"},
		// The plugin not being installed doesn't silence a binary that is
		// itself behind.
		{name: "plugin not installed, binary behind", binary: "0.23.0", plugin: "", pub: "0.24.0", wantLine: true},
		{name: "plugin not installed, binary current", binary: "0.24.0", plugin: "", pub: "0.24.0"},
		{name: "no published version read", binary: "0.23.0", plugin: "0.23.0", pub: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := updateAvailableLine(tc.binary, tc.plugin, tc.pub)
			if (got != "") != tc.wantLine {
				t.Fatalf("updateAvailableLine(%q, %q, %q) = %q, want a line: %v",
					tc.binary, tc.plugin, tc.pub, got, tc.wantLine)
			}
			if !tc.wantLine {
				return
			}
			if !strings.Contains(got, tc.pub) || !strings.Contains(got, tc.binary) {
				t.Errorf("line does not name the published and binary versions: %s", got)
			}
			if !strings.Contains(got, "polako update") {
				t.Errorf("line does not point at `polako update`: %s", got)
			}
		})
	}
}

func TestUpdateAvailableLineNamesPluginNotInstalled(t *testing.T) {
	t.Parallel()
	got := updateAvailableLine("0.23.0", "", "0.24.0")
	if !strings.Contains(got, "plugin not installed") {
		t.Errorf("line = %q, want it to say the plugin is not installed", got)
	}
}

func TestReadPublishedVersionSilentWhenSkillNamesAnotherPlugin(t *testing.T) {
	t.Parallel()
	cfg := updateGhCfg(t, &ghState{PublishedRef: "polako--v0.24.0"})
	cfg.skill = "my-fork:implement-issue"
	if _, ok := readPublishedVersion(context.Background(), cfg); ok {
		t.Error("readPublishedVersion should stay silent when -skill names another plugin")
	}
}

func TestReadPublishedVersionSilentOnAFailedRead(t *testing.T) {
	t.Parallel()
	cfg := updateGhCfg(t, &ghState{})
	cfg.skill = defaultSkill
	if _, ok := readPublishedVersion(context.Background(), cfg); ok {
		t.Error("readPublishedVersion should stay silent, not error, on a failed read")
	}
}

func TestReadPublishedVersionReadsTheSameFilePublishedVersionDoes(t *testing.T) {
	t.Parallel()
	cfg := updateGhCfg(t, &ghState{PublishedRef: "polako--v0.24.0"})
	cfg.skill = defaultSkill
	got, ok := readPublishedVersion(context.Background(), cfg)
	if !ok || got != "0.24.0" {
		t.Errorf("readPublishedVersion = %q, %v, want 0.24.0, true", got, ok)
	}
}

func TestUpdateNoticeLineEndToEnd(t *testing.T) {
	t.Parallel()
	cfg := updateGhCfg(t, &ghState{PublishedRef: "polako--v0.24.0"})
	cfg.skill = defaultSkill
	cfg.pluginVersion = "0.23.0"

	got := updateNoticeLine(context.Background(), "0.23.0", cfg)
	if !strings.Contains(got, "update available: polako 0.24.0 is out (binary 0.23.0, plugin 0.23.0)") {
		t.Errorf("updateNoticeLine = %q, want it to name all three versions", got)
	}
}

func TestUpdateNoticeLineSilentWhenCurrent(t *testing.T) {
	t.Parallel()
	cfg := updateGhCfg(t, &ghState{PublishedRef: "polako--v0.23.0"})
	cfg.skill = defaultSkill
	cfg.pluginVersion = "0.23.0"

	if got := updateNoticeLine(context.Background(), "0.23.0", cfg); got != "" {
		t.Errorf("updateNoticeLine = %q, want silence when both halves are current", got)
	}
}

// --- the plugin half ---

func TestResolvePluginPlanFrom(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		list          string
		wantState     pluginPlanState
		wantVersion   string
		wantID        string
		wantScope     string
		wantMarketkey string
	}{{
		name:          "found, one unambiguous copy",
		list:          `[{"id":"polako@scharissis","version":"0.3.0","scope":"user"}]`,
		wantState:     pluginFound,
		wantVersion:   "0.3.0",
		wantID:        "polako@scharissis",
		wantScope:     "user",
		wantMarketkey: "scharissis",
	}, {
		name:      "not installed",
		list:      `[]`,
		wantState: pluginNotInstalled,
	}, {
		name: "ambiguous — two marketplaces agreeing on a version",
		list: `[{"id":"polako@scharissis","version":"0.6.1","scope":"user"},
		        {"id":"polako@a-mirror","version":"0.6.1","scope":"user"}]`,
		wantState:   pluginAmbiguous,
		wantVersion: "0.6.1",
	}, {
		// A --plugin-dir load: session-scope, replacing the installed copy for
		// this session alone. "session" isn't a --scope `plugin update` takes,
		// and its marketplace half ("inline" here) isn't a real marketplace —
		// nothing for update to run `plugin marketplace update` against.
		name:        "a --plugin-dir session load",
		list:        `[{"id":"polako@inline","version":"0.6.1","scope":"session"}]`,
		wantState:   pluginSessionLoad,
		wantVersion: "0.6.1",
		wantID:      "polako@inline",
		wantScope:   "session",
	}} {
		t.Run(tc.name, func(t *testing.T) {
			got := resolvePluginPlanFrom([]byte(tc.list), pluginName)
			if got.state != tc.wantState {
				t.Errorf("state = %v, want %v", got.state, tc.wantState)
			}
			if got.version != tc.wantVersion || got.id != tc.wantID || got.scope != tc.wantScope {
				t.Errorf("got %+v, want version=%q id=%q scope=%q", got, tc.wantVersion, tc.wantID, tc.wantScope)
			}
			if got.marketplace != tc.wantMarketkey {
				t.Errorf("marketplace = %q, want %q", got.marketplace, tc.wantMarketkey)
			}
		})
	}
}

func TestPluginHalf(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		plan       pluginPlan
		published  string
		wantAction bool
		want       []string
	}{{
		name:      "hand-installed skill",
		plan:      pluginPlan{state: pluginNotConfigured, skill: skillDir},
		published: "0.24.0",
		want:      []string{skillDir, "hand-copied"},
	}, {
		name:      "not installed",
		plan:      pluginPlan{state: pluginNotInstalled},
		published: "0.24.0",
		want:      []string{"marketplace add", "plugin install"},
	}, {
		name:      "ambiguous",
		plan:      pluginPlan{state: pluginAmbiguous, version: "0.23.0"},
		published: "0.24.0",
		want:      []string{"0.23.0", "more than one"},
	}, {
		name:      "a --plugin-dir session load",
		plan:      pluginPlan{state: pluginSessionLoad, version: "0.6.1", id: "polako@inline", scope: "session"},
		published: "0.24.0",
		want:      []string{"polako@inline", "--plugin-dir", "leaves alone"},
	}, {
		name:      "found and current",
		plan:      pluginPlan{state: pluginFound, version: "0.24.0"},
		published: "0.24.0",
		want:      []string{"0.24.0", "up to date"},
	}, {
		name:       "found and behind",
		plan:       pluginPlan{state: pluginFound, version: "0.23.0", id: "polako@scharissis", scope: "user", marketplace: "scharissis"},
		published:  "0.24.0",
		wantAction: true,
		want: []string{"0.23.0", "0.24.0", "claude plugin marketplace update scharissis",
			"claude plugin update polako@scharissis --scope user"},
	}} {
		t.Run(tc.name, func(t *testing.T) {
			h := pluginHalf(tc.plan, tc.published)
			line, action := halfLines(h), h.action
			if action != tc.wantAction {
				t.Errorf("action = %v, want %v (line: %s)", action, tc.wantAction, line)
			}
			for _, want := range tc.want {
				if !strings.Contains(line, want) {
					t.Errorf("line %q does not contain %q", line, want)
				}
			}
		})
	}
}

// halfLines is a row's words as one string — the planned row, its detail
// and the finished row — for tests that only care what it names.
func halfLines(h updateHalf) string {
	return strings.Join(append(append([]string{h.text}, h.detail...), append([]string{h.doneText}, h.doneDetail...)...), "\n")
}

// --- the binary half ---

// A go-installed binary's module version, and a release's -ldflags stamp,
// both carry the "v" prefix (a Go module version always does; release.yml
// stamps the `vX.Y.Z` tag verbatim) — but publishedVersion's own answer is
// already stripped (releaseVersion, inside parseMarketplaceVersion). Without
// this normalization binaryHalf's `current == published` never matches
// even when they name the same release: exactly the bug the high-level
// review of this branch (PLAN.md) caught, since every other test here
// hand-builds binaryPlan.current without the prefix.
func TestNormalizeBuildVersion(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		tier buildTier
		v    string
		want string
	}{
		{name: "module version keeps the v stripped", tier: tierModule, v: "v0.23.0", want: "0.23.0"},
		{name: "stamped release keeps the v stripped", tier: tierStamped, v: "v0.23.0", want: "0.23.0"},
		{name: "vcs revision is untouched", tier: tierVCS, v: "a1b2c3d4e5f6", want: "a1b2c3d4e5f6"},
		{name: "unknown tier is untouched", tier: tierUnknown, v: "", want: ""},
		{name: "a pseudo-version doesn't parse as a release, so it passes through",
			tier: tierModule, v: "v0.23.1-0.20240101120000-abcdef123456", want: "v0.23.1-0.20240101120000-abcdef123456"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeBuildVersion(tc.tier, tc.v); got != tc.want {
				t.Errorf("normalizeBuildVersion(%v, %q) = %q, want %q", tc.tier, tc.v, got, tc.want)
			}
		})
	}
}

func TestBinaryHalf(t *testing.T) {
	t.Parallel()
	cfg := config{dir: t.TempDir(), goBin: fakeCLI(t)}
	setFakeEnv(&cfg, fakeGoEnv, "1")

	for _, tc := range []struct {
		name       string
		plan       binaryPlan
		published  string
		wantAction bool
		want       []string
	}{{
		name:      "module, current",
		plan:      binaryPlan{tier: tierModule, current: "0.24.0"},
		published: "0.24.0",
		want:      []string{"0.24.0", "up to date"},
	}, {
		name:       "module, behind",
		plan:       binaryPlan{tier: tierModule, current: "0.23.0"},
		published:  "0.24.0",
		wantAction: true,
		want:       []string{"0.23.0", "0.24.0", "go install " + updateModulePath + "@v0.24.0"},
	}, {
		name:      "stamped, current",
		plan:      binaryPlan{tier: tierStamped, current: "0.24.0"},
		published: "0.24.0",
		want:      []string{"0.24.0", "up to date"},
	}, {
		name:       "stamped, behind",
		plan:       binaryPlan{tier: tierStamped, current: "0.23.0"},
		published:  "0.24.0",
		wantAction: true,
		want:       []string{"0.23.0", "0.24.0", releaseAssetName("0.24.0")},
	}, {
		name:      "vcs build",
		plan:      binaryPlan{tier: tierVCS, current: "a1b2c3d4e5f6"},
		published: "0.24.0",
		want:      []string{"a1b2c3d4e5f6", "yours to rebuild"},
	}, {
		name:      "unknown build",
		plan:      binaryPlan{tier: tierUnknown},
		published: "0.24.0",
		want:      []string{"carries no version", "go install " + updateModulePath + "@v0.24.0"},
	}} {
		t.Run(tc.name, func(t *testing.T) {
			h := binaryHalf(context.Background(), cfg, tc.plan, tc.published)
			line, action := halfLines(h), h.action
			if action != tc.wantAction {
				t.Errorf("action = %v, want %v (line: %s)", action, tc.wantAction, line)
			}
			for _, want := range tc.want {
				if !strings.Contains(line, want) {
					t.Errorf("line %q does not contain %q", line, want)
				}
			}
		})
	}
}

func TestGoInstallDirPrefersGOBINOverGOPATH(t *testing.T) {
	t.Parallel()
	cfg := config{dir: t.TempDir(), goBin: fakeCLI(t)}
	setFakeEnv(&cfg, fakeGoEnv, "1")
	setFakeEnv(&cfg, fakeGoGOBINEnv, "/gobin")
	setFakeEnv(&cfg, fakeGoGOPATHEnv, "/gopath")

	got, err := goInstallDir(context.Background(), cfg)
	if err != nil {
		t.Fatalf("goInstallDir: %v", err)
	}
	if got != "/gobin" {
		t.Errorf("goInstallDir = %q, want GOBIN to win", got)
	}
}

func TestGoInstallDirFallsBackToGOPATHBin(t *testing.T) {
	t.Parallel()
	cfg := config{dir: t.TempDir(), goBin: fakeCLI(t)}
	setFakeEnv(&cfg, fakeGoEnv, "1")
	setFakeEnv(&cfg, fakeGoGOPATHEnv, "/gopath")

	got, err := goInstallDir(context.Background(), cfg)
	if err != nil {
		t.Fatalf("goInstallDir: %v", err)
	}
	if want := filepath.Join("/gopath", "bin"); got != want {
		t.Errorf("goInstallDir = %q, want %q", got, want)
	}
}

func TestGoInstallWarningSilentWhenRunningFromTheInstallDir(t *testing.T) {
	t.Parallel()
	// resolveBinaryPlan hands goInstallWarning an already-EvalSymlinks'd exe
	// (t.TempDir() itself can be a symlink, e.g. macOS's /var -> /private/var),
	// so the fixture resolves it too rather than assuming it's already clean.
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := config{dir: t.TempDir(), goBin: fakeCLI(t)}
	setFakeEnv(&cfg, fakeGoEnv, "1")
	setFakeEnv(&cfg, fakeGoGOBINEnv, dir)

	exe := filepath.Join(dir, exeBaseName())
	if got := goInstallWarning(context.Background(), cfg, exe); got != "" {
		t.Errorf("goInstallWarning = %q, want silence when exe is already under GOBIN", got)
	}
}

func TestGoInstallWarningNamesBothDirsWhenTheyDiffer(t *testing.T) {
	t.Parallel()
	running, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	installDir := t.TempDir()
	cfg := config{dir: t.TempDir(), goBin: fakeCLI(t)}
	setFakeEnv(&cfg, fakeGoEnv, "1")
	setFakeEnv(&cfg, fakeGoGOBINEnv, installDir)

	exe := filepath.Join(running, exeBaseName())
	got := goInstallWarning(context.Background(), cfg, exe)
	if !strings.Contains(got, running) || !strings.Contains(got, installDir) {
		t.Errorf("goInstallWarning = %q, want it to name both %s and %s", got, running, installDir)
	}
}

func TestGoInstallWarningSilentWithNoExe(t *testing.T) {
	t.Parallel()
	cfg := config{dir: t.TempDir(), goBin: fakeCLI(t)}
	setFakeEnv(&cfg, fakeGoEnv, "1")
	setFakeEnv(&cfg, fakeGoGOBINEnv, t.TempDir())

	if got := goInstallWarning(context.Background(), cfg, ""); got != "" {
		t.Errorf("goInstallWarning = %q, want silence with no known exe path", got)
	}
}

// --- applyStampedBinary / swapBinary (ticket 4) ---

// exeBaseName is the running-binary name applyStampedBinary and swapBinary
// tests write their fake "exe" as — real on every OS the suite runs on, so
// swapBinary's Windows-only rename-aside branch is exercised for real on the
// Windows CI runner rather than only on the OSes that happen to develop it.
func exeBaseName() string {
	if runtime.GOOS == "windows" {
		return "polako.exe"
	}
	return "polako"
}

func stampedGhCfg(t *testing.T, release *fakeRelease) config {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gh-state.json")
	if err := writeGhState(path, &ghState{Repo: "example/repo", Release: release}); err != nil {
		t.Fatalf("writing fake gh state: %v", err)
	}
	return config{dir: t.TempDir(), env: fakeEnv(fakeGhEnv, path), ghBin: fakeCLI(t)}
}

func TestChecksumFor(t *testing.T) {
	t.Parallel()
	raw := []byte("aaaa11  polako_v0.24.0_linux_amd64\nbbbb22 *polako_v0.24.0_darwin_arm64\n")
	if got, err := checksumFor(raw, "polako_v0.24.0_linux_amd64"); err != nil || got != "aaaa11" {
		t.Errorf("checksumFor(linux) = %q, %v, want aaaa11, nil", got, err)
	}
	// The "*" binary-mode marker sha256sum prefixes the name with is stripped.
	if got, err := checksumFor(raw, "polako_v0.24.0_darwin_arm64"); err != nil || got != "bbbb22" {
		t.Errorf("checksumFor(darwin) = %q, %v, want bbbb22, nil", got, err)
	}
	if _, err := checksumFor(raw, "polako_v0.24.0_windows_amd64.exe"); err == nil {
		t.Error("checksumFor should error on an asset with no entry")
	}
}

func TestApplyStampedBinaryReplacesTheRunningBinary(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	exe := filepath.Join(dir, exeBaseName())
	if err := os.WriteFile(exe, []byte("old binary"), 0o755); err != nil {
		t.Fatalf("seeding the running binary: %v", err)
	}
	asset := releaseAssetName("0.24.0")
	content := []byte("new binary content")
	cfg := stampedGhCfg(t, &fakeRelease{Assets: map[string][]byte{asset: content}})

	if err := applyStampedBinary(context.Background(), cfg, "0.24.0", exe); err != nil {
		t.Fatalf("applyStampedBinary: %v", err)
	}
	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatalf("reading the swapped binary: %v", err)
	}
	if !bytes.Equal(got, content) {
		t.Errorf("exe content = %q, want %q", got, content)
	}
	if runtime.GOOS != "windows" {
		// Windows mostly ignores POSIX mode bits; the ".old" dance below
		// covers what actually matters on that OS.
		info, err := os.Stat(exe)
		if err != nil {
			t.Fatalf("stat: %v", err)
		}
		if info.Mode().Perm() != 0o755 {
			t.Errorf("exe mode = %v, want 0755 (copied from the old binary)", info.Mode().Perm())
		}
	}
}

func TestApplyStampedBinaryRefusesOnChecksumMismatch(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	exe := filepath.Join(dir, exeBaseName())
	original := []byte("old binary")
	if err := os.WriteFile(exe, original, 0o755); err != nil {
		t.Fatalf("seeding the running binary: %v", err)
	}
	asset := releaseAssetName("0.24.0")
	cfg := stampedGhCfg(t, &fakeRelease{
		Assets:      map[string][]byte{asset: []byte("new binary")},
		BadChecksum: asset,
	})

	err := applyStampedBinary(context.Background(), cfg, "0.24.0", exe)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("err = %v, want a checksum mismatch", err)
	}
	got, readErr := os.ReadFile(exe)
	if readErr != nil || !bytes.Equal(got, original) {
		t.Errorf("exe = %q, %v, want the original binary untouched", got, readErr)
	}
}

func TestApplyStampedBinaryRefusesWithNoChecksumsFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	exe := filepath.Join(dir, exeBaseName())
	original := []byte("old binary")
	if err := os.WriteFile(exe, original, 0o755); err != nil {
		t.Fatalf("seeding the running binary: %v", err)
	}
	asset := releaseAssetName("0.24.0")
	cfg := stampedGhCfg(t, &fakeRelease{
		Assets:      map[string][]byte{asset: []byte("new binary")},
		NoChecksums: true,
	})

	err := applyStampedBinary(context.Background(), cfg, "0.24.0", exe)
	if err == nil || !strings.Contains(err.Error(), "checksums.txt") {
		t.Fatalf("err = %v, want it to name the missing checksums.txt", err)
	}
	got, readErr := os.ReadFile(exe)
	if readErr != nil || !bytes.Equal(got, original) {
		t.Errorf("exe = %q, %v, want the original binary untouched", got, readErr)
	}
}

func TestApplyStampedBinaryRefusesWithNoExePath(t *testing.T) {
	t.Parallel()
	cfg := stampedGhCfg(t, &fakeRelease{})
	err := applyStampedBinary(context.Background(), cfg, "0.24.0", "")
	if err == nil || !strings.Contains(err.Error(), releaseAssetName("0.24.0")) {
		t.Fatalf("err = %v, want it to name the asset to download by hand", err)
	}
}

func TestSwapBinaryReplacesTheRunningBinary(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	exe := filepath.Join(dir, exeBaseName())
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	newBinary := filepath.Join(dir, "new")
	if err := os.WriteFile(newBinary, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := swapBinary(newBinary, exe); err != nil {
		t.Fatalf("swapBinary: %v", err)
	}
	got, err := os.ReadFile(exe)
	if err != nil || string(got) != "new" {
		t.Errorf("exe = %q, %v, want \"new\"", got, err)
	}

	old := exe + ".old"
	if runtime.GOOS == "windows" {
		// The whole reason this dance exists: Windows can't rename over its
		// own loader's open file, so the original is left here for
		// removeStaleOldBinary to clean up on the next `update`.
		oldContent, err := os.ReadFile(old)
		if err != nil || string(oldContent) != "old" {
			t.Errorf("exe.old = %q, %v, want \"old\" left behind", oldContent, err)
		}
	} else if _, err := os.Stat(old); err == nil {
		t.Error("swapBinary left a .old file on a non-Windows OS")
	}
}

func TestSwapBinaryRestoresTheOriginalIfTheSecondRenameFails(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "windows" {
		t.Skip("only Windows renames the running binary aside before the swap")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, exeBaseName())
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A newBinary that doesn't exist makes the second rename fail, the same
	// as a transient lock or permission error would — after the first rename
	// (exe -> exe.old) has already gone through.
	missing := filepath.Join(dir, "does-not-exist")

	err := swapBinary(missing, exe)
	if err == nil {
		t.Fatal("swapBinary should have failed on the second rename")
	}
	if !strings.Contains(err.Error(), "the original binary was put back") {
		t.Errorf("err = %v, want it to say the original was restored", err)
	}
	got, readErr := os.ReadFile(exe)
	if readErr != nil || string(got) != "old" {
		t.Errorf("exe = %q, %v, want the original binary restored to its own name", got, readErr)
	}
	if _, statErr := os.Stat(exe + ".old"); statErr == nil {
		t.Error("exe.old should have been renamed back, not left behind")
	}
}

func TestRemoveStaleOldBinary(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "windows" {
		t.Skip("the .old dance only exists on Windows")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "polako.exe")
	old := exe + ".old"
	if err := os.WriteFile(old, []byte("stale"), 0o755); err != nil {
		t.Fatal(err)
	}
	removeStaleOldBinary(exe)
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("stale .old file was not removed (stat err = %v)", err)
	}
}

func TestRemoveStaleOldBinaryNoOpWithNothingThere(t *testing.T) {
	t.Parallel()
	// Best-effort: no .old file, and no exe path known at all, are both the
	// common case, not an error — nothing here should panic either way.
	removeStaleOldBinary(filepath.Join(t.TempDir(), "polako.exe"))
	removeStaleOldBinary("")
}

// --- applyUpdate orchestration ---

// applyUpdateCfg is the config every applyUpdate test runs under: fake claude
// and go binaries, their handshake on config.env, and the test's own ui.
func applyUpdateCfg(t *testing.T) config {
	t.Helper()
	return config{
		dir:       t.TempDir(),
		ui:        testUI(t),
		claudeBin: fakeCLI(t),
		goBin:     fakeCLI(t),
		env:       fakeEnv(fakeClaudeEnv, "stream", fakeGoEnv, "1"),
	}
}

func TestApplyUpdateChecksWithoutWriting(t *testing.T) {
	t.Parallel()
	cfg := applyUpdateCfg(t)
	argsOf := watchClaudeArgs(t, &cfg)

	plugin := pluginPlan{state: pluginFound, version: "0.23.0", id: "polako@scharissis", scope: "user", marketplace: "scharissis"}
	binary := binaryPlan{tier: tierModule, current: "0.23.0"}

	var out strings.Builder
	if err := applyUpdate(context.Background(), cfg, true, "0.24.0", plugin, binary, &out, report{}); err != nil {
		t.Fatalf("applyUpdate: %v", err)
	}
	for _, want := range []string{
		"Plugin  0.23.0, can update to 0.24.0\n  claude plugin marketplace update scharissis\n",
		"Binary  0.23.0, can update to 0.24.0\n  go install " + updateModulePath + "@v0.24.0\n",
		"Next: run `polako update` to update both",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("-check output lacks %q:\n%s", want, out.String())
		}
	}
	for _, args := range argsOf() {
		if strings.HasPrefix(args, "plugin marketplace update") || strings.HasPrefix(args, "plugin update") ||
			strings.HasPrefix(args, "install ") {
			t.Errorf("-check ran a write: %q", args)
		}
	}
}

func TestApplyUpdateRunsBothHalvesWhenBehind(t *testing.T) {
	t.Parallel()
	cfg := applyUpdateCfg(t)
	argsOf := watchClaudeArgs(t, &cfg)

	plugin := pluginPlan{state: pluginFound, version: "0.23.0", id: "polako@scharissis", scope: "user", marketplace: "scharissis"}
	binary := binaryPlan{tier: tierModule, current: "0.23.0"}

	var out strings.Builder
	if err := applyUpdate(context.Background(), cfg, false, "0.24.0", plugin, binary, &out, report{}); err != nil {
		t.Fatalf("applyUpdate: %v", err)
	}

	var sawMarketplaceUpdate, sawPluginUpdate, sawGoInstall bool
	for _, args := range argsOf() {
		switch {
		case strings.HasPrefix(args, "plugin marketplace update scharissis"):
			sawMarketplaceUpdate = true
		case strings.HasPrefix(args, "plugin update polako@scharissis --scope user"):
			sawPluginUpdate = true
		case strings.HasPrefix(args, "install "+updateModulePath+"@v0.24.0"):
			sawGoInstall = true
		}
	}
	if !sawMarketplaceUpdate {
		t.Error("did not run `claude plugin marketplace update`")
	}
	if !sawPluginUpdate {
		t.Error("did not run `claude plugin update`")
	}
	if !sawGoInstall {
		t.Error("did not run `go install`")
	}
}

func TestApplyUpdateRunsStampedBinaryWhenBehind(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	exe := filepath.Join(dir, exeBaseName())
	if err := os.WriteFile(exe, []byte("old binary"), 0o755); err != nil {
		t.Fatalf("seeding the running binary: %v", err)
	}
	asset := releaseAssetName("0.24.0")
	content := []byte("new binary content")
	cfg := stampedGhCfg(t, &fakeRelease{Assets: map[string][]byte{asset: content}})

	plugin := pluginPlan{state: pluginFound, version: "0.24.0"} // already current — only the binary half moves
	binary := binaryPlan{tier: tierStamped, current: "0.23.0", exe: exe}

	var out strings.Builder
	if err := applyUpdate(context.Background(), cfg, false, "0.24.0", plugin, binary, &out, report{}); err != nil {
		t.Fatalf("applyUpdate: %v", err)
	}
	got, err := os.ReadFile(exe)
	if err != nil || !bytes.Equal(got, content) {
		t.Errorf("exe = %q, %v, want the downloaded release content", got, err)
	}
}

func TestApplyUpdateRemovesAStaleOldBinaryOnARealRun(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "windows" {
		t.Skip("the .old dance only exists on Windows")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "polako.exe")
	old := exe + ".old"
	if err := os.WriteFile(old, []byte("stale"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("current"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := applyUpdateCfg(t)

	plugin := pluginPlan{state: pluginFound, version: "0.24.0"}
	binary := binaryPlan{tier: tierStamped, current: "0.24.0", exe: exe} // already current — nothing else to run

	var out strings.Builder
	if err := applyUpdate(context.Background(), cfg, false, "0.24.0", plugin, binary, &out, report{}); err != nil {
		t.Fatalf("applyUpdate: %v", err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("stale .old file was not cleared by a real run (stat err = %v)", err)
	}
}

// A ".old" beside a go-installed or VCS-tier binary was never swapBinary's
// own — only tierStamped ever calls it — so it's not this verb's to delete.
func TestApplyUpdateLeavesAnOldFileAloneForANonStampedTier(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "windows" {
		t.Skip("the .old dance only exists on Windows")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "polako.exe")
	old := exe + ".old"
	if err := os.WriteFile(old, []byte("somebody else's file"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("current"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := applyUpdateCfg(t)

	plugin := pluginPlan{state: pluginFound, version: "0.24.0"}
	binary := binaryPlan{tier: tierModule, current: "0.24.0", exe: exe}

	var out strings.Builder
	if err := applyUpdate(context.Background(), cfg, false, "0.24.0", plugin, binary, &out, report{}); err != nil {
		t.Fatalf("applyUpdate: %v", err)
	}
	if _, err := os.Stat(old); err != nil {
		t.Errorf("a module-tier update removed a .old file it never created: %v", err)
	}
}

func TestApplyUpdateLeavesAStaleOldBinaryUnderCheck(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "windows" {
		t.Skip("the .old dance only exists on Windows")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "polako.exe")
	old := exe + ".old"
	if err := os.WriteFile(old, []byte("stale"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("current"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := applyUpdateCfg(t)

	plugin := pluginPlan{state: pluginFound, version: "0.24.0"}
	binary := binaryPlan{tier: tierStamped, current: "0.24.0", exe: exe}

	var out strings.Builder
	if err := applyUpdate(context.Background(), cfg, true, "0.24.0", plugin, binary, &out, report{}); err != nil {
		t.Fatalf("applyUpdate: %v", err)
	}
	if _, err := os.Stat(old); err != nil {
		t.Errorf("-check removed the stale .old file, but -check must not write anything: %v", err)
	}
}

// --- runUpdate end to end ---
//
// Exercises the full wiring — flags, updateConfig, publishedVersion,
// resolvePluginPlan — through the fake gh and claude CLIs. The binary half
// is left unasserted here: resolveBinaryPlan reads this test binary's own
// real build info (go test -c never produces a module- or stamped-tier
// build), so what it reports depends on the environment the suite runs in,
// not on anything this test controls — the module-tier branch itself is
// covered above, directly, by TestApplyUpdateRunsBothHalvesWhenBehind.
func runUpdateCfg(t *testing.T, published, installedPluginVersion string) (seed config, args []string, argsOf func() []string) {
	t.Helper()
	bin := fakeCLI(t)

	ghPath := filepath.Join(t.TempDir(), "gh-state.json")
	if err := writeGhState(ghPath, &ghState{Repo: "example/repo", PublishedRef: "polako--v" + published}); err != nil {
		t.Fatalf("writing fake gh state: %v", err)
	}
	seed = config{
		ui: testUI(t),
		env: fakeEnv(fakeClaudeEnv, "stream", fakePluginEnv, installedPluginVersion,
			fakeGoEnv, "1", fakeGhEnv, ghPath),
	}
	argsOf = watchClaudeArgs(t, &seed)

	return seed, []string{"-claude", bin, "-gh", bin}, argsOf
}

func TestRunUpdateEndToEndRunsThePlanWhenBehind(t *testing.T) {
	t.Parallel()
	seed, args, argsOf := runUpdateCfg(t, "0.24.0", "0.23.0")

	var out strings.Builder
	if err := runUpdate(context.Background(), seed, args, &out, report{}); err != nil {
		t.Fatalf("runUpdate: %v", err)
	}
	for _, want := range []string{
		"polako 0.24.0 is the newest release\n",
		"Plugin  updated 0.23.0 → 0.24.0\n",
		"Next: restart Claude Code, or run /reload-plugins, to load the new plugin\n",
		"What's new since 0.23.0: " + changelogURL("0.24.0"),
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "claude plugin update") {
		t.Errorf("a real run printed the commands it ran, which only -check lists:\n%s", out.String())
	}
	var sawMarketplaceUpdate, sawPluginUpdate bool
	for _, a := range argsOf() {
		if strings.HasPrefix(a, "plugin marketplace update scharissis") {
			sawMarketplaceUpdate = true
		}
		if strings.HasPrefix(a, "plugin update polako@scharissis --scope user") {
			sawPluginUpdate = true
		}
	}
	if !sawMarketplaceUpdate || !sawPluginUpdate {
		t.Errorf("did not run both plugin commands: %v", argsOf())
	}
}

func TestRunUpdateEndToEndCheckRunsNothing(t *testing.T) {
	t.Parallel()
	seed, args, argsOf := runUpdateCfg(t, "0.24.0", "0.23.0")
	args = append(args, "-check")

	var out strings.Builder
	if err := runUpdate(context.Background(), seed, args, &out, report{}); err != nil {
		t.Fatalf("runUpdate: %v", err)
	}
	if !strings.Contains(out.String(), "Plugin  0.23.0, can update to 0.24.0") {
		t.Errorf("-check does not show the plugin behind: %s", out.String())
	}
	for _, a := range argsOf() {
		if strings.HasPrefix(a, "plugin marketplace update") || strings.HasPrefix(a, "plugin update") {
			t.Errorf("-check ran a write: %q", a)
		}
	}
}

func TestRunUpdateEndToEndBothCurrentRunsNothing(t *testing.T) {
	t.Parallel()
	seed, args, argsOf := runUpdateCfg(t, "0.23.0", "0.23.0")

	var out strings.Builder
	if err := runUpdate(context.Background(), seed, args, &out, report{}); err != nil {
		t.Fatalf("runUpdate: %v", err)
	}
	if !strings.Contains(out.String(), "Plugin  0.23.0, up to date") {
		t.Errorf("plan does not say the plugin is current: %s", out.String())
	}
	for _, a := range argsOf() {
		if strings.HasPrefix(a, "plugin marketplace update") || strings.HasPrefix(a, "plugin update") {
			t.Errorf("already current: ran a write: %q", a)
		}
	}
}

func TestApplyUpdateRunsNothingWhenAlreadyCurrent(t *testing.T) {
	t.Parallel()
	cfg := applyUpdateCfg(t)
	argsOf := watchClaudeArgs(t, &cfg)

	plugin := pluginPlan{state: pluginFound, version: "0.24.0", id: "polako@scharissis", scope: "user", marketplace: "scharissis"}
	binary := binaryPlan{tier: tierModule, current: "0.24.0"}

	var out strings.Builder
	if err := applyUpdate(context.Background(), cfg, false, "0.24.0", plugin, binary, &out, report{}); err != nil {
		t.Fatalf("applyUpdate: %v", err)
	}
	if got := argsOf(); len(got) != 0 {
		t.Errorf("already current: expected no calls, got %v", got)
	}
}
