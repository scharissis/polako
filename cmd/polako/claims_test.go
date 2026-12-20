package main

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// claimsOnState is a repo with the marked switch, plus whatever mut adds.
func claimsOnState(mut func(*ghState)) *ghState {
	st := &ghState{
		Labels:            []string{needsHumanLabel, proposedLabel, awaitingAnswerLabel, claimsLabel},
		LabelDescriptions: map[string]string{claimsLabel: claimsLabelDescription},
	}
	if mut != nil {
		mut(st)
	}
	return st
}

func TestCanAssignIsTriageOrAbove(t *testing.T) {
	t.Parallel()
	for perm, want := range map[string]bool{
		"ADMIN": true, "MAINTAIN": true, "WRITE": true, "TRIAGE": true, "triage": true,
		"READ": false, "": false, "NONE": false,
	} {
		if got := canAssign(perm); got != want {
			t.Errorf("canAssign(%q) = %v, want %v", perm, got, want)
		}
	}
}

// Without the label, preflight makes one label lookup for the switch and
// nothing else claims-shaped: no login read, no permission read.
func TestPreflightWithClaimsOffReadsOnlyTheSwitch(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	cfg, _ := drainConfig(t, "stream", &ghState{})
	cfg.dir = checkout
	logPath := filepath.Join(t.TempDir(), "gh.log")
	setFakeEnv(&cfg, fakeGhLogEnv, logPath)

	if err := preflight(context.Background(), &cfg); err != nil {
		t.Fatalf("preflight: %v", err)
	}
	defer cfg.queueLock.Close() // as run would
	if cfg.claims || cfg.claimsViewer != "" {
		t.Errorf("claims = %v, viewer %q; want off", cfg.claims, cfg.claimsViewer)
	}
	if got := ghCalls(t, logPath, "api repos/{owner}/{repo}/labels/"+claimsLabel); got != 1 {
		t.Errorf("switch lookups = %d, want 1", got)
	}
	for _, call := range []string{"api user", "repo view --json viewerPermission"} {
		if got := ghCalls(t, logPath, call); got != 0 {
			t.Errorf("%q calls = %d with claims off, want 0", call, got)
		}
	}
}

// A polako label someone made by hand, without the marker, is not the switch.
func TestPreflightIgnoresAnUnmarkedPolakoLabel(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	cfg, _ := drainConfig(t, "stream", &ghState{Labels: []string{claimsLabel}, ViewerPermission: "READ"})
	cfg.dir = checkout

	if err := preflight(context.Background(), &cfg); err != nil {
		t.Fatalf("an unmarked polako label refused the shift: %v", err)
	}
	defer cfg.queueLock.Close() // as run would
	if cfg.claims {
		t.Error("claims read as on from an unmarked label")
	}
}

func TestPreflightWithClaimsOnRefusesAnAccountThatCantAssign(t *testing.T) {
	t.Parallel()
	for name, mut := range map[string]func(*ghState){
		"read access": func(st *ghState) { st.ViewerPermission = "READ" },
		"no access":   func(st *ghState) { st.ViewerPermission = "NONE" },
		"login unreadable": func(st *ghState) {
			st.FailWith = map[string]*fakeFailure{"api user": {Times: 10, Stderr: "HTTP 403: Resource not accessible by integration"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, checkout := upstream(t)
			cfg, _ := drainConfig(t, "stream", claimsOnState(mut))
			cfg.dir = checkout

			err := preflight(context.Background(), &cfg)
			if err == nil {
				t.Fatal("preflight let a shift that can't claim start with claims on")
			}
			for _, want := range []string{"your own GitHub account", "gh label delete polako"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("refusal doesn't say %q:\n%v", want, err)
				}
			}

			dry := cfg
			dry.dryRun = true
			logged := captureLog(t)
			if err := preflight(context.Background(), &dry); err != nil {
				t.Fatalf("the claims gate stopped a dry run: %v", err)
			}
			if !strings.Contains(logged.String(), "gh label delete polako") {
				t.Error("a dry run should still say a real run would refuse")
			}
		})
	}
}

func TestPreflightWithClaimsOnLetsATriageAccountThrough(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	cfg, _ := drainConfig(t, "stream", claimsOnState(func(st *ghState) {
		st.ViewerPermission, st.ViewerLogin = "TRIAGE", "bob"
	}))
	cfg.dir = checkout

	if err := preflight(context.Background(), &cfg); err != nil {
		t.Fatalf("preflight: %v", err)
	}
	defer cfg.queueLock.Close() // as run would
	if !cfg.claims || cfg.claimsViewer != "bob" {
		t.Errorf("claims = %v, viewer %q; want on as bob", cfg.claims, cfg.claimsViewer)
	}
	if !slices.Contains(preflightPairs(cfg), [2]string{"Claims", "on — this shift runs as bob"}) {
		t.Errorf("startup recap has no claims row: %v", preflightPairs(cfg))
	}
}

