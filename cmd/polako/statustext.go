package main

// What `status`'s text report adds over the words -json carries: each open
// issue's title after its number, sentence case, and, on a terminal that
// renders them, numbers that link to GitHub. All of it happens here, on the
// way out, so nextLine, needsYouParts and the PR cells keep -json's words
// exactly and the two renderers still share one derivation.

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// statusText decorates the text report. titles are the open issues' titles,
// safeTitle'd by the listing and cut here to fit; issues and prs are the URLs
// GitHub gave for each, by number — its own, so the host is right on an
// Enterprise server too, and nothing here guesses one.
type statusText struct {
	rpt    report
	titles map[int]string
	issues map[int]string
	prs    map[int]string
}

func newStatusText(rpt report, snap statusSnapshot) statusText {
	t := statusText{rpt: rpt, titles: map[int]string{}, issues: map[int]string{}, prs: map[int]string{}}
	for _, n := range snap.queues.open() {
		t.titles[n] = snap.queues.detail[n].title
		t.issues[n] = snap.queues.detail[n].url
	}
	for _, p := range snap.prs {
		t.prs[p.number] = p.url
	}
	return t
}

var issueRefPattern = regexp.MustCompile(`#[0-9]+`)

// statusWidth is the widest a queue row or a needs-you line may run once
// titles are in. Past it a row drops its titles and an ask lists its issues
// one per line, so a batch of twenty proposals reads as one short row and a
// list, not one line that wraps a dozen times. 120 keeps a three-title ready
// row whole; the tables run about as wide with their URL column.
const statusWidth = 120

// refs puts the title after each #N naming an open issue, and with links on
// makes it and each known PR number a link. Issue and PR numbers share one
// sequence on GitHub, so the two maps never claim the same number. One pass
// over s, so a title holding "#5" is never decorated again.
func (t statusText) refs(s string) string { return t.decorate(s, true) }

// numbers is refs without the titles: for a row or a line that names more
// issues than their titles leave room for.
func (t statusText) numbers(s string) string { return t.decorate(s, false) }

// width is how many columns s takes once refs has added its titles, before
// any colour or link, which take none.
func (t statusText) width(s string) int {
	plain := t
	plain.rpt = report{}
	return utf8.RuneCountInString(plain.refs(s))
}

func (t statusText) decorate(s string, titles bool) string {
	var b strings.Builder
	last := 0
	for _, m := range issueRefPattern.FindAllStringIndex(s, -1) {
		ref := s[m[0]:m[1]]
		n, _ := strconv.Atoi(ref[1:])
		b.WriteString(s[last:m[0]])
		last = m[1]
		title, isIssue := t.titles[n]
		url, isPR := t.prs[n]
		switch {
		case isIssue:
			b.WriteString(t.link(t.issues[n], ref))
			if titles && title != "" && !inPhrase(s, m[0], m[1]) {
				b.WriteString(" " + cutTitle(title, titleMax))
			}
		case isPR:
			b.WriteString(t.link(url, ref))
		default:
			b.WriteString(ref)
		}
	}
	b.WriteString(s[last:])
	return b.String()
}

// inPhrase reports whether the ref at s[start:end] is one a title would
// clutter rather than name, so it gets none, though it still links: one
// glued to its neighbours, a possessive "#7's" ("#7 Fix it's design doc"
// misreads) or either end of a range "#3–#9", and one inside brackets, an
// aside about the issue before it ("#33 Lock out (behind #23)").
func inPhrase(s string, start, end int) bool {
	before := s[:start]
	return strings.HasPrefix(s[end:], "'") || strings.HasPrefix(s[end:], "–") ||
		strings.HasSuffix(before, "–") || strings.Count(before, "(") > strings.Count(before, ")")
}

// listed is issue n on a line of its own at indent: its number, linked,
// and as much of its title as the rest of statusWidth holds.
func (t statusText) listed(n, indent int) string {
	ref := "#" + strconv.Itoa(n)
	line := t.link(t.issues[n], ref)
	if title := t.titles[n]; title != "" {
		line += " " + cutTitle(title, statusWidth-indent-len(ref)-1)
	}
	return line
}

func (t statusText) link(url, text string) string {
	if !t.rpt.links {
		return text
	}
	return oscLink(url, text)
}

// sentence capitalises s's first letter, unless its first word is one a
// person types exactly as written — a path, a command, an issue-N branch —
// which has to stay as typed to be found. Text only: -json's words stay as
// they are, for whatever already reads them.
func sentence(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if !unicode.IsLower(r) {
		return s
	}
	if first, _, _ := strings.Cut(s, " "); typedWord.MatchString(first) {
		return s
	}
	return string(unicode.ToUpper(r)) + s[size:]
}

var typedWord = regexp.MustCompile(`/|^(gh|git|polako|claude)\b|^[a-z]+-[0-9]+\b`)

// checksMark is the mark a PR row's checks cell carries on a terminal.
func checksMark(checks string) string {
	switch checks {
	case checksPassing:
		return markSuccess
	case checksFailing:
		return markError
	case checksPending:
		return "*"
	case checksMissing, checksLost:
		return markWarning
	}
	return ""
}
