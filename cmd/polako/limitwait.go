package main

// Waiting out the plan's usage limit once it has refused a run: telling the
// refusal apart from a crash, reading when the limit lifts, and sleeping to
// it. The issue run (attempt.go's waitOutLimit) and every PR fix run
// (fixRunLimited) share it, because a limit is a fact about the account and
// spends neither -retries nor a fix run's attempts, whichever run it hits.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

// rateLimitInfo is the part of a rate_limit_event's payload this reads:
// status "rejected" means the plan refuses requests now, and resetsAt (unix
// seconds) says until when.
type rateLimitInfo struct {
	Status        string  `json:"status"`
	ResetsAt      float64 `json:"resetsAt"`
	RateLimitType string  `json:"rateLimitType"`
}

// parseRateLimitInfo decodes a rate_limit_event's payload. False for one that
// doesn't decode or names no status, which then counts as no event at all.
func parseRateLimitInfo(raw json.RawMessage) (rateLimitInfo, bool) {
	var info rateLimitInfo
	if len(raw) == 0 || json.Unmarshal(raw, &info) != nil || info.Status == "" {
		return rateLimitInfo{}, false
	}
	return info, true
}

// rateLimitLine is a rate_limit_event as the shift log shows it — "Plan
// limit five_hour: rejected, resets 20:10 CET" — for whoever reads back how a
// shift hit its limit.
func rateLimitLine(info rateLimitInfo) string {
	line := "Plan limit " + cmp.Or(info.RateLimitType, "(unnamed)") + ": " + info.Status
	if info.ResetsAt > 0 {
		line += ", resets " + time.Unix(int64(info.ResetsAt), 0).Format("Jan 2 15:04 MST")
	}
	return line
}

// errorClass reads an assistant event's error field, which the Agent SDK
// types as a bare string. Anything else reads as no error.
func errorClass(raw json.RawMessage) string {
	var s string
	if len(raw) == 0 || json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

// maxLimitWait bounds a reset read from any source. A weekly limit is the
// longest any plan has, so a reset further out than this is a misread — a
// unit or a year gone wrong — and a wait computed from it is worse than the
// fallbacks behind it.
const maxLimitWait = 8 * 24 * time.Hour

// limitSlack is how far past the named reset the wait runs: a resume sent on
// the named minute can still be refused by the CLI's own clock.
const limitSlack = 90 * time.Second

// limited reports whether the run ended refused over the account's usage
// limit, on any of three signals: the refusal's own words, the CLI's
// rate_limit_event saying the plan refuses requests, or the "rate_limit"
// error class on the run's last assistant message. The words alone went
// stale once (issue #912), so they're no longer the only one. Every signal
// needs a run that failed: a run that ends well got past whatever limit it
// saw, and a quote of a refusal in a healthy run's last words is not one.
func (r runReport) limited() bool {
	if r.interrupted {
		return false
	}
	if r.isError && limitRefusal(r.lastResultText) {
		return true
	}
	failed := r.isError || r.exitCode != 0
	return failed && (r.rateLimitRefused() || r.apiRateLimited)
}

// rateLimitRefused is whether the last rate_limit_event said the plan
// refuses requests.
func (r runReport) rateLimitRefused() bool {
	return r.hasRateLimit && r.rateLimit.Status == "rejected"
}

// limitErr is errLimit carrying what the run said about the reset, for
// waitOutUsageLimit to read.
func (r runReport) limitErr() error {
	le := &limitError{
		text: strings.TrimSpace(r.lastResultText),
		// A plan limit is worth asking /usage about; a bare 429 with no
		// plan words or event, as on an API key, has no pools to read.
		plan: r.hasRateLimit || limitRefusal(r.lastResultText),
	}
	if r.rateLimitRefused() && r.rateLimit.ResetsAt > 0 {
		le.resetAt = time.Unix(int64(r.rateLimit.ResetsAt), 0)
	}
	return le
}

// limitError is errLimit with what the refused run said about when the limit
// lifts. resetAt is the rate_limit_event's, zero when none came.
type limitError struct {
	text    string
	resetAt time.Time
	plan    bool
}

func (e *limitError) Error() string {
	if e.text == "" {
		return errLimit.Error()
	}
	return errLimit.Error() + ": " + e.text
}

func (e *limitError) Is(target error) bool { return target == errLimit }

// limitResetFor picks when the limit lifts, best source first: the CLI's
// rate_limit_event, a timestamp, so a weekly reset days out reads as well as
// a 5-hour one; then the refusal's own words; then the plan's /usage, the
// latest reset among the pools that are full. ok is false when none can say,
// and the caller polls instead.
func limitResetFor(ctx context.Context, cfg config, e *limitError, now time.Time) (time.Time, bool) {
	plausible := func(t time.Time) bool { return t.After(now) && t.Sub(now) <= maxLimitWait }
	if plausible(e.resetAt) {
		return e.resetAt, true
	}
	if t, ok := limitReset(e.text, now); ok && plausible(t) {
		return t, true
	}
	if !e.plan {
		return time.Time{}, false
	}
	snap, ok := probeUsage(ctx, cfg)
	if !ok {
		return time.Time{}, false
	}
	var full []time.Time
	for _, p := range snap.pools {
		if p.percent >= 100 && p.hasReset && plausible(p.reset) {
			full = append(full, p.reset)
		}
	}
	if len(full) == 0 {
		return time.Time{}, false
	}
	return slices.MaxFunc(full, time.Time.Compare), true
}

// waitOutUsageLimit sleeps until the limit that refused a run lifts, then
// returns so the caller can send the run again — next says what that is, in
// the line that explains the wait. Bounded by the clock either way: a reset
// it can read is at most maxLimitWait away, and one it can't falls back to
// one attempt per -poll rather than a tight loop. A non-nil error is the wait
// itself interrupted.
func waitOutUsageLimit(ctx context.Context, cfg config, err error, next string) error {
	var le *limitError
	if !errors.As(err, &le) {
		le = &limitError{}
	}
	wait := cfg.poll
	if reset, ok := limitResetFor(ctx, cfg, le, time.Now()); ok {
		wait = time.Until(reset) + limitSlack
		cfg.logf("Claude is over its usage limit until %s — waiting %s, then %s. "+
			"A limit isn't a failed try, so -retries is untouched "+
			"(Ctrl+C is safe: everything is on GitHub)", reset.Format("15:04 MST"), dur(wait), next)
	} else {
		cfg.logf("Claude is over its usage limit, and nothing says when it resets (%q) — "+
			"retrying every %s until it lifts. A limit isn't a failed try, so -retries is untouched "+
			"(Ctrl+C is safe: everything is on GitHub)", clip(le.text, 120), dur(cfg.poll))
	}
	return pauseFor(ctx, cfg, "Claude is over its usage limit", wait)
}

// fixRunLimited waits out a usage limit that refused a PR fix run. That run
// isn't a failed attempt — the account cut it off, and the PR's problem is
// untouched — so a true limited tells the caller to give back the attempt it
// charged and poll again, which sends the same fix once the limit lifts. Any
// other error is false, for the caller to count as before.
func fixRunLimited(ctx context.Context, cfg config, err error) (limited bool, werr error) {
	if !errors.Is(err, errLimit) {
		return false, nil
	}
	return true, waitOutUsageLimit(ctx, cfg, err, "running the fix again")
}
