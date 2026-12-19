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
// already cleanTitle'd by the listing; prs are the PR URLs by number.
type statusText struct {
	rpt    report
	titles map[int]string
	prs    map[int]string
	// issueBase is where an issue number links to, "…/owner/name/issues/".
	issueBase string
}

func newStatusText(rpt report, cfg config, snap statusSnapshot) statusText {
	t := statusText{rpt: rpt, titles: map[int]string{}, prs: map[int]string{}}
	for _, n := range snap.queues.open() {
		t.titles[n] = snap.queues.detail[n].title
	}
	for _, p := range snap.prs {
		t.prs[p.number] = p.url
	}
	t.issueBase = issueWebBase(cfg.repo, snap.prs)
	return t
}

// issueWebBase is the repo's issues URL. A PR URL carries GitHub's own host,
// which is right on an Enterprise server too; with no PR to read it off,
// github.com.
func issueWebBase(repo string, prs []statusPR) string {
	for _, p := range prs {
		if i := strings.LastIndex(p.url, "/pull/"); i > 0 {
			return p.url[:i] + "/issues/"
		}
	}
	return "https://github.com/" + repo + "/issues/"
}

var issueRefPattern = regexp.MustCompile(`#[0-9]+`)

// refs puts the title after each #N naming an open issue, and with links on
// makes it and each known PR number a link. Issue and PR numbers share one
// sequence on GitHub, so the two maps never claim the same number. One pass
// over s, so a title holding "#5" is never decorated again.
func (t statusText) refs(s string) string {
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
			b.WriteString(t.link(t.issueBase+strconv.Itoa(n), ref))
			if title != "" && !inPhrase(s, m[0], m[1]) {
				b.WriteString(" " + title)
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

func (t statusText) link(url, text string) string {
	if !t.rpt.links {
		return text
	}
	return oscLink(url, text)
}

// sentence capitalises s's first letter, unless its first word is a path,
// which has to stay as typed to be found. Text only: -json's words stay as
// they are, for whatever already reads them.
func sentence(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if !unicode.IsLower(r) {
		return s
	}
	if first, _, _ := strings.Cut(s, " "); strings.Contains(first, "/") {
		return s
	}
	return string(unicode.ToUpper(r)) + s[size:]
}

// sentencePairs is pairs with both halves in sentence case.
func sentencePairs(pairs [][2]string) [][2]string {
	out := make([][2]string, len(pairs))
	for i, p := range pairs {
		out[i] = [2]string{sentence(p[0]), sentence(p[1])}
	}
	return out
}

// checksMark is the mark a PR row's checks cell carries on a terminal.
func checksMark(checks string) string {
	switch checks {
	case checksPassing:
		return markSuccess
	case checksFailing:
		return markError
	case checksPending:
		return "*"
	}
	return ""
}
