package main

// The look-closely block's words and its splice into a PR body; the facts
// behind it are lookclosely.go's.

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// introducedIn matches the skill's red-first line in a PR body.
var introducedIn = regexp.MustCompile(`Introduced in #(\d+)`)

// repairedFixes is the PRs body says this one repairs that git calls fixes.
func (f lookFacts) repairedFixes(body string) []int {
	var out []int
	for _, m := range introducedIn.FindAllStringSubmatch(body, -1) {
		n, err := strconv.Atoi(m[1])
		if err == nil && f.rates.Kind(n) == "fix" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

const (
	lookLead    = "**Look closely:** "
	specReason  = "the spec check dismissed a finding"
	hotWords    = " is a fix hotspot: "
	repairWords = "repairs #"
)

// reasons is the block's reasons, in order: hotspots, SKILL.md files,
// repaired fixes, the spec check. A fact whose source didn't read keeps the
// reasons the block in body already gives for it.
func (f lookFacts) reasons(body string) []string {
	old := lookReasonsIn(body)
	var hot, repairs, spec []string
	if f.ratesKnown {
		for _, h := range f.hot {
			hot = append(hot, fmt.Sprintf("`%s`%s%d of %d PRs in 90 days were fixes, against %d%% repo-wide",
				h.File, hotWords, h.Fixes, h.PRs, (100*f.repoFixes+f.repoPRs/2)/f.repoPRs))
		}
		for _, n := range f.repairedFixes(body) {
			repairs = append(repairs, fmt.Sprintf("%s%d, itself a fix", repairWords, n))
		}
	} else {
		hot = keep(old, func(r string) bool { return strings.Contains(r, hotWords) })
		repairs = keep(old, func(r string) bool { return strings.HasPrefix(r, repairWords) })
	}
	switch {
	case f.specDismissed:
		spec = []string{specReason}
	case !f.planKnown:
		spec = keep(old, func(r string) bool { return r == specReason })
	}
	out := hot
	if len(f.skills) > 0 {
		quoted := make([]string, len(f.skills))
		for i, s := range f.skills {
			quoted[i] = "`" + s + "`"
		}
		out = append(out, "changes "+strings.Join(quoted, ", "))
	}
	return append(append(out, repairs...), spec...)
}

// lookReasonsIn reads back the reasons the block in body gives, nil when
// there is none. Only to carry a reason forward: never into a record or a
// log, since anyone who can edit the body can change it.
func lookReasonsIn(body string) []string {
	begin, end := blockMarkers(body, lookBegin, lookEnd)
	if begin < 0 {
		return nil
	}
	for _, line := range strings.Split(body[begin+len(lookBegin):end], "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), lookLead); ok {
			return strings.Split(strings.TrimSuffix(rest, "."), "; ")
		}
	}
	return nil
}

func keep(xs []string, ok func(string) bool) []string {
	var out []string
	for _, x := range xs {
		if ok(x) {
			out = append(out, x)
		}
	}
	return out
}

// spliceLook returns body with its look-closely block rebuilt from f: one
// line when any reason holds, and no block at all when none does. A new
// block goes first, where a skim starts; one already there is rebuilt where
// it stands. Everything outside the markers is left byte for byte, bar the
// blank line between a removed block and its neighbours.
func spliceLook(body string, f lookFacts) string {
	// The block's own text never says "Introduced in", so reading the whole
	// body, block included, finds only the run's line.
	reasons := f.reasons(body)
	begin, end := blockMarkers(body, lookBegin, lookEnd)
	if len(reasons) == 0 {
		if begin < 0 {
			return body
		}
		before := strings.TrimRight(body[:begin], " \t\r\n")
		after := strings.TrimLeft(body[end+len(lookEnd):], " \t\r\n")
		switch {
		case before == "":
			return after
		case after == "":
			return before + "\n"
		}
		return before + "\n\n" + after
	}
	block := lookBegin + "\n" + lookLead + strings.Join(reasons, "; ") + ".\n" + lookEnd
	if begin < 0 {
		return block + "\n\n" + body
	}
	return body[:begin] + block + body[end+len(lookEnd):]
}
