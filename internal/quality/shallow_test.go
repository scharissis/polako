package quality

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// strayFetch fetches one commit of an unrelated repo into dir with --depth 1.
// Git then calls dir shallow, though none of its own history is cut off.
func strayFetch(t *testing.T, dir string) {
	t.Helper()
	other := &scratch{t: t, dir: t.TempDir()}
	other.git(0, "init", "-q", "-b", "main")
	other.write("x", "1")
	other.commit(0, "init")
	other.write("x", "2")
	other.commit(1, "more")
	s := &scratch{t: t, dir: dir}
	s.git(0, "fetch", "-q", "--depth", "1", "file://"+filepath.ToSlash(other.dir), "main")
	if got := s.git(0, "rev-parse", "--is-shallow-repository"); got != "true" {
		t.Fatalf("is-shallow-repository = %q after a stray fetch, want true", got)
	}
}

func shallowClone(t *testing.T, dir string) string {
	t.Helper()
	clone := filepath.Join(t.TempDir(), "shallow")
	s := &scratch{t: t, dir: dir}
	s.git(0, "clone", "-q", "--depth", "2", "file://"+filepath.ToSlash(dir), clone)
	return clone
}

// measureBoth runs the two readers, which share one check.
func measureBoth(repo, ref string) map[string]error {
	_, report := Measure(repo, ref, time.Time{}, 10)
	_, reading := MeasureReading(repo, ref, time.Time{})
	return map[string]error{"Measure": report, "MeasureReading": reading}
}

func TestStrayShallowCommitIsNotAShallowClone(t *testing.T) {
	dir := history(t)
	strayFetch(t, dir)
	s := &scratch{t: t, dir: dir}
	linked := filepath.Join(t.TempDir(), "linked")
	s.git(0, "worktree", "add", "-q", "--detach", linked, "main")
	s.write("sub/note.txt", "x")

	for name, repo := range map[string]string{
		"checkout":        dir,
		"subdirectory":    filepath.Join(dir, "sub"),
		"linked worktree": linked,
	} {
		for fn, err := range measureBoth(repo, "HEAD") {
			if err != nil {
				t.Errorf("%s of a %s holding a stray shallow commit: %v", fn, name, err)
			}
		}
	}

	// A ref that isn't there is the ref's fault, not the history's.
	for fn, err := range measureBoth(dir, "nope") {
		var se *ShallowError
		if err == nil || errors.As(err, &se) {
			t.Errorf("%s of a missing ref = %v, want an error that isn't a ShallowError", fn, err)
		}
	}
}

func TestCutOffHistoryRefuses(t *testing.T) {
	dir := history(t)
	clone := shallowClone(t, dir)
	both := shallowClone(t, dir)
	strayFetch(t, both)
	linked := filepath.Join(t.TempDir(), "linked")
	(&scratch{t: t, dir: clone}).git(0, "worktree", "add", "-q", "--detach", linked, "HEAD")

	for _, tc := range []struct{ name, repo, ref string }{
		{"clone", clone, "HEAD"},
		{"clone with a stray commit too", both, "HEAD"},
		{"clone's linked worktree", linked, "HEAD"},
		{"clone, past its edge", clone, "HEAD~50"},
	} {
		for fn, err := range measureBoth(tc.repo, tc.ref) {
			var se *ShallowError
			if !errors.As(err, &se) || !strings.Contains(err.Error(), "--unshallow") {
				t.Errorf("%s of a %s: err = %v, want a ShallowError naming --unshallow", fn, tc.name, err)
			}
		}
	}
}
