package main

// The advice rows: never required, so these tests only check status/detail,
// never setupFailed.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupCIWorkflowRow(t *testing.T) {
	t.Parallel()
	if row := setupCIWorkflowRow(config{dir: t.TempDir()}); row.status != setupMissing || row.required {
		t.Errorf("row = %+v, want missing and not required with no .github/workflows", row)
	}

	dir := t.TempDir()
	wf := filepath.Join(dir, ".github", "workflows")
	if err := os.MkdirAll(wf, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", wf, err)
	}
	if err := os.WriteFile(filepath.Join(wf, "ci.yml"), []byte("on: push\n"), 0o644); err != nil {
		t.Fatalf("writing ci.yml: %v", err)
	}
	if row := setupCIWorkflowRow(config{dir: dir}); row.status != setupOK {
		t.Errorf("row = %+v, want ok with a workflow present", row)
	}
}

// A review finding: a real read failure on .github/workflows (here, it
// exists as a plain file, not a directory) must not read as "no CI".
func TestSetupCIWorkflowRowUnknownOnAReadFailure(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".github"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".github", "workflows"), nil, 0o644); err != nil {
		t.Fatalf("writing: %v", err)
	}
	if row := setupCIWorkflowRow(config{dir: dir}); row.status != setupUnknown {
		t.Errorf("row = %+v, want %q — a real read failure, not \"no CI\"", row, setupUnknown)
	}
}

func TestSetupBranchProtectionRow(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)

	cfg := setupCfg(t, &ghState{BranchProtected: true}, checkout)
	if row := setupBranchProtectionRow(context.Background(), cfg, "", true); row.status != setupOK {
		t.Errorf("protected: row = %+v, want ok", row)
	}

	cfg = setupCfg(t, &ghState{}, checkout)
	if row := setupBranchProtectionRow(context.Background(), cfg, "", true); row.status != setupMissing || row.required {
		t.Errorf("unprotected: row = %+v, want missing and not required (advice only)", row)
	}

	cfg = setupCfg(t, &ghState{NoAdminAccess: true}, checkout)
	row := setupBranchProtectionRow(context.Background(), cfg, "", true)
	if row.status != setupUnknown {
		t.Errorf("no admin access: row = %+v, want %q", row, setupUnknown)
	}
	if !strings.Contains(row.detail, "admin") {
		t.Errorf("detail = %q, want it to name the admin requirement", row.detail)
	}

	// Issue #738: a private repo on the free plan gets a 403 even on the
	// owner's token. That's the plan, not the token — say so.
	cfg = setupCfg(t, &ghState{BranchProtectionPlanGated: true}, checkout)
	row = setupBranchProtectionRow(context.Background(), cfg, "", true)
	if row.status != setupMissing || row.required {
		t.Errorf("plan-gated: row = %+v, want missing and not required (advice only)", row)
	}
	if !strings.Contains(row.detail, "not available on this plan") || !strings.Contains(row.detail, "advice only") ||
		strings.Contains(row.detail, "admin") {
		t.Errorf("plan-gated: detail = %q, want the plan named, advice only, no admin claim", row.detail)
	}
}

// A review finding: on a -dir that isn't a git checkout at all, this row
// must say so rather than the more general (and here misleading)
// "origin/HEAD does not resolve" — the same distinction setupOriginHeadRow
// already draws for the same underlying git failure.
func TestSetupBranchProtectionRowNamesANonCheckout(t *testing.T) {
	t.Parallel()
	cfg := config{dir: t.TempDir()} // no .git here at all
	row := setupBranchProtectionRow(context.Background(), cfg, "", true)
	if row.status != setupUnknown || !strings.Contains(row.detail, "not a git checkout") {
		t.Errorf("row = %+v, want it to name -dir as not a git checkout", row)
	}
}