// design shares preflightShared, so it's refused the same way.
func TestDesignPreflightSharesTheClaimsGate(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	cfg, _ := drainConfig(t, "stream", claimsOnState(func(st *ghState) { st.ViewerPermission = "READ" }))
	cfg.dir = checkout

	if err := preflightShared(context.Background(), &cfg, nil); err == nil ||
		!strings.Contains(err.Error(), "Triage") {
		t.Fatalf("preflightShared = %v, want the claims refusal", err)
	}
}

// --- setup ---

func TestSetupClaimsOffByDefaultAndYesKeepsItOff(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	cfg := setupCfg(t, &ghState{Labels: []string{needsHumanLabel, proposedLabel, awaitingAnswerLabel}}, checkout)
	logPath := filepath.Join(t.TempDir(), "gh.log")
	setFakeEnv(&cfg, fakeGhLogEnv, logPath)

	cfg, rows, _ := readSetup(context.Background(), cfg, false)
	if r := findSetupRow(t, rows, claimsRowName); r.status != setupOK || r.detail != claimsOffDetail {
		t.Errorf("claims row = %+v, want ok/off", r)
	}
	var out strings.Builder
	rows = applyClaims(context.Background(), newSetupPrompt(strings.NewReader(""), &out, true), cfg, rows)
	if r := findSetupRow(t, rows, claimsRowName); r.detail != claimsOffDetail {
		t.Errorf("-apply -yes turned claims on: %+v", r)
	}
	if got := ghCalls(t, logPath, "label create "+claimsLabel); got != 0 {
		t.Errorf("-apply -yes created the %s label", claimsLabel)
	}
}

func TestSetupApplyAnsweredYesCreatesTheMarkedLabel(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	cfg := setupCfg(t, &ghState{Labels: []string{needsHumanLabel, proposedLabel, awaitingAnswerLabel}}, checkout)

	cfg, rows, _ := readSetup(context.Background(), cfg, false)
	var out strings.Builder
	rows = applyClaims(context.Background(), newSetupPrompt(strings.NewReader("y\n"), &out, false), cfg, rows)
	if !strings.Contains(out.String(), "Will several people run polako here?") || !strings.Contains(out.String(), "[y/N]") {
		t.Errorf("prompt = %q, want the default-no question", out.String())
	}
	if r := findSetupRow(t, rows, claimsRowName); r.detail != "on" {
		t.Errorf("claims row after yes = %+v, want on", r)
	}
	if mode, err := readClaims(context.Background(), cfg); err != nil || mode != claimsOn {
		t.Errorf("readClaims after yes = %v, %v; want on", mode, err)
	}
}

// Ctrl+C after a yes is not a token without push access: the label write
// fails on the cancelled context, and applyClaims leaves the operator no
// "needs write access" line to chase. runSetup reports the interrupt.
func TestSetupApplyClaimsInterruptedBlamesNoPermission(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	cfg := setupCfg(t, &ghState{Labels: []string{needsHumanLabel, proposedLabel, awaitingAnswerLabel}}, checkout)

	cfg, rows, _ := readSetup(context.Background(), cfg, false)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out strings.Builder
	rows = applyClaims(ctx, newSetupPrompt(strings.NewReader("y\n"), &out, false), cfg, rows)
	if strings.Contains(out.String(), "write access") {
		t.Errorf("an interrupted -apply blamed permissions:\n%s", out.String())
	}
	if r := findSetupRow(t, rows, claimsRowName); r.detail != claimsOffDetail {
		t.Errorf("claims row after an interrupt = %+v, want off", r)
	}
}

func TestSetupOffersTheMarkerToAnUnmarkedPolakoLabel(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	cfg := setupCfg(t, &ghState{Labels: []string{needsHumanLabel, proposedLabel, awaitingAnswerLabel, claimsLabel}}, checkout)

	cfg, rows, _ := readSetup(context.Background(), cfg, false)
	if r := findSetupRow(t, rows, claimsRowName); r.detail != claimsUnmarkedDetail {
		t.Fatalf("claims row = %+v, want the unmarked detail", r)
	}
	var out strings.Builder
	rows = applyClaims(context.Background(), newSetupPrompt(strings.NewReader("y\n"), &out, false), cfg, rows)
	if mode, err := readClaims(context.Background(), cfg); err != nil || mode != claimsOn {
		t.Errorf("readClaims after marking = %v, %v; want on", mode, err)
	}
	if r := findSetupRow(t, rows, claimsRowName); r.detail != "on" {
		t.Errorf("claims row after marking = %+v, want on", r)
	}
}

