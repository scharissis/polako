package main

// Claims, the per-repo switch (docs/designs/done/shared-backlog.md, ticket 3). A
// repository turns claims on by having a `polako` label carrying
// claimsLabelDescription — the same marker trick gateLabelDescription plays
// for the gate label. The switch lives in GitHub so it is off on a solo repo
// and on for every teammate at once; a per-person flag would fail on the one
// teammate who forgot it. Only `setup -apply` creates it, and only after a yes
// to a default-no question, so `-yes` never turns it on.
//
// This file holds the switch and the reads that hang off it: preflight's
// refusal (claimsGate), setup's rows and -apply question, and the hint that a
// repo without claims has someone else's polako PRs open.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// claimsLabel is the switch's name; claimsLabelDescription its marker. A
// `polako` label with any other description was made some other way and
// leaves claims off — the marker, not the name, is the switch.
const (
	claimsLabel            = "polako"
	claimsLabelColor       = "0E8A16"
	claimsLabelDescription = "claims are on — each polako shift assigns its issue (`polako setup`)"
)

// claimsMode is what the label lookup says about the switch.
type claimsMode int

const (
	claimsOff claimsMode = iota
	claimsOn
	// claimsUnmarked is a `polako` label without the marker: off, but setup
	// offers to mark it.
	claimsUnmarked
	// claimsGateNamed is a `polako` label carrying the gate-label marker: off,
	// and never offered the claims marker, which would wipe the gate's.
	claimsGateNamed
)

// readClaims reads the switch with one label lookup — readSwitchMark, the
// Dependabot switches' reader, mapped onto the enum claims' callers use.
func readClaims(ctx context.Context, cfg config) (claimsMode, error) {
	mark, err := readSwitchMark(ctx, cfg, claimsLabel, claimsLabelDescription)
	switch mark {
	case switchMarked:
		return claimsOn, err
	case switchUnmarked:
		return claimsUnmarked, err
	case switchGateNamed:
		return claimsGateNamed, err
	}
	return claimsOff, err
}

// canAssign reports whether a viewerPermission lets its holder assign issues
// and apply labels: Triage or above, GitHub's own line for both.
func canAssign(permission string) bool {
	switch strings.ToUpper(permission) {
	case "TRIAGE", "WRITE", "MAINTAIN", "ADMIN":
		return true
	}
	return false
}

// readViewerPermission is the authenticated account's permission on the
// repository, as `gh repo view` reports it. Empty is GitHub saying nothing,
// which canAssign treats as no access.
func readViewerPermission(ctx context.Context, cfg config) (string, error) {
	out, err := gh(ctx, cfg, "repo", "view", "--json", "viewerPermission")
	if err != nil {
		return "", err
	}
	var v struct {
		ViewerPermission string `json:"viewerPermission"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return "", fmt.Errorf("parsing viewerPermission: %w", err)
	}
	return v.ViewerPermission, nil
}

// claimsGate is preflight's half: with claims off it returns at once, after
// the one label lookup, so a solo repo pays nothing more. With claims on, a
// shift that can't claim would work issues nobody can see it holds, so it is
// refused: an account whose login won't read (an app token, say), or one
// below Triage. refusal goes through refuseOrNote, so -dry-run still looks;
// err is a lookup that failed outright, which no dry run can see past.
func claimsGate(ctx context.Context, cfg config) (on bool, viewer string, refusal, err error) {
	mode, err := readClaims(ctx, cfg)
	if err != nil {
		return false, "", nil, fmt.Errorf("checking whether claims are on (the %s label): %w", claimsLabel, err)
	}
	if mode != claimsOn {
		return false, "", nil, nil
	}
	login, why := claimsAccount(ctx, cfg, nil)
	if why != "" {
		return true, login, claimsRefusal(why), nil
	}
	return true, login, nil, nil
}

// claimsAccount is the account half of the gate, shared with setup's
// can-assign row so the report can't call a repo ready that preflight then
// refuses. why is "" when the account can claim. permission is a
// viewerPermission already read (setup's own repo view), or nil to read it.
func claimsAccount(ctx context.Context, cfg config, permission *string) (login, why string) {
	login, err := ghViewerLogin(ctx, cfg)
	if err != nil {
		return "", fmt.Sprintf("polako couldn't read which account it runs as (%v)", err)
	}
	var perm string
	if permission != nil {
		perm = *permission
	} else if perm, err = readViewerPermission(ctx, cfg); err != nil {
		return login, fmt.Sprintf("polako couldn't read %s's access to %s (%v)", login, cfg.repo, err)
	}
	if !canAssign(perm) {
		return login, fmt.Sprintf("%s has %s access to %s, and claiming an issue needs Triage or above",
			login, permissionWord(perm), cfg.repo)
	}
	return login, ""
}

func claimsRefusal(why string) error {
	return fmt.Errorf("claims are on here (the %s label), so every shift assigns itself the issue it works — "+
		"and %s. Run polako under your own GitHub account, with Triage access or above. "+
		"If you work alone, turn claims off with `gh label delete %s`", claimsLabel, why, claimsLabel)
}

// permissionWord renders a viewerPermission for a sentence: "read", or "no"
// for GitHub saying nothing.
func permissionWord(permission string) string {
	if permission == "" {
		return "no"
	}
	return strings.ToLower(permission)
}

// claimsOffHint is said, by status and setup, when a repo without claims has
// an open polako PR opened by another account.
const claimsOffHint = "someone else runs polako here — turn on claims with `polako setup -apply`"

// polakoPR is what the claims-off hint needs from an open PR on an issue
// branch: who opened it, and whether from a fork. A fork's PR isn't another
// polako working this repo's backlog — its branch lives elsewhere.
type polakoPR struct {
	author    string
	crossRepo bool
}

// someoneElseRunsPolako reports whether any same-repo polako PR has an author
// other than this account. The login is read only once such a PR exists, so
// a repo with none pays nothing. Best-effort: a login that won't read is no
// hint, not an error — it's advice, and nothing depends on it.
func someoneElseRunsPolako(ctx context.Context, cfg config, prs []polakoPR) bool {
	var authors []string
	for _, p := range prs {
		if !p.crossRepo && p.author != "" {
			authors = append(authors, p.author)
		}
	}
	if len(authors) == 0 {
		return false
	}
	login, err := ghViewerLogin(ctx, cfg)
	if err != nil {
		return false
	}
	for _, a := range authors {
		if !strings.EqualFold(a, login) {
			return true
		}
	}
	return false
}

// claimsOffNote is status's hint, or "": someone else's polako PR is open and
// claims aren't on. The switch is read last, only when the hint is otherwise
// due.
func claimsOffNote(ctx context.Context, cfg config, prs []statusPR) string {
	pp := make([]polakoPR, len(prs))
	for i, p := range prs {
		pp[i] = polakoPR{author: p.author, crossRepo: p.crossRepo}
	}
	if !someoneElseRunsPolako(ctx, cfg, pp) {
		return ""
	}
	if mode, err := readClaims(ctx, cfg); err != nil || mode == claimsOn {
		return ""
	}
	return "hint: " + claimsOffHint
}
