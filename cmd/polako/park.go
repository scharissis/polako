package main

// How a run on one issue ends short of a merge: parkedError hands the issue to
// a human without stopping the drain, deferredError puts it down until someone
// answers a question, and leftWork is the on-disk probe that tells "the run
// decided nothing" apart from "the run did the work and never committed it".

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// deferredError puts an issue down without giving it up: a run asked something,
// the question is flagged on GitHub, and there is nothing more to do here until
// a person replies. It is the one non-terminal way a run can end — not a park,
// because nobody has decided anything, and not fatal, because every issue
// behind it is still perfectly workable.
//
// baseline is the newest comment on the thread when the question was flagged,
// so a later check can tell a reply from silence. See commentBaseline.
type deferredError struct{ baseline int64 }

func (e *deferredError) Error() string { return "waiting for an answer on the issue thread" }

// deferReason reports whether an error leaves its issue waiting on a human,
// and what the thread looked like at that point.
func deferReason(err error) (*deferredError, bool) {
	var de *deferredError
	if errors.As(err, &de) {
		return de, true
	}
	return nil, false
}

// parkedError ends work on one issue without ending the drain. The distinction
// is the whole point: an unimplementable issue is a fact about that issue, and
// stopping the session over it strands every later issue too — typically hours
// before anyone looks at the terminal. Fatal is reserved for conditions where
// no further progress is possible at all: a bad -dir, a gh that cannot answer,
// an origin that cannot be fetched, a -skill this installation does not have,
// a token the API refuses.
type parkedError struct {
	reason string
	// category is the same park in one identifier, for the terminal issue
	// record: the reason above is written for a person and quotes issue
	// numbers, dollars and branch names, none of which a record may hold. It is
	// an argument rather than something derived from the text so that a park
	// added later cannot forget to classify itself.
	category string
	// aside is for the operator's terminal and goes nowhere else. The reason is
	// posted to the issue thread verbatim, so anything that is nobody's business
	// but the operator's — a local absolute path, which names their account and
	// the layout of their disk — travels here instead, for the same reason the
	// resume id is kept out of the reason where the park is logged.
	aside string
	// entries are the thread-safe -add-tools entries a permission park could
	// derive from its refusals, nil for every other park. parkIssue appends
	// them as their own `Refused: ...` footer, a contract like the plan
	// footer — see parseParkFooter. Issue #432.
	entries []string
	// detail is a paragraph for the issue thread alone, after the reason: how
	// far the runs got and where their work is (parkNoPRDetail). Not in the
	// reason, because the reason is also the exit summary's one line and
	// unpark's, and those want the cause, not the map.
	detail string
}

func (e *parkedError) Error() string { return e.reason }

// park stops an issue and states why in terms a person can act on — the text
// goes on the issue thread and into the exit summary, so it is written for a
// reader who was not watching. why is the same thing said in one of the park
// reason identifiers, for the record.
func park(why, format string, a ...any) error {
	return &parkedError{reason: fmt.Sprintf(format, a...), category: why}
}

// parkCategoryOf classifies an error that ended an issue, for the record that
// says how it ended. A park carries its own category; the two fatal conditions
// that also end an issue name themselves; anything else genuinely cannot say,
// and says so rather than being filed under a category it did not earn.
func parkCategoryOf(err error) string {
	var pe *parkedError
	switch {
	case errors.As(err, &pe) && pe.category != "":
		return pe.category
	case errors.Is(err, errAuth):
		return parkAuth
	case errors.Is(err, errNoWork):
		return parkNoSkill
	}
	return parkUnknown
}

// parkReason reports whether an error parks its issue, and why.
func parkReason(err error) (string, bool) {
	var pe *parkedError
	if errors.As(err, &pe) {
		return pe.reason, true
	}
	return "", false
}

// parkAsideOf reports what a park has to say to the operator alone, or "".
func parkAsideOf(err error) string {
	var pe *parkedError
	if errors.As(err, &pe) {
		return pe.aside
	}
	return ""
}

// parkDetailOf reports the paragraph a park adds to its thread comment, or "".
func parkDetailOf(err error) string {
	var pe *parkedError
	if errors.As(err, &pe) {
		return pe.detail
	}
	return ""
}

// parkEntriesOf reports the -add-tools entries a permission park's thread
// comment names, or nil — every other park, and a permission park whose
// refusals derived nothing thread-safe.
func parkEntriesOf(err error) []string {
	var pe *parkedError
	if errors.As(err, &pe) {
		return pe.entries
	}
	return nil
}

