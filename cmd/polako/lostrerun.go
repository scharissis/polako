package main

// Asking GitHub to run a check again when it never started one. Only the
// binary asks: `gh run rerun` stays out of defaultTools, so a run can't clear
// its own red checks. And only when nothing else on the PR is bad, since a
// re-run takes every job of the workflow run that didn't pass.

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// maxReruns is how many times one workflow run gets asked for. A run belongs
// to one commit and GitHub numbers its attempts, the first being 1, so a
// restarted shift reads where the last one got to. A re-run someone else
// asked for counts too.
const maxReruns = 3

// rerunMemo is what one wait remembers by workflow run: which ones a person
// has been told about, and the attempt last seen ahead of the PR's checks. A
// restart loses it, and only says a line again.
type rerunMemo struct {
	told  map[string]bool
	ahead map[string]int
}

// rerunLost asks for every run behind the checks GitHub never started, and
// moves the checks now on their way from pr.lost to pr.again.
func rerunLost(ctx context.Context, cfg config, prNumber int, pr *prView, memo rerunMemo) {
	if pr.checks != checksLost || slices.ContainsFunc(pr.rollup, stuckAnyway) {
		return
	}
	byRun := map[string][]lostCheck{}
	for _, l := range pr.lost {
		byRun[l.run] = append(byRun[l.run], l)
	}
	var left []lostCheck
	going := map[string]bool{}
	for _, l := range pr.lost {
		if _, asked := going[l.run]; !asked {
			going[l.run] = rerunRun(ctx, cfg, prNumber, l.run, byRun[l.run], memo)
		}
		if going[l.run] {
			pr.again = append(pr.again, l)
		} else {
			left = append(left, l)
		}
	}
	pr.lost = left
}

// stuckAnyway is a check that did start and still waits on a person: an
// approval, or a job someone cancelled, which isn't polako's to undo.
func stuckAnyway(n checkNode) bool {
	return !n.neverStarted && !n.replaced && slices.Contains(checkStuck, n.Conclusion)
}

// rerunRun asks for one workflow run and reports whether it's on its way. A
// failure that isn't an answer (a blip, a spent rate limit) is left to the
// next poll: the attempt number says whether a lost reply had landed.
func rerunRun(ctx context.Context, cfg config, prNumber int, run string, lost []lostCheck, memo rerunMemo) bool {
	names := fewNames(lostNames(lost))
	attempt, going, err := readActionsRun(ctx, cfg, run)
	if err == nil && !going && memo.ahead[run] != attempt {
		// A newer attempt can have finished, green or really red, since the
		// checks were read. The next poll shows it. Once per attempt: one that
		// stays behind isn't lag, and mustn't hold this up for good.
		var behind bool
		if behind, err = anyBehind(ctx, cfg, lost, attempt); behind {
			memo.ahead[run] = attempt
			return true
		}
	}
	var stopped bool
	if err == nil && !going && attempt <= maxReruns && !memo.told[run] {
		stopped, err = anyStopped(ctx, cfg, lost)
	}
	if err == nil {
		switch {
		case going:
			return true
		case attempt > maxReruns:
			if !memo.told[run] {
				memo.told[run] = true
				cfg.narrate(sevWarning, "GitHub never started %s on PR #%d, and that run is on attempt %d — not asking again. "+
					"`gh run view %s --web` shows why; once that's sorted, %s: `%s`",
					names, prNumber, attempt, run, lostAgain(lost), lostCommands(lost)[0])
			}
			return false
		case memo.told[run]:
			return false
		case stopped:
			memo.told[run] = true
			cfg.narrate(sevWarning, "%s on PR #%d was cancelled or refused before it started, so polako won't re-run it. "+
				"`gh run view %s --web` shows why; if it should run, %s: `%s`",
				names, prNumber, run, lostAgain(lost), lostCommands(lost)[0])
			return false
		}
		cfg.logf("GitHub never started %s on PR #%d — asking it to %s (%d of %d)",
			names, prNumber, lostAgain(lost), attempt, maxReruns)
		if _, err = gh(ctx, cfg, "api", "-X", "POST", "repos/{owner}/{repo}/actions/runs/"+run+"/rerun-failed-jobs"); err == nil {
			return true
		}
		// GitHub turns down a run that's already going with a 403, the code it
		// has for a token that may not ask. Its words tell them apart, and so
		// does the run itself if they ever change.
		if strings.Contains(strings.ToLower(err.Error()), "already running") {
			return true
		}
		if now, going, rerr := readActionsRun(ctx, cfg, run); rerr == nil && (going || now > attempt) {
			return true
		}
	}
	switch {
	case ctx.Err() != nil:
	case !updateRefused(err) || isRateLimitError(err):
		cfg.narrate(sevWarning, "Transient: re-running %s on PR #%d failed (%v) — will retry", names, prNumber, err)
	case !memo.told[run]:
		memo.told[run] = true
		cfg.narrate(sevWarning, "GitHub won't let polako re-run %s on PR #%d (%v) — %s",
			names, prNumber, err, refusedAdvice(err, lost))
	}
	return false
}