func TestSetupBranchProtectionRowUnknownWithoutRepoOrGit(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	cfg := setupCfg(t, &ghState{}, checkout)
	if row := setupBranchProtectionRow(context.Background(), cfg, setupNoRepoYet, true); row.status != setupUnknown {
		t.Errorf("no repo: row = %+v, want %q", row, setupUnknown)
	}
	if row := setupBranchProtectionRow(context.Background(), cfg, "", false); row.status != setupUnknown {
		t.Errorf("no git: row = %+v, want %q", row, setupUnknown)
	}
}

func TestSetupDeleteBranchOnMergeRow(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)

	cfg := setupCfg(t, &ghState{DeleteBranchOnMerge: true}, checkout)
	if row := setupDeleteBranchOnMergeRow(context.Background(), cfg, ""); row.status != setupOK {
		t.Errorf("enabled: row = %+v, want ok", row)
	}

	cfg = setupCfg(t, &ghState{}, checkout)
	if row := setupDeleteBranchOnMergeRow(context.Background(), cfg, ""); row.status != setupMissing || row.required {
		t.Errorf("disabled: row = %+v, want missing and not required (advice only)", row)
	}

	cfg = setupCfg(t, &ghState{NoDeleteBranchOnMergeField: true}, checkout)
	if row := setupDeleteBranchOnMergeRow(context.Background(), cfg, ""); row.status != setupUnknown {
		t.Errorf("old gh: row = %+v, want %q", row, setupUnknown)
	}

	cfg = setupCfg(t, &ghState{}, checkout)
	if row := setupDeleteBranchOnMergeRow(context.Background(), cfg, setupNoRepoYet); row.status != setupUnknown {
		t.Errorf("no repo: row = %+v, want %q", row, setupUnknown)
	}
}

// Issue #1075: the row stands in for the warning the other verbs print, so the
// lookup itself has to log nothing.
func TestSetupStatsRepoRow(t *testing.T) {
	t.Parallel()
	off := func(detail string) setupRow { return setupRow{status: setupOK, warn: true, detail: detail} }
	for _, tc := range []struct {
		name string
		spec string
		st   ghState
		want setupRow
		mark string
	}{
		{name: "private", st: ghState{StatsRepos: map[string]string{ownStatsRepo: "PRIVATE"}},
			want: setupRow{status: setupOK, detail: ownStatsRepo, detailAsIs: true}, mark: markSuccess},
		{name: "missing", mark: markAside, want: setupRow{status: setupMissing,
			detail: "advice only — gh can't see " + ownStatsRepo + ". To share run data between machines, create it with " +
				"`gh repo create " + ownStatsRepo + " --private --add-readme`. If it already exists, check the name and that your account has access"}},
		{name: "named and missing", spec: "org/polako-stats", mark: markAside, want: setupRow{status: setupMissing,
			detail: "advice only — gh can't see org/polako-stats. To share run data between machines, create it with " +
				"`gh repo create org/polako-stats --private --add-readme`. If it already exists, check the name and that your account has access"}},
		{name: "public", st: ghState{StatsRepos: map[string]string{ownStatsRepo: "PUBLIC"}}, mark: markWarning,
			want: off("off — " + ownStatsRepo + " is public, so polako won't use it — make it private, or pass -stats-repo off")},
		{name: "the repo being set up", spec: "example/repo", st: ghState{StatsRepos: map[string]string{"example/repo": "PRIVATE"}},
			mark: markWarning, want: off("off — example/repo is the repo being worked on, so polako won't commit run data to it — " +
				"name another private repo, or pass -stats-repo off")},
		{name: "lookup failed", st: ghState{FailReads: map[string]int{"api stats-repo": 1}}, mark: markWarning,
			want: setupRow{status: setupUnknown,
				detail: "could not look it up (GitHub gave no usable answer, check `gh auth status`) — rerun setup, or pass -stats-repo off to skip it"}},
		{name: "not owner/name", spec: "numbers", mark: markWarning, want: setupRow{status: setupUnknown,
			detail: `-stats-repo "numbers" isn't owner/name or off — fix the flag or POLAKO_STATS_REPO`}},
		{name: "off", spec: "off", st: ghState{StatsRepos: map[string]string{ownStatsRepo: "PRIVATE"}}, mark: markAside,
			want: setupRow{status: setupOK, detail: "off"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg, log, _ := statsRepoCfg(t, &tc.st)
			cfg.repo, cfg.statsRepoSpec = "example/repo", tc.spec
			tc.want.name, tc.want.optional = statsRepoRowName, true
			row := setupStatsRepoRow(context.Background(), cfg)
			if row != tc.want {
				t.Errorf("row = %+v\nwant  %+v", row, tc.want)
			}
			if mark := setupMark(report{}, row); mark != tc.mark {
				t.Errorf("mark = %q, want %q", mark, tc.mark)
			}
			checkOneWarning(t, log.String(), "")
		})
	}
}

