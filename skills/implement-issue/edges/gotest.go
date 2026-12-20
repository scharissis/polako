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
	took            time.Duration
}

// goTest runs one package's tests in its own directory, so a nested module
// resolves its own go.mod. Never cached: the baseline's time sets each flip's
// timeout, and a cached pass takes no time at all.
func goTest(dir, overlay string, timeout time.Duration) testResult {
	args := []string{"test", "-count=1", "-timeout", timeout.String()}
	if overlay != "" {
		args = append(args, "-overlay", overlay)
	}
	cmd := exec.Command("go", append(args, ".")...)
	cmd.Dir = dir
	start := time.Now()
	out, err := cmd.CombinedOutput()
	return testResult{
		passed:  err == nil,
		noTests: strings.Contains(string(out), "[no test files]"),
		took:    time.Since(start),
	}
}

// flipTimeout bounds a flip by its package's clean run. A flip that turns a
// loop endless — `i > 0` to `i >= 0` on a uint — would otherwise hold the
// probe for the whole -timeout, eight times over. Timing out fails the run,
// which reads as caught: the tests did notice.
func flipTimeout(baseline, ceiling time.Duration) time.Duration {
	return min(3*baseline+30*time.Second, ceiling)
}
