package main

// Auto mode's two answers (ticket 5 of
// docs/designs/done/should-we-add-dependabot-support-to.md): a green minor or
// patch bump gets GitHub auto-merge, and a single-dependency major gets
// `@dependabot ignore this major version`. This is the one place polako lets
// a PR merge without a person: CLAUDE.md's *nothing merges itself* names it.
// GitHub does the merge once the repo's required checks pass, so a branch
// rule still holds it, or at the call itself when nothing is left to wait
// on; `--match-head-commit` pins it to the head whose checks polako read.
// Every write is fixed wording plus the head sha.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
)

// dependabotIgnoreMajor closes a single-dependency PR and stops Dependabot
// offering that major again. A grouped PR takes only forms that name the
// dependency, which is PR text, so it never gets one.
const dependabotIgnoreMajor = "@dependabot ignore this major version"

// autoMergeNotePrefix starts the marker on the comment polako leaves when it
// turns auto-merge on. It names the head, so a person who turns auto-merge
// off again isn't overruled on that same head.
const autoMergeNotePrefix = "polako:dependabot-automerge="

var autoMergeNoteRE = regexp.MustCompile(`<!-- ` + regexp.QuoteMeta(autoMergeNotePrefix) + `([0-9a-f]+) -->`)

func autoMergeNoteHead(body string) (string, bool) {
	m := autoMergeNoteRE.FindStringSubmatch(body)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// mergeSettings is what a repo allows, from its settings page.
type mergeSettings struct {
	// Auto is a pointer because GitHub leaves these keys out for a token
	// that can't write here: unread isn't the same as off.
	Auto   *bool `json:"allow_auto_merge"`
	Squash bool  `json:"allow_squash_merge"`
	Merge  bool  `json:"allow_merge_commit"`
	Rebase bool  `json:"allow_rebase_merge"`
}

// readMergeSettings reads them over REST: `gh repo view --json` has the
// three merge methods but no field for auto-merge. Auto is never nil when
// err is nil.
func readMergeSettings(ctx context.Context, cfg config) (mergeSettings, error) {
	var r mergeSettings
	out, err := gh(ctx, cfg, "api", "repos/{owner}/{repo}")
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return r, fmt.Errorf("parsing the repo's merge settings: %w", err)
	}
	if r.Auto == nil {
		return r, errors.New("GitHub shows merge settings only to accounts with write access — check gh's account and token have it")
	}
	return r, nil
}

// dependabotAutoOn is the merge flag this pass's auto mode uses, or "" for
// manual: the switch says auto, the repo allows auto-merge, and some merge
// method. Squash first, since a bump is one change; then whatever the repo
// allows, so a repo with squash off still gets auto mode. Anything less runs
// manual, with one line saying why.
func dependabotAutoOn(ctx context.Context, cfg config, mode dependabotMode) string {
	if mode != dependabotAuto {
		return ""
	}
	r, err := readMergeSettings(ctx, cfg)
	switch {
	case err != nil:
		cfg.narrate(sevWarning, "Dependabot pass: couldn't read whether this repo allows auto-merge (%v) — running as manual this shift", err)
	case !*r.Auto:
		cfg.narrate(sevWarning, "Dependabot pass: auto mode is on, but this repo doesn't allow auto-merge — running as manual. "+
			"Turn on \"Allow auto-merge\" in the repo's settings to use it")
	case r.Squash:
		return "--squash"
	case r.Merge:
		return "--merge"
	case r.Rebase:
		return "--rebase"
	default:
		cfg.narrate(sevWarning, "Dependabot pass: GitHub reports no merge method allowed here — running as manual this shift")
	}
	return ""
}

// autoIgnores is whether auto mode answers this bump with an ignore: a
// major it actually read, on a single-dependency PR (bump.ignorable).
func autoIgnores(b bump) bool {
	return b.kind == bumpMajor && b.ignorable
}

// ignoreMajor asks Dependabot to drop a major bump, once. Dependabot closes
// the PR within moments, so one still open behind an earlier ask is one it
// refused or never saw: that gets manual's note and a warning, for a person.
// The error is only ever Ctrl+C.
func ignoreMajor(ctx context.Context, cfg config, n int, v dependabotView) error {
	if v.ignoreAsked {
		cfg.narrate(sevWarning, "Dependabot PR #%d: still open after asking Dependabot to ignore this major — left for a human", n)
		return noteMajor(ctx, cfg, n, v)
	}
	if _, err := gh(ctx, cfg, "pr", "comment", strconv.Itoa(n), "--body", dependabotIgnoreMajor); err != nil {
		return dependabotSkip(ctx, cfg, n, fmt.Errorf("asking Dependabot to ignore the major: %w", err))
	}
	cfg.logf("Dependabot PR #%d: major bump — asked Dependabot to ignore this major, which closes it", n)
	return nil
}

// enableAutoMerge turns GitHub auto-merge on for a green minor or patch
// head, once per head. on false — the call failed, or a person turned
// auto-merge off on this head — falls back to manual's "ready to merge".
// The error is only ever Ctrl+C.
func enableAutoMerge(ctx context.Context, cfg config, n int, v dependabotView, method string) (on bool, err error) {
	if v.head == "" {
		return false, nil
	}
	if v.autoMerge {
		cfg.logf("Dependabot PR #%d: checks passing, auto-merge already on", n)
		return true, nil
	}
	if slices.Contains(v.autoMerged, v.head) {
		cfg.detailf("Dependabot PR #%d: auto-merge was turned off after polako turned it on for this head — leaving it off", n)
		return false, nil
	}
	if _, err := gh(ctx, cfg, "pr", "merge", strconv.Itoa(n), "--auto", method, "--match-head-commit", v.head); err != nil {
		return false, dependabotSkip(ctx, cfg, n, fmt.Errorf("turning on auto-merge: %w", err))
	}
	// With nothing left for GitHub to wait on, gh may merge at once rather
	// than turn auto-merge on. Which one happened is read back, not assumed,
	// so the note is never false.
	after, err := readDependabotView(ctx, cfg, n)
	switch {
	case err != nil:
		if ctx.Err() != nil {
			return true, ctx.Err()
		}
		cfg.narrate(sevSuccess, "Dependabot PR #%d: checks passing — asked GitHub to merge it (couldn't read back how: %v)", n, err)
		return true, nil
	case after.state == "MERGED":
		cfg.narrate(sevSuccess, "Dependabot PR #%d: checks passing — merged, with nothing left to wait on", n)
		return true, nil
	}
	cfg.narrate(sevSuccess, "Dependabot PR #%d: checks passing — turned on auto-merge; GitHub merges it once required checks pass", n)
	body := "polako turned on auto-merge for this minor or patch bump, at head " + shortSHA(v.head) +
		". Turn auto-merge off to stop it; polako won't turn it back on for this head.\n\n" +
		fmt.Sprintf("<!-- %s%s -->", autoMergeNotePrefix, v.head)
	if _, err := gh(ctx, cfg, "pr", "comment", strconv.Itoa(n), "--body", body); err != nil {
		if ctx.Err() != nil {
			return true, ctx.Err()
		}
		cfg.detailf("Dependabot PR #%d: couldn't leave the auto-merge note (%v)", n, err)
	}
	return true, nil
}
