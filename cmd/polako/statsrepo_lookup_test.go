package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const ownStatsRepo = fakeViewerLogin + "/" + statsRepoName

func TestStatsRepoResolves(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		spec  string
		st    ghState
		want  string
		why   statsRepoWhy
		warn  string // the one warning, "" for silence
		calls int
	}{
		{name: "missing", why: statsRepoMissing, calls: 1},
		{name: "private", st: ghState{StatsRepos: map[string]string{ownStatsRepo: "PRIVATE"}}, want: ownStatsRepo, calls: 1},
		{name: "public", st: ghState{StatsRepos: map[string]string{ownStatsRepo: "PUBLIC"}}, why: statsRepoNotPrivate,
			warn: ownStatsRepo + " is public, so polako won't use it — make it private, or pass -stats-repo off", calls: 1},
		{name: "internal", st: ghState{StatsRepos: map[string]string{ownStatsRepo: "INTERNAL"}}, why: statsRepoNotPrivate,
			warn: "is internal, so polako won't use it — make it private, or pass -stats-repo off", calls: 1},
		{name: "off", spec: "off", st: ghState{StatsRepos: map[string]string{ownStatsRepo: "PUBLIC"}}, why: statsRepoOff},
		{name: "off in capitals", spec: " OFF ", why: statsRepoOff},
		{name: "named", spec: "acme/numbers", want: "acme/numbers", calls: 1,
			st: ghState{StatsRepos: map[string]string{"acme/numbers": "PRIVATE", ownStatsRepo: "PUBLIC"}}},
		{name: "named and public", spec: "acme/numbers", st: ghState{StatsRepos: map[string]string{"acme/numbers": "PUBLIC"}},
			why: statsRepoNotPrivate, warn: "acme/numbers is public", calls: 1},
		{name: "named and missing", spec: "acme/numbers", why: statsRepoMissing, calls: 1},
		{name: "not owner/name", spec: "numbers", why: statsRepoLookupFailed,
			warn: `-stats-repo "numbers" isn't owner/name or off, so this run has no stats repo — fix the flag or POLAKO_STATS_REPO`},
		{name: "network down", st: ghState{FailReads: map[string]int{"api stats-repo": 1}}, why: statsRepoLookupFailed,
			warn: "Couldn't look up the stats repo (GitHub gave no usable answer, check `gh auth status`) — carrying on without it", calls: 1},
		{name: "token refused", why: statsRepoLookupFailed, calls: 1,
			st:   ghState{FailWith: map[string]*fakeFailure{"api stats-repo": {Times: 1, Stderr: "gh: Bad credentials (HTTP 401)"}}},
			warn: "(GitHub refused gh's token, check `gh auth status`)"},
		{name: "GitHub down", why: statsRepoLookupFailed, calls: 1,
			st:   ghState{FailWith: map[string]*fakeFailure{"api stats-repo": {Times: 1, Stderr: "gh: HTTP 502"}}},
			warn: "(GitHub had a server error)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg, log, calls := statsRepoCfg(t, &tc.st)
			got, why := resolveStatsRepo(context.Background(), cfg, tc.spec)
			if got != tc.want || why != tc.why {
				t.Errorf("resolveStatsRepo = %q, %q; want %q, %q", got, why, tc.want, tc.why)
			}
			if n := len(calls()); n != tc.calls {
				t.Errorf("%d lookups, want %d", n, tc.calls)
			}
			checkOneWarning(t, log.String(), tc.warn)
		})
	}
}

// checkOneWarning wants exactly one logged line, holding warn, or none.
func checkOneWarning(t *testing.T, log, warn string) {
	t.Helper()
	if warn == "" {
		if log != "" {
			t.Errorf("want silence, got:\n%s", log)
		}
		return
	}
	if strings.Count(log, "\n") != 1 || !strings.Contains(log, warn) {
		t.Errorf("want one line with %q, got:\n%s", warn, log)
	}
}

func TestStatsRepoLookupTimesOut(t *testing.T) {
	t.Parallel()
	cfg, log, _ := statsRepoCfg(t, &ghState{StatsRepoHangs: true, StatsRepos: map[string]string{ownStatsRepo: "PRIVATE"}})
	cfg.statsRepoTimeout = time.Second
	if got, why := resolveStatsRepo(context.Background(), cfg, ""); got != "" || why != statsRepoLookupFailed {
		t.Errorf("resolveStatsRepo = %q, %q; want none, lookup failed", got, why)
	}
	checkOneWarning(t, log.String(), "(gh didn't answer in 1s) — carrying on without it; pass -stats-repo off")
}

// stats runs with no gh installed, so its warning has to name that.
func TestStatsRepoWithNoGh(t *testing.T) {
	t.Parallel()
	log := captureLog(t)
	cfg := config{dir: t.TempDir(), ghBin: "polako-no-such-gh", ui: testUI(t)}
	if got, why := resolveStatsRepo(context.Background(), cfg, ""); got != "" || why != statsRepoLookupFailed {
		t.Errorf("resolveStatsRepo = %q, %q; want none, lookup failed", got, why)
	}
	checkOneWarning(t, log.String(), "(gh isn't on PATH, install it to use one)")
}

