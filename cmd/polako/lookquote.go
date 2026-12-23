package main

// The findings the look-closely block quotes: read out of PLAN.md's
// `## Review`, cut to size, and made plain text. The words come from a model
// that read the issue, which anyone can write, so nothing in them may act on
// the PR they land in.

import (
	"regexp"
	"strings"
)

const (
	// lookQuotes is how many findings the block quotes, lookQuoteMax how many
	// characters of each.
	lookQuotes   = 5
	lookQuoteMax = 300
)

var (
	// specLabel is a heading of the spec check's report, alone on its line or
	// leading a finding.
	specLabel = regexp.MustCompile(`^\**(?:Ask|Inputs|Messages|Flagged):\**\s*`)
	// The gate's two verdicts, set off from the finding's own words on both
	// sides, since a finding may quote either.
	saysNotFixed = regexp.MustCompile("(?i)(?:^|[—–:.;,)-])[\\s*\"`]*not fixed[*\"`]*\\s*(?:$|[—–:.;,(-])")
	saysShown    = regexp.MustCompile("(?i)(?:^|[—–:.;,)-])[\\s*\"`]*shown[*\"`]*\\s*[—–:-]")
)

// specDismissedIn is each finding of the review gate's spec check that the
// run chose not to act on: in PLAN.md's `## Review`, one under `Spec check:`
// marked "not fixed". The skill's own triage words, so only a run that
// dismissed a finding writes one. A finding marked "shown" was met another
// way, so it isn't one. A finding wrapped over several lines comes back as
// one, without its bullet and label.
func specDismissedIn(plan string) []string {
	var out []string
	item, itemIndent := "", 0
	flush := func() {
		if dismissed(item) {
			out = append(out, specLabel.ReplaceAllString(item, ""))
		}
		item = ""
	}
	inReview, inSpec, afterBlank := false, false, false
	for _, line := range strings.Split(plan, "\n") {
		t := strings.TrimSpace(line)
		// The space tells a heading from a wrapped line that starts "#1040".
		if title := strings.TrimLeft(t, "#"); title != t && strings.HasPrefix(title, " ") {
			flush()
			inReview, inSpec = strings.TrimSpace(title) == "Review", false
			continue
		}
		if !inReview {
			continue
		}
		if t == "" {
			afterBlank = true
			continue
		}
		wasBlank := afterBlank
		afterBlank = false
		bare := strings.Trim(strings.TrimLeft(t, "-* "), "*")
		switch {
		case strings.HasPrefix(bare, "Spec check:"):
			flush()
			inSpec = !strings.Contains(bare, "unavailable")
			continue
		case strings.HasPrefix(bare, "Edge probe:"), strings.HasPrefix(bare, "Reviewed through:"):
			flush()
			inSpec = false
			continue
		case !inSpec:
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		text, bullet := cutBullet(t)
		more := false
		switch {
		case item == "":
		case bullet:
			// A verdict on a bullet of its own, under its finding.
			at := saysNotFixed.FindStringIndex(text)
			more = indent > itemIndent && at != nil && at[0] == 0
		default:
			more = !specLabel.MatchString(text) && (!wasBlank || indent > itemIndent)
		}
		if more {
			item += " " + text
			continue
		}
		flush()
		if specLabel.ReplaceAllString(text, "") != "" {
			item, itemIndent = text, indent
		}
	}
	flush()
	return out
}

// dismissed says a finding's verdict is "not fixed". One that says it with no
// clear break around it still counts, unless the finding is marked shown: a
// needless warning costs less than a missed one.
func dismissed(item string) bool {
	if saysNotFixed.MatchString(item) {
		return true
	}
	return strings.Contains(strings.ToLower(item), "not fixed") && !saysShown.MatchString(item)
}

// cutBullet takes a list marker off a line, and says whether it had one.
func cutBullet(t string) (string, bool) {
	for _, m := range []string{"- ", "* ", "+ "} {
		if rest, ok := strings.CutPrefix(t, m); ok {
			return strings.TrimSpace(rest), true
		}
	}
	return t, false
}

// lookQuote is one finding as the block shows it.
func lookQuote(s string) string { return inertText(cutMiddle(safeTitle(s), lookQuoteMax)) }

// cutMiddle cuts s to max characters out of its middle: a finding opens with
// what was asked and ends with why the run left it, and a reviewer needs both.
func cutMiddle(s string, max int) string {
	rs := []rune(s)
	if len(rs) <= max {
		return s
	}
	const cut = " … "
	tail := max / 2
	head := max - tail - len([]rune(cut))
	return strings.TrimSpace(string(rs[:head])) + cut + strings.TrimSpace(string(rs[len(rs)-tail:]))
}

var (
	// markdownMarks is what markdown, or GitHub's math, could read as more
	// than itself.
	markdownMarks = regexp.MustCompile("[\\\\`*_\\[\\]~$|#]")
	leadingMark   = regexp.MustCompile(`^(\d*)([-+=.)])`)
	issueRef      = regexp.MustCompile(`(?i)\b(GH-)(\d)`)
	webPrefix     = regexp.MustCompile(`(?i)\b(www)\.`)
)

// inertText makes one line of text show as itself in a PR body. An HTML tag
// or comment can't open or close, and markdown is escaped. GitHub links
// @names, #N and URLs after it has undone any escape, and a closing keyword
// also counts in a merge commit made from the raw body, so a zero-width space
// breaks those instead.
func inertText(s string) string {
	const gap = "\u200b"
	s = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
	s = markdownMarks.ReplaceAllString(s, `\$0`)
	s = leadingMark.ReplaceAllString(s, `$1\$2`)
	s = strings.NewReplacer("@", "@"+gap, "#", "#"+gap, "://", ":"+gap+"//").Replace(s)
	s = issueRef.ReplaceAllString(s, "${1}"+gap+"${2}")
	return webPrefix.ReplaceAllString(s, "${1}"+gap+".")
}
