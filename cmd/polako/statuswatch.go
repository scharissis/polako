package main

// `polako status -watch`: the same report, redrawn every -poll until Ctrl+C,
// on the alternate screen the way `gh run watch` does it. Reads only, like
// status itself, and nothing is kept between refreshes but the last good
// report's text, which is what goes back to the normal screen at the end so
// it stays in scrollback.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	csiAltOn  = "\x1b[?1049h"
	csiAltOff = "\x1b[?1049l"
	csiHome   = "\x1b[H"
	csiClear  = "\x1b[2J"

	// watchEvery is -poll's default. One refresh is one whole readStatus:
	// the listings, one call per issue awaiting an answer, one `gh pr view`
	// per open issue PR (up to statusPRs), two per base branch for its
	// required checks, the park and plan-doc reads, and
	// probeUsage's claude process. Even at the PR cap that is a few dozen
	// calls, so once a minute stays well inside the 5000-an-hour limit
	// beside a running shift.
	watchEvery = time.Minute
	// watchFloor is the shortest -poll a watch takes. At the floor a backlog
	// with a full statusPRs of open PRs nears the hourly limit, so the floor
	// is for small backlogs; under it nothing is cheap enough.
	watchFloor = 15 * time.Second
	// watchFails is how many failed refreshes in a row end the watch. One or
	// two is a network blip the next refresh rides out; three is gh or the
	// token gone, which another minute won't fix.
	watchFails = 3
	// watchReasonMax clips a refresh error to one short line.
	watchReasonMax = 120
)

// errWatchNeedsTerminal is the one refusal -watch has, for every case it
// can't redraw in: a pipe, -json, -design, and a terminal that would print
// the escape codes as text (Windows conhost, TERM=dumb — the same test the
// live footer makes, liveWanted).
var errWatchNeedsTerminal = errors.New("-watch needs a terminal; run polako status without it to print once")

// statusClock is what a watch reads the time from and waits on, so a test
// can drive refreshes without sleeping.
type statusClock struct {
	now  func() time.Time
	wait func(ctx context.Context, d time.Duration) error
}

func realStatusClock() statusClock { return statusClock{now: time.Now, wait: sleep} }

// checkWatch refuses a -watch that can't redraw, and a -poll under the
// floor. -poll is checked only under -watch: a POLAKO_POLL set for work
// reaches status through applyEnvDefaults too, and a one-shot report has
// no use for it.
func checkWatch(opt statusOptions, tty bool, term string) error {
	if !opt.watch {
		return nil
	}
	if opt.poll < watchFloor {
		return fmt.Errorf("-poll %s is under the %s floor — pass -poll %s or more", dur(opt.poll), dur(watchFloor), dur(watchFloor))
	}
	if !tty || !ansiCapable || term == "dumb" || opt.json || opt.design != "" {
		return errWatchNeedsTerminal
	}
	return nil
}

// watchStatus redraws refresh's report every interval until ctx ends. The
// screen goes back on every way out — a return, an error, a panic — because
// the restore is deferred: cursor shown, alternate screen left, and the last
// good report printed once on the normal screen. A cancelled ctx (Ctrl+C,
// SIGTERM, SIGHUP) is how a watch is meant to end, so it returns nil.
func watchStatus(ctx context.Context, out io.Writer, rpt report, every time.Duration, clock statusClock,
	refresh func(ctx context.Context, now time.Time) (string, error)) error {
	io.WriteString(out, csiAltOn+csiCursorHide)
	var last string
	defer func() {
		io.WriteString(out, csiCursorShow+csiAltOff+last)
	}()
	var updated time.Time
	fails := 0
	for {
		now := clock.now()
		body, err := refresh(ctx, now)
		if ctx.Err() != nil {
			return nil
		}
		warn := ""
		if err != nil {
			if fails++; fails >= watchFails {
				return fmt.Errorf("couldn't refresh %d times in a row: %w — run polako status once to see whether gh can answer", fails, err)
			}
			warn = fmt.Sprintf("! Couldn't refresh: %s, trying again in %s\n", watchReason(err), dur(every))
		} else {
			fails, last, updated = 0, body, now
		}
		io.WriteString(out, csiHome+csiClear+rpt.dim(watchHeader(every, updated))+"\n\n"+warn+last)
		if clock.wait(ctx, every) != nil {
			return nil
		}
	}
}

// watchHeader is the line above every frame. updated is the last good
// refresh, zero before the first one.
func watchHeader(every time.Duration, updated time.Time) string {
	at := "not yet"
	if !updated.IsZero() {
		at = updated.Format("15:04")
	}
	return fmt.Sprintf("Every %s · updated %s · Ctrl+C to stop", dur(every), at)
}

// watchReason is a refresh error on one line. It carries gh's stderr, which
// can hold anything a server sent back, so it gets the same cleaning a title
// does before it reaches the terminal.
func watchReason(err error) string {
	rs := []rune(safeTitle(err.Error()))
	if len(rs) > watchReasonMax {
		rs = append([]rune(strings.TrimRight(string(rs[:watchReasonMax-1]), " ")), '…')
	}
	return string(rs)
}
