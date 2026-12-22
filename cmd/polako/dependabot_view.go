package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// dependabotView is one read of a Dependabot PR: whether a rebase was already
// asked for its head, and where its checks stand.
type dependabotView struct {
	state string
	// mergeable is GitHub's word for it; only CONFLICTING decides anything.
	// UNKNOWN is normal right after a push and reads as no conflict.
	mergeable string
	head      string
	base      string // the base branch's name
	checks    string
	failing   []string
	reported  []string // every check in the rollup, by name
	missing   []string // required checks not in it, once readDependabotChecks has asked
	rollup    []checkNode
	lost      []lostCheck // the checks that earned a checksLost verdict
	// headAt is the newest commit's date; askedAt the newest trusted
	// `@dependabot rebase` comment's.
	headAt, askedAt time.Time
	// noted is the heads a trusted major-bump note already names.
	noted []string
	// autoMerge is GitHub auto-merge already on for the PR, whoever turned
	// it on; autoMerged the heads a trusted auto-merge note names.
	autoMerge  bool
	autoMerged []string
	// ignoreAsked is a trusted `@dependabot ignore this … version` already
	// on the PR, which Dependabot hasn't acted on yet.
	ignoreAsked bool
	// fixed is the heads a trusted fix-run note names (dependabot_fix.go).
	fixed []string
	// foreign is a commit on the branch Dependabot didn't author: someone,
	// polako's fix run most likely, pushed to it, and Dependabot won't rebase
	// it any more.
	foreign bool
	// mergeState is GitHub's mergeStateStatus; only BEHIND decides anything.
	mergeState string
	assignees  []string
}

// asked reports a rebase already asked for this head. GitHub's own dates are
// the whole record, so a restarted shift reads the same answer: an ask newer
// than the newest commit covers that commit. Once Dependabot rebases, the
// head is newer than the ask, so the next shift asks once more; if nothing
// moved on the base, Dependabot leaves the head alone and that ask covers it.
//
// Dates, not the head sha, because the sha needs a marker in the comment,
// and the comment is a command Dependabot parses. Dependabot only ever moves
// its branch with fresh commits, so a head dated before the ask is the head
// that was asked about.
func (v dependabotView) asked() bool {
	return !v.askedAt.IsZero() && v.askedAt.After(v.headAt)
}

// askDue reports that a rebase would do something: this head has no ask, or
// the base branch moved after the last one. baseAt zero, when GitHub couldn't
// say, falls back to the head alone.
func (v dependabotView) askDue(baseAt time.Time) bool {
	return !v.asked() || !v.askedAt.After(baseAt)
}

// settled reports checks that are done moving. No checks at all, or a
// required one missing, is settled only once the head has held still across a
// poll: right after a rebase a check may not have registered against the new
// commit yet.
func (v dependabotView) settled(prevHead string) bool {
	switch v.checks {
	case checksPassing, checksFailing, checksHuman, checksLost:
		return true
	case checksNone, checksMissing:
		return v.head == prevHead
	}
	return false
}

// answered reports checks that can be read as the rebased head's: Dependabot
// pushed since the last ask, or the ask has had dependabotAskGrace polls.
func (v dependabotView) answered(poll time.Duration, now time.Time) bool {
	return !v.asked() || now.Sub(v.askedAt) >= dependabotAskGrace*poll
}

func readDependabotView(ctx context.Context, cfg config, n int) (dependabotView, error) {
	raw, err := retryRead(ctx, cfg, fmt.Sprintf("reading Dependabot PR #%d", n), func() ([]byte, error) {
		return gh(ctx, cfg, "pr", "view", strconv.Itoa(n), "--json", "state,mergeable,mergeStateStatus,headRefOid,baseRefName,statusCheckRollup,commits,comments,autoMergeRequest,assignees")
	})
	if err != nil {
		return dependabotView{}, err
	}
	v, err := parseDependabotView(raw)
	if err != nil || v.state != "OPEN" {
		return v, err
	}
	marked, err := markLost(ctx, cfg, v.rollup)
	if err != nil {
		return dependabotView{}, err
	}
	if marked {
		v.checks, v.failing, v.lost = dependabotChecks(v.rollup)
	}
	return v, nil
}

// readDependabotChecks is readDependabotView with an open PR's checks held to
// what its base requires, for the reads the pass judges green or not by.
func readDependabotChecks(ctx context.Context, cfg config, n int) (dependabotView, error) {
	v, err := readDependabotView(ctx, cfg, n)
	if err != nil || v.state != "OPEN" {
		return v, err
	}
	return retryRead(ctx, cfg, fmt.Sprintf("reading Dependabot PR #%d's required checks", n), func() (dependabotView, error) {
		var err error
		v := v
		v.checks, v.missing, err = withRequired(ctx, cfg, v.base, v.checks, v.reported, nil)
		return v, err
	})
}

// parseDependabotView counts an ask or a note only from an OWNER, MEMBER or
// COLLABORATOR, the people Dependabot itself takes commands from, so a
// passer-by's comment can't hold any of them back.
func parseDependabotView(raw []byte) (dependabotView, error) {
	var p struct {
		State      string      `json:"state"`
		Mergeable  string      `json:"mergeable"`
		HeadRefOid string      `json:"headRefOid"`
		BaseRef    string      `json:"baseRefName"`
		Rollup     []checkNode `json:"statusCheckRollup"`
		MergeState string      `json:"mergeStateStatus"`
		Commits    []struct {
			CommittedDate string        `json:"committedDate"`
			Authors       []commitActor `json:"authors"`
		} `json:"commits"`
		Comments []prComment `json:"comments"`
		// null when auto-merge is off.
		AutoMergeRequest json.RawMessage `json:"autoMergeRequest"`
		Assignees        []ghLogin       `json:"assignees"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return dependabotView{}, fmt.Errorf("parsing Dependabot PR: %w", err)
	}
	v := dependabotView{state: p.State, mergeable: p.Mergeable, head: p.HeadRefOid, base: p.BaseRef,
		mergeState: p.MergeState, autoMerge: len(p.AutoMergeRequest) > 0 && string(p.AutoMergeRequest) != "null"}
	v.checks, v.failing, v.lost = dependabotChecks(p.Rollup)
	v.reported, v.rollup = checkNames(p.Rollup), p.Rollup
	for _, a := range p.Assignees {
		v.assignees = append(v.assignees, a.Login)
	}
	for _, c := range p.Commits {
		if at, err := time.Parse(time.RFC3339, c.CommittedDate); err == nil && at.After(v.headAt) {
			v.headAt = at
		}
		// A commit gh names no author for says nothing either way.
		if len(c.Authors) > 0 && !slices.ContainsFunc(c.Authors, commitActor.isDependabot) {
			v.foreign = true
		}
	}
	for _, c := range p.Comments {
		if !trustedReviewer(c.AuthorAssociation) {
			continue
		}
		if sha, ok := majorNoteHead(c.Body); ok {
			v.noted = append(v.noted, sha)
		}
		if sha, ok := autoMergeNoteHead(c.Body); ok {
			v.autoMerged = append(v.autoMerged, sha)
		}
		if sha, ok := fixNoteHead(c.Body); ok {
			v.fixed = append(v.fixed, sha)
		}
		if slices.Contains(dependabotIgnores, strings.TrimSpace(c.Body)) {
			v.ignoreAsked = true
		}
		if strings.TrimSpace(c.Body) != dependabotRebase {
			continue
		}
		if at, err := time.Parse(time.RFC3339, c.CreatedAt); err == nil && at.After(v.askedAt) {
			v.askedAt = at
		}
	}
	return v, nil
}
