package main

// Reading the CLI's usage-limit refusal: whether a run's final words are that
// refusal, and the instant its "resets 10:50am (Europe/London)" clock names,
// so the drain can sleep to it instead of polling.

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// limitRefusal reports whether a failing run's result text is the CLI refusing
// to work over the account's usage limit. Head-anchored for the same reason
// authFailure is, and here the quoting risk is not hypothetical: issue #67 on
// this very repository carries these messages verbatim in its body, so a run
// implementing it could end with a final message that merely repeats one. The
// residual mis-read costs one bounded wait rather than a park or a stopped
// drain, which is the cheap side of the same trade authFailure makes.
func limitRefusal(result string) bool {
	return headMatchesAny(result,
		"you've hit your session limit", // the CLI's wording, and the one observed
		"you've hit your usage limit",   // its sibling for the account-wide pools
		"session limit reached",         // shorter spellings, defensively
		"usage limit reached",
		"5-hour limit reached",
		"weekly limit reached",
	)
}

// limitResetRe reads the reset clause out of a limit refusal — "resets 10:50am
// (Europe/London)". Minutes and the zone are optional; a clause this does not
// match (a weekly limit's "resets Oct 14, 10am", a wording change) is not an
// error, it just means the caller polls instead of sleeping to a clock.
var limitResetRe = regexp.MustCompile(`(?i)\bresets\s+(\d{1,2})(?::([0-5]\d))?([ap]m)(?:\s*\(([^)]+)\))?`)

// limitReset turns a limit refusal into the instant the limit lifts: the next
// occurrence of the named wall-clock time, in the named zone. False whenever
// any part cannot be trusted — no clause, an hour that is not one, a zone this
// build cannot resolve — because a wait computed from a misread clock is worse
// than the poll fallback the caller has.
func limitReset(msg string, now time.Time) (time.Time, bool) {
	m := limitResetRe.FindStringSubmatch(msg)
	if m == nil {
		return time.Time{}, false
	}
	hour, minute, ok := clock12h(m[1], m[2], m[3])
	if !ok {
		return time.Time{}, false
	}
	loc, ok := resolveZone(m[4], now.Location())
	if !ok {
		return time.Time{}, false
	}
	at := now.In(loc)
	reset := time.Date(at.Year(), at.Month(), at.Day(), hour, minute, 0, 0, loc)
	if !reset.After(now) {
		// The named time is already behind the clock, so it means tomorrow.
		// AddDate rather than 24h, so a DST change cannot shift the wall time.
		reset = reset.AddDate(0, 0, 1)
	}
	return reset, true
}

// clock12h turns an hour/minute/meridiem triple — the shape both a limit
// refusal's clock and the usage probe's dated reset clause spell a time in —
// into 24-hour components. False for an hour outside 1-12, the one shape
// neither caller can trust.
func clock12h(hourStr, minuteStr, meridiem string) (hour, minute int, ok bool) {
	hour, err := strconv.Atoi(hourStr)
	if err != nil || hour < 1 || hour > 12 {
		return 0, 0, false
	}
	if minuteStr != "" {
		minute, _ = strconv.Atoi(minuteStr)
	}
	if strings.EqualFold(meridiem, "pm") {
		if hour != 12 {
			hour += 12
		}
	} else if hour == 12 {
		hour = 0
	}
	return hour, minute, true
}

// resolveZone reads an optional zone name — empty meaning "the caller's own",
// which is what a clause naming no zone at all means. False only for a name
// this build's tzdata cannot resolve.
func resolveZone(name string, fallback *time.Location) (*time.Location, bool) {
	if name == "" {
		return fallback, true
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, false
	}
	return loc, true
}
