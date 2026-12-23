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
// The block itself is skipped: a finding it quotes can say anything.
func (f lookFacts) repairedFixes(body string) []int {
	if begin, end := blockMarkers(body, lookBegin, lookEnd); begin >= 0 {
		body = body[:begin] + body[end:]
	}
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
	lookHead = "> [!WARNING]\n> **Look closely before you merge**\n"
	// lookBullet starts a reason in the box, lookSub a finding under one.
	lookBullet  = "> - "
	lookSub     = "  - "
	hotWords    = " is a fix hotspot: "
	repairWords = "Repairs #"
	specWords   = "The spec check raised "
	// specUnread is for a dismissed finding whose words are gone: a block in
	// the old shape, and no PLAN.md left to quote.
	specUnread = specWords + "a finding, and the run chose not to fix it. Look for it under Verification."

	// The block before issue #1098 was one line, still read so an open PR's
	// reasons carry into the box.
	oldLookLead    = "**Look closely:** "
	oldRepairWords = "repairs #"
	oldSpecReason  = "the spec check dismissed a finding"
)

// reasons is the block's reasons, in order: the spec check, hotspots,
// SKILL.md files, repaired fixes. The spec check goes first because it's the
// only one that is an open question about this diff. A reason is one line,
// plus one for each finding under it. A fact whose source didn't read keeps
// the reasons the block in body already gives for it.
func (f lookFacts) reasons(body string) []string {
	old := lookReasonsIn(body)
	var out, repairs []string
	switch {
	case len(f.specDismissed) > 0:
		out = append(out, specReason(f.specDismissed))
	case !f.planKnown:
		out = keep(old, func(r string) bool { return strings.HasPrefix(r, specWords) })
	}
	if f.ratesKnown {
		for _, h := range f.hot {
			out = append(out, fmt.Sprintf("`%s`%s%d of %d PRs in 90 days were fixes, against %d%% repo-wide",
				h.File, hotWords, h.Fixes, h.PRs, (100*f.repoFixes+f.repoPRs/2)/f.repoPRs))
		}
		for _, n := range f.repairedFixes(body) {
			repairs = append(repairs, fmt.Sprintf("%s%d, itself a fix", repairWords, n))
		}
	} else {
		// A quoted finding may hold the hotspot's words too.
		out = append(out, keep(old, func(r string) bool {
			return strings.Contains(r, hotWords) && !strings.HasPrefix(r, specWords)
		})...)
		repairs = keep(old, func(r string) bool { return strings.HasPrefix(r, repairWords) })
	}
	if len(f.skills) > 0 {
		quoted := make([]string, len(f.skills))
		for i, s := range f.skills {
			quoted[i] = "`" + s + "`"
		}
		out = append(out, "Changes "+strings.Join(quoted, ", "))
	}
	return append(out, repairs...)
}

// specReason quotes the findings the run left open, the first few of them.
func specReason(findings []string) string {
	what := "this, and the run chose not to fix it:"
	if len(findings) > 1 {
		what = "these, and the run chose not to fix them:"
	}
	lines := []string{specWords + what}
	for _, f := range findings[:min(len(findings), lookQuotes)] {
		lines = append(lines, lookSub+lookQuote(f))
	}
	if more := len(findings) - lookQuotes; more > 0 {
		lines = append(lines, fmt.Sprintf("%sand %d more", lookSub, more))
	}
	return strings.Join(lines, "\n")
}

// lookReasonsIn reads back the reasons the block in body gives, nil when
// there is none. Only to carry a reason forward: never into a record or a
// log, since anyone who can edit the body can change it.
func lookReasonsIn(body string) []string {
	begin, end := blockMarkers(body, lookBegin, lookEnd)
	if begin < 0 {
		return nil
	}
	var out []string
	for _, line := range strings.Split(body[begin+len(lookBegin):end], "\n") {
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, oldLookLead); ok {
			return oldLookReasons(rest)
		}
		if rest, ok := strings.CutPrefix(line, lookBullet); ok {
			out = append(out, rest)
		} else if rest, ok := strings.CutPrefix(line, "> "+lookSub); ok && len(out) > 0 {
			out[len(out)-1] += "\n" + lookSub + rest
		}
	}
	return out
}

// oldLookReasons is the one-line block's reasons, in the box's words.
func oldLookReasons(line string) []string {
	rs := strings.Split(strings.TrimSuffix(line, "."), "; ")
	for i, r := range rs {
		if n, ok := strings.CutPrefix(r, oldRepairWords); ok {
			rs[i] = repairWords + n
		} else if r == oldSpecReason {
			rs[i] = specUnread
		}
	}
	return rs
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

// spliceLook returns body with its look-closely block rebuilt from f: a
// warning box when any reason holds, and no block at all when none does. A
// new block goes first, where a skim starts; one already there is rebuilt
// where it stands. Everything outside the markers is left byte for byte, bar
// the blank line between a removed block and its neighbours.
func spliceLook(body string, f lookFacts) string {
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
	block := lookBegin + "\n" + lookHead
	for _, r := range reasons {
		block += lookBullet + strings.ReplaceAll(r, "\n", "\n> ") + "\n"
	}
	block += lookEnd
	if begin < 0 {
		return block + "\n\n" + body
	}
	return body[:begin] + block + body[end+len(lookEnd):]
}
