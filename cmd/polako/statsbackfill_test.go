package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const contentsRoot = "repos/" + testStatsRepo + "/contents/"

// oldRun is one run record of repo's issue n.
func oldRun(repo string, n int) string {
	return fmt.Sprintf(`{"v":1,"kind":"run","ts":"2026-08-20T09:00:00Z","repo":%q,"issue":%d,"cost_usd":1}`+"\n", repo, n)
}

// backfillPath is where content goes: named by itself, so a rerun can't add a
// second copy.
func backfillPath(slug, content string) string {
	return contentsRoot + slug + "/backfill/" + fmt.Sprintf("%x", sha256.Sum256([]byte(content)))[:12] + ".jsonl"
}

func recordsDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// repoHolding is the download of a stats repo with these files.
func repoHolding(t *testing.T, files map[string]string) *statsRepoRead {
	t.Helper()
	read := &statsRepoRead{name: testStatsRepo}
	if len(files) > 0 {
		sources, err := tarballSources(tarball(t, files))
		if err != nil {
			t.Fatal(err)
		}
		read.sources, read.files = sources, len(sources)
	}
	return read
}

// The whole verb, on the machine's own records: the first stats sends them
// all, the next sends none, and a typed -metrics never sends.
func TestStatsBackfillsOnceFromTheOwnMetricsDirectory(t *testing.T) {
	dir := fixtureDir(t)
	t.Setenv("POLAKO_METRICS", dir)
	run := func(st *ghState, args ...string) (out, errOut, warned string, puts []statsPut) {
		t.Helper()
		st.StatsRepos = map[string]string{testStatsRepo: "PRIVATE"}
		cfg, log, _ := statsRepoCfg(t, st)
		cfg.claudeBin = "polako-no-such-claude"
		var o, e bytes.Buffer
		if err := runStatsWith(cfg, append([]string{"-stats-repo", testStatsRepo}, args...), &o, &e, fixtureNow, report{}); err != nil {
			t.Fatal(err)
		}
		for _, kv := range cfg.env {
			if path, ok := strings.CutPrefix(kv, fakeGhEnv+"="); ok {
				puts = finalGhState(t, path).StatsPuts
			}
		}
		return o.String(), e.String(), log.String(), puts
	}

	// A repo with no commit gets everything but the torn last line: the 11 the
	// report counts, an ending a later one overtook, and a newer version's kind.
	out, _, warned, puts := run(&ghState{})
	if !strings.HasSuffix(out, "\nSent 13 records to acme/numbers\n") || strings.Count(out, "Sent ") != 1 {
		t.Errorf("want the count last, once:\n%s", out)
	}
	checkOneWarning(t, warned, "")
	uploaded, lines := map[string]string{}, 0
	for _, p := range puts {
		uploaded[strings.TrimPrefix(p.Path, contentsRoot)] = p.Content
		lines += strings.Count(p.Content, "\n")
	}
	if len(puts) != 2 || lines != 13 {
		t.Fatalf("%d uploads of %d lines, want one per local file and 13", len(puts), lines)
	}

	out, _, warned, puts = run(&ghState{StatsTarball: tarball(t, uploaded)})
	if len(puts) != 0 || strings.Contains(out, "Sent ") {
		t.Errorf("a rerun sent %d files:\n%s", len(puts), out)
	}
	checkOneWarning(t, warned, "")

	// -json keeps stdout to its one document.
	out, errOut, _, _ := run(&ghState{}, "-json")
	decodeStats(t, out)
	if errOut != "\nSent 13 records to acme/numbers\n" {
		t.Errorf("stderr = %q, want the count", errOut)
	}

	for name, tc := range map[string]struct {
		st   ghState
		args []string
	}{
		"a typed -metrics":  {args: []string{"-metrics", dir}},
		"-stats-repo off":   {args: []string{"-stats-repo", "off"}},
		"a failed download": {st: ghState{StatsTarball: []byte("<html>")}},
	} {
		if out, _, _, puts := run(&tc.st, tc.args...); len(puts) != 0 || strings.Contains(out, "Sent ") {
			t.Errorf("%s: sent %d files:\n%s", name, len(puts), out)
		}
	}
}

