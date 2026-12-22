package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/scharissis/polako/internal/deadcode"
)

// fakeDeadcodeEnv names a fixture directory. With it set, fake `go install`
// puts the fake CLI in GOBIN as deadcode, and that deadcode answers each run
// from <goos>.json or <goos>-test.json there, or fails with <goos>[-test].err
// on stderr. An install-fails file there makes the install fail.
const fakeDeadcodeEnv = "POLAKO_FAKE_DEADCODE"

func fakeInstallDeadcode(dir string, args []string) int {
	cwd, _ := os.Getwd()
	logLine(filepath.Join(dir, "install.log"), fmt.Sprintf("%s %s/%s %s", strings.Join(args, " "), os.Getenv("GOOS"), os.Getenv("GOARCH"), cwd))
	if _, err := os.Stat(filepath.Join(dir, "install-fails")); err == nil {
		fmt.Fprintln(os.Stderr, "go: golang.org/x/tools@v0.54.0 requires go >= 1.26 (running go 1.25; GOTOOLCHAIN=local)")
		return 1
	}
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake go:", err)
		return 1
	}
	dst := filepath.Join(os.Getenv("GOBIN"), "deadcode")
	if runtime.GOOS == "windows" {
		dst += ".exe"
	}
	if os.Link(self, dst) == nil {
		return 0
	}
	body, err := os.ReadFile(self)
	if err == nil {
		err = os.WriteFile(dst, body, 0o755)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake go:", err)
		return 1
	}
	return 0
}

func fakeDeadcode(dir string, args []string) int {
	name := os.Getenv("GOOS")
	if slices.Contains(args, "-test") {
		name += "-test"
	}
	cwd, _ := os.Getwd()
	logLine(filepath.Join(dir, "runs.log"), name+" "+strings.Join(args, " ")+" "+cwd)
	if msg, err := os.ReadFile(filepath.Join(dir, name+".err")); err == nil {
		os.Stderr.Write(msg)
		return 1
	}
	body, err := os.ReadFile(filepath.Join(dir, name+".json"))
	if err != nil {
		body = []byte("[]")
	}
	os.Stdout.Write(body)
	return 0
}

func logLine(path, line string) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, line)
}

// dcFunc is one function a fake deadcode run reports.
type dcFunc struct{ pkg, name, file string }

var (
	dcUnused       = dcFunc{"main", "unused", "main.go"}
	dcTestOnly     = dcFunc{"main", "testOnly", "main.go"}
	dcWindowsCalls = dcFunc{"main", "windowsCalls", "main.go"}
	dcOnWindows    = dcFunc{"main", "deadOnWindows", "win_windows.go"}
	dcLibExported  = dcFunc{"example.com/m/lib", "Exported", "lib/lib.go"}
	dcLibHelper    = dcFunc{"example.com/m/lib", "helper", "lib/lib.go"}
	dcInternal     = dcFunc{"example.com/m/internal/x", "Exported", "internal/x/x.go"}
)

// deadcodeRepo is a module with a file for every dcFunc, so the build
// constraints deadcode.Builds reads are real.
func deadcodeRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{
		"go.mod":          "module example.com/m\n\ngo 1.26\n",
		"main.go":         "package main\n",
		"win_windows.go":  "package main\n",
		"lib/lib.go":      "package lib\n",
		"internal/x/x.go": "package x\n",
	} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return dir
}

