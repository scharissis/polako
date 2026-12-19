package main

// The two waits on a human's reply: waitForReply, for one issue under
// -strict-order or design -wait, and awaitAnswer, for whichever of the issues
// the drain put down answers first. Both peek between full reads (peek.go).

import (
	"context"
	"fmt"
	"time"
)

func waitForReply(ctx context.Context, cfg config, issue int, baseline int64) error {
	watch := []*etagWatch{issueWatch(issue)}
	deadline := time.Now().Add(cfg.poll)
	defer liveAnswering(cfg, []int{issue}, time.Now(), deadline)()
	var lastLine string
	var lastShown time.Time
	for {
		changed, err := waitForChange(ctx, cfg, deadline, watch)
		if err != nil {
			return err
		}
		full := len(changed) == 0
		if full {
			deadline = time.Now().Add(cfg.poll)
			next := deadline
			cfg.sink().liveUpdate(func(n *shiftNow) { n.act.next = next })
		}
		comments, err := issueComments(ctx, cfg, issue)
		if err != nil {
			cfg.narrate(sevWarning, "Transient: checking #%d comments failed (%v) — will retry", issue, err)
			continue
		}
		if replyArrived(comments, baseline) {
			return nil
		}
		// An early wake that wasn't a reply — a bot, a label, an edit — says
		// so only when a new bot comment caused it, and otherwise waits out the
		// full poll without a line per peek; stillOpen decides the rest.
		line := fmt.Sprintf("Issue #%d still awaiting a reply%s — %s", issue, botsOnly(comments, baseline), nextCheck(cfg))
		lastShown = stillOpen(cfg, line, lastLine, lastShown, !full)
		lastLine = line
	}
}

// liveAnswering puts a reply wait on the footer until the restore.
func liveAnswering(cfg config, issues []int, since, next time.Time) (restore func()) {
	return cfg.sink().livePush(activity{kind: liveAnswer, issues: issues, since: since, next: next})
}

// botsOnly says out loud that the thread moved and it still was not an answer.
// Without it a filtered-out comment is invisible: the log repeats "still
// awaiting a reply" while GitHub plainly shows new comments, and the honest
// reading of that is that the drain is broken.
func botsOnly(comments []issueComment, baseline int64) string {
	n := 0
	for _, c := range comments {
		if c.ID > baseline && c.fromBot() {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(" (%d new comment(s), none of them from a person)", n)
}

// awaitAnswer decides which of the issues waiting on a human is worth running
// now, and blocks until one of them is. It returns 0 when the queue itself
// moved instead — a label removed by hand, a new issue opened — because
// re-deriving the queue outranks going on waiting.
//
// An issue this drain did not flag itself is run straight away. Its answer may
// already be sitting on the thread — left before this process started, or while
// an earlier one was down — and nothing on GitHub says whether it is. Which
// comment is this drain's own question is exactly what it cannot tell, running
// as it does under the credentials of the person it is asking. One run settles
// it for a price the skill keeps low: it re-reads the thread and stops again
// without re-asking when the answer is not there. From then on this drain holds
// a baseline to compare against, so the question is only paid for once.
func awaitAnswer(ctx context.Context, cfg config, blocked []int, states map[int]*issueState) (int, error) {
	for _, issue := range blocked {
		if st := states[issue]; st == nil || !st.awaiting {
			cfg.logf("Issue #%d was already labelled %q when this shift reached it — re-running it "+
				"to see whether the answer is on the thread", issue, awaitingAnswerLabel)
			return issue, nil
		}
	}
	// Said once per wait: this hands back to the drain every -poll, and
	// comes straight back here while nothing has changed.
	now, fresh := time.Now(), false
	since := now
	for _, issue := range blocked {
		st := states[issue]
		if st.waitSince.IsZero() {
			st.waitSince, fresh = now, true
		}
		if st.waitSince.Before(since) {
			since = st.waitSince
		}
	}
	turn := fmt.Sprintf("Your turn: nothing else to work until you reply on %s — %s", issueRefs(blocked), nextCheck(cfg))
	if fresh {
		cfg.narrate(sevTurn, "%s", turn)
	} else {
		cfg.detailf("%s", turn)
	}
	watches := make([]*etagWatch, len(blocked))
	for i, issue := range blocked {
		if states[issue].thread == nil {
			states[issue].thread = issueWatch(issue)
		}
		watches[i] = states[issue].thread
	}
	deadline := time.Now().Add(cfg.poll)
	defer liveAnswering(cfg, blocked, since, deadline)()
	notes := map[int]string{}
	for {
		changed, err := waitForChange(ctx, cfg, deadline, watches)
		if err != nil {
			return 0, err
		}
		// An early wake reads only the threads that moved; the full check at
		// the deadline reads them all, then hands back to the drain so the
		// queue is re-derived at least every -poll, as before.
		full := len(changed) == 0
		toRead := blocked
		if !full {
			toRead = nil
			for _, i := range changed {
				toRead = append(toRead, blocked[i])
			}
		}
		issue, newBots, err := replyOn(ctx, cfg, toRead, states, notes, full)
		if issue != 0 || err != nil {
			return issue, err
		}
		// A new bot comment is the one change that means keep waiting. Anything
		// else — a label taken off, the issue closed, an edit — may have moved
		// the queue, and re-deriving it outranks waiting, so say so now rather
		// than at -poll.
		if full || !newBots {
			return 0, nil
		}
	}
}

// replyOn reads each issue's thread and returns the first one a person has
// answered, and whether any thread gained a bot comment since the last read.
// notes is the bot note each thread last logged, so an early wake repeats one
// only when a new bot comment is behind it; the full check logs it regardless,
// as it always has.
func replyOn(ctx context.Context, cfg config, issues []int, states map[int]*issueState,
	notes map[int]string, full bool) (int, bool, error) {
	newBots := false
	for _, issue := range issues {
		comments, err := issueComments(ctx, cfg, issue)
		if err != nil {
			if ctx.Err() != nil {
				return 0, false, ctx.Err()
			}
			cfg.narrate(sevWarning, "Transient: checking #%d comments failed (%v) — will retry", issue, err)
			// Unread, so not known to be anything but a bot: keep waiting.
			newBots = true
			continue
		}
		baseline := states[issue].baseline
		if replyArrived(comments, baseline) {
			cfg.logf("Somebody replied on #%d — re-running to fold the answers in", issue)
			states[issue].answered = true
			return issue, false, nil
		}
		note := botsOnly(comments, baseline)
		if note != notes[issue] {
			newBots = true
		}
		if note != "" && (full || note != notes[issue]) {
			cfg.logf("Issue #%d still awaiting a reply%s", issue, note)
			notes[issue] = note
		}
	}
	return 0, newBots, nil
}
