package main

// The ran-on block: a marked `## Ran on` section in a PR body naming each
// provider · model · effort that worked on the PR (issues #614, #673). The skill
// can't write it — no event reports effort, and the provider is a CLI setting
// — so the binary does, after the run that opens the PR and after each
// remediation that pushes to it. Identifiers only: no cost, no tokens, no
// account. Cost has its own block (prcost.go), behind -post-summary, written
// in the same edit.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	ranOnBegin   = "<!-- polako:ran-on -->"
	ranOnEnd     = "<!-- /polako:ran-on -->"
	ranOnHeading = "## Ran on"
	ranOnBullet  = "- "
	// ranOnPrefix is the line shape before #673, still read so a block
	// already on an open PR merges rather than doubling up.
	ranOnPrefix = "Ran on "
)

// trailerLine matches the lines a PR body ends on — a closing keyword, the
// attribution, a co-author — which the block goes above.
var trailerLine = regexp.MustCompile(`(?i)^((close|resolve)[sd]?|fix(e[sd])?)\s+\S*#\d+|^🤖 generated with|^co-authored-by:`)

// prRanOn is one line of the block: a provider · model · effort and the run
// reasons that used it, first seen first. raw is a line between the markers
// this couldn't parse — a hand edit, say — kept verbatim and never merged.
type prRanOn struct {
	combo   string
	reasons []string
	raw     string
}

func (l prRanOn) String() string {
	if l.raw != "" {
		return l.raw
	}
	return fmt.Sprintf("%s%s (%s)", ranOnBullet, l.combo, strings.Join(l.reasons, ", "))
}

// prCombo names what one run ran on, in stats' own words (ranOn): model is
// what the run's init reported, with what polako asked for beside it; effort
// is only ever what was asked for, since no event reports the effort that ran.
func prCombo(r runRecord) string {
	provider, model, effort := ranOn(r)
	if r.RequestedModel != "" {
		model += " (asked for " + r.RequestedModel + ")"
	}
	return fmt.Sprintf("%s · %s · effort %s", provider, model, effort)
}

// noteRanOn adds one finished run to the issue's lines, from the record the
// run just produced — built even under -metrics off — so the block and the
// run data can't disagree about what ran. A run that did no observable work
// names nothing: init reports a model before the first API call, so a run
// refused for a usage limit or a dead token still carries one.
func noteRanOn(st *issueState, rec runRecord, rep runReport) {
	if rec.Model == "" || !rep.progressed() {
		return
	}
	st.ranOn = mergeRanOn(st.ranOn, prRanOn{combo: prCombo(rec), reasons: []string{rec.Reason}})
}

// mergeRanOn folds add into lines: a combo already there gains add's new
// reasons, a new one goes last.
func mergeRanOn(lines []prRanOn, add prRanOn) []prRanOn {
	if add.raw != "" {
		return append(lines, add)
	}
	i := slices.IndexFunc(lines, func(l prRanOn) bool { return l.raw == "" && l.combo == add.combo })
	if i < 0 {
		return append(lines, prRanOn{combo: add.combo, reasons: slices.Clone(add.reasons)})
	}
	for _, r := range add.reasons {
		if !slices.Contains(lines[i].reasons, r) {
			lines[i].reasons = append(lines[i].reasons, r)
		}
	}
	return lines
}

// parseRanOn reads a line this file wrote back into its combo and reasons,
// in either shape.
func parseRanOn(line string) (prRanOn, bool) {
	rest, ok := strings.CutPrefix(line, ranOnBullet)
	if !ok {
		rest, ok = strings.CutPrefix(line, ranOnPrefix)
	}
	if !ok || !strings.HasSuffix(rest, ")") {
		return prRanOn{}, false
	}
	i := strings.LastIndex(rest, " (")
	if i <= 0 {
		return prRanOn{}, false
	}
	reasons := strings.Split(strings.TrimSuffix(rest[i+2:], ")"), ", ")
	return prRanOn{combo: rest[:i], reasons: reasons}, true
}

// spliceRanOn returns body with ours merged into its block. Lines already in
// the block stay, so a restarted supervisor or a later remediation adds to it
// rather than replacing it.
func spliceRanOn(body string, ours []prRanOn) string {
	return spliceBlock(body, ranOnBegin, ranOnEnd, func(inner []string) string {
		var lines []prRanOn
		for _, l := range inner {
			if t := strings.TrimSpace(l); t == "" || t == ranOnHeading {
				continue
			}
			p, ok := parseRanOn(l)
			if !ok {
				p = prRanOn{raw: l}
			}
			lines = mergeRanOn(lines, p)
		}
		for _, l := range ours {
			lines = mergeRanOn(lines, l)
		}
		return renderRanOn(lines)
	})
}

