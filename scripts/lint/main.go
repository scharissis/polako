// Command lint runs the two static checks go vet doesn't: staticcheck, and
// deadcode, which finds functions no shipped binary ever reaches. Both run at
// pinned versions through the go command, so neither enters go.mod and the
// module stays stdlib-only. scripts/check.sh, check.ps1 and CI run it.
//
// Run it from the repo root: `go run ./scripts/lint`. Each tool runs once per
// GOOS the release builds, and an unused function counts only if every GOOS
// that builds its file finds it unused (internal/deadcode), so a helper only
// a _windows.go file calls passes on Linux.
//
// deadcode runs without tests as roots, on purpose: a function only a test
// calls is code the product never runs, kept alive by a test that pins it.
// Its pin is internal/deadcode's, which `polako health` runs too.
package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/scharissis/polako/internal/deadcode"
)

const staticcheckPkg = "honnef.co/go/tools/cmd/staticcheck@v0.8.2"

// allowlist is dead code kept on purpose: "path: Func" (deadcode's name,
// "Type.Method" for a method) to the reason it stays. An entry that matches
// nothing fails the check, so the list can't outlive what it excuses.
var allowlist = map[string]string{
	"cmd/polako/findingmarker.go: parseFindingMarker": "holds review-health to its marker until health's ledger reads it (issue #1142)",
	"cmd/polako/findingmarker.go: healthFooterNext":   "parseFindingMarker's helper (issue #1142)",
	"cmd/polako/footer.go: parseHealthFooter":         "holds review-health to its footer until health's ledger reads it (issue #1142)",
}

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
func targetEnv(t deadcode.Target) []string {
	return append(hostEnv(), "GOOS="+t.GOOS, "GOARCH="+t.GOARCH)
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
// — the same rule deadcode.Unreached applies.
func runStaticcheck(dir string) error {
	bin, err := install(dir, staticcheckPkg)
	if err != nil {
		return err
	}
	var runs []string
	for _, t := range deadcode.Targets {
		path := filepath.Join(dir, "staticcheck-"+t.GOOS+".bin")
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
// reaches (deadcode.Unreached).
func runDeadcode(dir string, out io.Writer) error {
	bin, err := install(dir, deadcode.Pkg)
	if err != nil {
		return err
	}
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	reports := map[deadcode.Target][]deadcode.Finding{}
	for _, t := range deadcode.Targets {
		cmd := exec.Command(bin, "-json", "./...")
		cmd.Env = targetEnv(t)
		var stdout bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("deadcode for %s failed (%v); its output is above", t, err)
		}
		fs, err := deadcode.Parse(stdout.Bytes(), root)
		if err != nil {
			return fmt.Errorf("deadcode for %s: %v", t, err)
		}
		reports[t] = fs
	}

	dead, stale := applyAllowlist(deadcode.Unreached(reports, deadcode.Builds(root)), allowlist)
	for _, f := range dead {
		fmt.Fprintf(out, "%s:%d:%d: unreachable func: %s\n", f.File, f.Line, f.Col, f.Name)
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
