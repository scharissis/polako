package main

import (
	"os/exec"
	"strings"
	"time"
)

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