// anyBehind reports a lost job from an attempt before the run's latest one.
func anyBehind(ctx context.Context, cfg config, lost []lostCheck, attempt int) (bool, error) {
	for _, l := range lost {
		out, err := gh(ctx, cfg, "api", "repos/{owner}/{repo}/actions/jobs/"+l.job)
		if err != nil {
			return false, err
		}
		var job struct {
			Attempt int `json:"run_attempt"`
		}
		if err := json.Unmarshal(out, &job); err != nil {
			return false, fmt.Errorf("parsing Actions job %s: %w", l.job, err)
		}
		if job.Attempt > 0 && job.Attempt < attempt {
			return true, nil
		}
	}
	return false, nil
}

// stoppedWords are what GitHub writes on a job that never started because
// someone, or a rule, stopped it: cancelled by hand, pushed out of a
// concurrency queue by a newer run, or refused by a deployment's reviewer or
// branch rule. The job itself looks the same as one no machine took. Running
// it again would overrule that person, or push the newer run out in turn.
var stoppedWords = []string{
	"canceled by", "higher priority waiting request", "deployment was rejected", "protection rules",
}

// anyStopped reads what GitHub wrote on each job; a check run and its job
// share an id. Notes it can't see say nothing, so they stop nothing.
func anyStopped(ctx context.Context, cfg config, lost []lostCheck) (bool, error) {
	for _, l := range lost {
		out, err := gh(ctx, cfg, "api", "repos/{owner}/{repo}/check-runs/"+l.job+"/annotations")
		if err != nil {
			if updateRefused(err) && !isRateLimitError(err) {
				continue
			}
			return false, err
		}
		var notes []struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal(out, &notes); err != nil {
			return false, fmt.Errorf("parsing the notes on Actions job %s: %w", l.job, err)
		}
		for _, n := range notes {
			msg := strings.ToLower(n.Message)
			if slices.ContainsFunc(stoppedWords, func(w string) bool { return strings.Contains(msg, w) }) {
				return true, nil
			}
		}
	}
	return false, nil
}

// refusedAdvice is the way out of a refusal. Only a token that may not ask is
// helped by another account: GitHub also turns down a run that's over a month
// old, or gone, whoever asks, and that one needs a new commit.
func refusedAdvice(err error, lost []lostCheck) string {
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "not accessible") || strings.Contains(msg, "must have") {
		return fmt.Sprintf("%s from an account that can: `%s`", lostAgain(lost), lostCommands(lost)[0])
	}
	return fmt.Sprintf("try `%s`, and if GitHub turns that down too, push a new commit", lostCommands(lost)[0])
}

// readActionsRun is a workflow run's attempt number, and whether it's queued
// or running rather than finished.
func readActionsRun(ctx context.Context, cfg config, run string) (attempt int, going bool, err error) {
	out, err := gh(ctx, cfg, "api", "repos/{owner}/{repo}/actions/runs/"+run)
	if err != nil {
		return 0, false, err
	}
	var v struct {
		Status  string `json:"status"`
		Attempt int    `json:"run_attempt"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return 0, false, fmt.Errorf("parsing Actions run %s: %w", run, err)
	}
	// Without a count there's no limit to hold to, so it can't be asked for.
	if v.Status == "" || v.Attempt < 1 {
		return 0, false, fmt.Errorf("GitHub's answer about Actions run %s has no status or attempt number", run)
	}
	return v.Attempt, v.Status != "completed", nil
}

// lostWaitWords is the wait line's half: what's running again, then what a
// person still has to start.
func lostWaitWords(lost, again []lostCheck) string {
	var parts []string
	if len(again) > 0 {
		parts = append(parts, "GitHub never started "+fewNames(lostNames(again))+" — a re-run is on its way")
	}
	if len(lost) > 0 {
		parts = append(parts, lostWords(lost))
	}
	return strings.Join(parts, "; ")
}
