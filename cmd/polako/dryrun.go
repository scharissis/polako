package main

// `polako work -dry-run`: resolve the next issue exactly as the drain would and
// print the claude invocation it would get — or the PR it would wait on
// instead. Every GitHub call it makes is a read, and it writes nothing.

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
)

// dryRun answers "what would this do here?" without doing any of it. It
// resolves the next issue exactly as the drain would and reports what that
// issue would get: an invocation, or the PR it would wait on instead.
//
// Nothing is run and nothing is written. Every GitHub call it makes is a read,
// preflight declares no label, and the recorder is off — so pointing it at an
// unfamiliar repository leaves that repository exactly as it found it.
//
// The narration goes to the log and the invocation alone to out — stdout for a
// real invocation — so the command can be piped somewhere useful instead of
// being fished out of a transcript.
func dryRun(ctx context.Context, cfg config, out io.Writer) error {
	// A dry run says what the next issue would be, and a container is never that
	// issue — but a real run also closes a finished, unheld container before it
	// picks one up, so this names the containers it would close and writes
	// nothing, the same promise the rest of the command keeps.
	q, err := openIssues(ctx, cfg)
	if err != nil {
		return err
	}
	ready, blocked := q.ready, q.blocked
	for _, c := range q.containers {
		if c.finished() && !c.held {
			cfg.logf("Epic #%d: all %s closed — would comment on it and close it", c.number, plural(c.total, "sub-issue"))
		}
	}
	// What the operator would see if they ran it for real, in the two queues
	// the drain actually keeps. -skip is applied here as well, so a queue this
	// prints is a queue this would work.
	workable := func(ns []int) []int {
		queue := slices.DeleteFunc(slices.Clone(ns), func(n int) bool { return cfg.skip[n] })
		slices.Sort(queue)
		return queue
	}
	if queue := workable(ready); len(queue) > 0 {
		cfg.logf("Ready: %s", issueRefs(queue))
	}
	if waiting := workable(blocked); len(waiting) > 0 {
		cfg.logf("Waiting on an answer: %s", issueRefs(waiting))
	}
	if refs := heldBackRefs(q.heldBack, cfg.skip); refs != "" {
		cfg.logf("Held back: %s", refs)
	}
	if len(q.taken) > 0 {
		cfg.logf("Skipping, claimed by someone else: %s", takenRefs(q.taken))
	}
	// The drain waits on an open PR first, then takes the lowest ready issue —
	// with claims on, its own first (pickNext). With none, it runs the lowest issue
	// waiting on an answer, to find out whether the reply is already on the
	// thread — which is what awaitAnswer does on a drain that flagged none of
	// them itself.
	openPR, err := openPRIssues(ctx, cfg, q)
	if err != nil {
		return err
	}
	issue := pickNext(ready, openPR, q.mineFirst(cfg), cfg.skip)
	if issue == 0 {
		issue = pickLowest(blocked, cfg.skip)
	}
	if issue == 0 {
		cfg.logf("No open issues — nothing to work")
		return nil
	}
	return printIssueInvocation(ctx, cfg, issue, out)
}

// printIssueInvocation is the half of a dry run that is about one issue
// already chosen: the PR it would wait on, or the exact invocation it would
// get. Shared with `polako design -dry-run`, which names its issue rather
// than resolving one, so both print what a real run would do the same way.
func printIssueInvocation(ctx context.Context, cfg config, issue int, out io.Writer) error {
	// Restart safety is the first thing an issue is put through, and the answer
	// an operator most wants from a dry run: an issue whose branch already has
	// a PR never gets a claude run at all.
	branch := issueBranch(cfg.branchPrefix, issue)
	pr, err := prForBranch(ctx, cfg, branch)
	if err != nil {
		return err
	}
	if pr != nil {
		// Which of the three the drain would do depends on the PR's state, and
		// naming the wrong one is the single thing this flag must not do: a
		// merged PR is the case where it would write to GitHub at all.
		next := "wait on that PR"
		switch pr.State {
		case "MERGED":
			next = "close the issue and move on"
		case "OPEN":
		default:
			next = "park the issue for a human"
		}
		cfg.logf("Issue #%d already has PR #%d (%s) on branch %s — it would %s "+
			"rather than run claude: %s", issue, pr.Number, pr.State, branch, next, pr.URL)
		return nil
	}
	if foreignBranch(ctx, cfg, branch) {
		cfg.logf("Issue #%d would be parked for a human rather than run claude: %v", issue, foreignBranchPark(branch))
		return nil
	}
	runCfg, prompt, _ := issueRun(cfg, issue)
	// Route the implement dispatch through the same policy seam a real run
	// uses, so -dry-run keeps its promise of printing the exact invocation: the
	// issue's model:/effort: labels and its Estimate: size resolve here just as
	// they would at pickup, so --model and --effort show the value a real run
	// would get — the epic's labels (#364) included, since issuePickupPolicy
	// reads them.
	policy := newRunPolicy(cfg)
	policy.labels, policy.size = issuePickupPolicy(ctx, cfg, issue)
	runCfg = policy.choose(reasonImplement).apply(runCfg)
	cfg.logf("Issue #%d would be worked next; the invocation follows on stdout", issue)
	if runCfg.remote {
		// Under -remote the prompt travels on stdin (see remoteStdin), not
		// argv — the printed invocation alone would no longer show it, so
		// say it here instead of leaving a dry run silent about the one
		// thing it exists to reveal.
		cfg.logf("-remote is on, so the prompt travels on stdin, not argv: %s", prompt)
	}
	runCfg.checkPluginPin()
	_, err = fmt.Fprintln(out, commandLine(cfg.claudeBin, buildArgs(runCfg, prompt, "")))
	return err
}

// commandLine renders an argv the way a person would type it, so what a dry run
// prints can be pasted into a shell rather than merely read. The quoting is
// POSIX because a printed command line has to pick a dialect; nothing here is
// ever run through a shell, so this is documentation of an argv and not the
// argv itself.
func commandLine(bin string, args []string) string {
	parts := make([]string, 0, len(args)+1)
	for _, a := range append([]string{bin}, args...) {
		parts = append(parts, shellQuote(a))
	}
	return strings.Join(parts, " ")
}

// shellQuote wraps anything a shell would not take literally in single quotes —
// the one form needing no further escaping, bar the single quote itself, which
// is spelled by closing, escaping and reopening. The allowlist is deliberate:
// guessing at which punctuation is safe is how a printed command line ends up
// meaning something else.
func shellQuote(s string) string {
	safe := func(r rune) bool {
		return r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' ||
			strings.ContainsRune("-_./:=+,@", r)
	}
	if s != "" && !strings.ContainsFunc(s, func(r rune) bool { return !safe(r) }) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