// answer writes what the fake reports for one GOOS, with -test or without.
func answer(t *testing.T, fixtures, repo, goos string, test bool, fns ...dcFunc) {
	t.Helper()
	type fn struct {
		Name     string
		Position struct {
			File      string
			Line, Col int
		}
	}
	type pkg struct {
		Name, Path string
		Funcs      []fn
	}
	byPath := map[string]*pkg{}
	var pkgs []*pkg
	for i, f := range fns {
		path, name := f.pkg, filepath.Base(f.pkg)
		if f.pkg == "main" {
			path = "example.com/m"
		}
		p := byPath[path]
		if p == nil {
			p = &pkg{Name: name, Path: path}
			byPath[path] = p
			pkgs = append(pkgs, p)
		}
		var x fn
		x.Name = f.name
		x.Position.File = filepath.Join(repo, filepath.FromSlash(f.file))
		x.Position.Line, x.Position.Col = 3+i, 6
		p.Funcs = append(p.Funcs, x)
	}
	body, err := json.Marshal(pkgs)
	if err != nil {
		t.Fatal(err)
	}
	name := goos
	if test {
		name += "-test"
	}
	if err := os.WriteFile(filepath.Join(fixtures, name+".json"), body, 0o644); err != nil {
		t.Fatal(err)
	}
}

// fail makes one GOOS's run exit 1 with msg on stderr.
func fail(t *testing.T, fixtures, goos string, test bool, msg string) {
	t.Helper()
	name := goos
	if test {
		name += "-test"
	}
	if err := os.WriteFile(filepath.Join(fixtures, name+".err"), []byte(msg+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// deadcodeConfig points a config at repo with the fakes wired in.
func deadcodeConfig(t *testing.T, repo string) (config, string) {
	t.Helper()
	fixtures := t.TempDir()
	cfg := config{dir: repo, goBin: fakeCLI(t)}
	setFakeEnv(&cfg, fakeGoEnv, "1", fakeDeadcodeEnv, fixtures)
	return cfg, fixtures
}

// found spells findings as "file name", for comparing.
func found(fs []deadcode.Finding) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.File+" "+f.Name)
	}
	return out
}

// The repo every case below starts from: on linux and darwin windowsCalls
// is unreached, since only win_windows.go calls it; on windows
// deadOnWindows is, in the file only windows builds. testOnly is reached
// only with -test.
func answerTheUsualRepo(t *testing.T, fixtures, repo string) {
	t.Helper()
	for _, goos := range []string{"linux", "darwin"} {
		answer(t, fixtures, repo, goos, true, dcUnused, dcWindowsCalls, dcLibExported, dcLibHelper, dcInternal)
		answer(t, fixtures, repo, goos, false, dcUnused, dcTestOnly, dcWindowsCalls, dcLibExported, dcLibHelper, dcInternal)
	}
	answer(t, fixtures, repo, "windows", true, dcUnused, dcOnWindows, dcLibExported, dcLibHelper, dcInternal)
	answer(t, fixtures, repo, "windows", false, dcUnused, dcTestOnly, dcOnWindows, dcLibExported, dcLibHelper, dcInternal)
}

