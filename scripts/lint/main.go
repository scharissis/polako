// Command lint runs the two static checks go vet doesn't: staticcheck, and
// deadcode, which finds functions no shipped binary ever reaches. Both run at
// pinned versions through the go command, so neither enters go.mod and the
// module stays stdlib-only. scripts/check.sh, check.ps1 and CI run it.
//
// Run it from the repo root: `go run ./scripts/lint`. Each tool runs once per
// GOOS the release builds, and an unused function counts only if every GOOS
// that builds its file finds it unused, so a helper only a _windows.go file
// calls passes on Linux.
//
// deadcode runs without tests as roots, on purpose: a function only a test
// calls is code the product never runs, kept alive by a test that pins it.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/build"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

const (
	staticcheckPkg = "honnef.co/go/tools/cmd/staticcheck@v0.8.2"
	deadcodePkg    = "golang.org/x/tools/cmd/deadcode@v0.54.0"
)

type target struct{ goos, goarch string }

func (t target) String() string { return t.goos + "/" + t.goarch }

// releaseTargets is one target per GOOS release.yml builds. Each tool only
// sees the files a target's build includes, so each GOOS gets its own run.
// No file here is tagged by arch, so one arch per GOOS is enough.
// TestReleaseTargets holds this list to release.yml.
var releaseTargets = []target{{"linux", "amd64"}, {"darwin", "arm64"}, {"windows", "amd64"}}

// allowlist is dead code kept on purpose: "path: Func" (deadcode's name,
// "Type.Method" for a method) to the reason it stays. An entry that matches
// nothing fails the check, so the list can't outlive what it excuses.
var allowlist = map[string]string{}

func main() {
	if len(os.Args) > 1 {
		fmt.Fprintln(os.Stderr, "lint: takes no arguments; run `go run ./scripts/lint` from the repo root.")
		os.Exit(2)
	}
	dir, err := os.MkdirTemp("", "polako-lint-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "lint:", err)
		os.Exit(1)
	}
	failed := false
	for _, run := range []func() error{
		func() error { return runStaticcheck(dir) },
		func() error { return runDeadcode(dir, os.Stdout) },
	} {
		if err := run(); err != nil {
			fmt.Fprintln(os.Stderr, "lint:", err)
			failed = true
		}
	}
	os.RemoveAll(dir)
	if failed {
		os.Exit(1)
	}
}

// install builds pkg for this machine into dir, returning the binary's path.
// Both tools run once per release GOOS with GOOS set on the run; `go run`
// with GOOS set would build the tool for that GOOS too, and fail with "exec
// format error".
func install(dir, pkg string) (string, error) {
	cmd := exec.Command("go", "install", pkg)
	cmd.Env = append(hostEnv(), "GOBIN="+dir)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("installing %s failed (%v); check the go command can reach the module proxy", pkg, err)
	}
	name, _, _ := strings.Cut(pkg[strings.LastIndex(pkg, "/")+1:], "@")
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(dir, name), nil
}

// targetEnv is the environment for one release target's run.
func targetEnv(t target) []string {
	return append(hostEnv(), "GOOS="+t.goos, "GOARCH="+t.goarch)
}

// hostEnv is the environment without GOOS and GOARCH, so a tool builds and
// runs for this machine even when the caller's shell is set to cross-compile.
func hostEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GOOS=") || strings.HasPrefix(kv, "GOARCH=") {
			continue
		}
		env = append(env, kv)
	}
	return env
}

// runStaticcheck runs staticcheck once per release GOOS and merges the runs
// with its own -merge, which reports an unused object only if no run used it
// — the same rule unreached applies to deadcode.
func runStaticcheck(dir string) error {
	bin, err := install(dir, staticcheckPkg)
	if err != nil {
		return err
	}
	var runs []string
	for _, t := range releaseTargets {
		path := filepath.Join(dir, "staticcheck-"+t.goos+".bin")
		f, err := os.Create(path)
		if err != nil {
			return err
		}
		cmd := exec.Command(bin, "-f", "binary", "./...")
		cmd.Env = targetEnv(t)
		cmd.Stdout, cmd.Stderr = f, os.Stderr
		err = cmd.Run()
		f.Close()
		// -f binary exits 1 when it found something; an empty file means it
		// never got as far as checking.
		if st, statErr := os.Stat(path); err != nil && (statErr != nil || st.Size() == 0) {
			return fmt.Errorf("staticcheck for %s failed (%v); its output is above", t, err)
		}
		runs = append(runs, path)
	}
	merge := exec.Command(bin, append([]string{"-merge"}, runs...)...)
	merge.Env = hostEnv()
	merge.Stdout, merge.Stderr = os.Stdout, os.Stderr
	if err := merge.Run(); err != nil {
		return fmt.Errorf("staticcheck failed (%v). Fix what it names above; https://staticcheck.dev/docs/checks explains each code", err)
	}
	return nil
}

