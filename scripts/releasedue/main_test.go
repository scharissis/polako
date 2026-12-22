package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// now is when every fixture is checked; commits are placed in hours before it.
var now = time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)

type scratch struct {
	t   *testing.T
	dir string
}

// git runs in the fixture with the commit dated hoursAgo before now, as
// committer email (empty: a person's).
func (s *scratch) git(hoursAgo int, email string, args ...string) string {
	s.t.Helper()
	if email == "" {
		email = "dev@example.com"
	}
	cmd := exec.Command("git", append([]string{"-C", s.dir, "-c", "user.name=t", "-c", "user.email=" + email, "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
	when := fmt.Sprintf("@%d +0000", now.Add(-time.Duration(hoursAgo)*time.Hour).Unix())
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+when, "GIT_COMMITTER_DATE="+when)
	out, err := cmd.CombinedOutput()
	if err != nil {
		s.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit writes path and commits it as subject.
func (s *scratch) commit(hoursAgo int, email, path, subject string) string {
	s.t.Helper()
	full := filepath.Join(s.dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(subject+"\n"), 0o644); err != nil {
		s.t.Fatal(err)
	}
	s.git(hoursAgo, email, "add", path)
	s.git(hoursAgo, email, "commit", "-q", "-m", subject)
	return s.git(0, "", "rev-parse", "HEAD")
}

func manifest(version string) string { return `{"name":"polako","version":"` + version + `"}` }

// released is a repo whose v0.1.0 was cut 100 hours ago.
func released(t *testing.T) *scratch {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	s := &scratch{t: t, dir: t.TempDir()}
	s.git(100, "", "init", "-q", "-b", "main")
	s.write(".claude-plugin/plugin.json", manifest("0.1.0"))
	s.commit(100, "", "cmd/polako/main.go", "chore(release): 0.1.0")
	s.git(100, "", "tag", "v0.1.0")
	return s
}

func (s *scratch) write(path, body string) {
	s.t.Helper()
	full := filepath.Join(s.dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
		s.t.Fatal(err)
	}
	s.git(0, "", "add", path)
}

// releasePR branches release-X.Y.Z off main the way start-release.yml does:
// one bot commit bumping plugin.json. main is checked out again after.
func (s *scratch) releasePR(hoursAgo int, version string) string {
	s.t.Helper()
	s.git(hoursAgo, "", "switch", "-q", "-c", "release-"+version)
	s.write(".claude-plugin/plugin.json", manifest(version))
	s.git(hoursAgo, botEmail, "commit", "-q", "-m", "chore(release): "+version)
	head := s.git(0, "", "rev-parse", "HEAD")
	s.git(0, "", "switch", "-q", "main")
	return head
}

type result struct {
	code int
	out  string
	gh   map[string]string // the -out file's key=value lines
}

func check(t *testing.T, s *scratch, prs []pr) result {
	t.Helper()
	args := []string{"-repo", s.dir, "-ref", "main"}
	outFile := filepath.Join(t.TempDir(), "github_output")
	if prs != nil {
		b, err := json.Marshal(prs)
		if err != nil {
			t.Fatal(err)
		}
		prsFile := filepath.Join(t.TempDir(), "prs.json")
		if err := os.WriteFile(prsFile, b, 0o644); err != nil {
			t.Fatal(err)
		}
		args = append(args, "-prs", prsFile, "-out", outFile)
	}
	var stdout, stderr bytes.Buffer
	r := result{code: run(args, &stdout, &stderr, now), out: stdout.String() + stderr.String(), gh: map[string]string{}}
	if b, err := os.ReadFile(outFile); err == nil {
		for line := range strings.SplitSeq(strings.TrimSpace(string(b)), "\n") {
			k, v, _ := strings.Cut(line, "=")
			r.gh[k] = v
		}
	}
	return r
}

func (r result) want(t *testing.T, code int, action, prNum string, says ...string) {
	t.Helper()
	if r.code != code {
		t.Errorf("exit %d, want %d\n%s", r.code, code, r.out)
	}
	if action != "" && r.gh["action"] != action {
		t.Errorf("action=%q, want %q\n%s", r.gh["action"], action, r.out)
	}
	if action != "" && r.gh["pr"] != prNum {
		t.Errorf("pr=%q, want %q", r.gh["pr"], prNum)
	}
	for _, s := range says {
		if !strings.Contains(r.out, s) {
			t.Errorf("output lacks %q:\n%s", s, r.out)
		}
	}
}

func TestNothingOverdue(t *testing.T) {
	s := released(t)
	// Test-only and docs changes never reach a `go install` user, however old.
	s.commit(80, "", "cmd/polako/main_test.go", "test: cover a thing")
	s.commit(80, "", "docs/x.md", "docs: say a thing")
	s.commit(2, "", "skills/x/SKILL.md", "Merge pull request #5 from o/issue-5")
	check(t, s, nil).want(t, 0, "", "", "1 change(s) on skills/ or cmd/", "Not overdue yet.")
	check(t, s, []pr{}).want(t, 0, actNone, "")
}

func TestOverdueWithNoPR(t *testing.T) {
	s := released(t)
	s.commit(30, "", "cmd/polako/a.go", "Merge pull request #5 from o/issue-5")
	s.commit(2, "", "skills/x/SKILL.md", "Merge pull request #6 from o/issue-6")
	check(t, s, nil).want(t, 1, "", "", "2 change(s)", "the oldest 30h old (grace 24h)", "Overdue:", "Start a release")
	// A merged release PR from an earlier cycle is history, not a hold.
	merged := pr{Number: 3, HeadRefName: "release-0.1.0", State: "MERGED", ClosedAt: now.Add(-100 * time.Hour)}
	r := check(t, s, []pr{merged})
	r.want(t, 1, actStart, "", "opens one with the auto bump")
	if r.gh["overdue"] != "true" {
		t.Errorf("overdue=%q, want true", r.gh["overdue"])
	}
}

func TestUntouchedPRWithNewerMergesIsRebuilt(t *testing.T) {
	s := released(t)
	s.commit(40, "", "cmd/polako/a.go", "Merge pull request #5 from o/issue-5")
	// Any release-X.Y.Z, not only the next version's: auto may have moved on.
	head := s.releasePR(30, "0.1.1")
	s.commit(10, "", "cmd/polako/b.go", "Merge pull request #7 from o/issue-7")
	open := pr{Number: 6, HeadRefName: "release-0.1.1", HeadRefOid: head, State: "OPEN"}
	check(t, s, []pr{open}).want(t, 1, actRebuild, "6", "#6 is untouched", "Merge pull request #7")
}

func TestUntouchedPRWithOnlyPlumbingSinceIsCurrent(t *testing.T) {
	s := released(t)
	s.commit(40, "", "cmd/polako/a.go", "Merge pull request #5 from o/issue-5")
	head := s.releasePR(30, "0.1.1")
	s.commit(10, "", ".claude-plugin/marketplace.json", "Merge pull request #4 from o/publish-0.1.0")
	open := pr{Number: 6, HeadRefName: "release-0.1.1", HeadRefOid: head, State: "OPEN"}
	check(t, s, []pr{open}).want(t, 1, actCurrent, "6", "#6 is open and its notes are up to date")
}

func TestPRAPersonPushedToIsLeft(t *testing.T) {
	s := released(t)
	s.commit(40, "", "cmd/polako/a.go", "Merge pull request #5 from o/issue-5")
	s.releasePR(30, "0.2.0")
	s.git(20, "", "switch", "-q", "release-0.2.0")
	s.commit(20, "", "CHANGELOG.md", "docs: add an operator impact line")
	head := s.git(0, "", "rev-parse", "HEAD")
	s.git(0, "", "switch", "-q", "main")
	s.commit(10, "", "cmd/polako/b.go", "Merge pull request #7 from o/issue-7")
	open := pr{Number: 6, HeadRefName: "release-0.2.0", HeadRefOid: head, State: "OPEN"}
	r := check(t, s, []pr{open})
	r.want(t, 1, actLeave, "", "Someone pushed to #6", "Merge pull request #7")
	if _, miss, _ := strings.Cut(r.out, "Someone pushed"); strings.Contains(miss, "Merge pull request #5") {
		t.Errorf("listed #5 as missing, but #6's notes already cover it:\n%s", r.out)
	}
}

// GitHub's "Update branch" merges main into the PR. That's a person's push,
// and the merged-in PRs are still missing from its notes.
func TestPRWithMainMergedInIsLeft(t *testing.T) {
	s := released(t)
	s.commit(40, "", "cmd/polako/a.go", "Merge pull request #5 from o/issue-5")
	s.releasePR(30, "0.2.0")
	s.commit(20, "", "cmd/polako/b.go", "Merge pull request #7 from o/issue-7")
	s.git(10, "", "switch", "-q", "release-0.2.0")
	s.git(10, "", "merge", "-q", "--no-edit", "main")
	head := s.git(0, "", "rev-parse", "HEAD")
	s.git(0, "", "switch", "-q", "main")
	open := pr{Number: 6, HeadRefName: "release-0.2.0", HeadRefOid: head, State: "OPEN"}
	check(t, s, []pr{open}).want(t, 1, actLeave, "", "Someone pushed to #6", "Merge pull request #7")
}

func TestTwoOpenPRsAreLeft(t *testing.T) {
	s := released(t)
	s.commit(40, "", "cmd/polako/a.go", "Merge pull request #5 from o/issue-5")
	a := s.releasePR(30, "0.1.1")
	b := s.releasePR(20, "0.2.0")
	check(t, s, []pr{
		{Number: 6, HeadRefName: "release-0.1.1", HeadRefOid: a, State: "OPEN"},
		{Number: 8, HeadRefName: "release-0.2.0", HeadRefOid: b, State: "OPEN"},
	}).want(t, 1, actLeave, "", "2 release PRs are open", "#6 release-0.1.1", "#8 release-0.2.0")
}

// Anyone can open a PR from a fork's release-9.9.9; it must not hold the
// pipeline, nor fail it for a head this checkout never fetched.
func TestForkPRNamedLikeAReleaseIsIgnored(t *testing.T) {
	s := released(t)
	s.commit(40, "", "cmd/polako/a.go", "Merge pull request #5 from o/issue-5")
	fork := pr{Number: 6, HeadRefName: "release-9.9.9", HeadRefOid: "0123456789012345678901234567890123456789",
		State: "OPEN", IsCrossRepository: true}
	check(t, s, []pr{fork}).want(t, 1, actStart, "")
}

func TestPRClosedUnmergedWaitsForAnotherChange(t *testing.T) {
	s := released(t)
	s.commit(40, "", "cmd/polako/a.go", "Merge pull request #5 from o/issue-5")
	closed := pr{Number: 6, HeadRefName: "release-0.1.1", State: "CLOSED", ClosedAt: now.Add(-30 * time.Hour)}
	// A non-release PR closed later doesn't count.
	other := pr{Number: 9, HeadRefName: "issue-9", State: "CLOSED", ClosedAt: now.Add(-time.Hour)}
	check(t, s, []pr{closed, other}).want(t, 1, actWait, "", "closed unmerged")

	// A docs merge isn't a shipped change, so it still waits.
	s.commit(20, "", "docs/x.md", "Merge pull request #10 from o/issue-10")
	check(t, s, []pr{closed}).want(t, 1, actWait, "")

	s.commit(10, "", "skills/x/SKILL.md", "Merge pull request #7 from o/issue-7")
	check(t, s, []pr{closed}).want(t, 1, actStart, "")
}

func TestReleaseInFlight(t *testing.T) {
	s := released(t)
	s.commit(40, "", "cmd/polako/a.go", "Merge pull request #5 from o/issue-5")
	s.write(".claude-plugin/plugin.json", manifest("0.2.0"))
	s.git(30, "", "commit", "-q", "-m", "chore(release): 0.2.0")
	check(t, s, nil).want(t, 0, "", "", "0.2.0 is in flight")
	check(t, s, []pr{}).want(t, 0, actNone, "")
}

func TestNewestTagBySemver(t *testing.T) {
	s := released(t)
	s.commit(90, "", "cmd/polako/a.go", "fix: a")
	s.git(90, "", "tag", "v0.10.0")
	s.commit(85, "", "cmd/polako/b.go", "fix: b")
	s.git(85, "", "tag", "v0.9.0")
	// Lexically v0.9.0 is newest and b would be released; by semver v0.10.0
	// is, and b is not.
	s.write(".claude-plugin/plugin.json", manifest("0.10.0"))
	s.git(85, "", "commit", "-q", "-m", "fix: keep the manifest at the tag")
	check(t, s, nil).want(t, 1, "", "", "v0.10.0 is the newest release", "fix: b")
}

func TestCantTell(t *testing.T) {
	s := released(t)
	s.commit(40, "", "cmd/polako/a.go", "Merge pull request #5 from o/issue-5")
	open := pr{Number: 6, HeadRefName: "release-0.1.1", HeadRefOid: "0123456789012345678901234567890123456789", State: "OPEN"}
	check(t, s, []pr{open}).want(t, 2, "", "", "fetch the release branches first")

	s.git(0, "", "tag", "-d", "v0.1.0")
	check(t, s, nil).want(t, 2, "", "", "no vX.Y.Z release tags")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-repo", s.dir, "-ref", "origin/main"}, &stdout, &stderr, now); code != 2 ||
		!strings.Contains(stderr.String(), "origin/main not found") {
		t.Errorf("no origin/main: exit %d, %q; want 2 and a fetch hint", code, stderr.String())
	}
}
