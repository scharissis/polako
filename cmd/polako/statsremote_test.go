package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// tarball is a repo's archive as GitHub builds one: a pax header naming the
// commit, then everything under one <owner>-<repo>-<sha>/ folder.
func tarball(t *testing.T, files map[string]string) []byte {
	t.Helper()
	const root = "acme-numbers-1a2b3c4/"
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	add := func(h *tar.Header, body string) {
		h.Size = int64(len(body))
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	add(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header",
		PAXRecords: map[string]string{"comment": "1a2b3c4"}}, "")
	add(&tar.Header{Typeflag: tar.TypeDir, Name: root, Mode: 0o755}, "")
	for _, name := range slices.Sorted(maps.Keys(files)) {
		add(&tar.Header{Typeflag: tar.TypeReg, Name: root + name, Mode: 0o644}, files[name])
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func localRecords(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "scharissis--polako.jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// remoteStats runs stats over dir with the stats repo st holds. calls is the
// gh argv log, a line each.
func remoteStats(t *testing.T, st *ghState, now time.Time, args ...string) (out, warned, calls string) {
	t.Helper()
	st.StatsRepos = map[string]string{testStatsRepo: "PRIVATE"}
	cfg, log, _ := statsRepoCfg(t, st)
	cfg.claudeBin = "polako-no-such-claude"
	ghLog := filepath.Join(t.TempDir(), "calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, ghLog)
	if st.StatsTarballHangs {
		cfg.statsRepoTimeout = time.Second
	}
	var buf, errOut bytes.Buffer
	if err := runStatsWith(cfg, append([]string{"-stats-repo", testStatsRepo}, args...), &buf, &errOut, now, report{}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(ghLog)
	if err != nil {
		t.Fatal(err)
	}
	return buf.String(), log.String(), string(b)
}

func decodeStats(t *testing.T, out string) statsDoc {
	t.Helper()
	var doc statsDoc
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("decoding -json: %v\n%s", err, out)
	}
	return doc
}

// The repo holds this machine's own uploads beside another's. The report is
// the local totals plus only what the other machine recorded.
func TestStatsReadsTheStatsRepoBesideLocalFiles(t *testing.T) {
	t.Parallel()
	local := strings.TrimPrefix(fixtureMain, "\n")
	other := strings.TrimPrefix(fixtureOther, "\n") // one $1.00 run and its merge
	lines := strings.SplitAfter(local, "\n")
	const shared = 5
	st := &ghState{StatsTarball: tarball(t, map[string]string{
		"README.md": "# polako-stats\n",
		"scharissis--polako/2026-08/aaaa1111.jsonl": strings.Join(lines[:shared], ""),
		"scharissis--other/2026-08/bbbb2222.jsonl":  other,
	})}
	dir := localRecords(t, local)

	want := decodeStats(t, stats(t, "-metrics", dir, "-json"))
	out, warned, calls := remoteStats(t, st, fixtureNow, "-metrics", dir, "-json")
	got := decodeStats(t, out)
	if got.Runs.Total != want.Runs.Total+1 || got.Cost.TotalUSD != want.Cost.TotalUSD+1 || got.Issues.Done != want.Issues.Done+1 {
		t.Errorf("runs %d, cost %v, done %d; want the local %d, %v, %d plus one run of $1 and one issue",
			got.Runs.Total, got.Cost.TotalUSD, got.Issues.Done, want.Runs.Total, want.Cost.TotalUSD, want.Issues.Done)
	}
	if got.Source.Duplicates != shared || got.Source.Files != 3 {
		t.Errorf("source = %+v, want %d duplicates over 3 files", got.Source, shared)
	}
	if r := got.Source.StatsRepo; r == nil || *r != (statsDocRepo{testStatsRepo, 2}) {
		t.Errorf("source.stats_repo = %+v, want %s with 2 files", r, testStatsRepo)
	}
	if want.Source.StatsRepo != nil {
		t.Errorf("no stats repo, but source.stats_repo = %+v", want.Source.StatsRepo)
	}
	if warned != "" {
		t.Errorf("want silence, got:\n%s", warned)
	}
	if n := strings.Count(calls, "/tarball"); n != 1 {
		t.Errorf("%d downloads, want 1:\n%s", n, calls)
	}

	text, _, _ := remoteStats(t, st, fixtureNow, "-metrics", dir)
	if !hasLine(text, "Read 3 files (2 from acme/numbers), 11 records (1 unreadable line skipped, 5 duplicate lines skipped)") {
		t.Errorf("the Read line should name the repo:\n%s", text)
	}
}

// Two real runs can write the same bytes, so a repeat inside one uploaded
// file counts twice, and still twice when this machine holds both too.
func TestStatsKeepsIdenticalRunsInOneUploadedFile(t *testing.T) {
	t.Parallel()
	crash := `{"v":1,"kind":"run","ts":"2026-08-20T09:00:00Z","ended":"2026-08-20T09:00:00Z","repo":"r/r","issue":7,"reason":"implement","attempt":1,"status":"crash","outcome":"nothing"}` + "\n"
	for name, dir := range map[string]string{"remote only": t.TempDir(), "on both": localRecords(t, crash+crash)} {
		st := &ghState{StatsTarball: tarball(t, map[string]string{"r--r/2026-08/aaaa1111.jsonl": crash + crash})}
		out, _, _ := remoteStats(t, st, fixtureNow, "-metrics", dir, "-json")
		if got := decodeStats(t, out).Runs.Total; got != 2 {
			t.Errorf("%s: %d runs, want 2", name, got)
		}
	}
}

// -window session reads every source twice: once for the anchor, which here
// only the repo has, and once for the report. The download is still one.
func TestStatsWindowSessionReadsTheStatsRepoTwice(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 8, 25, 12, 0, 0, 0, time.UTC)
	dir := localRecords(t, `{"v":1,"kind":"run","ts":"2026-08-25T10:00:00Z","repo":"r/r","issue":3,"cost_usd":1}`+"\n")
	earlier := `{"v":1,"kind":"run","ts":"2026-08-25T08:30:00Z","repo":"r/r","issue":2,"cost_usd":2}` + "\n"
	st := &ghState{StatsTarball: tarball(t, map[string]string{"r--r/2026-08/aaaa1111.jsonl": earlier})}
	out, _, calls := remoteStats(t, st, now, "-metrics", dir, "-window", "session", "-json")
	got := decodeStats(t, out)
	if got.Window == nil || got.Window.From != "2026-08-25T08:30:00Z" {
		t.Errorf("window = %+v, want it anchored to the repo's 08:30 run", got.Window)
	}
	if got.Runs.Total != 2 || got.Cost.TotalUSD != 3 {
		t.Errorf("%d runs, $%v; want 2 and $3", got.Runs.Total, got.Cost.TotalUSD)
	}
	if n := strings.Count(calls, "/tarball"); n != 1 {
		t.Errorf("%d downloads, want 1", n)
	}
}

// -shift last is the newest shift anywhere, another machine's included, and
// -stats-repo off brings it back to this one's.
func TestStatsShiftLastCountsTheStatsRepo(t *testing.T) {
	t.Parallel()
	run := func(day, shift string) string {
		return `{"v":1,"kind":"run","ts":"2026-08-` + day + `T09:00:00Z","repo":"r/r","issue":1,"shift":"` + shift + `","cost_usd":1}` + "\n"
	}
	dir := localRecords(t, run("20", "aaaa1111"))
	st := &ghState{StatsTarball: tarball(t, map[string]string{"r--r/2026-08/bbbb2222.jsonl": run("21", "bbbb2222")})}
	out, _, _ := remoteStats(t, st, fixtureNow, "-metrics", dir, "-shift", "last", "-json")
	if got := decodeStats(t, out); got.Scope.Shift != "bbbb2222" || got.Runs.Total != 1 {
		t.Errorf("shift %q, %d runs; want bbbb2222's one", got.Scope.Shift, got.Runs.Total)
	}
	if got := decodeStats(t, stats(t, "-metrics", dir, "-shift", "last", "-json")); got.Scope.Shift != "aaaa1111" {
		t.Errorf("without the repo: shift %q, want aaaa1111", got.Scope.Shift)
	}
}

// A teammate's shift handed #12 over and uploaded that. This machine finished
// it but stopped before the merge, so only GitHub knows. The hand-over must
// not stand in for the ending. With nobody's run after it, it still does.
func TestStatsLooksPastATeammatesHandOver(t *testing.T) {
	t.Parallel()
	theirs := `{"v":1,"kind":"run","ts":"2026-08-20T09:00:00Z","ended":"2026-08-20T09:30:00Z","repo":"r/r","issue":12,"reason":"implement","status":"ok","outcome":"nothing","cost_usd":1}` + "\n" +
		`{"v":1,"kind":"issue","ts":"2026-08-20T10:00:00Z","repo":"r/r","issue":12,"outcome":"handed_off"}` + "\n"
	mine := `{"v":1,"kind":"run","ts":"2026-08-20T11:00:00Z","ended":"2026-08-20T11:30:00Z","repo":"r/r","issue":12,"pr":34,"reason":"implement","status":"ok","outcome":"opened_pr","cost_usd":2}` + "\n"
	merged := map[string]*fakePR{"issue-12": {Number: 34, State: "MERGED", MergedAt: "2026-08-20T15:00:00Z", ClosedAt: "2026-08-20T15:00:00Z"}}
	repo := tarball(t, map[string]string{"r--r/2026-08/aaaa1111.jsonl": theirs})

	out, _, _ := remoteStats(t, &ghState{StatsTarball: repo, PRs: merged}, fixtureNow, "-metrics", localRecords(t, mine), "-json")
	if got := decodeStats(t, out).Issues; !reflect.DeepEqual(got.Terminal, map[string]int{issueMerged: 1}) || got.FromGitHub != 1 {
		t.Errorf("issues = %+v, want #12 merged, from GitHub", got)
	}
	out, _, _ = remoteStats(t, &ghState{StatsTarball: repo, PRs: merged}, fixtureNow, "-metrics", t.TempDir(), "-json")
	if got := decodeStats(t, out).Issues; !reflect.DeepEqual(got.Terminal, map[string]int{issueHandedOff: 1}) {
		t.Errorf("issues = %+v, want #12 handed off", got)
	}
}

// A repo with no commit has no tarball to give. That's no files, not a
// failure.
func TestStatsReadsAnEmptyStatsRepo(t *testing.T) {
	t.Parallel()
	out, warned, _ := remoteStats(t, &ghState{}, fixtureNow, "-metrics", fixtureDir(t))
	if !hasLine(out, "Read 2 files (0 from acme/numbers), 11 records") {
		t.Errorf("the Read line should say the repo held nothing:\n%s", out)
	}
	checkOneWarning(t, warned, "")

	empty := t.TempDir()
	out, _, _ = remoteStats(t, &ghState{}, fixtureNow, "-metrics", empty)
	if !strings.Contains(out, "No run data in "+empty+" or acme/numbers\n") {
		t.Errorf("with no records anywhere, both places should be named:\n%s", out)
	}
}

// A download that fails says so once, and the report is the local one.
func TestStatsReportsLocalDataWhenTheDownloadFails(t *testing.T) {
	t.Parallel()
	whole := tarball(t, map[string]string{"r--r/2026-08/aaaa1111.jsonl": strings.TrimPrefix(fixtureOther, "\n")})
	refused := func(stderr string) ghState {
		return ghState{StatsTarball: whole, FailWith: map[string]*fakeFailure{"api stats-tarball": {Times: 1, Stderr: stderr}}}
	}
	for _, tc := range []struct {
		name string
		st   ghState
		why  string
	}{
		{"network down", ghState{StatsTarball: whole, FailReads: map[string]int{"api stats-tarball": 1}}, "GitHub gave no usable answer, check `gh auth status`"},
		{"no answer", ghState{StatsTarball: whole, StatsTarballHangs: true}, "gh didn't answer in 1s"},
		{"can't read the files", refused("gh: Not Found (HTTP 404)"), "GitHub won't let this account read its files, check `gh auth status` and that the token can read the repo's contents)"},
		{"token lacks the scope", refused("gh: Resource not accessible by personal access token (HTTP 403)"), "GitHub won't let this account read its files"},
		{"rate limit", refused("gh: API rate limit exceeded (HTTP 403)"), "GitHub's rate limit is used up, wait for it to reset"},
		{"server error", refused("gh: HTTP 502"), "GitHub had a server error"},
		{"nobody knows if it's empty", ghState{FailReads: map[string]int{"api stats-empty": 1}}, "GitHub gave no usable answer"},
		{"cut short", ghState{StatsTarball: whole[:len(whole)/2]}, "the download was cut short or isn't an archive"},
		{"not an archive", ghState{StatsTarball: []byte("<html>sign in</html>")}, "the download was cut short or isn't an archive"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := fixtureDir(t)
			want := decodeStats(t, stats(t, "-metrics", dir, "-json"))
			out, warned, _ := remoteStats(t, &tc.st, fixtureNow, "-metrics", dir, "-json")
			if got := decodeStats(t, out); !reflect.DeepEqual(got.Source, want.Source) || !reflect.DeepEqual(got.Cost, want.Cost) {
				t.Errorf("not the local report:\n got %+v\nwant %+v", got.Source, want.Source)
			}
			checkOneWarning(t, warned, "Couldn't read the stats repo acme/numbers ("+tc.why)
			checkOneWarning(t, warned, "this report covers local records only")
		})
	}
}

// statsReadSample is run-data.md's sample of the Read line with a stats repo:
// a laptop's own history, already uploaded, beside a desktop's.
func statsReadSample(t *testing.T) string {
	t.Helper()
	local := strings.TrimPrefix(fixtureMain, "\n")
	local = local[:strings.LastIndex(local, "\n")+1] // without the torn line
	st := &ghState{StatsTarball: tarball(t, map[string]string{
		"scharissis--polako/2026-08/7f3a91c4.jsonl": local,
		"scharissis--other/2026-08/2c90d1be.jsonl":  strings.TrimPrefix(fixtureOther, "\n"),
	})}
	out, _, _ := remoteStats(t, st, fixtureNow, "-metrics", localRecords(t, local))
	for line := range strings.Lines(out) {
		if strings.HasPrefix(strings.TrimSpace(line), "Read ") {
			return strings.ReplaceAll(line, testStatsRepo, "you/polako-stats")
		}
	}
	t.Fatalf("stats printed no Read line:\n%s", out)
	return ""
}
