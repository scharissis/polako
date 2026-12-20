package main

import "testing"

func TestCarriesTotals(t *testing.T) {
	t.Parallel()
	for ver, want := range map[string]bool{
		"2.1.277": true, "2.1.280": true, "2.2.0": true, "3.0.0": true,
		"2.1.276": false, "2.1.252": false, "1.9.999": false,
		// Unreadable counts as older: summing is what every record before
		// this did, and subtracting on a per-process CLI would undercount.
		"": false, "dev": false, "2.1.280 (Claude Code)": false,
	} {
		if got := carriesTotals(ver); got != want {
			t.Errorf("carriesTotals(%q) = %v, want %v", ver, got, want)
		}
	}
}

func TestOwnSpend(t *testing.T) {
	t.Parallel()
	base := &runningTotal{id: "s", ver: "2.1.280", costUSD: 2, models: map[string]modelTokens{
		"opus": {tokenCounts: tokenCounts{In: 100, Out: 10}, CostUSD: 1.5},
	}}
	report := func(cost float64) runReport {
		return runReport{sessionID: "s", hasResult: true, costUSD: cost, modelUsage: map[string]modelTokens{
			"opus":  {tokenCounts: tokenCounts{In: 150, Out: 5}, CostUSD: 2.5},
			"haiku": {tokenCounts: tokenCounts{In: 7}, CostUSD: 0.5},
		}}
	}

	rep := report(3)
	rep.ownSpend(base, "2.1.277")
	if rep.costUSD != 1 {
		t.Errorf("cost = %v, want 1 — the session's $3 less the $2 already seen", rep.costUSD)
	}
	if got := rep.modelUsage["opus"]; got.In != 50 || got.Out != 0 || got.CostUSD != 1 {
		t.Errorf("opus = %+v, want In 50, Out floored at 0, cost 1", got)
	}
	if got := rep.modelUsage["haiku"]; got.In != 7 || got.CostUSD != 0.5 {
		t.Errorf("haiku = %+v, want all of it — the base never saw that model", got)
	}
	if rep.reported.costUSD != 3 || rep.reported.models["opus"].In != 150 || rep.reported.ver != "2.1.277" {
		t.Errorf("reported = %+v, want the raw total kept for the next resume", rep.reported)
	}

	rep = report(1.5)
	rep.ownSpend(base, "2.1.280")
	if rep.costUSD != 0 {
		t.Errorf("cost = %v, want 0 — a total below the base floors there", rep.costUSD)
	}

	for name, tc := range map[string]struct {
		base *runningTotal
		ver  string
	}{
		"older CLI":     {base, "2.1.276"},
		"unknown CLI":   {base, ""},
		"fresh run":     {nil, "2.1.280"},
		"other session": {&runningTotal{id: "t", ver: "2.1.280", costUSD: 2}, "2.1.280"},
		// The CLI updated mid-shift: the base is the older CLI's own
		// process spend, so the newer report has nothing of it to take off.
		"base from older CLI": {&runningTotal{id: "s", ver: "2.1.276", costUSD: 2}, "2.1.280"},
	} {
		rep := report(3)
		rep.ownSpend(tc.base, tc.ver)
		if rep.costUSD != 3 || rep.modelUsage["opus"].In != 150 {
			t.Errorf("%s: cost %v, opus %+v — want the report untouched", name, rep.costUSD, rep.modelUsage["opus"])
		}
		if rep.reported.id != "s" || rep.reported.costUSD != 3 {
			t.Errorf("%s: reported = %+v, want the raw total", name, rep.reported)
		}
	}

	var none runReport
	none.ownSpend(base, "2.1.280")
	if none.reported.id != "" {
		t.Errorf("a run with no result reported %+v, want nothing — there is no total to remember", none.reported)
	}
}
