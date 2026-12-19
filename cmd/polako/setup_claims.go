package main

// setup's claims rows and -apply question — see claims.go for the switch
// itself. Apart from setup_apply.go's label loop on purpose: the claims label
// isn't in labelTable, so a plain -apply -yes never offers it, and its
// question defaults to no.

import (
	"context"
	"encoding/json"
	"fmt"
)

const (
	claimsRowName = "claims"
	// claimsOffDetail and claimsUnmarkedDetail are the claims row's details
	// applyClaims reads back to decide what to offer.
	claimsOffDetail      = "off"
	claimsUnmarkedDetail = "off — a " + claimsLabel + " label exists, not marked as the claims switch"
)

// setupClaimsRows is the claims row and, with claims on, whether this account
// can claim — claimsAccount, the same check preflight makes. Neither is
// required unless claims are on: a repo with them off is a solo repo, and a
// solo repo is ready. permission is setup's own viewerPermission read, or nil
// when its repo view fell back to fields without it.
func setupClaimsRows(ctx context.Context, cfg config, repoGap string, permission *string) []setupRow {
	if repoGap != "" {
		return []setupRow{{name: claimsRowName, status: setupUnknown, detail: repoGap}}
	}
	mode, err := readClaims(ctx, cfg)
	if err != nil {
		return []setupRow{{name: claimsRowName, status: setupUnknown, detail: err.Error()}}
	}
	switch mode {
	case claimsGateNamed:
		return []setupRow{{name: claimsRowName, status: setupOK, warn: true,
			detail: "off — the " + claimsLabel + " label is the gate label; rename it to turn claims on"}}
	case claimsUnmarked:
		return []setupRow{{name: claimsRowName, status: setupOK, detail: claimsUnmarkedDetail, warn: true}}
	case claimsOff:
		row := setupRow{name: claimsRowName, status: setupOK, detail: claimsOffDetail}
		if prs, err := listPolakoPRs(ctx, cfg); err == nil && someoneElseRunsPolako(ctx, cfg, prs) {
			row.detail += " — " + claimsOffHint
			row.warn = true
		}
		return []setupRow{row}
	}
	const assign = "can assign issues"
	login, why := claimsAccount(ctx, cfg, permission)
	if why != "" {
		return []setupRow{{name: claimsRowName, status: setupOK, detail: "on"},
			{name: assign, status: setupMissing, required: true, detailAsIs: true,
				detail: why + " — polako work refuses to start; run it under your own account, " +
					"or `gh label delete " + claimsLabel + "` if you work alone"}}
	}
	return []setupRow{{name: claimsRowName, status: setupOK, detail: "on"},
		{name: assign, status: setupOK, detail: login, detailAsIs: true}}
}

// listPolakoPRs is the open PRs on issue branches, author and fork bit only,
// for the claims-off hint. status reads the same fields off its own listing.
func listPolakoPRs(ctx context.Context, cfg config) ([]polakoPR, error) {
	out, err := gh(ctx, cfg, "pr", "list", "--state", "open", "--limit", "200",
		"--json", "headRefName,author,isCrossRepository")
	if err != nil {
		return nil, err
	}
	var listed []struct {
		HeadRefName string `json:"headRefName"`
		Author      struct {
			Login string `json:"login"`
		} `json:"author"`
		IsCrossRepository bool `json:"isCrossRepository"`
	}
	if err := json.Unmarshal(out, &listed); err != nil {
		return nil, fmt.Errorf("parsing PR list: %w", err)
	}
	var prs []polakoPR
	for _, p := range listed {
		if _, ok := issueForBranch(p.HeadRefName, cfg.branchPrefix); ok {
			prs = append(prs, polakoPR{author: p.Author.Login, crossRepo: p.IsCrossRepository})
		}
	}
	return prs, nil
}

// applyClaims is -apply's claims question. Default no, so -yes never turns
// claims on: a solo user who took the defaults would otherwise get polako
// assigning them every issue and refusing tokens that can't. Marking an
// existing unmarked label turns claims on too, so it asks the same question.
func applyClaims(ctx context.Context, prompt *setupPrompt, cfg config, rows []setupRow) []setupRow {
	i := -1
	for j, r := range rows {
		if r.name == claimsRowName {
			i = j
			break
		}
	}
	if i < 0 || rows[i].status != setupOK {
		return rows
	}
	unmarked := rows[i].detail == claimsUnmarkedDetail
	if !unmarked && rows[i].detail != claimsOffDetail && rows[i].detail != claimsOffDetail+" — "+claimsOffHint {
		return rows
	}
	if !prompt.confirmDefault("Will several people run polako here? (turns on claims)", false) {
		return rows
	}
	var err error
	if unmarked {
		_, err = gh(ctx, cfg, "label", "edit", claimsLabel, "--description", claimsLabelDescription)
	} else {
		err = ensureLabel(ctx, cfg, claimsLabel, claimsLabelColor, claimsLabelDescription)
	}
	if err != nil {
		if ctx.Err() != nil {
			return rows // Ctrl+C, not a missing permission: runSetup says so
		}
		fmt.Fprintf(prompt.out, "  could not turn claims on — needs write access to %s\n", cfg.repo)
		return rows
	}
	rows[i] = setupRow{name: claimsRowName, status: setupOK, detail: "on"}
	fmt.Fprintf(prompt.out, "  turned claims on — the %q label is the switch; `gh label delete %s` turns it off\n",
		claimsLabel, claimsLabel)
	return rows
}