func TestStatsBackfillSendsOnlyWhatIsMissing(t *testing.T) {
	t.Parallel()
	a, b, c := oldRun("r/r", 1), oldRun("r/r", 2), oldRun("r/r", 3)
	for name, tc := range map[string]struct {
		local, repo map[string]string
		want        map[string]string // slug → content
		sent        int
	}{
		"part of it uploaded": {
			local: map[string]string{"r--r.jsonl": a + b + c},
			repo:  map[string]string{"r--r/2026-08/aaaa1111.jsonl": b},
			want:  map[string]string{"r--r": a + c}, sent: 2,
		},
		"held under another name": {
			local: map[string]string{"r--r.jsonl": a},
			repo:  map[string]string{"elsewhere/backfill/0.jsonl": a},
		},
		"a file with its own gap each": {
			local: map[string]string{"r--r.jsonl": a, "o--o.jsonl": oldRun("o/o", 1)},
			want:  map[string]string{"r--r": a, "o--o": oldRun("o/o", 1)}, sent: 2,
		},
		// Two real runs can write the same bytes; the reader counts both.
		"a repeat in one file": {
			local: map[string]string{"r--r.jsonl": a + a},
			want:  map[string]string{"r--r": a + a}, sent: 2,
		},
		"a file copied beside itself": {
			local: map[string]string{"r--r.jsonl": a + b, "r--r copy.jsonl": a + b},
			want:  map[string]string{"r--r_copy": a + b}, sent: 2,
		},
		"torn, blank and CRLF lines": {
			local: map[string]string{"r--r.jsonl": strings.TrimSuffix(a, "\n") + "\r\n\n" + b[:20]},
			want:  map[string]string{"r--r": a}, sent: 1,
		},
		// The record is whole, only its newline is missing.
		"no newline at the end": {
			local: map[string]string{"r--r.jsonl": strings.TrimSuffix(a, "\n")},
			want:  map[string]string{"r--r": a}, sent: 1,
		},
		"JSON that isn't a record": {
			local: map[string]string{
				"r--r.jsonl":       a + `{"kind":"note","text":"secret"}` + "\n" + `{"repo":"r/r","text":"secret"}` + "\n",
				"transcript.jsonl": `{"type":"assistant","message":{"content":"secret"}}` + "\n",
			},
			want: map[string]string{"r--r": a}, sent: 1,
		},
		"no local records": {},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			log := captureLog(t)
			cfg, state := uploadCfg(t, &ghState{})
			if got := backfillStats(context.Background(), cfg, recordsDir(t, tc.local), repoHolding(t, tc.repo)); got != tc.sent {
				t.Errorf("sent %d, want %d", got, tc.sent)
			}
			puts := finalGhState(t, state).StatsPuts
			if len(puts) != len(tc.want) {
				t.Errorf("%d uploads, want %d: %+v", len(puts), len(tc.want), puts)
			}
			got := map[string]string{}
			for _, p := range puts {
				got[p.Path] = p.Content
			}
			for slug, content := range tc.want {
				if path := backfillPath(slug, content); got[path] != content {
					t.Errorf("%s = %q, want %q (uploads %v)", path, got[path], content, got)
				}
			}
			checkOneWarning(t, log.String(), "")
		})
	}
}

func TestStatsBackfillFailures(t *testing.T) {
	t.Parallel()
	// The smaller goes first, though its name sorts last.
	big, small := oldRun("a/a", 2)+oldRun("a/a", 3), oldRun("b/b", 1)
	fail := func(times int, stderr string) ghState {
		return ghState{FailWith: map[string]*fakeFailure{"api stats-put": {Times: times, Stderr: stderr}}}
	}
	for _, tc := range []struct {
		name string
		st   ghState
		sent int
		puts int
		warn string
	}{
		// Already there under its content's name: the next file still goes.
		{"already there", ghState{StatsFiles: map[string]string{backfillPath("b--b", small): "blob"}}, 2, 1, ""},
		{"the branch moved", fail(1, "gh: is at a but expected b (HTTP 409)"), 3, 2, ""},
		{"a branch rule", fail(2, "gh: is at a but expected b (HTTP 409)"), 0, 0,
			"Older run data not uploaded to acme/numbers (GitHub refused the write twice, check the repo has no branch rule that blocks a push) — the next stats tries again; to only read that repo, pass -metrics "},
		{"read-only token", fail(1, "gh: Not Found (HTTP 404)"), 0, 0, "(GitHub won't let this account write there"},
		// What landed first still counts, and nothing is tried after.
		{"a failure partway", ghState{FailWith: map[string]*fakeFailure{"api stats-put": {After: 1, Times: 1, Stderr: "gh: HTTP 502"}}}, 1, 1,
			"(GitHub had a server error)"},
		{"no answer", ghState{StatsPutHangs: true}, 0, 0, "(gh didn't answer in "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			log := captureLog(t)
			cfg, state := uploadCfg(t, &tc.st)
			if tc.st.StatsPutHangs {
				cfg.statsRepoTimeout = 500 * time.Millisecond
			}
			dir := recordsDir(t, map[string]string{"a--a.jsonl": big, "b--b.jsonl": small})
			if got := backfillStats(context.Background(), cfg, dir, repoHolding(t, nil)); got != tc.sent {
				t.Errorf("sent %d, want %d", got, tc.sent)
			}
			if got := len(finalGhState(t, state).StatsPuts); got != tc.puts {
				t.Errorf("%d uploads, want %d", got, tc.puts)
			}
			checkOneWarning(t, log.String(), tc.warn)
		})
	}
}

// A shift refuses the repo it works on, since an upload is a commit to the
// default branch. stats finds that out from the records.
func TestStatsBackfillRefusesARepoPolakoWorkedOn(t *testing.T) {
	t.Parallel()
	log := captureLog(t)
	cfg, state := uploadCfg(t, &ghState{})
	own := oldRun("Acme/Numbers", 1)
	dir := recordsDir(t, map[string]string{"Acme--Numbers.jsonl": own, "r--r.jsonl": oldRun("r/r", 1)})
	if got := backfillStats(context.Background(), cfg, dir, repoHolding(t, nil)); got != 0 {
		t.Errorf("sent %d, want 0", got)
	}
	checkPuts(t, state)
	checkOneWarning(t, log.String(), "Stats repo acme/numbers is a repo polako has worked on, so stats won't commit run data to it")
}
