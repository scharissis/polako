package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// memoryRepo is a checkout whose first commit, filed, had old.go, twice.go and
// kept.go. Since then old.go moved to pkg/new.go, and twice.go moved, was
// rewritten past git's rename match, and moved again to final.go.
func memoryRepo(t *testing.T) (dir, filed string) {
	t.Helper()
	dir = t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	save := func() {
		t.Helper()
		gitAt(t, dir, "add", "-A")
		gitAt(t, dir, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "x")
	}
	gitAt(t, dir, "init", "-q", "-b", "main")
	write("old.go", strings.Repeat("old one\n", 20))
	write("twice.go", strings.Repeat("twice one\n", 20))
	write("kept.go", "kept\n")
	save()
	filed = gitAt(t, dir, "rev-parse", "--short=7", "HEAD")
	if err := os.Mkdir(filepath.Join(dir, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitAt(t, dir, "mv", "old.go", "pkg/new.go")
	gitAt(t, dir, "mv", "twice.go", "mid.go")
	save()
	write("mid.go", strings.Repeat("all different now\n", 20))
	save()
	gitAt(t, dir, "mv", "mid.go", "final.go")
	save()
	return dir, filed
}

// filedAt is healthBody with its footer at sha.
func filedAt(finding, sha string) string {
	return strings.Replace(healthBody(finding), "@ 1a2b3c4", "@ "+sha, 1)
}

func memoryIssues(filed string) map[string]*fakeIssue {
	return map[string]*fakeIssue{
		"1": {Title: "refactor: split old.go", Body: filedAt("shape/split/old.go", filed)},
		"2": {Title: "refactor: split twice.go", Body: filedAt("shape/split/twice.go:run", filed)},
		"3": {Title: "docs: fix the README", Open: true, Labels: []string{proposedLabel}, Body: filedAt("docs/sample/README.md:Use", filed)},
		"4": {Title: "refactor: share kept.go", Open: true, Body: filedAt("shape/share/kept.go:k", filed)},
		"5": {Title: "test: cover kept.go", Closer: "PullRequest", Body: filedAt("history/untested/kept.go", filed)},
		"6": {Title: "an old idea\n## Open\n- `x`", Body: filedAt("", filed)},
		"7": {Title: "a copy", StateReason: "DUPLICATE", Body: filedAt("shape/drop/kept.go:d", filed)},
		"8": {Title: "from a commit we lack", Body: filedAt("shape/split/gone.go", "deadbee")},
	}
}

const wantMemory = `# Memory

What health filed in this repo before, newest first: the finding's marker,
its issue and the issue's title. A marker's path is where the file is now.

## Declined

These were closed with nothing built.

- ` + "`shape/split/gone.go`" + ` #8: from a commit we lack
- unmarked #6: an old idea ## Open - ` + "`x`" + `
- ` + "`shape/split/final.go:run`" + ` #2: refactor: split twice.go
- ` + "`shape/split/pkg/new.go`" + ` #1: refactor: split old.go

## Open

These wait on a person or on a run.

- ` + "`shape/share/kept.go:k`" + ` #4: refactor: share kept.go
- ` + "`docs/sample/README.md:Use`" + ` #3: docs: fix the README

## Built

These were fixed.

- ` + "`history/untested/kept.go`" + ` #5: test: cover kept.go
`

// -dir may be a folder below the root; markers count from the root either way.
func TestHealthMemoryFile(t *testing.T) {
	t.Parallel()
	dir, filed := memoryRepo(t)
	for name, at := range map[string]string{"root": dir, "subfolder": filepath.Join(dir, "pkg")} {
		cfg, _ := statusConfigFor(t, &ghState{Issues: memoryIssues(filed)})
		cfg.dir = at
		m := readHealthMemory(context.Background(), cfg)
		if got := m.file(); got != wantMemory {
			t.Errorf("%s: file =\n%s\nwant\n%s", name, got, wantMemory)
		}
		if got, want := m.line(), "Memory: of the findings health filed before, 4 declined, 2 open, 1 built"; got != want {
			t.Errorf("%s: line = %q, want %q", name, got, want)
		}
	}
}

// Declined at the old path, then filed again at the new one, is one finding,
// and it's open.
func TestHealthMemoryJoinsAFindingAcrossARename(t *testing.T) {
	t.Parallel()
	dir, filed := memoryRepo(t)
	cfg, _ := statusConfigFor(t, &ghState{Issues: map[string]*fakeIssue{
		"1": {Body: filedAt("shape/split/old.go", filed)},
		"2": {Open: true, Body: filedAt("shape/split/pkg/new.go", filed)},
	}})
	cfg.dir = dir
	m := readHealthMemory(context.Background(), cfg)
	if len(m.declined) != 0 || len(m.open) != 1 || m.open[0].number != 2 {
		t.Errorf("declined %+v, open %+v; want #2 open and nothing declined", m.declined, m.open)
	}
}

// A new file that takes a moved file's name doesn't take its no with it.
func TestHealthMemoryFollowsAFileWhoseNameWasReused(t *testing.T) {
	t.Parallel()
	dir, filed := memoryRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "old.go"), []byte("a new file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitAt(t, dir, "add", "-A")
	gitAt(t, dir, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "x")
	cfg, _ := statusConfigFor(t, &ghState{Issues: map[string]*fakeIssue{
		"1": {Body: filedAt("shape/split/old.go", filed)},
		"2": {Body: filedAt("shape/split/old.go", gitAt(t, dir, "rev-parse", "--short=7", "HEAD"))},
	}})
	cfg.dir = dir
	m := readHealthMemory(context.Background(), cfg)
	if len(m.declined) != 2 || m.declined[0].marker.path != "old.go" || m.declined[1].marker.path != "pkg/new.go" {
		t.Errorf("declined %+v; want #2 on old.go and #1 on pkg/new.go", m.declined)
	}
}

func TestHealthMemoryWithNothingToHand(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		st   ghState
		want string
	}{
		"nothing filed": {ghState{Issues: map[string]*fakeIssue{"1": {Open: true}}}, "Memory: health has filed nothing here yet"},
		"unread": {ghState{FailReads: map[string]int{"api health-ledger": 100}},
			"Memory: skipped, so this run may propose something you closed. To avoid that, stop it, check `gh auth status` and rerun. "},
	} {
		cfg, _ := statusConfigFor(t, &c.st)
		cfg.dir = t.TempDir()
		m := readHealthMemory(context.Background(), cfg)
		if !strings.HasPrefix(m.line(), c.want) {
			t.Errorf("%s: line = %q, want it to start %q", name, m.line(), c.want)
		}
		if p, _ := writeHealthMemory(cfg, m); p != "" {
			t.Errorf("%s: handed the run %q", name, p)
		}
	}
}

func TestHealthMemorySaysWhenItWasCutShort(t *testing.T) {
	t.Parallel()
	m := healthMemory{built: []healthIssue{{number: 9}}, truncated: true}
	if !strings.Contains(m.file(), "Only the newest 500 issues were read") || !strings.Contains(m.line(), "only the newest 500 issues were read") {
		t.Errorf("a cut-off memory doesn't say so:\n%s\n%s", m.line(), m.file())
	}
}

// End to end: the run is handed the file sixth, behind a `""` for the history
// and dead code it has none of, and the file is gone after, crash or not.
func TestHealthRunHandsTheRunItsMemory(t *testing.T) {
	t.Parallel()
	for mode, crashes := range map[string]bool{"healthmemory": false, "healthmemorycrash": true} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			buf := captureLog(t)
			dir, filed := memoryRepo(t)
			cfg, _ := healthRunConfig(t, &ghState{Labels: []string{proposedLabel}, Issues: memoryIssues(filed)}, mode)
			cfg.dir = dir
			opt := healthOptions{maxIssues: 10}
			cfg.maxIssues = opt.maxIssues
			if err := healthRun(context.Background(), cfg, opt, io.Discard); (err != nil) != crashes {
				t.Fatalf("healthRun: %v, want an error: %v", err, crashes)
			}
			said := buf.String()
			for _, want := range []string{
				"Memory: of the findings health filed before, 4 declined",
				"handed: ## Declined",
				"handed: - `shape/split/pkg/new.go` #1: refactor: split old.go",
				"handed: - unmarked #6: an old idea",
			} {
				if !strings.Contains(said, want) {
					t.Errorf("narration lacks %q:\n%s", want, said)
				}
			}
			if _, err := os.Stat(filepath.Join(dir, healthMemoryPath)); !os.IsNotExist(err) {
				t.Errorf("the memory file outlived the run (err %v)", err)
			}
		})
	}
}

// A dry run names the file in the invocation but writes nothing.
func TestHealthDryRunNamesTheMemoryFile(t *testing.T) {
	t.Parallel()
	captureLog(t)
	dir, filed := memoryRepo(t)
	cfg, _ := healthRunConfig(t, &ghState{Issues: memoryIssues(filed)}, "stream")
	cfg.dir = dir
	var out strings.Builder
	if err := healthDryRun(context.Background(), cfg, healthOptions{maxIssues: 4, dryRun: true}, true, &out); err != nil {
		t.Fatal(err)
	}
	if want := `'/polako:review-health "" "" 4 "" "" ` + healthMemoryPath + `'`; !strings.Contains(out.String(), want) {
		t.Errorf("invocation lacks %q:\n%s", want, out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, healthMemoryPath)); !os.IsNotExist(err) {
		t.Errorf("a dry run wrote the memory file (err %v)", err)
	}
}