func TestHealthDeadcodeSortsWhatItFinds(t *testing.T) {
	t.Parallel()
	repo := deadcodeRepo(t)
	cfg, fixtures := deadcodeConfig(t, repo)
	answerTheUsualRepo(t, fixtures, repo)

	h := readHealthDeadcode(context.Background(), cfg)
	if h.skip != "" {
		t.Fatalf("skipped: %s", h.skip)
	}
	// Left out: windowsCalls (windows reaches it), and all of lib, a public
	// package: Exported may be API, and helper may be what Exported calls.
	wantDead := []string{"internal/x/x.go Exported", "main.go unused", "win_windows.go deadOnWindows"}
	if got := found(h.dead); !slices.Equal(got, wantDead) {
		t.Errorf("nothing reaches:\n got %v\nwant %v", got, wantDead)
	}
	if got, want := found(h.testOnly), []string{"main.go testOnly"}; !slices.Equal(got, want) {
		t.Errorf("only tests reach:\n got %v\nwant %v", got, want)
	}
	if got, want := h.line(), "Dead code: 3 functions nothing reaches, 1 function only tests reach (deadcode "+
		deadcode.Version()+", linux, darwin and windows)"; got != want {
		t.Errorf("line:\n got %q\nwant %q", got, want)
	}
	file := h.file()
	for _, want := range []string{
		"## Nothing reaches these\n\n### internal/x/x.go\n\n- `Exported` at line",
		"### win_windows.go\n\n- `deadOnWindows` at line",
		"## Only tests reach these\n\nA test calls each one, but nothing the product runs does.\n\n### main.go\n\n- `testOnly` at line",
	} {
		if !strings.Contains(file, want) {
			t.Errorf("file lacks %q:\n%s", want, file)
		}
	}
	for _, unwanted := range []string{"windowsCalls", "lib/lib.go", repo} {
		if strings.Contains(file, unwanted) {
			t.Errorf("file holds %q:\n%s", unwanted, file)
		}
	}

	// Installed once, for this machine, from outside the repo; then each
	// GOOS run twice in the repo.
	install, _ := os.ReadFile(filepath.Join(fixtures, "install.log"))
	if want := "install " + deadcode.Pkg + " " + runtime.GOOS + "/" + runtime.GOARCH + " "; !strings.HasPrefix(string(install), want) ||
		strings.Count(string(install), "\n") != 1 || strings.Contains(string(install), repo) {
		t.Errorf("install: %q, want one %q outside %s", install, want, repo)
	}
	runs, _ := os.ReadFile(filepath.Join(fixtures, "runs.log"))
	for _, goos := range []string{"linux", "darwin", "windows"} {
		for _, want := range []string{goos + "-test -json -test ./... ", goos + " -json ./... "} {
			if strings.Count(string(runs), want) != 1 {
				t.Errorf("runs lack one %q:\n%s", want, runs)
			}
		}
	}
	realRepo, _ := filepath.EvalSymlinks(repo)
	for _, line := range strings.Split(strings.TrimSpace(string(runs)), "\n") {
		cwd := line[strings.LastIndex(line, " ")+1:]
		if real, _ := filepath.EvalSymlinks(cwd); real != realRepo {
			t.Errorf("a run ran in %s, not the repo: %q", cwd, line)
		}
	}
}

// A library with no main package: the plain runs refuse, so test-only code
// can't be told apart, and what the -test runs miss is still dead.
func TestHealthDeadcodeWithNoMainPackage(t *testing.T) {
	t.Parallel()
	repo := deadcodeRepo(t)
	cfg, fixtures := deadcodeConfig(t, repo)
	for _, goos := range []string{"linux", "darwin", "windows"} {
		answer(t, fixtures, repo, goos, true, dcLibHelper, dcLibExported, dcInternal)
		fail(t, fixtures, goos, false, "deadcode: no main packages")
	}
	h := readHealthDeadcode(context.Background(), cfg)
	if h.skip != "" || !h.noMain {
		t.Fatalf("skip %q, noMain %v; want the -test half only", h.skip, h.noMain)
	}
	if got, want := found(h.dead), []string{"internal/x/x.go Exported"}; !slices.Equal(got, want) || h.testOnly != nil {
		t.Errorf("dead %v, test-only %v; want %v and none", got, found(h.testOnly), want)
	}
	if want := "Dead code: 1 function nothing reaches; there's no main package, so code only tests reach can't be told apart"; h.line() != want {
		t.Errorf("line:\n got %q\nwant %q", h.line(), want)
	}
	if !strings.Contains(h.file(), "Not traced: the repo has no main package") {
		t.Errorf("file doesn't say the test-only half wasn't traced:\n%s", h.file())
	}
}

