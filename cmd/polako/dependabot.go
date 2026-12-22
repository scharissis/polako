package main

// Open Dependabot PRs, which no issue-N branch covers. status lists them,
// and the Dependabot pass (dependabot_pass.go,
// docs/designs/done/should-we-add-dependabot-support-to.md) works from the
// same read.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
)

// dependabotAuthor is how gh names the Dependabot app as a PR author.
const dependabotAuthor = "app/dependabot"

// dependabotPR is one open Dependabot PR and the state of its checks, in the
// same words the issue-branch PR table uses (checksPassing and the rest).
type dependabotPR struct {
	number int
	// title is safeTitle'd: Dependabot writes it, but from upstream names, so
	// it gets the same scrub an issue title does before it reaches a terminal.
	title   string
	branch  string
	head    string
	url     string
	checks  string
	failing []string
	// What withRequired works checks and missing out from.
	base     string
	reported []string
	missing  []string
	// What markLost asks about, and the checks that earned a checksLost
	// verdict.
	rollup []checkNode
	lost   []lostCheck
	// bump is read off the raw title and body; the body itself isn't kept.
	bump bump
}

// listDependabotPRs is one `gh pr list` for every open PR the Dependabot app
// opened on this repo.
func listDependabotPRs(ctx context.Context, cfg config) ([]dependabotPR, error) {
	raw, err := retryRead(ctx, cfg, "listing Dependabot PRs", func() ([]byte, error) {
		return gh(ctx, cfg, "pr", "list", "--author", dependabotAuthor, "--state", "open", "--limit", "100",
			"--json", "number,title,body,headRefName,headRefOid,baseRefName,isCrossRepository,statusCheckRollup,url")
	})
	if err != nil {
		return nil, err
	}
	return parseDependabotPRs(raw)
}

// parseDependabotPRs drops cross-repo PRs: Dependabot pushes its branches to
// the repo itself, so a fork PR claiming its name is somebody else's.
func parseDependabotPRs(raw []byte) ([]dependabotPR, error) {
	var listed []struct {
		Number            int         `json:"number"`
		Title             string      `json:"title"`
		Body              string      `json:"body"`
		HeadRefName       string      `json:"headRefName"`
		HeadRefOid        string      `json:"headRefOid"`
		BaseRef           string      `json:"baseRefName"`
		IsCrossRepository bool        `json:"isCrossRepository"`
		Rollup            []checkNode `json:"statusCheckRollup"`
		URL               string      `json:"url"`
	}
	if err := json.Unmarshal(raw, &listed); err != nil {
		return nil, fmt.Errorf("parsing Dependabot PR list: %w", err)
	}
	var out []dependabotPR
	for _, p := range listed {
		if p.IsCrossRepository {
			continue
		}
		pr := dependabotPR{number: p.Number, title: safeTitle(p.Title), branch: p.HeadRefName,
			head: p.HeadRefOid, url: p.URL, rollup: p.Rollup,
			base: p.BaseRef, reported: checkNames(p.Rollup), bump: bumpKind(p.Title, p.Body)}
		pr.checks, pr.failing, pr.lost = dependabotChecks(p.Rollup)
		out = append(out, pr)
	}
	slices.SortFunc(out, func(a, b dependabotPR) int { return a.number - b.number })
	return out, nil
}

// dependabotChecks is a rollup's verdict and the checks that earned it. A
// status context is named by whatever app posted it, so a name gets the
// title's scrub too.
func dependabotChecks(rollup []checkNode) (verdict string, failing []string, lost []lostCheck) {
	verdict, failing = classifyChecks(rollup)
	for i, name := range failing {
		failing[i] = safeTitle(name)
	}
	if verdict == checksLost {
		lost = lostChecks(rollup)
	}
	return verdict, failing, lost
}

// checksCell is the Checks column, worded like the issue-branch table's.
func (p dependabotPR) checksCell() string {
	return checksWords(p.checks, p.failing, p.missing, p.lost)
}

// markDependabotChecks holds each listed PR's verdict to what its jobs say
// and what its base requires. Only status asks: the Dependabot pass reads
// each PR again.
func markDependabotChecks(ctx context.Context, cfg config, prs []dependabotPR) error {
	memo := map[string][]string{}
	for i := range prs {
		p := &prs[i]
		marked, err := markLost(ctx, cfg, p.rollup)
		if err != nil {
			return err
		}
		if marked {
			p.checks, p.failing, p.lost = dependabotChecks(p.rollup)
		}
		if err := markMissing(ctx, cfg, p.number, &p.checks, func() (err error) {
			p.checks, p.missing, err = withRequired(ctx, cfg, p.base, p.checks, p.reported, memo)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

// printDependabotPRs is the open Dependabot PRs, which no issue branch
// covers, laid out like the issue-branch table. Absent when there are none.
func printDependabotPRs(w io.Writer, rpt report, text statusText, prs []dependabotPR) {
	if len(prs) == 0 {
		return
	}
	rows := make([][]string, 0, len(prs))
	for _, p := range prs {
		checks := p.checksCell()
		if m := checksMark(p.checks); m != "" {
			checks = rpt.mark(m, checks)
		}
		row := []string{"#" + strconv.Itoa(p.number), cleanTitle(p.title), checks}
		if !rpt.links {
			row = append(row, p.url)
		}
		rows = append(rows, row)
	}
	header := []string{"PR", "Title", "Checks"}
	if !rpt.links {
		header = append(header, "URL")
	}
	link := func(r, col int, cell string) string {
		if col == 0 {
			return text.link(prs[r].url, cell)
		}
		return cell
	}
	printTableWith(w, rpt, "Open Dependabot PRs", header, rows, len(header), link)
}
