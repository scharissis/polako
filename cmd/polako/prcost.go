package main

// The cost block: a marked `## Cost` section in a PR body saying what the
// runs behind the PR cost, one line per shift that worked it, behind
// -post-summary. It is written in the same edit as the ran-on block
// (writeRanOn), after the run that opens the PR, after each remediation
// that pushes, and at merge, so a reviewer reads it before merging.
//
// One line per shift is what lets the figure outlive a restart without
// local state: a shift rewrites its own line from its tally and keeps every
// other line as it found it, so the PR holds the issue's whole history. The
// numbers a line carries are read back for one thing only, the total line
// beside them. Nothing read here reaches a record, a cap or the shift log —
// anyone who can edit the body can change them, and the worst that does is
// a wrong total on that PR.

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	costBegin   = "<!-- polako:cost -->"
	costEnd     = "<!-- /polako:cost -->"
	costHeading = "## Cost"
	costTotal   = "**Total:** "
	costNote    = "<sub>"
)

// costData is the hidden tail of a shift's line: the exact figures, since
// the visible ones are rounded and a total of rounded figures drifts.
var costData = regexp.MustCompile(`<!-- polako:shift=(\S*) runs=(\d+) usd=([0-9.]+) tokens=(\d+) ms=(\d+) approx=(\d+) -->$`)

// prCost is one line of the block: a shift's figures, or a line this
// couldn't parse — a hand edit, say — kept verbatim (raw).
type prCost struct {
	shift string
	tally issueTally
	raw   string
}

func (c prCost) String() string {
	if c.raw != "" {
		return c.raw
	}
	t := c.tally
	return fmt.Sprintf("- Shift %s: %s <!-- polako:shift=%s runs=%d usd=%.4f tokens=%d ms=%d approx=%d -->",
		c.shift, tallyWords(t), c.shift, t.runs, t.costUSD, t.tokens.total(), t.wallMS, t.approximated)
}

// parseCost reads a shift's line back; false for anything else.
func parseCost(line string) (prCost, bool) {
	m := costData.FindStringSubmatch(line)
	if m == nil || !strings.HasPrefix(line, "- ") {
		return prCost{}, false
	}
	runs, _ := strconv.Atoi(m[2])
	usd, _ := strconv.ParseFloat(m[3], 64)
	tokens, _ := strconv.ParseInt(m[4], 10, 64)
	ms, _ := strconv.ParseInt(m[5], 10, 64)
	approx, _ := strconv.Atoi(m[6])
	return prCost{shift: m[1], tally: issueTally{runs: runs, costUSD: usd,
		tokens: tokenCounts{In: tokens}, wallMS: ms, approximated: approx}}, true
}

// spliceCost returns body with this shift's line in its cost block, set to
// t: replaced if the shift already has one, added last if not.
func spliceCost(body, shift string, t issueTally) string {
	return spliceBlock(body, costBegin, costEnd, func(inner []string) string {
		var lines []prCost
		for _, l := range inner {
			switch tr := strings.TrimSpace(l); {
			case tr == "", tr == costHeading, strings.HasPrefix(tr, costTotal), strings.HasPrefix(tr, costNote):
				continue
			}
			c, ok := parseCost(l)
			if !ok {
				c = prCost{raw: l}
			}
			lines = append(lines, c)
		}
		ours := prCost{shift: shift, tally: t}
		if i := slices.IndexFunc(lines, func(c prCost) bool { return c.raw == "" && c.shift == shift }); i >= 0 {
			lines[i] = ours
		} else {
			lines = append(lines, ours)
		}
		return renderCost(lines)
	})
}

// renderCost is the block itself, markers included: the shift lines, a
// total once there are two, and what the dollars are.
func renderCost(lines []prCost) string {
	var b strings.Builder
	b.WriteString(costBegin + "\n" + costHeading + "\n\n")
	var sum issueTally
	shifts := 0
	for i, l := range lines {
		if i > 0 && (l.raw != "" || lines[i-1].raw != "") {
			b.WriteString("\n")
		}
		b.WriteString(l.String() + "\n")
		if l.raw == "" {
			shifts++
			sum.runs += l.tally.runs
			sum.costUSD += l.tally.costUSD
			sum.tokens.addCounts(l.tally.tokens)
			sum.wallMS += l.tally.wallMS
			sum.approximated += l.tally.approximated
		}
	}
	if shifts > 1 {
		b.WriteString("\n" + costTotal + tallyWords(sum) + "\n")
	}
	tool := pluginName
	if v := polakoVersion(); v != "" {
		tool += " " + v
	}
	b.WriteString("\n" + costNote + "Counted by " + tool + " from its own runs on this PR. " +
		"Dollars are Claude Code's API-equivalent pricing, not what a plan bills.</sub>\n")
	b.WriteString(costEnd)
	return b.String()
}