// spliceBlock returns body with the block between begin and end rebuilt:
// build gets the lines the block holds now, none when there is no block, and
// returns the whole new block, markers included. Everything outside the
// markers is left byte for byte, bar the blank lines around a block that
// moves. A block goes above the body's closing trailers — the skill's
// `Closes #N`, the attribution — so those still end the PR; with no
// trailers, at the end. A block with only whitespace after it is moved there,
// which is how one written before #673, at the very end, gets its place; one
// with text after it stays put. A marker counts only on a line of its own,
// and the last complete block wins, so a PR body that quotes the markers in
// prose or code — this feature's own PRs do — is just text.
func spliceBlock(body, beginMark, endMark string, build func(inner []string) string) string {
	begin, end := blockMarkers(body, beginMark, endMark)
	var inner []string
	if begin >= 0 {
		for _, l := range strings.Split(body[begin+len(beginMark):end], "\n") {
			inner = append(inner, strings.TrimRight(l, "\r"))
		}
	}
	block := build(inner)
	// after is how the body ended past a block being moved, restored so the
	// move doesn't also change the body's last byte.
	after := ""
	if begin >= 0 {
		after = body[end+len(endMark):]
		if strings.TrimSpace(after) != "" {
			return body[:begin] + block + after
		}
		body = strings.TrimRight(body[:begin], " \t\r\n")
	}
	if at := trailerStart(body); at >= 0 {
		return body[:at] + blankLineBefore(body[:at]) + block + "\n\n" + body[at:] + after
	}
	if begin < 0 {
		// Trimmed as the move above trims it, so splicing the result again
		// changes nothing: writeRanOn reads "unchanged" as "already there".
		body = strings.TrimRight(body, " \t\r\n")
		after = "\n"
	}
	return body + blankLineBefore(body) + block + after
}

// renderRanOn is the block itself, markers included. A line nobody could
// parse gets a blank line either side, or markdown folds it into a bullet.
func renderRanOn(lines []prRanOn) string {
	var b strings.Builder
	b.WriteString(ranOnBegin + "\n" + ranOnHeading + "\n\n")
	for i, l := range lines {
		if i > 0 && (l.raw != "" || lines[i-1].raw != "") {
			b.WriteString("\n")
		}
		b.WriteString(l.String() + "\n")
	}
	b.WriteString(ranOnEnd)
	return b.String()
}

// trailerStart is the offset of the first line in body's closing run of
// trailer lines, blank lines allowed between them; -1 when body doesn't end
// on one.
func trailerStart(body string) int {
	start := -1
	for rest := body; rest != ""; {
		i := strings.LastIndex(strings.TrimSuffix(rest, "\n"), "\n") + 1
		switch line := strings.TrimSpace(rest[i:]); {
		case line == "":
		case trailerLine.MatchString(line):
			start = i
		default:
			return start
		}
		rest = rest[:i]
	}
	return start
}

// blankLineBefore is what s needs appended so the next line is a new
// paragraph: nothing for an empty s or one already ending in a blank line.
func blankLineBefore(s string) string {
	if s == "" {
		return ""
	}
	switch strings.Count(s[len(strings.TrimRight(s, " \t\r\n")):], "\n") {
	case 0:
		return "\n\n"
	case 1:
		return "\n"
	}
	return ""
}

// blockMarkers finds the last begin line followed by an end line, returning
// the offset where each marker starts; (-1, -1) when there is no such pair.
func blockMarkers(body, beginMark, endMark string) (begin, end int) {
	begin, end = -1, -1
	cand := -1
	for off := 0; off < len(body); {
		line, _, _ := strings.Cut(body[off:], "\n")
		switch strings.TrimSpace(line) {
		case beginMark:
			cand = off + strings.Index(line, beginMark)
		case endMark:
			if cand >= 0 {
				begin, end = cand, off+strings.Index(line, endMark)
				cand = -1
			}
		}
		off += len(line) + 1
	}
	return begin, end
}

// ghServerError matches a GitHub 5xx in gh's error text, in the REST client's
// spelling and the GraphQL client's.
var ghServerError = regexp.MustCompile(`(HTTP|status code:) 5\d\d`)

// ghRefused reports an error GitHub won't answer differently a second time:
// a token it rejects or one that may not write here. A 403 naming a rate
// limit — "abuse detection" in GitHub's older wording — is the other kind of
// 403, and passes with time.
func ghRefused(err error) bool {
	s := err.Error()
	// The last three carry no status: `gh pr edit` is a GraphQL mutation, and
	// GraphQL refuses with a 200 and a message, or gh refuses before asking.
	for _, sure := range []string{
		"HTTP 401", "status code: 401", "Bad credentials", "Resource not accessible",
		"not been granted the required scopes", "does not have the correct permissions", "gh auth login",
	} {
		if strings.Contains(s, sure) {
			return true
		}
	}
	forbidden := strings.Contains(s, "HTTP 403") || strings.Contains(s, "status code: 403")
	low := strings.ToLower(s)
	return forbidden && !strings.Contains(low, "rate limit") && !strings.Contains(low, "abuse detection")
}