// runDeadcode runs deadcode once per release GOOS and keeps what no run
// reaches (unreached).
func runDeadcode(dir string, out io.Writer) error {
	bin, err := install(dir, deadcodePkg)
	if err != nil {
		return err
	}
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	reports := map[target][]finding{}
	for _, t := range releaseTargets {
		cmd := exec.Command(bin, "-json", "./...")
		cmd.Env = targetEnv(t)
		var stdout bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("deadcode for %s failed (%v); its output is above", t, err)
		}
		fs, err := parseDeadcode(stdout.Bytes(), root)
		if err != nil {
			return fmt.Errorf("deadcode for %s: %v", t, err)
		}
		reports[t] = fs
	}

	dead, stale := applyAllowlist(unreached(reports, builds), allowlist)
	for _, f := range dead {
		fmt.Fprintf(out, "%s:%d:%d: unreachable func: %s\n", f.file, f.line, f.col, f.name)
	}
	var problems []string
	if n := len(dead); n > 0 {
		problems = append(problems, fmt.Sprintf("deadcode: %d function(s) above that no release build reaches. "+
			"Delete each one and any test that only pins it, move a test-only helper into a _test.go file, "+
			"or add it to allowlist in scripts/lint/main.go with its reason", n))
	}
	for _, k := range stale {
		problems = append(problems, fmt.Sprintf("deadcode: allowlist entry %q matches nothing deadcode found; delete it from scripts/lint/main.go", k))
	}
	if problems != nil {
		return fmt.Errorf("%s", strings.Join(problems, "\nlint: "))
	}
	return nil
}

type finding struct {
	file      string // repo-relative, slash-separated
	line, col int
	name      string
}

// key leaves the line out, so an allowlist entry survives edits above it.
func (f finding) key() string { return f.file + ": " + f.name }

// parseDeadcode reads deadcode -json's package list.
func parseDeadcode(raw []byte, root string) ([]finding, error) {
	var pkgs []struct {
		Funcs []struct {
			Name     string
			Position struct {
				File      string
				Line, Col int
			}
		}
	}
	if err := json.Unmarshal(raw, &pkgs); err != nil {
		return nil, fmt.Errorf("reading its -json output: %v", err)
	}
	var out []finding
	for _, p := range pkgs {
		for _, fn := range p.Funcs {
			file := fn.Position.File
			if filepath.IsAbs(file) {
				if rel, err := filepath.Rel(root, file); err == nil {
					file = rel
				}
			}
			out = append(out, finding{file: filepath.ToSlash(file), line: fn.Position.Line, col: fn.Position.Col, name: fn.Name})
		}
	}
	return out, nil
}

// builds reports whether t's build includes file, by its name and build
// constraints.
func builds(t target, file string) bool {
	ctx := build.Default
	ctx.GOOS, ctx.GOARCH = t.goos, t.goarch
	native := filepath.FromSlash(file)
	ok, err := ctx.MatchFile(filepath.Dir(native), filepath.Base(native))
	// A file deadcode just parsed can't fail to open; if it somehow does,
	// count it as built, so the finding needs that target's report too.
	return err != nil || ok
}

// unreached is what no target reaches: a finding stays only if every target
// whose build includes its file reported it. So a function only a
// _windows.go file calls passes, since the windows run reaches it, and dead
// code inside a _windows.go file still fails, since only windows builds it.
func unreached(reports map[target][]finding, builds func(target, string) bool) []finding {
	found := map[string]finding{}
	by := map[string]map[target]bool{}
	for t, fs := range reports {
		for _, f := range fs {
			k := f.key()
			found[k] = f
			if by[k] == nil {
				by[k] = map[target]bool{}
			}
			by[k][t] = true
		}
	}
	var out []finding
	for k, f := range found {
		dead := true
		for t := range reports {
			if builds(t, f.file) && !by[k][t] {
				dead = false
				break
			}
		}
		if dead {
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].file != out[j].file {
			return out[i].file < out[j].file
		}
		return out[i].line < out[j].line
	})
	return out
}

// applyAllowlist drops allowed findings, and returns the entries that matched
// none, sorted.
func applyAllowlist(fs []finding, allow map[string]string) (kept []finding, stale []string) {
	used := map[string]bool{}
	for _, f := range fs {
		if _, ok := allow[f.key()]; ok {
			used[f.key()] = true
			continue
		}
		kept = append(kept, f)
	}
	for k := range allow {
		if !used[k] {
			stale = append(stale, k)
		}
	}
	sort.Strings(stale)
	return kept, stale
}
