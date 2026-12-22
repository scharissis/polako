package main

// Health's dead-code lens. review-health can read code but not trace its
// calls, so it can't tell a function nothing reaches from one a test keeps
// alive. Before the run the binary asks x/tools' deadcode, at the version
// scripts/lint pins (internal/deadcode), and hands the run what it found
// the way it hands the history file.
//
// The tool is installed by version from a temp directory, so the audited
// repo's go.mod can't swap it. It loads the repo's packages the way go vet
// does and runs none of its code. Each GOOS gets two runs, with and without
// -test: what the -test runs don't reach, nothing does; what only the plain
// runs miss, only tests reach.

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/scharissis/polako/internal/deadcode"
)

// healthDeadcodePath is where health writes the dead-code file, beside the
// history file.
const healthDeadcodePath = ".polako-scratch/health-deadcode.md"

// deadcodeListed caps the functions listed per section, so a repo with a
// lot of dead code doesn't hand the run a long file. The run files one
// issue per file anyway, under -max-issues.
const deadcodeListed = 100

// healthDeadcode is what deadcode found. skip is set, and nothing is handed
// to the run, when it couldn't run. noMain says the repo has no main
// package, so test-only code can't be told apart. failed are the targets
// whose runs failed and were left out.
type healthDeadcode struct {
	dead, testOnly []deadcode.Finding
	noMain         bool
	failed         []deadcode.Target
	skip           string
}

// errNoMain is deadcode's refusal for a run with nothing to start from.
var errNoMain = errors.New("no main packages")

// readHealthDeadcode runs the lens on cfg.dir. Every way it can fail ends in
// a skip reason, never an error: the other lenses still work.
func readHealthDeadcode(ctx context.Context, cfg config) healthDeadcode {
	root, err := filepath.Abs(cfg.dir)
	if err != nil {
		return healthDeadcode{skip: "couldn't resolve -dir: " + err.Error()}
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		return healthDeadcode{skip: "no go.mod in -dir, and this lens reads Go only"}
	}
	tmp, err := os.MkdirTemp("", "polako-deadcode-")
	if err != nil {
		return healthDeadcode{skip: "couldn't make a directory for the tool: " + err.Error()}
	}
	defer os.RemoveAll(tmp)
	bin, err := installDeadcode(ctx, cfg, tmp)
	if err != nil {
		return healthDeadcode{skip: err.Error()}
	}

	// A target that fails is left out rather than ending the lens: plenty
	// of repos don't build for one of the three. What only its files call
	// may then be listed, which the file says, and the run checks each
	// finding with Grep anyway.
	withTests := map[deadcode.Target][]deadcode.Finding{}
	plain := map[deadcode.Target][]deadcode.Finding{}
	var failed []deadcode.Target
	var firstErr error
	fail := func(t deadcode.Target, err error) {
		failed = append(failed, t)
		firstErr = cmp.Or(firstErr, err)
	}
	for _, t := range deadcode.Targets {
		fs, err := runDeadcode(ctx, cfg, root, bin, t, true)
		if err != nil {
			fail(t, err)
			continue
		}
		withTests[t] = fs
		fs, err = runDeadcode(ctx, cfg, root, bin, t, false)
		switch {
		case err == nil:
			plain[t] = fs
		case errors.Is(err, errNoMain):
			// No main package for this GOOS: nothing outside tests reaches
			// anything here, which leaving the target out says.
		default:
			delete(withTests, t)
			fail(t, err)
		}
	}
	if len(withTests) == 0 {
		if errors.Is(firstErr, errNoMain) {
			return healthDeadcode{skip: "no main package and no tests, so nothing counts as reached"}
		}
		return healthDeadcode{skip: firstErr.Error()}
	}

	builds := deadcode.Builds(root)
	h := healthDeadcode{dead: deadcodeCounts(deadcode.Unreached(withTests, builds)), failed: failed}
	if len(plain) == 0 {
		h.noMain = true
		return h
	}
	dead := map[string]bool{}
	for _, f := range h.dead {
		dead[f.Key()] = true
	}
	for _, f := range deadcodeCounts(deadcode.Unreached(plain, builds)) {
		if !dead[f.Key()] {
			h.testOnly = append(h.testOnly, f)
		}
	}
	return h
}

// installDeadcode builds the pinned tool for this machine into dir. GOOS
// and GOARCH are the host's: each run sets them for its target, and a tool
// built with them set wouldn't run here. dir is the cwd too, so the audited
// repo's go.mod never picks the toolchain that builds it.
func installDeadcode(ctx context.Context, cfg config, dir string) (string, error) {
	cmd := exec.CommandContext(ctx, cmp.Or(cfg.goBin, "go"), "install", deadcode.Pkg)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), append(slices.Clone(cfg.env),
		"GOBIN="+dir, "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("couldn't install deadcode %s (%s); it needs the module proxy and Go 1.26 or newer",
			deadcode.Version(), firstLineOf(out, err))
	}
	name := "deadcode"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(dir, name), nil
}