// An upload commits to the default branch, which on the repo being worked on
// is a person's to move.
func TestStatsRepoRefusesTheRepoBeingWorkedOn(t *testing.T) {
	t.Parallel()
	cfg, log, _ := statsRepoCfg(t, &ghState{StatsRepos: map[string]string{"acme/app": "PRIVATE"}})
	cfg.repo = "Acme/App"
	if got, why := resolveStatsRepo(context.Background(), cfg, "acme/app"); got != "" || why != statsRepoIsWorkRepo {
		t.Errorf("resolveStatsRepo = %q, %q; want none, %q", got, why, statsRepoIsWorkRepo)
	}
	checkOneWarning(t, log.String(), "acme/app is the repo being worked on, so polako won't commit run data to it — name another private repo")
}

// Ctrl+C during the lookup isn't gh failing.
func TestStatsRepoInterruptedSaysNothing(t *testing.T) {
	t.Parallel()
	cfg, log, _ := statsRepoCfg(t, &ghState{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got, why := resolveStatsRepo(ctx, cfg, ""); got != "" || why != statsRepoLookupFailed {
		t.Errorf("resolveStatsRepo = %q, %q; want none, lookup failed", got, why)
	}
	checkOneWarning(t, log.String(), "")
}

// Replies no fake gives: only NOT_FOUND means missing.
func TestStatsRepoReadsTheAnswer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
		want       statsRepoWhy
	}{
		{"an org's SSO refusal", `{"data":{"repository":null},"errors":[{"type":"FORBIDDEN"}]}`, statsRepoLookupFailed},
		{"not found beside another error", `{"data":{"repository":null},"errors":[{"type":"NOT_FOUND"},{"type":"RATE_LIMITED"}]}`, statsRepoLookupFailed},
		{"null with no error", `{"data":{"viewer":{"login":"a","repository":null}}}`, statsRepoMissing},
		{"no data", `{"errors":[{"type":"RATE_LIMITED"}]}`, statsRepoLookupFailed},
		{"a REST error body", `{"message":"Bad credentials"}`, statsRepoLookupFailed},
		{"nothing", ``, statsRepoLookupFailed},
		{"no visibility", `{"data":{"repository":{"nameWithOwner":"a/b"}}}`, statsRepoLookupFailed},
	} {
		if _, why := readStatsRepoAnswer([]byte(tc.body)); why != tc.want {
			t.Errorf("%s: why = %q, want %q", tc.name, why, tc.want)
		}
	}
}

// Each verb's startup makes the lookup once, with its own -stats-repo.
func TestStatsRepoLookedUpAtStartup(t *testing.T) {
	t.Parallel()
	state := func() *ghState {
		return &ghState{Repo: "o/n", Issues: map[string]*fakeIssue{},
			StatsRepos: map[string]string{"acme/numbers": "PRIVATE"}}
	}
	for name, start := range map[string]func(ctx context.Context, cfg *config) error{
		"work and design": func(ctx context.Context, cfg *config) error { return preflightShared(ctx, cfg, nil) },
		"plan and health": func(ctx context.Context, cfg *config) error {
			_, err := intakePreflight(ctx, cfg, &intakeOptions{}, "health", false)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, checkout := upstream(t)
			cfg, _ := drainConfig(t, "stream", state())
			cfg.dir = checkout
			ghLog := filepath.Join(t.TempDir(), "gh.log")
			setFakeEnv(&cfg, fakeGhLogEnv, ghLog)
			cfg.statsRepoSpec = "acme/numbers"
			if err := start(context.Background(), &cfg); err != nil {
				t.Fatal(err)
			}
			if n := len(statsRepoCalls(t, ghLog)); n != 1 || cfg.statsRepo != "acme/numbers" {
				t.Errorf("%d lookups, statsRepo %q; want 1 and acme/numbers", n, cfg.statsRepo)
			}
		})
	}
	t.Run("intake flag reaches the config", func(t *testing.T) {
		t.Parallel()
		cfg, err := intakeConfig(&intakeOptions{maxIssues: 1, metrics: metricsOff, statsRepo: "acme/numbers"})
		if err != nil || cfg.statsRepoSpec != "acme/numbers" {
			t.Errorf("statsRepoSpec = %q, %v; want acme/numbers", cfg.statsRepoSpec, err)
		}
	})
	t.Run("stats", func(t *testing.T) {
		t.Parallel()
		cfg, log, calls := statsRepoCfg(t, &ghState{StatsRepos: map[string]string{"acme/numbers": "PUBLIC"}})
		stats := func(args ...string) string {
			t.Helper()
			var out bytes.Buffer
			if err := runStatsWith(cfg, append([]string{"-metrics", t.TempDir()}, args...), &out, &out, fixtureNow, report{}); err != nil {
				t.Fatal(err)
			}
			return out.String()
		}
		if out := stats("-stats-repo", "acme/numbers", "-json"); strings.Contains(out, "acme/numbers") {
			t.Errorf("the warning reached the JSON document:\n%s", out)
		}
		checkOneWarning(t, log.String(), "acme/numbers is public")
		stats("-stats-repo", "off")
		if n := len(calls()); n != 1 {
			t.Errorf("%d lookups, want 1: -stats-repo off makes none", n)
		}
	})
}