// One label can't be both the gate and the switch: neither marker may
// overwrite the other.
func TestSetupKeepsTheGateLabelAndClaimsSwitchApart(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	cfg := setupCfg(t, &ghState{
		Labels:            []string{needsHumanLabel, proposedLabel, awaitingAnswerLabel, claimsLabel},
		LabelDescriptions: map[string]string{claimsLabel: gateLabelDescription},
	}, checkout)
	cfg.label = claimsLabel
	logPath := filepath.Join(t.TempDir(), "gh.log")
	setFakeEnv(&cfg, fakeGhLogEnv, logPath)

	cfg, rows, defs := readSetup(context.Background(), cfg, false)
	if r := findSetupRow(t, rows, claimsRowName); !strings.Contains(r.detail, "is the gate label") {
		t.Errorf("claims row = %+v, want it to say the label is the gate label", r)
	}
	var out strings.Builder
	prompt := newSetupPrompt(strings.NewReader("y\ny\ny\n"), &out, false)
	rows, _ = applySetup(context.Background(), prompt, cfg, rows, defs)
	_ = applyClaims(context.Background(), prompt, cfg, rows)
	if got := ghCalls(t, logPath, "label edit "+claimsLabel); got != 0 {
		t.Errorf("label edit %s calls = %d, want 0 — one marker would wipe the other", claimsLabel, got)
	}
	if strings.Contains(out.String(), "Will several people") {
		t.Error("offered to turn claims on over the gate label")
	}
	if !setupFailed(rows) {
		t.Error("-label polako should fail the report: it names the claims switch")
	}
}

func TestSetupClaimsOnShowsWhetherThisAccountCanAssign(t *testing.T) {
	t.Parallel()
	// Every case preflight refuses, setup calls missing — and the reverse.
	cases := map[string]struct {
		mut        func(*ghState)
		wantStatus string
	}{
		"WRITE":     {func(st *ghState) { st.ViewerPermission = "WRITE" }, setupOK},
		"READ":      {func(st *ghState) { st.ViewerPermission = "READ" }, setupMissing},
		"no access": {func(st *ghState) { st.ViewerPermission = "NONE" }, setupMissing},
		"app token": {func(st *ghState) {
			st.FailWith = map[string]*fakeFailure{"api user": {Times: 10, Stderr: "HTTP 403: Resource not accessible by integration"}}
		}, setupMissing},
	}
	for perm, c := range cases {
		wantStatus := c.wantStatus
		t.Run(perm, func(t *testing.T) {
			t.Parallel()
			_, checkout := upstream(t)
			cfg := setupCfg(t, claimsOnState(c.mut), checkout)

			_, rows, _ := readSetup(context.Background(), cfg, false)
			if r := findSetupRow(t, rows, claimsRowName); r.detail != "on" {
				t.Errorf("claims row = %+v, want on", r)
			}
			r := findSetupRow(t, rows, "can assign issues")
			if r.status != wantStatus {
				t.Errorf("can-assign row = %+v, want %s", r, wantStatus)
			}
			if failed := setupFailed(rows); failed != (wantStatus == setupMissing) {
				t.Errorf("setupFailed = %v with %s access", failed, perm)
			}
		})
	}
}

func TestSetupClaimsOffHintsAtSomeoneElsesPR(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	cfg := setupCfg(t, &ghState{
		Labels:      []string{needsHumanLabel, proposedLabel, awaitingAnswerLabel},
		ViewerLogin: "bob",
		Issues:      map[string]*fakeIssue{"12": {Open: true}},
		PRs:         map[string]*fakePR{"issue-12": {Number: 61, State: "OPEN", Author: "alice"}},
	}, checkout)
	cfg.branchPrefix = "issue-" // setupConfig's own default

	_, rows, _ := readSetup(context.Background(), cfg, false)
	if r := findSetupRow(t, rows, claimsRowName); !strings.Contains(r.detail, claimsOffHint) {
		t.Errorf("claims row = %+v, want the hint", r)
	}
}

func TestSetupBranchProtectionAdviceSuggestsUpToDate(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	cfg := setupCfg(t, &ghState{}, checkout)
	_, rows, _ := readSetup(context.Background(), cfg, false)
	if r := findSetupRow(t, rows, "branch protection"); !strings.Contains(r.detail, "Require branches to be up to date") {
		t.Errorf("branch protection row = %+v, want the up-to-date advice", r)
	}
}

// --- status ---

func TestStatusHintsAtAnotherAccountsPolakoPR(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		mut  func(*ghState, *fakePR)
		want bool
	}{
		"alice's PR, you're bob": {func(*ghState, *fakePR) {}, true},
		"your own PR":            {func(_ *ghState, pr *fakePR) { pr.Author = "bob" }, false},
		"a fork's PR":            {func(_ *ghState, pr *fakePR) { pr.CrossRepo = true }, false},
		"claims already on": {func(st *ghState, _ *fakePR) {
			st.Labels = append(st.Labels, claimsLabel)
			st.LabelDescriptions = map[string]string{claimsLabel: claimsLabelDescription}
		}, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pr := &fakePR{Number: 61, State: "OPEN", Mergeable: "MERGEABLE", Head: "abc", Author: "alice"}
			st := &ghState{
				ViewerLogin: "bob",
				Issues:      map[string]*fakeIssue{"12": {Open: true}},
				PRs:         map[string]*fakePR{"issue-12": pr},
			}
			c.mut(st, pr)
			cfg, _ := statusConfigFor(t, st)

			snap, err := readStatus(context.Background(), cfg, statusNow)
			if err != nil {
				t.Fatalf("readStatus: %v", err)
			}
			var out strings.Builder
			renderStatus(&out, report{}, cfg, snap)
			if got := strings.Contains(out.String(), claimsOffHint); got != c.want {
				t.Errorf("hint shown = %v, want %v:\n%s", got, c.want, out.String())
			}
		})
	}
}
