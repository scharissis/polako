package main

// The findings the look-closely block quotes: read out of PLAN.md's
// `## Review`, cut to size, and made plain text. The words come from a model
// that read the issue, which anyone can write, so nothing in them may act on
// the PR they land in.

import (
	"regexp"
	"strings"
	"unicode/utf8"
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
	listMark  = regexp.MustCompile(`^(?:[-*+]|\d+[.)])\s+`)

	// The gate's verdicts, set off from the finding's own words on both
	// sides, since a finding may quote one. looseNotFixed is a verdict with
	// no break before it, as a verdict on a line of its own has once joined.
	saysNotFixed  = regexp.MustCompile("(?i)(?:^|[—–:.;,)-])[\\s*\"`]*(not fixed)[*\"`]*\\s*(?:$|[—–:.;,(-]|because|since)")
	looseNotFixed = regexp.MustCompile(`(?i)\s\**(not fixed)\**\s*(?:[—–:]|because|since)`)
	saysClosed    = regexp.MustCompile("(?i)(?:^|[—–:.;,)-])[\\s*\"`]*(?:shown|fixed)[*\"`]*\\s*(?:$|[—–:.;,(-])")
)

// specDismissedIn is each finding of the review gate's spec check that the
// run chose not to act on: in PLAN.md's `## Review`, one under `Spec check:`
// marked "not fixed". The skill's own triage words, so only a run that
// dismissed a finding writes one. A finding marked "shown" was met another
// way, so it isn't one. A finding wrapped over several lines, or with its
// verdict on a bullet under it, comes back as one, without bullet and label.
func specDismissedIn(plan string) []string {
	var out []string
	item, itemIndent := "", 0
	flush := func() {
		if notFixedAt(item) >= 0 {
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
			// Detail under a finding, up to and including its verdict.
			more = indent > itemIndent && !hasVerdict(item)
		case indent > itemIndent:
			more = true
		default:
			// Not indented, so either a lazy wrap or, when both have a
			// verdict, a finding with no bullet.
			more = !wasBlank && !specLabel.MatchString(text) && (!hasVerdict(item) || !hasVerdict(text))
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

// notFixedAt is where a finding's "not fixed" verdict starts, -1 when that
// isn't its verdict.
func notFixedAt(item string) int {
	if m := saysNotFixed.FindStringSubmatchIndex(item); m != nil {
		return m[2]
	}
	if m := looseNotFixed.FindStringSubmatchIndex(item); m != nil && !saysClosed.MatchString(item) {
		return m[2]
	}
	return -1
}

func hasVerdict(item string) bool { return notFixedAt(item) >= 0 || saysClosed.MatchString(item) }

// cutBullet takes a list marker off a line, and says whether it had one.
func cutBullet(t string) (string, bool) {
	rest := listMark.ReplaceAllString(t, "")
	return rest, rest != t
}

// lookQuote is one finding as the block shows it.
func lookQuote(s string) string { return inertText(cutFinding(safeTitle(s), lookQuoteMax)) }

// cutFinding cuts a finding to max characters. It opens with what was asked
// and ends with why the run left it, and a reviewer needs both: the ask gives
// way first, down to a third of the room, then the reason's own end.
func cutFinding(s string, max int) string {
	ask, reason := s, ""
	if at := notFixedAt(s); at >= 0 {
		ask, reason = s[:at], s[at:]
	}
	askLen := utf8.RuneCountInString(ask)
	reason = cutTitle(reason, max-min(askLen, max/3))
	if room := max - utf8.RuneCountInString(reason); askLen > room {
		ask = cutTitle(ask, room-1) + " "
	}
	return ask + reason
}

var (
	// markdownMarks is what markdown, or GitHub's math, could read as more
	// than itself.
	markdownMarks = regexp.MustCompile("[\\\\`*_\\[\\]~$|#]")
	leadingMark   = regexp.MustCompile(`^(\d*)([-+=.)])`)
	issueRef      = regexp.MustCompile(`(?i)\b(GH-)(\d)`)
	webPrefix     = regexp.MustCompile(`(?i)(www)\.`)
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
