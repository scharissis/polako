package quality

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

var day0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

type scratch struct {
	t   *testing.T
	dir string
}

func (s *scratch) git(at int, args ...string) string {
	s.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", s.dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	when := day0.Add(time.Duration(at) * day).Format(time.RFC3339)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+when, "GIT_COMMITTER_DATE="+when)
	out, err := cmd.CombinedOutput()
	if err != nil {
		s.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func (s *scratch) write(name string, lines ...string) {
	s.t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(s.dir, name)), 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, name), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		s.t.Fatal(err)
	}
}

func (s *scratch) commit(at int, msg string) {
	s.git(at, "add", "-A")
	s.git(at, "commit", "-q", "-m", msg)
}

// pr merges branch into main the way GitHub's merge button does.
func (s *scratch) pr(at, n int, branch, title string) {
	s.git(at, "checkout", "-q", "main")
	s.git(at, "merge", "-q", "--no-ff", "-m", "Merge pull request #"+strconv.Itoa(n)+" from o/"+branch, "-m", title, branch)
}

// history builds:
//
//	#1 feat  issue-1  adds two lines to app.go; one review-gate fix: commit
//	#2 fix   issue-2  changes a #1 line (two days later), plus a test file
//	#3 fix   issue-3  changes #2's line: a fix of a fix
//	#4 feat  issue-4  cut from before #2, adds a line to other.go
//	   release-0.1.0 and a dependabot bump, both left out
//	#7 fix   squash   changes #4's line, 34 days after it
//	#9 fix   issue-9  a pure addition below a #1 line: a weak trace
func history(t *testing.T) string {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	s := &scratch{t: t, dir: t.TempDir()}
	s.git(0, "init", "-q", "-b", "main")
	s.write("app.go", "l1", "l2", "l3")
	s.write("other.go", "o1", "o2")
	s.commit(0, "init")

	s.git(1, "checkout", "-q", "-b", "issue-1")
	s.write("app.go", "l1", "l2", "l3", "feat1-a", "feat1-bx")
	s.commit(1, "feat: one")
	s.write("app.go", "l1", "l2", "l3", "feat1-a", "feat1-b")
	s.commit(1, "fix: review finding")
	s.pr(1, 1, "issue-1", "feat: one")
	cut := s.git(1, "rev-parse", "HEAD")

	s.git(3, "checkout", "-q", "-b", "issue-2")
	s.write("app.go", "l1", "l2", "l3", "fix2-a", "feat1-b")
	s.write("app_test.go", "t1")
	s.commit(3, "fix: two")
	s.pr(3, 2, "issue-2", "fix: two")

	s.git(5, "checkout", "-q", "-b", "issue-3")
	s.write("app.go", "l1", "l2", "l3", "fix3-a", "feat1-b")
	s.commit(5, "fix: three")
	s.pr(5, 3, "issue-3", "fix: three")

	s.git(6, "checkout", "-q", "-b", "issue-4", cut)
	s.write("other.go", "o1", "o2", "feat4-a")
	s.commit(6, "feat: four")
	s.pr(6, 4, "issue-4", "feat: four")

	s.git(7, "checkout", "-q", "-b", "release-0.1.0")
	s.write("scripts/release.sh", "v1")
	s.commit(7, "chore(release): 0.1.0")
	s.pr(7, 5, "release-0.1.0", "chore(release): 0.1.0")

	s.git(8, "checkout", "-q", "-b", "dependabot/go_modules/x")
	s.write(".github/deps.yml", "x")
	s.commit(8, "build(deps): bump x")
	s.pr(8, 6, "dependabot/go_modules/x", "build(deps): bump x")

	s.write("other.go", "o1", "o2", "fix7-a")
	s.commit(40, "fix: seven (#7)")

	s.git(44, "checkout", "-q", "-b", "issue-9")
	s.write("app.go", "l1", "l2", "l3", "fix3-a", "feat1-b", "fix9")
	s.commit(44, "fix: nine")
	s.pr(44, 9, "issue-9", "fix: nine")
	return s.dir
}

