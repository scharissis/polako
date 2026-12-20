package main

import (
	"os/exec"
	"strings"
	"time"
)

// builtFiles asks the go command which files it compiles in dir. A file it
// leaves out — foo_windows.go on a Mac, a cgo file with no C compiler, a tag
// GOFLAGS doesn't set — would pass every flip untested, and only go itself
// sees the build context go test will use.
func builtFiles(dir string) (map[string]bool, error) {
	cmd := exec.Command("go", "list", "-f", `{{join .GoFiles "\n"}}{{"\n"}}{{join .CgoFiles "\n"}}`, ".")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	built := map[string]bool{}
	for _, f := range strings.Split(string(out), "\n") {
		if f != "" {
			built[f] = true
		}
	}
	return built, nil
}

type testResult struct {
	passed, noTests bool
}

// goTest runs one package's tests in its own directory, so a nested module
// resolves its own go.mod. With an overlay the result can't be cached; the
// baseline, with none, may be — that's the point of running it first.
func goTest(dir, overlay string, timeout time.Duration) testResult {
	args := []string{"test", "-timeout", timeout.String()}
	if overlay != "" {
		args = append(args, "-count=1", "-overlay", overlay)
	}
	cmd := exec.Command("go", append(args, ".")...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return testResult{
		passed:  err == nil,
		noTests: strings.Contains(string(out), "[no test files]"),
	}
}
