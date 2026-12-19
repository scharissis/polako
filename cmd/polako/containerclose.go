package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// finishedContainerMarker tags the comment polako leaves on a container before
// it closes it, so a shift whose close failed can tell, next time round, that
// the explanation is already on the thread and only the close needs retrying.
// Matched as a substring of a comment's body, so rewording the prose around it
// never breaks the check.
const finishedContainerMarker = "<!-- polako: epic finished -->"

// finishedContainerComment is the record of why the close that follows it
// happened, posted first. The wording reports rather than asks: the machine is
// not judging whether the work is done — the children decided that by closing —
// it acts on the near-certain reading that "every child closed" means "the epic
// is finished", which a reopen undoes for one click the rare time it is wrong.
// It says only that the children are closed, which is all the sub-issue rollup
// proves; whether each closed behind a merged PR is not a claim to make on a
// permanent thread. The child issues are not named: containerInfo carries only
// their count, and listing them by number would cost an extra `gh` call per
// container.
func finishedContainerComment(c containerInfo) string {
	return fmt.Sprintf("All %s closed, so I closed this epic. If the children did not add up to "+
		"the design recorded above, reopen it — that costs one click.\n\n%s",
		plural(c.total, "sub-issue"), finishedContainerMarker)
}

// closeFinishedContainers closes every container in scope whose children have
// all closed, commenting on the thread first to say why — a close with no
// explanation on the thread is the thing that would make this feel arbitrary.
// A container a human has held (needs-human, or still proposed) is left alone:
// not commented, not closed, named in the exit summary as theirs to close. That
// opt-out needs no new flag — needs-human on the container already means hands
// off everywhere else, and exclusion beats inclusion the same way
// selectableIssues orders it.
//
// The comment and the close are two different questions and one flag cannot
// answer both. The comment is gated on the marker: the thread is read once per
// shift (the commented memo, mirroring the drain loop's own skip map, keeps it
// to one read) and the comment posted only if it is not already there. The
// close is gated only on the container still being open — which every container
// in this listing is, because the listing is --state open — so a shift that
// commented and then failed to close retries only the close next time rather
// than being turned away by its own marker. That retry is next *shift*, not
// next pass: closedThisShift records every container this shift has already
// tried to close, success or failure, so a single stale listing (GitHub's
// issue list lags a close by seconds) does not fire epic-done twice, and a
// close that keeps failing warns once a shift rather than once a pass.
//
// notifyEpicDone fires once, on the successful close: naturally once-ever, since
// the container is gone from every later listing. A held container fires
// nothing — with no comment there is no durable anchor to fire once against,
// and firing it every shift is exactly the "paged every night about an epic you
// have not closed" failure the marker gate was built to prevent.
//
// Best-effort like parkIssue's own comment: nothing else in the drain reads any
// of this back, so a failed comment or a failed close is a warning and the
// shift carries on — except a context cancellation, the operator stopping the
// process on purpose, which propagates like every other gh call in this loop.
// Returns the containers it closed this call, for the exit summary and for
// pick's retire sweep (retire.go). Never reached on a dry run — dryRun and
// drain are separate paths off run().
func closeFinishedContainers(ctx context.Context, cfg config, containers []containerInfo, commented, closedThisShift map[int]bool) ([]containerInfo, error) {
	var closed []containerInfo
	for _, c := range containers {
		if !c.finished() || c.held || closedThisShift[c.number] {
			continue
		}
		if !commented[c.number] {
			comments, err := issueComments(ctx, cfg, c.number)
			if err != nil {
				if ctx.Err() != nil {
					return closed, ctx.Err()
				}
				cfg.narrate(sevWarning, "could not read #%d's thread to check for the epic-finished note (%v) — "+
					"will try again next pass", c.number, err)
				continue
			}
			hasMarker := slices.ContainsFunc(comments, func(cm issueComment) bool {
				return strings.Contains(cm.Body, finishedContainerMarker)
			})
			if !hasMarker {
				if _, err := gh(ctx, cfg, "issue", "comment", strconv.Itoa(c.number), "--body", finishedContainerComment(c)); err != nil {
					if ctx.Err() != nil {
						return closed, ctx.Err()
					}
					cfg.narrate(sevWarning, "could not comment on finished epic #%d (%v) — will try again next pass", c.number, err)
					continue
				}
			}
			commented[c.number] = true
		}
		if _, err := gh(ctx, cfg, "issue", "close", strconv.Itoa(c.number), "--reason", "completed"); err != nil {
			if ctx.Err() != nil {
				return closed, ctx.Err()
			}
			closedThisShift[c.number] = true
			cfg.narrate(sevWarning, "could not close finished epic #%d (%v) — the comment saying why is on the thread; "+
				"the close is retried next shift", c.number, err)
			continue
		}
		closedThisShift[c.number] = true
		closed = append(closed, c)
		cfg.logf("epic #%d: all %s closed — commented and closed it", c.number, plural(c.total, "sub-issue"))
		notify(ctx, cfg, notification{event: notifyEpicDone, issue: c.number,
			reason: fmt.Sprintf("all %s closed — closed it", plural(c.total, "sub-issue"))})
	}
	return closed, nil
}
