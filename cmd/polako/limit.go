package main

// Reading the CLI's usage-limit refusal: whether a run's final words are that
// refusal, and the instant its "resets 10:50am (Europe/London)" clock names,
// so the drain can sleep to it instead of polling. The refusal's words are the
// second source: limitwait.go asks the CLI's own rate_limit_event first.

import (
	"fmt"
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
	if headMatchesAny(result,
		"you've hit your session limit", // the wording #67 observed
		"you've hit your usage limit",   // its sibling for the account-wide pools
		"session limit reached",         // shorter spellings, defensively
		"usage limit reached",
		"5-hour limit reached",
		"weekly limit reached",
	) {
		return true
	}
	m := limitHeadRe.FindStringSubmatch(resultHead(result))
	return m != nil && !strings.Contains(m[1], "context")
}

// limitHeadRe is the shape of the CLI's refusal rather than one spelling of
// it: "You've hit your" then the limit's own name — "5-hour", "weekly",
// "Opus", or nothing at all — then "limit". The CLI builds the sentence from
// that name, and the name moved under the list above once already: issue
// #912's run was told "You've hit your 5-hour limit", matched nothing, and was
// resumed into the same wall until it parked. Up to three words, so a limit
// named in a phrase still reads; a context window is the one "limit" here
// that no reset lifts, so limitRefusal turns it away.
var limitHeadRe = regexp.MustCompile(`^you(?:'|\x{2019})?ve (?:hit|reached) your ((?:[a-z0-9'\x{2019}-]+ ){0,3}?)limit(?:$|[^a-z0-9])`)

// limitResetRe reads the reset clause out of a limit refusal — "resets 10:50am
// (Europe/London)". Minutes and the zone are optional; a clause this does not
// match (a wording change) is not an error, it just means the caller looks
// elsewhere instead of sleeping to a clock.
var limitResetRe = regexp.MustCompile(`(?i)\bresets\s+(\d{1,2})(?::([0-5]\d))?([ap]m)(?:\s*\(([^)]+)\))?`)

// limitDatedResetRe is the weekly limit's form of the same clause, a date
// rather than a clock: "resets Oct 14, 10am", or "resets Oct 14 at 10am
// (Europe/London)" in the /usage probe's own spelling.
var limitDatedResetRe = regexp.MustCompile(`(?i)\bresets\s+([a-z]{3,9})\s+(\d{1,2}),?\s+(?:at\s+)?(\d{1,2})(?::([0-5]\d))?\s*([ap]m)(?:\s*\(([^)]+)\))?`)

// limitReset turns a limit refusal into the instant the limit lifts: the next
// occurrence of the named wall-clock time, in the named zone, or the named
// date. False whenever any part cannot be trusted — no clause, an hour that is
// not one, a zone this build cannot resolve — because a wait computed from a
// misread clock is worse than the fallbacks the caller has.
func limitReset(msg string, now time.Time) (time.Time, bool) {
	m := limitResetRe.FindStringSubmatch(msg)
	if m == nil {
		return limitDatedReset(msg, now)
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

// limitDatedReset reads limitDatedResetRe's clause through usageReset, the
// probe's parser for the same dated instant, so the two can't disagree about
// what "Dec 23, 6pm" means.
func limitDatedReset(msg string, now time.Time) (time.Time, bool) {
	m := limitDatedResetRe.FindStringSubmatch(msg)
	if m == nil {
		return time.Time{}, false
	}
	clause := fmt.Sprintf("%s %s at %s", m[1], m[2], m[3])
	if m[4] != "" {
		clause += ":" + m[4]
	}
	clause += m[5]
	if m[6] != "" {
		clause += " (" + m[6] + ")"
	}
	reset, ok := usageReset(clause, now)
	if !ok || !reset.After(now) {
		return time.Time{}, false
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
