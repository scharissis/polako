package main

// stats' Written section: how long what the runs wrote came out, and how
// often it broke a writing rule. The counting is written.go's, done while the
// text was at hand; this only adds up the numbers on the records. It reads
// four kinds: issue, plus the design-issue, plan and health ones the rest of
// stats leaves out, since their runs would skew what a merged issue costs.

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
)

// writtenRecord is the part of a record this section reads, whatever its
// kind: a field a kind doesn't have stays empty.
type writtenRecord struct {
	Kind          string `json:"kind"`
	TS            string `json:"ts"`
	Shift         string `json:"shift"`
	Repo          string `json:"repo"`
	Issue         int    `json:"issue"`
	PluginVersion string `json:"plugin_version"`
	prWritten
	proposalWritten
}

// writtenIn reads one record line's counts. ok is false for a record without
// any: another kind, one from before the fields, one whose read failed.
func writtenIn(kind string, line []byte) (rec writtenRecord, ok bool) {
	switch kind {
	case "issue", "design-issue", "plan", "health":
	default:
		return rec, false
	}
	if json.Unmarshal(line, &rec) != nil {
		return rec, false
	}
	return rec, rec.counted() || len(rec.IssueWords) > 0 || len(rec.EpicWords) > 0
}

// latestWritten keeps one count per issue, the newest, since a second record
// for an issue counts the same PR again. Only counted records get here, so a
// later shift that just watched the merge doesn't hide the count of the one
// that wrote the PR. Each plan and health run files its own issues, so all of
// those stay.
func latestWritten(records []writtenRecord) []writtenRecord {
	type key struct {
		repo  string
		issue int
	}
	at := map[key]int{}
	var out []writtenRecord
	for _, r := range records {
		if r.Issue == 0 {
			out = append(out, r)
			continue
		}
		k := key{r.Repo, r.Issue}
		if i, ok := at[k]; !ok {
			at[k] = len(out)
			out = append(out, r)
		} else if !recTime(r.TS).Before(recTime(out[i].TS)) {
			out[i] = r
		}
	}
	return out
}

// writtenRow is one kind of text over a set of records.
type writtenRow struct {
	what        string
	count       int
	medianWords int
	hitsPer100  float64
}

// buildWritten is a row per kind of text the records count, in a fixed order,
// none for a kind nobody counted.
func buildWritten(records []writtenRecord) []writtenRow {
	var body, doc, ticket, issue, epic []int
	var bodyHits, docHits, ticketHits, issueHits, epicHits int
	for _, r := range records {
		if r.PRWords > 0 {
			body = append(body, r.PRWords)
			bodyHits += r.PRHits
		}
		if r.DocWords > 0 {
			doc = append(doc, r.DocWords)
			docHits += r.DocHits
		}
		ticket, ticketHits = append(ticket, r.TicketWords...), ticketHits+r.TicketHits
		issue, issueHits = append(issue, r.IssueWords...), issueHits+r.IssueHits
		epic, epicHits = append(epic, r.EpicWords...), epicHits+r.EpicHits
	}
	var rows []writtenRow
	add := func(what string, words []int, hits int) {
		if len(words) == 0 {
			return
		}
		total := 0
		for _, n := range words {
			total += n
		}
		row := writtenRow{what: what, count: len(words), medianWords: median(words)}
		if total > 0 {
			row.hitsPer100 = float64(hits) * 100 / float64(total)
		}
		rows = append(rows, row)
	}
	add("PR bodies", body, bodyHits)
	add("Design docs", doc, docHits)
	add("Doc tickets", ticket, ticketHits)
	add("Issues", issue, issueHits)
	add("Epics", epic, epicHits)
	return rows
}

func writtenPairs(rows []writtenRow) [][2]string {
	var pairs [][2]string
	for _, r := range rows {
		pairs = append(pairs, [2]string{r.what, fmt.Sprintf("%s median, %.1f style hits per 100 words (%d counted)",
			plural(r.medianWords, "word"), r.hitsPer100, r.count)})
	}
	return pairs
}

const (
	writtenVersionTitle = "Written, by version"
	// writtenVersionLeft is how many of the columns are names.
	writtenVersionLeft = 2
)

var writtenVersionHeader = []string{"Version", "What", "Counted", "Median words", "Hits/100 words"}

type versionWritten struct {
	version string
	rows    []writtenRow
}

// writtenByVersion splits the rows by the skill version on each record,
// oldest first. Its own table rather than columns on the by-version one: that
// one groups runs, and a plan or health run isn't among them.
func writtenByVersion(ds dataset) []versionWritten {
	groups := map[string][]writtenRecord{}
	var order []string
	for _, r := range ds.written {
		v := r.PluginVersion
		if v == "" {
			v = noneGroup
		}
		if _, ok := groups[v]; !ok {
			order = append(order, v)
		}
		groups[v] = append(groups[v], r)
	}
	slices.SortStableFunc(order, func(a, b string) int {
		switch {
		case versionBefore(a, b):
			return -1
		case versionBefore(b, a):
			return 1
		}
		return 0
	})
	out := make([]versionWritten, 0, len(order))
	for _, v := range order {
		out = append(out, versionWritten{v, buildWritten(groups[v])})
	}
	return out
}

func writtenVersionRows(ds dataset) [][]string {
	var rows [][]string
	for _, v := range writtenByVersion(ds) {
		for _, r := range v.rows {
			rows = append(rows, []string{v.version, r.what, strconv.Itoa(r.count),
				strconv.Itoa(r.medianWords), fmt.Sprintf("%.1f", r.hitsPer100)})
		}
	}
	return rows
}

// statsDocWritten is one row of the Written section, or of its by-version
// table, where Version is set.
type statsDocWritten struct {
	Version     string  `json:"version,omitempty"`
	What        string  `json:"what"`
	Counted     int     `json:"counted"`
	MedianWords int     `json:"median_words"`
	HitsPer100  float64 `json:"hits_per_100_words"`
}

// writtenDocNames spells a row's kind for a script, in the records' words.
var writtenDocNames = map[string]string{
	"PR bodies":   "pr_body",
	"Design docs": "design_doc",
	"Doc tickets": "doc_ticket",
	"Issues":      "issue",
	"Epics":       "epic",
}

func statsDocWrittenFrom(rows []writtenRow) []statsDocWritten {
	var out []statsDocWritten
	for _, r := range rows {
		out = append(out, statsDocWritten{What: writtenDocNames[r.what], Counted: r.count,
			MedianWords: r.medianWords, HitsPer100: r.hitsPer100})
	}
	return out
}