// leftWork is what a run left on disk for one issue: commits on the branch the
// skill works on, and uncommitted changes in the worktree it works in.
//
// A run that implemented the whole change and never committed it exits exactly
// as cleanly as one that decided nothing, so the park message is the same for
// both — and the two are completely different jobs for the human it is
// addressed to. The first is half an hour of rebase and review; the second
// needs the issue re-specified. Everything needed to tell them apart is on
// disk, one git call from a supervisor that already knows the branch name.
type leftWork struct {
	branch string
	base   string // the default branch the commits were counted against, "" when unread
	path   string // the worktree holding that branch, "" when none does
	// commits on the branch the default branch does not have, and whether that
	// comparison could be made at all. A checkout with no origin/HEAD to compare
	// against must not be reported as a branch with nothing on it: "no commits"
	// is the half of this message a person acts on, so it is only ever said when
	// it was actually counted.
	commits int
	counted bool
	dirty   int // paths that worktree reports as changed or untracked
	// a worktree is listed for this branch and its directory is on disk, but
	// `git status` there would not run — an index lock, a half-broken checkout.
	// Distinct from "no worktree" (path ""), which the blanked path reads as
	// once this is set: reclaim must leave the first for a human rather than
	// force past a state it could not inspect.
	unreadable bool
	// pushed is whether branch's tip matches its remote-tracking ref. False
	// covers both "confirmed not pushed" and "no remote-tracking ref to check
	// at all" — every reader of this field runs before any PR exists for this
	// branch (dispatchRun's budget gate and the clean-exit park both live
	// inside that same no-PR arm of the loop), so an absent ref cannot mean
	// "merged and deleted" the way it can for tidy's own reclaim sweep; it can
	// only mean the branch never reached origin. Biasing the unreadable case
	// toward "not pushed" undercounts in the direction budget.go's own caps
	// already do: the failure this exists to report — #318's branch on one
	// machine's disk and nowhere else — is worse to miss than a spurious
	// "not pushed" is to over-report.
	pushed bool
	// foreign is a branch that came from someone else's PR (foreignBranch), so
	// a shift parks on it and nothing pushes it.
	foreign bool
}

// salvageable reports whether a run got far enough that a person should start
// from what is there rather than from scratch. It is also the discriminator a
// caller deciding resume-versus-park would want, which is why it is a predicate
// on the probe rather than a condition spelled out at the one call site.
func (w leftWork) salvageable() bool { return w.commits > 0 || w.dirty > 0 }

// describe says what is there, in the words the park reason carries to the log,
// the run summary and the issue thread alike. Empty when nothing is there, so
// the message that means "the run decided nothing" still means only that.
//
// The worktree's path is deliberately not in here; see where.
func (w leftWork) describe() string {
	if !w.salvageable() {
		return ""
	}
	branch := fmt.Sprintf("branch %s could not be compared with the default branch", w.branch)
	if w.counted {
		commits := "no commits"
		if w.commits > 0 {
			commits = plural(w.commits, "commit")
		}
		branch = fmt.Sprintf("branch %s has %s", w.branch, commits)
	}
	if w.commits > 0 {
		if w.pushed {
			branch += ", pushed to origin"
		} else {
			branch += ", not pushed to origin"
		}
	}
	clauses := []string{branch}
	if w.path != "" {
		changes := "no uncommitted changes"
		if w.dirty > 0 {
			changes = "uncommitted changes in " + plural(w.dirty, "file")
		}
		clauses = append(clauses, "its worktree has "+changes)
	}
	return strings.Join(clauses, " and ") +
		" — the run left work behind, so start there rather than from scratch"
}

// branchPushed reports whether branch's local tip matches its remote-tracking
// ref, and whether that comparison could be made at all — false, false when
// there is no remote-tracking ref to compare against, whether because the
// branch was never pushed or because something (GitHub, on merge) deleted it.
// Shared by leftWork's own probe and tidy's unpushedReason, which both need
// exactly this comparison.
func branchPushed(ctx context.Context, cfg config, branch string) (pushed, known bool) {
	remoteSHA, err := git(ctx, cfg, "rev-parse", "--verify", "-q", "refs/remotes/origin/"+branch)
	if err != nil {
		return false, false
	}
	localSHA, err := git(ctx, cfg, "rev-parse", branch)
	if err != nil {
		return false, false
	}
	return strings.TrimSpace(string(remoteSHA)) == strings.TrimSpace(string(localSHA)), true
}

// pushLeftWork pushes a parked issue's branch when it has commits origin
// lacks, so the work isn't only on this disk: #318's commits and #912's both
// sat on one machine, where nobody reading the thread could see them and no
// other machine's shift could build on them. Best-effort, and before the
// reason is built, so describe() says what is true after it. A branch with no
// PR is not a merge and touches no default branch, so *nothing merges itself*
// holds, and the skill builds on a pushed branch the same way it builds on a
// local one. A failed push comes back as a clause for the reason, since that
// is the one case where the work really is nowhere but this disk.
func pushLeftWork(ctx context.Context, cfg config, w *leftWork) string {
	if w.commits == 0 || w.pushed {
		return ""
	}
	if _, err := git(ctx, cfg, "push", "origin", w.branch); err != nil {
		return fmt.Sprintf("tried to push branch %s to origin so the work "+
			"is not only on this machine, but the push failed — push it by hand "+
			"(`git push origin %s`), then remove needs-human", w.branch, w.branch)
	}
	w.pushed = true
	return ""
}