func TestReport(t *testing.T) {
	dir := history(t)
	r, err := Measure(dir, "HEAD", time.Time{}, 10)
	if err != nil {
		t.Fatal(err)
	}

	jan := Row{Period: "2026-01", PRs: 4, FixPRs: 2, Traced: 2, FixFix: 1, Feature: 2,
		Old7: 2, Fixed7: 1, Old30: 2, Fixed30: 1, RunFeat: 2, RunFix: 1}
	feb := Row{Period: "2026-02", PRs: 2, FixPRs: 2, Traced: 2, Weak: 1}
	all := Row{Period: "all", PRs: 6, FixPRs: 4, Traced: 4, Weak: 1, FixFix: 1, Feature: 2,
		Old7: 2, Fixed7: 1, Old30: 2, Fixed30: 1, RunFeat: 2, RunFix: 1}
	if !reflect.DeepEqual(r.Months, []Row{jan, feb}) {
		t.Errorf("months:\n got %+v\nwant %+v", r.Months, []Row{jan, feb})
	}
	if r.All != all {
		t.Errorf("all:\n got %+v\nwant %+v", r.All, all)
	}

	// Two dots would put #2's and #3's app.go edits in #4's diff too.
	wantHot := []Hotspot{
		{File: "app.go", PRs: 4, Fixes: 3, FixedBy: []int{2, 3, 9}},
		{File: "other.go", PRs: 2, Fixes: 1, FixedBy: []int{7}},
	}
	if !reflect.DeepEqual(r.Hotspots, wantHot) {
		t.Errorf("hotspots:\n got %+v\nwant %+v", r.Hotspots, wantHot)
	}

	// Each repair names the commit that landed it, so a reader can show its diff.
	for i, rp := range r.Repairs {
		if got := strings.TrimSpace(gitOut(t, dir, "rev-parse", rp.Merge+"^{commit}")); got != rp.Merge || len(got) != 40 {
			t.Errorf("repair #%d names merge %q, which isn't a commit", rp.PR, rp.Merge)
		}
		r.Repairs[i].Merge = ""
	}
	wantRepairs := []Repair{
		{PR: 2, Merged: "2026-01-04", Origin: 1, OriginKind: "feat", Days: 2},
		{PR: 3, Merged: "2026-01-06", Origin: 2, OriginKind: "fix", Days: 2},
		{PR: 7, Merged: "2026-02-10", Origin: 4, OriginKind: "feat", Days: 34},
		{PR: 9, Merged: "2026-02-14", Origin: 1, OriginKind: "feat", Weak: true, Days: 43},
	}
	if !reflect.DeepEqual(r.Repairs, wantRepairs) {
		t.Errorf("repairs:\n got %+v\nwant %+v", r.Repairs, wantRepairs)
	}
}

// The tip is #9 on day 44. #1 and #2 were each fixed two days on; #3 never
// was; #7 fixed #4 34 days on, past the window, so #4 is clean; #7 and #9
// are younger than 30 days. #5 is a release, left out, and #99 never landed.
func TestFates(t *testing.T) {
	dir := history(t)
	got, tip, err := Fates(dir, "HEAD", []int{1, 2, 3, 4, 5, 7, 9, 99}, 30*day)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int]Fate{1: FateFixed, 2: FateFixed, 3: FateClean, 4: FateClean, 7: FateRecent, 9: FateRecent}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("fates:\n got %v\nwant %v", got, want)
	}
	if head := strings.TrimSpace(gitOut(t, dir, "rev-parse", "HEAD")); tip != head {
		t.Errorf("tip = %q, want HEAD %q", tip, head)
	}

	// Asking only about #4 still traces #7, which merged after it.
	got, _, err = Fates(dir, "HEAD", []int{4}, 35*day)
	if err != nil {
		t.Fatal(err)
	}
	if got[4] != FateFixed {
		t.Errorf("#4 over 35 days = %q, want fixed", got[4])
	}
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := git(dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSince(t *testing.T) {
	dir := history(t)
	r, err := Measure(dir, "HEAD", time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), 10)
	if err != nil {
		t.Fatal(err)
	}
	if r.All.PRs != 2 || r.All.FixPRs != 2 || len(r.Months) != 1 {
		t.Errorf("since 2026-02-01: got %+v over %d months, want 2 fix PRs in one month", r.All, len(r.Months))
	}
	// #7's origin merged before -since, and still counts as what it repaired.
	if r.All.Traced != 2 {
		t.Errorf("traced = %d, want 2", r.All.Traced)
	}
}

// rateHistory is squash merges only: four features on b.go, then a feature
// and two fixes on a.go, and one old fix on c.go 200 days before the rest.
func rateHistory(t *testing.T) string {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	s := &scratch{t: t, dir: t.TempDir()}
	s.git(0, "init", "-q", "-b", "main")
	s.write("a.go", "a")
	s.write("b.go", "b")
	s.write("c.go", "c")
	s.commit(0, "init")
	s.write("c.go", "c1")
	s.commit(1, "fix: old (#1)")
	s.write("c.go", "c2")
	s.commit(2, "fix: older still (#2)")
	for i, n := range []int{3, 4, 5, 6} {
		s.write("b.go", "b"+strconv.Itoa(i))
		s.commit(200+i, "feat: b "+strconv.Itoa(n)+" (#"+strconv.Itoa(n)+")")
	}
	s.write("a.go", "a1")
	s.commit(210, "feat: a (#7)")
	s.write("a.go", "a2")
	s.commit(211, "fix: a (#8)")
	s.write("a.go", "a3")
	s.commit(212, "fix(x): a again (#9)")
	return s.dir
}

