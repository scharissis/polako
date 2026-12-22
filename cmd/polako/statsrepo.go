package main

// Which private GitHub repo, if any, holds this operator's run data for every
// machine (docs/designs/shared-polako-stats-in-a-private-github.md). Creating
// the repo is the opt-in, so the common answer is "there isn't one", and that
// says nothing. polako never creates it. Best-effort throughout: no answer
// here ever stops a shift.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// statsRepoName is the repo looked for under the operator's own login.
const statsRepoName = "polako-stats"

const statsRepoOffSpec = "off"

const statsRepoHelp = `private GitHub repo to share run data through, owner/name, or "off" to skip the lookup ` +
	`(default <your login>/` + statsRepoName + `, if it exists)`

const statsRepoLookupTimeout = 10 * time.Second

// statsRepoWhy is why there's no stats repo to use; empty when there is one.
type statsRepoWhy string

const (
	statsRepoOff          statsRepoWhy = "off"
	statsRepoMissing      statsRepoWhy = "missing"
	statsRepoNotPrivate   statsRepoWhy = "not private"
	statsRepoLookupFailed statsRepoWhy = "lookup failed"
	statsRepoIsWorkRepo   statsRepoWhy = "the repo being worked on"
)

const (
	viewerStatsRepoQuery = `query($name: String!) { viewer { login repository(name: $name) { nameWithOwner visibility } } }`
	namedStatsRepoQuery  = `query($owner: String!, $name: String!) { repository(owner: $owner, name: $name) { nameWithOwner visibility } }`
)

// resolveStatsRepo is the stats repo's owner/name, or empty and why. spec is
// -stats-repo: empty for the operator's own polako-stats, an owner/name, or
// "off". It warns at most once per call, and each verb calls it once.
//
// A public or internal repo is refused rather than used: the numbers would
// reach people the operator never added. So is the repo being worked on: an
// upload is a commit to the default branch, where only a person's merge goes.
func resolveStatsRepo(ctx context.Context, cfg config, spec string) (string, statsRepoWhy) {
	spec = strings.TrimSpace(spec)
	// No gh is stats' own test seam: ask nothing (resolveFromGitHub).
	if strings.EqualFold(spec, statsRepoOffSpec) || cfg.ghBin == "" {
		return "", statsRepoOff
	}
	named, err := parseRepoFlag(spec)
	if err != nil {
		cfg.narrate(sevWarning, "-stats-repo %q isn't owner/name or off, so this run has no stats repo — fix the flag or %s",
			spec, envVarName("stats-repo"))
		return "", statsRepoLookupFailed
	}

	timeout := cmp.Or(cfg.statsRepoTimeout, statsRepoLookupTimeout)
	askCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// captureAll, not gh: gh exits 1 over a repo GitHub can't find, and what
	// tells that from a failed lookup is the body it still prints.
	out, err := captureAll(askCtx, cfg.dir, cfg.env, nil, cfg.ghBin, statsRepoArgs(named)...)
	found, why := readStatsRepoAnswer(out)
	if why == "" && strings.EqualFold(found.NameWithOwner, cfg.repo) {
		why = statsRepoIsWorkRepo
	}
	switch {
	case why == statsRepoIsWorkRepo:
		cfg.narrate(sevWarning, "Stats repo %s is the repo being worked on, so polako won't commit run data to it — name another private repo, or pass -stats-repo off",
			found.NameWithOwner)
	case why == statsRepoLookupFailed && ctx.Err() != nil:
		// Ctrl+C, which the caller reports as itself.
	case why == statsRepoLookupFailed:
		cfg.narrate(sevWarning, "Couldn't look up the stats repo (%s) — carrying on without it; pass -stats-repo off to skip the lookup",
			statsRepoFailure(err, timeout))
	case why == statsRepoNotPrivate:
		cfg.narrate(sevWarning, "Stats repo %s is %s, so polako won't use it — make it private, or pass -stats-repo off",
			found.NameWithOwner, strings.ToLower(found.Visibility))
	}
	if why != "" {
		return "", why
	}
	return found.NameWithOwner, ""
}

// statsRepoArgs is the gh call that asks: for named, or with none for the
// operator's own. Names go as variables, so none needs quoting.
func statsRepoArgs(named string) []string {
	if named == "" {
		return []string{"api", "graphql", "-f", "query=" + viewerStatsRepoQuery, "-f", "name=" + statsRepoName}
	}
	owner, name, _ := strings.Cut(named, "/")
	return []string{"api", "graphql", "-f", "query=" + namedStatsRepoQuery, "-f", "owner=" + owner, "-f", "name=" + name}
}

type statsRepoFound struct {
	NameWithOwner string `json:"nameWithOwner"`
	Visibility    string `json:"visibility"`
}

// readStatsRepoAnswer reads either query's reply. Missing takes GitHub saying
// so: a null repository with no error but NOT_FOUND. A null for any other
// reason (an org's SSO, a rate limit) is a lookup that failed.
func readStatsRepoAnswer(out []byte) (statsRepoFound, statsRepoWhy) {
	var resp struct {
		Data *struct {
			Repository *statsRepoFound `json:"repository"`
			Viewer     struct {
				Repository *statsRepoFound `json:"repository"`
			} `json:"viewer"`
		} `json:"data"`
		Errors []struct {
			Type string `json:"type"`
		} `json:"errors"`
	}
	if json.Unmarshal(out, &resp) != nil || resp.Data == nil {
		return statsRepoFound{}, statsRepoLookupFailed
	}
	repo := cmp.Or(resp.Data.Repository, resp.Data.Viewer.Repository)
	if repo == nil {
		for _, e := range resp.Errors {
			if e.Type != "NOT_FOUND" {
				return statsRepoFound{}, statsRepoLookupFailed
			}
		}
		return statsRepoFound{}, statsRepoMissing
	}
	switch {
	case repo.NameWithOwner == "" || repo.Visibility == "":
		return statsRepoFound{}, statsRepoLookupFailed
	case repo.Visibility != "PRIVATE":
		return *repo, statsRepoNotPrivate
	}
	return *repo, ""
}

// statsRepoFailure says why a lookup got no answer, in polako's own words:
// gh's error quotes the whole query back.
func statsRepoFailure(err error, timeout time.Duration) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Sprintf("gh didn't answer in %s", dur(timeout))
	case errors.Is(err, exec.ErrNotFound):
		// Only stats gets here: every verb that starts runs refuses first.
		return "gh isn't on PATH, install it to use one"
	case err != nil && ghRefused(err):
		return "GitHub refused gh's token, check `gh auth status`"
	case err != nil && ghServerError.MatchString(err.Error()):
		return "GitHub had a server error"
	}
	return "GitHub gave no usable answer, check `gh auth status`"
}
