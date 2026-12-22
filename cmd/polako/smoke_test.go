package main

// scripts/smoke.sh and smoke.ps1 run the release binary and look for a few
// fixed phrases in what it prints, where `work -dry-run` has no structured
// form (printedtext_test.go lists them). Each phrase test here holds one
// phrase to both sides: the binary still prints it, and both scripts still
// look for it, ignoring case. The binary's wording moves with its own Go
// tests; nothing moved the scripts with it, and that went wrong two ways. A
// check that
// wants its phrase goes red on a sound release: 0.52.0's sentence case
// turned "no run data" into "No run data". A check that wants its phrase
// absent goes blind instead: smoke.sh's skew check could not fire from
// 0.51.0 on, once the warning began "Version skew".

import (
	"bytes"
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// The smoke checks the pair with a dry run scoped to a label left missing on
// purpose. Run for real, that stops at the label gate before any version
// check, and the smoke goes red on a release with nothing wrong in it. The
// scripts tell the label's note from a real refusal by refuseOrNote's phrase
// plus the label's name, so this holds both scripts to the dry run and that
// phrase to what the binary logs.
func TestSmokePairCheckMatchesTheDryRunNote(t *testing.T) {
	t.Parallel()
	const label, phrase = "__polako-smoke__", "a real run would refuse"
	_, checkout := upstream(t)
	cfg, _ := drainConfig(t, "stream", &ghState{})
	cfg.dir = checkout
	cfg.label = label
	cfg.dryRun = true

	logged := captureLog(t)

	if err := preflight(context.Background(), &cfg); err != nil {
		t.Fatalf("the smoke's dry run failed preflight: %v", err)
	}
	var noted bool
	for line := range strings.SplitSeq(logged.String(), "\n") {
		noted = noted || (strings.Contains(strings.ToLower(line), phrase) && strings.Contains(line, label))
	}
	if !noted {
		t.Errorf("no line holds both %q and %q — the smoke would read the missing label as a real refusal:\n%s",
			phrase, label, logged)
	}
	for _, script := range []string{"smoke.sh", "smoke.ps1"} {
		if !strings.Contains(readRepoFile(t, "scripts", script), "-dry-run") {
			t.Errorf("scripts/%s no longer runs its pair check as a dry run — run for real, it stops at the label gate", script)
		}
	}
	smokeLooksFor(t, phrase)
}

// The smoke's stats check runs `stats -json -metrics` on an empty directory it
// just made, and wants a clean exit — keyed on the exit status, not on any
// wording (issue #1034).
func TestSmokeStatsCheckMatchesTheEmptyReport(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	if err := runStatsWith(offlineStats, []string{"-json", "-metrics", t.TempDir()}, &out, &errOut, fixtureNow, report{}); err != nil {
		t.Fatalf("stats -json on an empty directory failed, which the smoke reads as a broken release: %v\n%s", err, &errOut)
	}
	if !json.Valid(out.Bytes()) {
		t.Errorf("stats -json on an empty directory printed something other than one JSON document:\n%s", &out)
	}
	for _, script := range []string{"smoke.sh", "smoke.ps1"} {
		if !strings.Contains(readRepoFile(t, "scripts", script), `stats -json -metrics "$tmp`) {
			t.Errorf("scripts/%s no longer runs `stats -json -metrics` on its empty directory", script)
		}
	}
}

// The smoke's skew check passes when its phrase is absent, so a reworded
// warning would let a skewed pair through. The plugin is ahead of the binary
// here: behind, preflight refuses instead, and the pair check sees that.
func TestSmokeSkewCheckMatchesTheWarning(t *testing.T) {
	t.Parallel()
	const phrase = "version skew"
	logged := captureLog(t)

	warnOnVersionSkew("0.4.0", config{ui: testUI(t), skill: defaultSkill, pluginVersion: "0.5.0"})

	if !strings.Contains(strings.ToLower(logged.String()), phrase) {
		t.Errorf("the skew warning no longer says %q, so the smoke would pass a skewed pair:\n%s", phrase, logged)
	}
	smokeLooksFor(t, phrase)
}

// smokeLooksFor fails unless both scripts look for phrase whatever its case:
// every grep for it in smoke.sh carries -i, and smoke.ps1 has it behind
// -match, which ignores case by default.
func smokeLooksFor(t *testing.T, phrase string) {
	t.Helper()
	sh := readRepoFile(t, "scripts", "smoke.sh")
	grep := regexp.MustCompile(`grep((?:\s+-\w+)*)\s+["']` + regexp.QuoteMeta(phrase) + `["']`)
	greps := grep.FindAllStringSubmatch(sh, -1)
	if len(greps) == 0 {
		t.Errorf("scripts/smoke.sh no longer greps for %q — its check can't see the line the binary prints", phrase)
	}
	for _, g := range greps {
		if !strings.Contains(g[1], "i") {
			t.Errorf("scripts/smoke.sh runs `%s` without -i — a capital letter in the binary's line would fail a sound release, or blind the check", g[0])
		}
	}
	if !strings.Contains(readRepoFile(t, "scripts", "smoke.ps1"), "-match '"+phrase+"'") {
		t.Errorf("scripts/smoke.ps1 no longer has -match '%s' — its check can't see the line the binary prints", phrase)
	}
}
