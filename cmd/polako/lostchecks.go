package main

// Checks GitHub ended without ever starting them. A job no machine takes in
// 15 minutes ends CANCELLED, and one a billing limit stops ends FAILURE, so
// the rollup alone reads them as an approval someone owes, or as a broken
// branch worth a fix run. Only the job says which: it has no runner and no
// steps. Running it again is the one thing that helps: the wait on an issue's
// PR asks for that (lostrerun.go), and everywhere else it's a person's call.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// lostEndings are the conclusions a job that never started can carry.
var lostEndings = []string{"CANCELLED", "FAILURE"}

// actionsJobURL is a check's detailsUrl when GitHub Actions ran it, on
// github.com or an Enterprise host: the run id, then the job id.
var actionsJobURL = regexp.MustCompile(`/actions/runs/([0-9]+)/job/([0-9]+)(?:[?#].*)?$`)

// lostCheck is a check whose job never started, and the run to start again.
type lostCheck struct {
	name string // safeTitle'd: a workflow names its own jobs
	run  string
	job  string
}

// markLost sets neverStarted, or replaced, on each check whose job GitHub
// never started, and reports whether it set any. It asks only when the answer can change
// what polako does: a pending or green rollup reads the same either way. A
// job that won't read is left as the rollup has it. The one error is a
// cancelled context.
func markLost(ctx context.Context, cfg config, nodes []checkNode) (bool, error) {
	if verdict, _ := classifyChecks(nodes); verdict != checksFailing && verdict != checksHuman {
		return false, nil
	}
	marked := false
	for i, n := range nodes {
		m := actionsJobURL.FindStringSubmatch(n.DetailsURL)
		if m == nil || !slices.Contains(lostEndings, n.Conclusion) {
			continue
		}
		lost, err := jobNeverStarted(ctx, cfg, m[2])
		if ctx.Err() != nil {
			return marked, ctx.Err()
		}
		if err != nil {
			cfg.detailf("Could not read the job behind check %s (%v) — going by what the check says", safeTitle(n.Name), err)
			continue
		}
		if lost {
			nodes[i].replaced = replacedBy(nodes, n, m[2])
			nodes[i].neverStarted, marked = !nodes[i].replaced, true
		}
	}
	return marked, nil
}

// replacedBy reports a newer job for the same check: a workflow's concurrency
// group cancels a queued run when the next one arrives, and both can sit in
// the rollup. Job ids only go up, and a job no machine took has no other date
// worth trusting.
func replacedBy(nodes []checkNode, n checkNode, job string) bool {
	id, _ := strconv.ParseInt(job, 10, 64)
	return slices.ContainsFunc(nodes, func(o checkNode) bool {
		m := actionsJobURL.FindStringSubmatch(o.DetailsURL)
		if m == nil || o.Name != n.Name || o.WorkflowName != n.WorkflowName {
			return false
		}
		other, _ := strconv.ParseInt(m[2], 10, 64)
		return other > id
	})
}

// jobNeverStarted reads one finished job, once a process: it can't change,
// and running it again makes a new one with its own id.
func jobNeverStarted(ctx context.Context, cfg config, id string) (bool, error) {
	if lost, ok := cfg.lostJobs[id]; ok {
		return lost, nil
	}
	lost, err := retryRead(ctx, cfg, "reading Actions job "+id, func() (bool, error) {
		out, err := gh(ctx, cfg, "api", "repos/{owner}/{repo}/actions/jobs/"+id)
		if err != nil {
			// Gone, or the token can't see Actions: asking again won't help.
			if isNotFoundError(err) || isForbiddenError(err) && !isRateLimitError(err) {
				return false, nil
			}
			return false, err
		}
		// A job no machine took has 0 and "" or null for its runner,
		// all of which decode to the zero value.
		var job struct {
			ID         int64             `json:"id"`
			RunnerID   int64             `json:"runner_id"`
			RunnerName string            `json:"runner_name"`
			Steps      []json.RawMessage `json:"steps"`
		}
		if err := json.Unmarshal(out, &job); err != nil {
			return false, fmt.Errorf("parsing the job: %w", err)
		}
		return job.ID != 0 && job.RunnerID == 0 && job.RunnerName == "" && len(job.Steps) == 0, nil
	})
	if err == nil && cfg.lostJobs != nil {
		cfg.lostJobs[id] = lost
	}
	return lost, err
}

// lostChecks is the marked checks in a rollup.
func lostChecks(nodes []checkNode) []lostCheck {
	var out []lostCheck
	for _, n := range nodes {
		if n.neverStarted {
			m := actionsJobURL.FindStringSubmatch(n.DetailsURL)
			out = append(out, lostCheck{name: safeTitle(n.Name), run: m[1], job: m[2]})
		}
	}
	return out
}

func lostNames(lost []lostCheck) []string {
	names := make([]string, len(lost))
	for i, l := range lost {
		names[i] = l.name
	}
	return names
}

// lostCommands is one rerun per workflow run: --failed takes every job of the
// run that didn't pass, cancelled ones too.
func lostCommands(lost []lostCheck) []string {
	var cmds []string
	for _, l := range lost {
		if c := "gh run rerun " + l.run + " --failed"; !slices.Contains(cmds, c) {
			cmds = append(cmds, c)
		}
	}
	return cmds
}

// lostAgain is "run it again", or them.
func lostAgain(lost []lostCheck) string {
	if len(lost) == 1 {
		return "run it again"
	}
	return "run them again"
}

// lostWords names the checks GitHub never started and says how to start them.
func lostWords(lost []lostCheck) string {
	return fmt.Sprintf("GitHub never started %s — %s: `%s`",
		fewNames(lostNames(lost)), lostAgain(lost), strings.Join(lostCommands(lost), "` and `"))
}

// lostAsk is status's needs-you ask for the same thing.
func lostAsk(prNumber int, lost []lostCheck) needsYouAsk {
	return needsYouAsk{say: fmt.Sprintf("GitHub never started %s on PR #%d. %s",
		fewNames(lostNames(lost)), prNumber, sentence(lostAgain(lost))), cmds: lostCommands(lost)}
}