// runDeadcode is one target's run, with tests as roots or without.
func runDeadcode(ctx context.Context, cfg config, root, bin string, t deadcode.Target, tests bool) ([]deadcode.Finding, error) {
	args := []string{"-json"}
	if tests {
		args = append(args, "-test")
	}
	cmd := exec.CommandContext(ctx, bin, append(args, "./...")...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), append(slices.Clone(cfg.env), "GOOS="+t.GOOS, "GOARCH="+t.GOARCH)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if strings.Contains(stderr.String(), errNoMain.Error()) {
			return nil, errNoMain
		}
		return nil, fmt.Errorf("deadcode failed for %s (%s)", t, firstLineOf(stderr.Bytes(), err))
	}
	fs, err := deadcode.Parse(stdout.Bytes(), root)
	if err != nil {
		return nil, fmt.Errorf("deadcode for %s: %v", t, err)
	}
	return fs, nil
}

// deadcodeCounts keeps the findings the run may file: those in a main or
// internal package. Anywhere else an exported function may be API another
// module calls, and so may the unexported code it calls, which deadcode
// reports unreached too. A path outside the checkout is out, and so is one
// that could forge structure in the file the run reads.
func deadcodeCounts(fs []deadcode.Finding) []deadcode.Finding {
	var out []deadcode.Finding
	for _, f := range fs {
		if filepath.IsAbs(filepath.FromSlash(f.File)) || strings.HasPrefix(f.File, "../") || !historyPathIsPlain(f.File) {
			continue
		}
		if f.PkgName != "main" && !slices.Contains(strings.Split(f.Pkg, "/"), "internal") {
			continue
		}
		out = append(out, f)
	}
	return out
}

// firstLineOf is a tool's first line of output, or err when it printed none.
func firstLineOf(out []byte, err error) string {
	for _, line := range strings.Split(string(out), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			if len(line) > 200 {
				line = line[:200] + "…"
			}
			return line
		}
	}
	return err.Error()
}

// hand says whether there's a file for the run to read.
func (h healthDeadcode) hand() bool {
	return h.skip == "" && len(h.dead)+len(h.testOnly) > 0
}

// line is the one line health prints before its run.
func (h healthDeadcode) line() string {
	if h.skip != "" {
		return "Dead code: skipped — " + h.skip
	}
	var line string
	if h.noMain {
		line = fmt.Sprintf("Dead code: %s nothing reaches; there's no main package, so code only tests reach can't be told apart",
			functions(len(h.dead)))
	} else {
		line = fmt.Sprintf("Dead code: %s nothing reaches, %s only tests reach (deadcode %s, %s)",
			functions(len(h.dead)), functions(len(h.testOnly)), deadcode.Version(), h.ran())
	}
	if len(h.failed) > 0 {
		line += fmt.Sprintf("; %s didn't build, so its runs were left out", goosNames(h.failed))
	}
	return line
}

// ran names the targets whose runs counted.
func (h healthDeadcode) ran() string {
	var ts []deadcode.Target
	for _, t := range deadcode.Targets {
		if !slices.Contains(h.failed, t) {
			ts = append(ts, t)
		}
	}
	return goosNames(ts)
}

func functions(n int) string {
	if n == 1 {
		return "1 function"
	}
	return fmt.Sprintf("%d functions", n)
}

// goosNames is "linux, darwin and windows".
func goosNames(ts []deadcode.Target) string {
	var gs []string
	for _, t := range ts {
		gs = append(gs, t.GOOS)
	}
	if len(gs) < 2 {
		return strings.Join(gs, "")
	}
	return strings.Join(gs[:len(gs)-1], ", ") + " and " + gs[len(gs)-1]
}

// file renders the dead-code file the run is handed.
func (h healthDeadcode) file() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Dead code\n\nFound by deadcode %s, run for %s. A function is listed only if none\n"+
		"of those builds reaches it, so one only another platform's files call (a\n"+
		"_freebsd.go, a _linux_arm64.go) may be listed. Only main and internal\n"+
		"packages are listed, since other modules may call any other package.\n", deadcode.Version(), h.ran())
	if len(h.failed) > 0 {
		fmt.Fprintf(&b, "\n%s didn't build, so a function only its files call may be listed.\n", goosNames(h.failed))
	}
	b.WriteString("\n## Nothing reaches these\n")
	writeDeadcodeSection(&b, h.dead)
	b.WriteString("\n## Only tests reach these\n\n")
	if h.noMain {
		b.WriteString("Not traced: the repo has no main package, so only tests reach anything.\n")
	} else {
		b.WriteString("A test calls each one, but nothing the product runs does.\n")
		writeDeadcodeSection(&b, h.testOnly)
	}
	return b.String()
}

// writeDeadcodeSection lists findings by file, at most deadcodeListed.
func writeDeadcodeSection(b *strings.Builder, fs []deadcode.Finding) {
	if len(fs) == 0 {
		b.WriteString("\nNone.\n")
		return
	}
	file := ""
	for i, f := range fs {
		if i == deadcodeListed {
			fmt.Fprintf(b, "\n%d more not listed.\n", len(fs)-i)
			return
		}
		if f.File != file {
			file = f.File
			fmt.Fprintf(b, "\n### %s\n\n", file)
		}
		fmt.Fprintf(b, "- `%s` at line %d\n", f.Name, f.Line)
	}
}

// writeHealthDeadcode writes the file for the run and returns the path the
// prompt names, or "" when there's nothing to hand on.
func writeHealthDeadcode(cfg config, h healthDeadcode) (prompt string, cleanup func()) {
	if !h.hand() {
		return "", func() {}
	}
	return writeHealthScratch(cfg, healthDeadcodePath, h.file(), "dead-code")
}