// Each way it can't run is one line naming why, and nothing handed on.
func TestHealthDeadcodeSkipReasons(t *testing.T) {
	t.Parallel()
	notGo := t.TempDir()
	noGo, _ := deadcodeConfig(t, notGo)

	broken := deadcodeRepo(t)
	brokenCfg, brokenFix := deadcodeConfig(t, broken)
	for _, goos := range []string{"linux", "darwin", "windows"} {
		fail(t, brokenFix, goos, true, "deadcode: main.go:1:1: expected 'package', found 'EOF'")
	}

	offline := deadcodeRepo(t)
	offlineCfg, offlineFix := deadcodeConfig(t, offline)
	if err := os.WriteFile(filepath.Join(offlineFix, "install-fails"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	nothing := deadcodeRepo(t)
	nothingCfg, nothingFix := deadcodeConfig(t, nothing)
	for _, goos := range []string{"linux", "darwin", "windows"} {
		fail(t, nothingFix, goos, true, "deadcode: no main packages")
	}

	for name, tc := range map[string]struct {
		cfg  config
		want string
	}{
		"not go": {noGo, "Dead code: skipped — no go.mod in -dir, and this lens reads Go only"},
		"won't install": {offlineCfg, "Dead code: skipped — couldn't install deadcode " + deadcode.Version() +
			" (go: golang.org/x/tools@v0.54.0 requires go >= 1.26 (running go 1.25; GOTOOLCHAIN=local)); it needs the module proxy and Go 1.26 or newer"},
		"won't run":       {brokenCfg, "Dead code: skipped — deadcode failed for linux/amd64 (deadcode: main.go:1:1: expected 'package', found 'EOF')"},
		"nothing to root": {nothingCfg, "Dead code: skipped — no main package and no tests, so nothing counts as reached"},
	} {
		h := readHealthDeadcode(context.Background(), tc.cfg)
		if got := h.line(); got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", name, got, tc.want)
		}
		if p, _ := writeHealthDeadcode(tc.cfg, h); p != "" {
			t.Errorf("%s: handed the run %q with nothing to read", name, p)
		}
	}
}

// A repo that doesn't build for one GOOS still gets the others' findings,
// and the line and file name the one left out.
func TestHealthDeadcodeLeavesOutAGOOSThatFails(t *testing.T) {
	t.Parallel()
	repo := deadcodeRepo(t)
	cfg, fixtures := deadcodeConfig(t, repo)
	answerTheUsualRepo(t, fixtures, repo)
	fail(t, fixtures, "windows", false, "deadcode: packages contain errors")

	h := readHealthDeadcode(context.Background(), cfg)
	if h.skip != "" {
		t.Fatalf("skipped: %s", h.skip)
	}
	// With windows out, nothing sees win_windows.go: its caller's callee
	// shows up, and its own dead function doesn't.
	if got, want := found(h.dead), []string{"internal/x/x.go Exported", "main.go unused", "main.go windowsCalls"}; !slices.Equal(got, want) {
		t.Errorf("nothing reaches:\n got %v\nwant %v", got, want)
	}
	if want := "only tests reach (deadcode " + deadcode.Version() + ", linux and darwin); windows didn't build, so its runs were left out"; !strings.HasSuffix(h.line(), want) {
		t.Errorf("line %q, want it to end %q", h.line(), want)
	}
	if !strings.Contains(h.file(), "windows didn't build, so a function only its files call may be listed") {
		t.Errorf("file doesn't name the GOOS left out:\n%s", h.file())
	}
}

// A clean repo hands nothing: the line says so and the prompt stays short.
func TestHealthDeadcodeNoneFound(t *testing.T) {
	t.Parallel()
	repo := deadcodeRepo(t)
	cfg, _ := deadcodeConfig(t, repo)
	h := readHealthDeadcode(context.Background(), cfg)
	if h.hand() || !strings.HasPrefix(h.line(), "Dead code: 0 functions nothing reaches, 0 functions only tests reach") {
		t.Errorf("hand %v, line %q; want nothing handed", h.hand(), h.line())
	}
}

func TestHealthDeadcodeFileCapsTheList(t *testing.T) {
	t.Parallel()
	var h healthDeadcode
	for i := range deadcodeListed + 3 {
		h.dead = append(h.dead, deadcode.Finding{File: "a.go", Line: i + 1, Name: fmt.Sprintf("f%d", i)})
	}
	file := h.file()
	if !strings.Contains(file, "\n3 more not listed.\n") || strings.Contains(file, fmt.Sprintf("`f%d`", deadcodeListed)) {
		t.Errorf("want %d listed and the rest counted:\n%s", deadcodeListed, file)
	}
}

// End to end: the run is handed the file fifth, behind a `""` for the
// history this checkout has none of, and the file is gone after.
func TestHealthRunHandsTheRunItsDeadCode(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := healthRunConfig(t, &ghState{Labels: []string{proposedLabel}}, "healthdeadcode")
	cfg.dir = deadcodeRepo(t)
	cfg.goBin = fakeCLI(t)
	fixtures := t.TempDir()
	setFakeEnv(&cfg, fakeGoEnv, "1", fakeDeadcodeEnv, fixtures)
	answerTheUsualRepo(t, fixtures, cfg.dir)
	opt := healthOptions{maxIssues: 10}
	cfg.maxIssues = opt.maxIssues
	if err := healthRun(context.Background(), cfg, opt, io.Discard); err != nil {
		t.Fatalf("healthRun: %v", err)
	}
	said := buf.String()
	for _, want := range []string{
		"Dead code: 3 functions nothing reaches, 1 function only tests reach",
		"handed: ## Nothing reaches these",
		"handed: - `testOnly` at line",
	} {
		if !strings.Contains(said, want) {
			t.Errorf("narration lacks %q:\n%s", want, said)
		}
	}
	if strings.Index(said, "Dead code: 3") > strings.Index(said, "Running ") {
		t.Errorf("the dead-code line should come before the run starts:\n%s", said)
	}
	if _, err := os.Stat(filepath.Join(cfg.dir, healthDeadcodePath)); !os.IsNotExist(err) {
		t.Errorf("the dead-code file outlived the run (err %v)", err)
	}
}

// A dry run names the file in the invocation but writes nothing.
func TestHealthDryRunNamesTheDeadcodeFile(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, _, _ := healthTestConfig(t, &ghState{})
	cfg.dir = deadcodeRepo(t)
	cfg.goBin = fakeCLI(t)
	fixtures := t.TempDir()
	setFakeEnv(&cfg, fakeGoEnv, "1", fakeDeadcodeEnv, fixtures)
	answerTheUsualRepo(t, fixtures, cfg.dir)
	var out strings.Builder
	if err := healthDryRun(context.Background(), cfg, healthOptions{maxIssues: 4, dryRun: true}, true, &out); err != nil {
		t.Fatal(err)
	}
	if want := `'/polako:review-health "" "" 4 "" ` + healthDeadcodePath + `'`; !strings.Contains(out.String(), want) {
		t.Errorf("invocation lacks %q:\n%s", want, out.String())
	}
	if _, err := os.Stat(filepath.Join(cfg.dir, healthDeadcodePath)); !os.IsNotExist(err) {
		t.Errorf("a dry run wrote the dead-code file (err %v)", err)
	}
}

// Issue #1045: health and check.sh run the same deadcode. scripts/lint
// takes the pin from internal/deadcode rather than spelling its own, and
// check.sh runs scripts/lint.
func TestHealthDeadcodePinIsCheckShs(t *testing.T) {
	t.Parallel()
	if !strings.Contains(readRepoFile(t, "scripts/check.sh"), "go run ./scripts/lint") {
		t.Error("scripts/check.sh no longer runs scripts/lint; pin health's deadcode to whatever check.sh runs now")
	}
	var lint string
	for _, name := range []string{"scripts/lint/main.go", "scripts/lint/findings.go"} {
		lint += readRepoFile(t, name)
	}
	if !strings.Contains(lint, "install(dir, deadcode.Pkg)") {
		t.Error("scripts/lint no longer installs deadcode.Pkg, so check.sh and health can run different deadcode versions")
	}
	if strings.Contains(lint, "x/tools/cmd/deadcode@") {
		t.Error("scripts/lint spells its own deadcode version; take internal/deadcode's Pkg, which health runs")
	}
}