// A folder that isn't a repo yet, or a -dir that isn't there, says nothing
// about the operator's own stats repo.
func TestSetupStatsRepoRowNeedsNoCheckout(t *testing.T) {
	t.Parallel()
	for name, dir := range map[string]string{
		"not a repo":  t.TempDir(),
		"missing dir": filepath.Join(t.TempDir(), "gone"),
	} {
		cfg := setupCfg(t, &ghState{StatsRepos: map[string]string{ownStatsRepo: "PRIVATE"}}, dir)
		_, rows, _ := readSetup(context.Background(), cfg, false)
		if r := findSetupRow(t, rows, statsRepoRowName); r.status != setupOK || r.detail != ownStatsRepo {
			t.Errorf("%s: row = %+v, want ok with %s", name, r, ownStatsRepo)
		}
	}
}

func TestSetupStatsRepoRowWithNoGh(t *testing.T) {
	t.Parallel()
	row := setupStatsRepoRow(context.Background(), config{ghBin: "polako-no-such-gh"})
	if row.status != setupUnknown || !strings.Contains(row.detail, "gh isn't on PATH") {
		t.Errorf("row = %+v, want %q naming the missing gh", row, setupUnknown)
	}
}

// Creating the stats repo is the opt-in, so -apply answering yes to everything
// still leaves it to the operator.
func TestSetupApplyNeverCreatesTheStatsRepo(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	cfg := setupCfg(t, publicSetupState(), checkout)
	cfg.env = append(cfg.env, gitIdentity...) // the setup PR's commit
	cfg.statsRepoSpec = "org/polako-stats"
	ghLog := filepath.Join(t.TempDir(), "gh.log")
	setFakeEnv(&cfg, fakeGhLogEnv, ghLog)

	var out strings.Builder
	in := strings.NewReader(strings.Repeat("y\n", 20))
	if err := runSetupChecks(context.Background(), cfg, setupOptions{apply: true}, in, &out, report{}); err != nil {
		t.Fatalf("runSetupChecks: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "`gh repo create org/polako-stats --private --add-readme`") {
		t.Errorf("the report lacks the command to create org/polako-stats:\n%s", out.String())
	}
	b, err := os.ReadFile(ghLog)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "label create") {
		t.Errorf("-apply wrote nothing, so this proves nothing:\n%s", b)
	}
	if strings.Contains(string(b), "repo create") {
		t.Errorf("setup created a repo:\n%s", b)
	}
}

func TestSetupStatsRepoFlagReachesTheConfig(t *testing.T) {
	t.Parallel()
	cfg, err := setupConfig(setupOptions{dir: ".", statsRepo: "org/polako-stats"})
	if err != nil || cfg.statsRepoSpec != "org/polako-stats" {
		t.Errorf("statsRepoSpec = %q, %v; want org/polako-stats", cfg.statsRepoSpec, err)
	}
	// The command line takes it: a cancelled context stops past the parsing,
	// before any gh call.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out strings.Builder
	args := []string{"-dir", t.TempDir(), "-stats-repo", "org/polako-stats"}
	if err := runSetup(ctx, args, strings.NewReader(""), false, &out, report{}); !errors.Is(err, context.Canceled) {
		t.Errorf("runSetup(%q) = %v, want the flag parsed:\n%s", args, err, out.String())
	}
}