// parkNoPRDetail is the thread-only paragraph a park with no PR adds after its
// reason: the furthest stage any run on the issue reached, and a link to the
// branch once it is on origin. Both are what a person deciding between
// "remove the label" and "look first" wants, and neither fits the one-line
// reason. The stage is narration (stages.go), so this says only how far
// polako saw a run get. A design run gets no stage line: the implement-issue
// map doesn't describe its phases.
func parkNoPRDetail(cfg config, furthest stage, w leftWork) string {
	var parts []string
	if p := stagePhrase(furthest); p != "" && cfg.verb != designVerb {
		parts = append(parts, "Furthest it got: "+p+".")
	}
	if w.commits > 0 && w.pushed && cfg.repoURL != "" && w.base != "" {
		parts = append(parts, fmt.Sprintf("The work is on [%s](%s/compare/%s...%s); the next run builds on it.",
			w.branch, strings.TrimSuffix(cfg.repoURL, "/"), w.base, w.branch))
	}
	return strings.Join(parts, " ")
}

// where names the worktree on disk, for the log and nothing else. It is the one
// part of this a person cannot get from the issue thread, and the one part that
// must not go there: an absolute path names the operator's account and how their
// disk is laid out, and the thread may be public. See parkedError.aside.
func (w leftWork) where() string {
	if w.path == "" || !w.salvageable() {
		return ""
	}
	return "The work it left is in " + w.path
}

// inspectLeftWork reads what is on disk for one issue. Best-effort in the same
// way as claudeVersion: every git call that fails leaves the field it would
// have filled at zero, so the worst case is the message this had before — a
// park never becomes an error over its own diagnosis.
//
// It reads git and writes nothing, and every answer is derived from the working
// copy rather than from anything this process remembers between runs, so the
// orchestration state still lives entirely in GitHub.
func inspectLeftWork(ctx context.Context, cfg config, issue int) leftWork {
	w := leftWork{branch: issueBranch(cfg.branchPrefix, issue)}
	// origin's default branch rather than the local one: the count is the same
	// either way, and the remote ref does not depend on the operator's checkout
	// being on the right branch when the park happens.
	if base, def, err := originHead(ctx, cfg); err == nil {
		w.base = def
		if out, err := git(ctx, cfg, "rev-list", "--count", base+".."+w.branch); err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(string(out))); err == nil {
				w.commits, w.counted = n, true
			}
		}
	}
	w.pushed, _ = branchPushed(ctx, cfg, w.branch)
	w.foreign = foreignBranch(ctx, cfg, w.branch)
	if list, err := git(ctx, cfg, "worktree", "list", "--porcelain"); err == nil {
		w.path = worktreeFor(string(list), w.branch)
	}
	if w.path != "" {
		// --untracked-files=all, because the default folds a whole new directory
		// into one `?? pkg/` line — and a run that wrote a new package and never
		// committed it is exactly the case this message exists for, so "1 file"
		// there would understate it by however many files it added.
		out, err := capture(ctx, w.path, cfg.env, "git", "status", "--porcelain", "--untracked-files=all")
		if err != nil {
			// git goes on listing a worktree whose directory somebody deleted by
			// hand until the next prune, and sending a person to a path that is
			// not there is worse than sending them nowhere. A worktree that
			// cannot be read is reported as no worktree at all — the branch
			// clause still says what is there. When the directory is still on
			// disk, though, `git status` failing means a lock or a half-broken
			// checkout rather than a stale admin entry: reclaim records that
			// separately, because a worktree it cannot vet is not one it may
			// force past.
			if _, statErr := os.Stat(w.path); statErr == nil {
				w.unreadable = true
			}
			w.path = ""
		}
		for _, line := range strings.Split(string(out), "\n") {
			if p := porcelainPath(line); p != "" && !skillScratch(p) {
				w.dirty++
			}
		}
	}
	return w
}

// skillScratch reports whether a porcelain path is one of the skill's own
// throwaway files rather than work a run left behind: the plan note, or
// anything under the two scratch directories.
func skillScratch(p string) bool {
	return p == planFile ||
		strings.HasPrefix(p, evidenceDir+"/") ||
		strings.HasPrefix(p, scratchDir+"/")
}

