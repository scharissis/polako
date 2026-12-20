package main

// What a resumed run spent on its own. From Claude Code 2.1.277 a result
// event's total_cost_usd and modelUsage are the session's running totals: a
// --resume starts from the total its transcript saved, so the figure covers
// every earlier process in that session too (issue #950). Before it they
// were per process (measured on 2.1.252, issue #258), which is what the
// tally's plain sum assumes. ownSpend turns the newer shape back into the
// older one, so everything downstream — finish line, record, tally, caps —
// keeps reading one process's spend.

import "maps"

// sessionTotalsSince is the first CLI whose result event carries the
// session's running totals rather than the process's own.
var sessionTotalsSince = [3]int{2, 1, 277}

// carriesTotals reports whether a CLI at ver reports session running totals.
// A version this can't read counts as older: subtracting on a CLI that
// reports per process would undercount every resume, and summing is what
// every record before this change already did.
func carriesTotals(ver string) bool {
	_, v, ok := releaseVersion(ver)
	return ok && !semverLess(v, sessionTotalsSince)
}

// runningTotal is the last running total a run reported for one session:
// what the next resume of it subtracts. Memory only, on issueState, like the
// session id it sits beside. ver is the CLI that reported it: a figure an
// older CLI wrote is that process's alone, and a newer CLI resuming its
// transcript finds no saved total to continue from.
type runningTotal struct {
	id      string
	ver     string
	costUSD float64
	models  map[string]modelTokens
}

// ownSpend keeps the totals the run reported on rep.reported and, when both
// this run's CLI and base's carry totals and base is this session's last
// total, cuts costUSD and modelUsage down to this process's share. Floored
// at zero: a total below the base means the CLI started counting over, and
// nothing a run did costs less than nothing.
func (r *runReport) ownSpend(base *runningTotal, ver string) {
	if !r.hasResult {
		return
	}
	r.reported = runningTotal{id: r.sessionID, ver: ver, costUSD: r.costUSD, models: maps.Clone(r.modelUsage)}
	if base == nil || base.id != r.sessionID || !carriesTotals(ver) || !carriesTotals(base.ver) {
		return
	}
	r.costUSD = max(r.costUSD-base.costUSD, 0)
	for name, u := range r.modelUsage {
		b := base.models[name]
		r.modelUsage[name] = modelTokens{
			tokenCounts: tokenCounts{
				In:         max(u.In-b.In, 0),
				Out:        max(u.Out-b.Out, 0),
				CacheRead:  max(u.CacheRead-b.CacheRead, 0),
				CacheWrite: max(u.CacheWrite-b.CacheWrite, 0),
			},
			CostUSD: max(u.CostUSD-b.CostUSD, 0),
		}
	}
}
