package main

import (
	"sort"
	"time"
)

// row is one period's numbers. Every share is left to the printer, so the
// JSON carries the counts it was worked out from.
type row struct {
	Period  string `json:"period"`
	PRs     int    `json:"prs"`
	FixPRs  int    `json:"fix_prs"`
	Traced  int    `json:"traced"`
	Weak    int    `json:"traced_weak"`
	FixFix  int    `json:"fix_of_fix"`
	Feature int    `json:"feature_prs"`
	// A feature is old enough for a window once the ref is that many days
	// past its merge; younger ones would read as unfixed only for lack of time.
	Old7    int `json:"features_7d_old"`
	Fixed7  int `json:"features_fixed_7d"`
	Old30   int `json:"features_30d_old"`
	Fixed30 int `json:"features_fixed_30d"`
	RunFeat int `json:"run_feature_prs"`
	RunFix  int `json:"run_feature_fix_commits"`
}

type hotspot struct {
	File  string `json:"file"`
	PRs   int    `json:"prs"`
	Fixes int    `json:"fix_prs"`
}

// repair is one fix PR and what it repaired. Origin is 0 when the blame led
// nowhere: new files only, or lines from before the first PR.
type repair struct {
	PR         int    `json:"pr"`
	Merged     string `json:"merged"`
	Origin     int    `json:"origin,omitempty"`
	OriginKind string `json:"origin_kind,omitempty"`
	Weak       bool   `json:"weak,omitempty"`
	Days       int    `json:"days_after,omitempty"`
}

type report struct {
	Ref      string    `json:"ref"`
	Since    string    `json:"since,omitempty"`
	Months   []row     `json:"months"`
	All      row       `json:"all"`
	Hotspots []hotspot `json:"hotspots"`
	Repairs  []repair  `json:"repairs"`
}

const day = 24 * time.Hour

// build works the numbers out of PRs already read and fixes already traced.
// now is the ref's own commit time, so the same ref always gives the same
// report.
func build(prs []*pr, origins map[*pr]origin, files map[*pr][]string, since time.Time, now time.Time, topN int) report {
	// fixedAfter holds, per feature, how long after it each fix that traced
	// to it merged.
	fixedAfter := map[*pr][]time.Duration{}
	for f, o := range origins {
		if o.pr != nil {
			fixedAfter[o.pr] = append(fixedAfter[o.pr], f.when.Sub(o.pr.when))
		}
	}
	months := map[string]*row{}
	all := row{Period: "all"}
	for _, p := range prs {
		if p.when.Before(since) {
			continue
		}
		key := p.when.Format("2006-01")
		m, ok := months[key]
		if !ok {
			m = &row{Period: key}
			months[key] = m
		}
		for _, r := range []*row{m, &all} {
			add(r, p, origins, fixedAfter[p], now)
		}
	}
	var out report
	for _, m := range months {
		out.Months = append(out.Months, *m)
	}
	sort.Slice(out.Months, func(i, j int) bool { return out.Months[i].Period < out.Months[j].Period })
	out.All = all
	out.Hotspots = hotspots(prs, files, since, topN)
	out.Repairs = repairs(prs, origins, since)
	return out
}

func repairs(prs []*pr, origins map[*pr]origin, since time.Time) []repair {
	var out []repair
	for _, p := range prs {
		if !p.isFix() || p.when.Before(since) {
			continue
		}
		r := repair{PR: p.number, Merged: p.when.Format("2006-01-02")}
		if o := origins[p]; o.pr != nil {
			r.Origin, r.OriginKind, r.Weak = o.pr.number, o.pr.kind, o.weak
			r.Days = int(p.when.Sub(o.pr.when) / day)
		}
		out = append(out, r)
	}
	return out
}

func add(r *row, p *pr, origins map[*pr]origin, fixes []time.Duration, now time.Time) {
	r.PRs++
	if p.isFix() {
		r.FixPRs++
		if o := origins[p]; o.pr != nil {
			r.Traced++
			if o.weak {
				r.Weak++
			}
			if o.pr.isFix() {
				r.FixFix++
			}
		}
	}
	if !p.isFeature() {
		return
	}
	r.Feature++
	age := now.Sub(p.when)
	if age >= 7*day {
		r.Old7++
		if fixedWithin(fixes, 7*day) {
			r.Fixed7++
		}
	}
	if age >= 30*day {
		r.Old30++
		if fixedWithin(fixes, 30*day) {
			r.Fixed30++
		}
	}
	if p.isRun() {
		r.RunFeat++
		for _, c := range p.own {
			if fixSubject.MatchString(c.subject) {
				r.RunFix++
			}
		}
	}
}

func fixedWithin(after []time.Duration, window time.Duration) bool {
	for _, d := range after {
		if d <= window {
			return true
		}
	}
	return false
}

// hotspots ranks files by how many of the PRs touching them were fixes.
func hotspots(prs []*pr, files map[*pr][]string, since time.Time, topN int) []hotspot {
	by := map[string]*hotspot{}
	for _, p := range prs {
		if p.when.Before(since) {
			continue
		}
		for _, f := range files[p] {
			h, ok := by[f]
			if !ok {
				h = &hotspot{File: f}
				by[f] = h
			}
			h.PRs++
			if p.isFix() {
				h.Fixes++
			}
		}
	}
	var out []hotspot
	for _, h := range by {
		if h.Fixes > 0 {
			out = append(out, *h)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Fixes != b.Fixes {
			return a.Fixes > b.Fixes
		}
		if a.PRs != b.PRs {
			return a.PRs < b.PRs // same fixes over fewer PRs is the hotter file
		}
		return a.File < b.File
	})
	if len(out) > topN {
		out = out[:topN]
	}
	return out
}
