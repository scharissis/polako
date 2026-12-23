package main

// Counting what a run wrote for a person to read: a PR body, a design doc, a
// proposed issue. docs/writing.md sets a word limit for each, and a limit
// nobody measures drifts. Anything over is named in the exit summary, and the
// counts go on the run's record for `stats` (statswritten.go). Numbers only,
// never the text. Nothing here edits, parks or fails anything, and a read
// that fails only loses the count.

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/scharissis/polako/internal/prose"
)

// The word limits docs/writing.md states; TestWordLimitsMatchTheWritingRules
// holds the two together.
const (
	prBodyMaxWords = 200
	issueMaxWords  = 250
	epicMaxWords   = 500
	docMaxWords    = 1300 // outside its tickets
	ticketMaxWords = 200
)

// prWritten is what one issue's PR holds to read: its body, and for a design
// run its doc. Embedded in the issue record, so the tags are the schema. A
// record with words and no hits field had none; one with no words field was
// never counted.
type prWritten struct {
	PRWords     int   `json:"pr_words,omitempty"`
	PRHits      int   `json:"pr_hits,omitempty"`
	DocWords    int   `json:"doc_words,omitempty"` // outside the tickets
	DocHits     int   `json:"doc_hits,omitempty"`
	TicketWords []int `json:"ticket_words,omitempty"`
	TicketHits  int   `json:"ticket_hits,omitempty"`
}

func (w prWritten) counted() bool { return w.PRWords > 0 || w.DocWords > 0 }

// proposalWritten is what a plan or health run's issues hold to read, epics
// apart because they have their own limit. Embedded in both records.
type proposalWritten struct {
	IssueWords []int `json:"issue_words,omitempty"`
	IssueHits  int   `json:"issue_hits,omitempty"`
	EpicWords  []int `json:"epic_words,omitempty"`
	EpicHits   int   `json:"epic_hits,omitempty"`
}

// writtenCount is the last count of an issue's PR, plus the names the exit
// summary needs and the record doesn't get.
type writtenCount struct {
	prWritten
	pr      int
	doc     string   // the design doc's path, "" for a PR with none
	tickets []string // each ticket's ID, beside TicketWords
}

// countWritten counts the PR's body, and a design run's doc, after the run
// that opened the PR or one that pushed to it. It reads the body itself:
// writeRanOn skips its read when it has nothing new to write. The old count
// goes first, so a read that fails can't leave a stale number standing.
// Dependabot's PRs come as issue 0 and are never counted: Dependabot wrote
// the body.
func countWritten(ctx context.Context, cfg config, issue, prNumber int, st *issueState) {
	if issue <= 0 || prNumber == 0 || cfg.dryRun {
		return
	}
	st.wrote = writtenCount{pr: prNumber}
	if out, err := gh(ctx, cfg, "pr", "view", strconv.Itoa(prNumber), "--json", "body"); err == nil {
		var v struct {
			Body string `json:"body"`
		}
		if json.Unmarshal(out, &v) == nil {
			r := prose.Check(v.Body)
			st.wrote.PRWords, st.wrote.PRHits = r.Words, len(r.Hits)
		}
	}
	if cfg.verb != designVerb {
		return
	}
	doc := designDocOf(ctx, cfg, prNumber)
	if doc == "" {
		return
	}
	// The run's push moved origin's ref here, so this needs no fetch. The local
	// branch can be behind it: a fix run may work on a detached checkout.
	text, err := git(ctx, cfg, "show", "origin/"+issueBranch(cfg.branchPrefix, issue)+":"+doc)
	if err != nil {
		return
	}
	st.wrote.addDoc(doc, string(text))
}

// addDoc counts a design doc: each drafted ticket, heading included, against
// its own limit, and everything else together. A doc whose items don't parse
// isn't counted, since its tickets can't be told from the rest.
func (w *writtenCount) addDoc(path, text string) {
	doc, err := parseDocItems(path, text)
	if err != nil {
		return
	}
	lines := scanMarkdown(text)
	var rest []mdLine
	at := 0
	for _, it := range doc.items {
		if it.kind != itemTicket {
			continue
		}
		start := it.line - 1
		end := headingEnd(lines, start)
		rest = append(rest, lines[at:start]...)
		at = end
		r := prose.Check(rawLines(lines[start:end]))
		w.tickets = append(w.tickets, it.id)
		w.TicketWords = append(w.TicketWords, r.Words)
		w.TicketHits += len(r.Hits)
	}
	r := prose.Check(rawLines(append(rest, lines[at:]...)))
	w.doc, w.DocWords, w.DocHits = path, r.Words, len(r.Hits)
}

// rawLines is lines as the doc wrote them. joinLines trims, which would move
// a line's meaning in markdown.
func rawLines(lines []mdLine) string {
	texts := make([]string, len(lines))
	for i, l := range lines {
		texts[i] = l.text
	}
	return strings.Join(texts, "\n")
}

// over is one line per thing past its limit, none when all of it fits.
func (w writtenCount) over() []string {
	var out []string
	add := func(what string, words, limit int) {
		if words > limit {
			out = append(out, overLine(what, words, limit))
		}
	}
	add(fmt.Sprintf("PR #%d's body", w.pr), w.PRWords, prBodyMaxWords)
	add(w.doc+", outside its tickets,", w.DocWords, docMaxWords)
	for i, n := range w.TicketWords {
		add(fmt.Sprintf("%s ticket %s", w.doc, w.tickets[i]), n, ticketMaxWords)
	}
	return out
}

func overLine(what string, words, limit int) string {
	return fmt.Sprintf("%s is %d words, over the limit of %d", what, words, limit)
}

// writtenLines is the exit summary's lines for what this shift's PRs hold
// over their limits. An issue picked up twice names its PR once, by the
// latest count.
func writtenLines(results []issueResult) []summaryLine {
	latest := map[int]int{}
	for i, r := range results {
		if r.wrote.counted() {
			latest[r.wrote.pr] = i
		}
	}
	var lines []summaryLine
	for i, r := range results {
		if !r.wrote.counted() || latest[r.wrote.pr] != i {
			continue
		}
		for _, l := range r.wrote.over() {
			lines = append(lines, summaryLine{sevProgress, "  Long    " + l})
		}
	}
	return lines
}

// withoutProposalFooter drops the footer the skill tells the run to end an
// issue with. Its wording is fixed and has a dash in it, so counted it would
// charge every issue a style hit no run could avoid.
func withoutProposalFooter(body string) string {
	lines := strings.Split(body, "\n")
	for i, l := range slices.Backward(lines) {
		if strings.HasPrefix(l, planFooterPrefix) || strings.HasPrefix(l, healthFooterPrefix) {
			return strings.Join(slices.Delete(lines, i, i+1), "\n")
		}
	}
	return body
}

// countProposal counts one issue a plan or health run filed, and names it in
// overLimit when it's too long. An empty body still counts, as 0 words.
func (o *labelPassOutcome) countProposal(number int, epic bool, body string) {
	r := prose.Check(withoutProposalFooter(body))
	what, limit := fmt.Sprintf("#%d", number), issueMaxWords
	if epic {
		what, limit = fmt.Sprintf("Epic #%d", number), epicMaxWords
		o.wrote.EpicWords = append(o.wrote.EpicWords, r.Words)
		o.wrote.EpicHits += len(r.Hits)
	} else {
		o.wrote.IssueWords = append(o.wrote.IssueWords, r.Words)
		o.wrote.IssueHits += len(r.Hits)
	}
	if r.Words > limit {
		o.overLimit = append(o.overLimit, overLine(what, r.Words, limit))
	}
}