// ranOnHint is what the operator can do about a ran-on write that failed
// for good: something for a refusal, nothing for GitHub's own 5xx, and no
// guess for anything else.
func ranOnHint(err error) string {
	switch {
	case ghRefused(err):
		return "; check `gh auth status` can edit PRs here"
	case ghServerError.MatchString(err.Error()):
		return "; GitHub had a server error, so there's nothing to fix here"
	}
	return ""
}

// writeRanOn puts the issue's lines on its PR, under -post-summary what
// this shift's runs on the issue cost (prcost.go), and the look-closely line
// once noteLookClosely has read its facts (lookclosely.go): every block in
// one edit.
// issue is 0 for a Dependabot PR, whose runs share one tally (states' key
// 0), so no cost block can be told apart there and none is written.
// Best-effort: a write that fails for good is one warning, never a park or
// a stopped shift. The body goes to gh on stdin, never argv — a failed
// call's error quotes its argv, and nothing from the body may reach the
// shift log.
//
// It is the one write that retries (see retryRead for why the rest don't).
// Nothing after it would: it runs after the run that opens the PR, after a
// remediation that pushes, and once more at merge, so a one-run issue gets
// few calls. And repeating is safe: every try reads the body first, and the
// splices hand back a body that already holds these lines unchanged, so a
// try after an edit that landed sends nothing. That read is also how a lost
// reply is told from a lost write — GitHub can save the edit and then answer
// 502 — which is why a failed last edit gets one more read before the
// warning.
func writeRanOn(ctx context.Context, cfg config, issue, prNumber int, st *issueState) {
	cost := cfg.postSummary && issue > 0 && st.tally.runs > 0
	look := st.look != nil && issue > 0
	if cfg.dryRun || prNumber == 0 || (len(st.ranOn) == 0 && !cost && !look) {
		return
	}
	// Nothing new since this process last wrote: skip the read and the edit.
	sent := fmt.Sprint(prNumber, st.ranOn)
	what := "which provider, model and effort ran on it"
	if cost {
		sent += fmt.Sprint(st.tally)
		what = "what ran on it and what it cost"
	}
	if look {
		sent += st.look.key()
	}
	if sent == st.ranOnSent {
		return
	}
	splice := func(body string) string {
		if len(st.ranOn) > 0 {
			body = spliceRanOn(body, st.ranOn)
		}
		if cost {
			body = spliceCost(body, cfg.shiftID, st.tally)
		}
		if look {
			body = spliceLook(body, *st.look)
		}
		return body
	}
	n := strconv.Itoa(prNumber)
	// editErr is the last edit's failure, kept past the read that follows it:
	// when that read shows the block still missing, this is the reason.
	var editErr error
	for attempt := 1; ; attempt++ {
		out, err := gh(ctx, cfg, "pr", "view", n, "--json", "body")
		var v struct {
			Body string `json:"body"`
		}
		if err == nil {
			err = json.Unmarshal(out, &v)
		}
		readOK := err == nil
		if readOK {
			next := splice(v.Body)
			if next == v.Body {
				st.ranOnSent = sent
				// Already there before this call asked: nothing was written,
				// so nothing is logged.
				if editErr != nil {
					cfg.detailf("Noted on PR #%d %s", prNumber, what)
				}
				return
			}
			if attempt > ghReads {
				err = editErr
			} else if _, err = ghStdin(ctx, cfg, next, "pr", "edit", n, "--body-file", "-"); err == nil {
				st.ranOnSent = sent
				cfg.detailf("Noted on PR #%d %s", prNumber, what)
				return
			} else {
				editErr = err
			}
		}
		if ctx.Err() != nil {
			return
		}
		// Out of tries: the check read after the last edit just ran, or the
		// last try never got as far as an edit.
		last := attempt > ghReads || (attempt == ghReads && !readOK)
		if last || ghRefused(err) {
			cfg.narrate(sevWarning, "Could not note on PR #%d %s (%v) — "+
				"the shift continues%s", prNumber, what, err, ranOnHint(err))
			return
		}
		if attempt < ghReads {
			cfg.narrate(sevWarning, "Transient: noting on PR #%d what ran on it failed (%v) — will retry in %s (%d of %d)",
				prNumber, err, dur(cfg.ghRetryWait), attempt, ghReads)
		}
		if sleep(ctx, cfg.ghRetryWait) != nil {
			return
		}
	}
}