// parkCommentPrefix opens every comment parkIssue posts — shared with
// unpark.go, which reads it back to tell polako's own park comment apart
// from the rest of the thread and to find where the reason clause ends.
const parkCommentPrefix = "**polako parked this issue.** "

// parkCommentBody is the comment parkIssue posts — pulled out so unpark_test.go
// can build the exact same shape a real park would have left, rather than a
// second, driftable copy of the template. detail, when set, is a paragraph of
// its own after the reason — past the blank line parkCommentReason stops at,
// so unpark still reads the reason alone. category always gets its own
// `Park: <category>` line, after the `Refused:` one when entries names any.
func parkCommentBody(issue int, reason, detail string, entries []string, category string) string {
	n := strconv.Itoa(issue)
	body := parkCommentPrefix + reason + "\n\n"
	if detail != "" {
		body += detail + "\n\n"
	}
	body += fmt.Sprintf("Nothing will run on it again until the `%s` label is removed — "+
		"`gh issue edit %s --remove-label %s`.", needsHumanLabel, n, needsHumanLabel)
	footer := parkCategoryFooter(category)
	if refused := parkFooter(entries); refused != "" {
		footer = refused + "\n" + footer
	}
	body += "\n\n" + footer
	return body
}

// parkIssue hands one issue back to a person: the label that takes it out of
// the queue, and a comment saying what happened. Both are best-effort — a
// GitHub call that fails must not end a drain that is otherwise healthy — but
// a label that did not take means the next drain retries this issue, so that
// one says so out loud rather than failing quietly. detail is the park's
// thread-only paragraph (parkedError.detail), "" for most parks. entries,
// when non-empty, is a permission park's own -add-tools entries — issue
// #432 — appended as a `Refused: ...` footer parseParkFooter reads back.
// category is the park's own identifier (metrics.go) — issue #530 —
// appended as a `Park: ...` footer parseParkCategory reads back.
func parkIssue(ctx context.Context, cfg config, issue int, reason, detail string, entries []string, category string) {
	n := strconv.Itoa(issue)
	_, err := gh(ctx, cfg, "issue", "edit", n, "--add-label", needsHumanLabel)
	if err != nil {
		// Far the likeliest cause is a repository that has never used the
		// label: GitHub refuses to add one that does not exist yet. A create
		// that fails means the label was already there, so the first failure
		// was something else and retrying the edit would only repeat it.
		l := labelByName(needsHumanLabel)
		if cerr := ensureLabel(ctx, cfg, l.name, l.color, l.description); cerr == nil {
			_, err = gh(ctx, cfg, "issue", "edit", n, "--add-label", needsHumanLabel)
		}
	}
	if err != nil {
		cfg.narrate(sevWarning, "Could not label issue #%d %q (%v) — the next shift will pick it up again "+
			"unless you label it yourself or close it", issue, needsHumanLabel, err)
	}
	// Parking supersedes any question still flagged on the issue: what it now
	// waits on is a decision, not a reply. Left up, the flag would also outlive
	// the park — the drain that follows an operator removing needs-human would
	// read it as a question of its own and sit waiting for a comment nobody
	// owes it. Best-effort and silent: the issue is already parked either way.
	_, _ = gh(ctx, cfg, "issue", "edit", n, "--remove-label", awaitingAnswerLabel)
	body := parkCommentBody(issue, reason, detail, entries, category)
	if _, cerr := gh(ctx, cfg, "issue", "comment", n, "--body", body); cerr != nil {
		cfg.narrate(sevWarning, "Could not comment on issue #%d (%v) — the reason is in this log and in the exit summary",
			issue, cerr)
	}
}

// parkAndMoveOn is the GitHub-facing half of a park: the narration, the label
// and comment, and the notify. The drain loop has already dropped the issue
// from this shift's queue by the time this runs — split out so the loop body
// reads as one step per line.
func parkAndMoveOn(ctx context.Context, cfg config, issue int, st *issueState, reason string, err error) {
	cfg.narrate(sevWarning, "Parked #%d for a human: %s", issue, reason)
	cfg.sink().liveParked()
	// Whatever the park had to say that the issue thread must not carry. Today
	// that is where on this disk the work it left is sitting.
	if aside := parkAsideOf(err); aside != "" {
		cfg.narrate(sevHint, "%s", aside)
	}
	// A park is exactly when somebody wants to read what the run actually did,
	// and the session is the whole transcript of it.
	resumeHint(cfg, issue, st)
	entries := parkEntriesOf(err)
	parkIssue(ctx, cfg, issue, reason, parkDetailOf(err), entries, parkCategoryOf(err))
	// After the park, not before: by now the label and the comment saying why
	// are on the issue, so somebody following the notification finds the whole
	// story there.
	notify(ctx, cfg, notification{event: notifyParked, issue: issue, reason: reason, grants: entries})
}