func TestRates(t *testing.T) {
	dir := rateHistory(t)
	r, err := ReadRates(dir, "HEAD", 90*day)
	if err != nil {
		t.Fatal(err)
	}
	// c.go's fixes are 200 days old, so the window holds #3–#9 only.
	if r.PRs != 7 || r.Fixes != 2 {
		t.Errorf("window: %d PRs, %d fixes; want 7 and 2", r.PRs, r.Fixes)
	}
	// a.go: 2 of 3 against 2 of 7 repo-wide, so twice the rate and more.
	if fr, hot := r.Hot("a.go"); !hot || fr != (FileRate{File: "a.go", PRs: 3, Fixes: 2}) {
		t.Errorf("Hot(a.go) = %+v, %v; want 2 of 3, hot", fr, hot)
	}
	for _, f := range []string{"b.go", "c.go", "missing.go"} {
		if _, hot := r.Hot(f); hot {
			t.Errorf("Hot(%s) = true, want false", f)
		}
	}
	// Kind reaches past the window.
	for n, want := range map[int]string{1: "fix", 7: "feat", 9: "fix", 99: ""} {
		if got := r.Kind(n); got != want {
			t.Errorf("Kind(%d) = %q, want %q", n, got, want)
		}
	}

	// Over the whole history c.go has two fixes of two PRs, against 4 of 9.
	all, err := ReadRates(dir, "HEAD", 1000*day)
	if err != nil {
		t.Fatal(err)
	}
	if _, hot := all.Hot("c.go"); !hot {
		t.Error("over 1000 days c.go should be hot")
	}
	if _, hot := all.Hot("a.go"); hot {
		t.Error("over 1000 days a.go's 2 of 3 is under twice 4 of 9")
	}
}

// A path with a space, and a removed line that prints as "--- note", both
// once looked like a file header to the diff parser.
func TestOldHunksAwkwardDiff(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	s := &scratch{t: t, dir: t.TempDir()}
	s.git(0, "init", "-q", "-b", "main")
	s.write("scripts/my tool.sh", "a", "-- note", "b", "c")
	s.commit(0, "init")
	base := s.git(0, "rev-parse", "HEAD")
	s.write("scripts/my tool.sh", "a", "b", "c2")
	s.commit(1, "fix: edit")

	got, err := oldHunks(s.dir, base, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]hunk{"scripts/my tool.sh": {{start: 2, end: 2}, {start: 4, end: 4}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("oldHunks = %+v, want %+v", got, want)
	}
	files, err := changedFiles(s.dir, &pr{base: base, head: "HEAD"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(files, []string{"scripts/my tool.sh"}) {
		t.Errorf("changedFiles = %q, want the one path", files)
	}
	if _, _, err := blameLines(s.dir, base, "scripts/my tool.sh", want["scripts/my tool.sh"]); err != nil {
		t.Errorf("blame of a path with a space: %v", err)
	}
}

func TestShallowRefuses(t *testing.T) {
	dir := history(t)
	shallow := filepath.Join(t.TempDir(), "shallow")
	s := &scratch{t: t, dir: dir}
	s.git(0, "clone", "-q", "--depth", "2", "file://"+filepath.ToSlash(dir), shallow)
	_, err := Measure(shallow, "HEAD", time.Time{}, 10)
	var se *ShallowError
	if !errors.As(err, &se) || !strings.Contains(err.Error(), "--unshallow") {
		t.Fatalf("Measure on a shallow clone: err = %v, want a ShallowError naming --unshallow", err)
	}
}

// A line commit the log didn't parse — as when log.showSignature puts gpg
// lines in front of a signed merge's record — is skipped, not dereferenced.
func TestReadPRsSkipsAnUnparsedLineCommit(t *testing.T) {
	commits := map[string]*commit{"a": {sha: "a", subject: "init"}}
	prs, _, err := readPRs(t.TempDir(), commits, []string{"a", "b"}, time.Time{})
	if err != nil || len(prs) != 0 {
		t.Errorf("readPRs = %v, %v; want no PRs and no error", prs, err)
	}
}

func TestParsePR(t *testing.T) {
	for _, tc := range []struct {
		c    commit
		want *pr
	}{
		{commit{subject: "Merge pull request #12 from o/issue-12", body: "feat: x\n\nmore", parents: []string{"a", "b"}},
			&pr{number: 12, branch: "issue-12", title: "feat: x", head: "b"}},
		{commit{subject: "fix(status): y (#30)", parents: []string{"a"}},
			&pr{number: 30, title: "fix(status): y", base: "a"}},
		{commit{subject: "Merge branch 'main' into x", parents: []string{"a", "b"}}, nil},
		{commit{subject: "direct commit", parents: []string{"a"}}, nil},
	} {
		got := parsePR(&tc.c)
		if got != nil {
			got.merge, got.when = "", time.Time{}
			if got.head == tc.c.sha {
				got.head = ""
			}
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("parsePR(%q) = %+v, want %+v", tc.c.subject, got, tc.want)
		}
	}
}

func TestCounted(t *testing.T) {
	for p, want := range map[string]bool{
		"cmd/polako/main.go":              true,
		"cmd/polako/main_test.go":         false,
		"skills/implement-issue/SKILL.md": true,
		"scripts/check.sh":                true,
		".github/workflows/ci.yml":        true,
		"docs/reference.md":               false,
		"cmd/polako/testdata/fake/x.go":   false,
		"skills/implement-issue/notes.md": false,
	} {
		if got := counted(p); got != want {
			t.Errorf("counted(%q) = %v, want %v", p, got, want)
		}
	}
}
