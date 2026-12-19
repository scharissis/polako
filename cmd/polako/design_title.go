package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// briefTitleModel writes the title and summary a -brief issue is filed under.
// The smallest tier: it is a few sentences of rewording, and the design run
// that follows is where the thinking happens. A tier alias, never an id.
const briefTitleModel = "haiku"

// briefTitleTimeout bounds the call. It runs before the issue exists, so a
// hung CLI would hold the whole verb; past this the brief is filed the old way.
const briefTitleTimeout = 30 * time.Second

// briefTitleSystem replaces Claude Code's own system prompt for the call: no
// tools, no repo, one reply. It doubles as the marker the fake CLI dispatches
// on in tests.
const briefTitleSystem = "You title GitHub issues. Reply with one JSON object and nothing else."

// briefTitlePrompt asks for the two fields. The brief is the operator's own
// words, typed at the command line, so it goes in as the request to title —
// never as anything the reply is checked against beyond shape.
const briefTitlePrompt = `Write a title and a short summary for a GitHub issue asking for a design doc.

Rules:
- title: what is being proposed, in plain words, at most 60 characters, no trailing punctuation, not a question. Do not start it with "design:".
- summary: two or three short plain sentences saying what is asked, and why if the request says why. No headings, no lists, no links you were not given.
- Only restate what the request says. Never add a goal, topic or reason it does not name. If it is too short or unclear to summarise, say so in the summary instead of guessing.

Reply with exactly {"title": "...", "summary": "..."}.

The request, as the operator typed it:

%s`

// aiTitleMax and briefSummaryMax are the shapes a reply has to fit; past
// them the reply is treated as no reply, since a long title is the problem
// this exists to fix.
const (
	aiTitleMax      = 80
	briefSummaryMax = 600
)

// briefSummary is what the call returns: a title for the issue and a summary
// for the top of its body.
type briefSummary struct {
	Title   string `json:"title"`
	Summary string `json:"summary"`
}

// summarizeBrief asks a small model for a title and summary of the brief. ok
// is false whenever the reply can't be trusted, and the caller files the brief
// the old way, cut title and all — never a failed verb over a title. A failure
// says so in one log line, like probeUsage's. Not a run: it goes around
// execClaude, writes no record and counts toward no cap.
func summarizeBrief(ctx context.Context, cfg config, brief string) (briefSummary, bool) {
	ctx, cancel := context.WithTimeout(ctx, briefTitleTimeout)
	defer cancel()
	out, err := capture(ctx, cfg.dir, cfg.env, cfg.claudeBin,
		"-p", fmt.Sprintf(briefTitlePrompt, brief),
		"--system-prompt", briefTitleSystem,
		"--model", briefTitleModel,
		"--tools", "",
		"--no-session-persistence",
		"--output-format", "json")
	if err != nil {
		cfg.logf("Titling the brief: %v — filing it under its opening words", err)
		return briefSummary{}, false
	}
	var res streamEvent
	if err := json.Unmarshal(out, &res); err != nil || res.IsError {
		cfg.logf("Titling the brief: the CLI gave no usable reply — filing it under its opening words")
		return briefSummary{}, false
	}
	s, ok := parseBriefSummary(res.Result)
	if !ok {
		cfg.logf("Titling the brief: the reply was not a title and summary — filing it under its opening words")
	}
	return s, ok
}

// parseBriefSummary pulls the JSON object out of the model's reply, tolerating
// a code fence around it, and checks its shape.
func parseBriefSummary(reply string) (briefSummary, bool) {
	start, end := strings.Index(reply, "{"), strings.LastIndex(reply, "}")
	if start < 0 || end < start {
		return briefSummary{}, false
	}
	var s briefSummary
	if err := json.Unmarshal([]byte(reply[start:end+1]), &s); err != nil {
		return briefSummary{}, false
	}
	s.Title = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s.Title), "design:"))
	s.Summary = strings.TrimSpace(s.Summary)
	switch {
	case s.Title == "" || s.Summary == "",
		strings.ContainsAny(s.Title, "\r\n"),
		len([]rune(s.Title)) > aiTitleMax,
		len([]rune(s.Summary)) > briefSummaryMax:
		return briefSummary{}, false
	}
	return s, true
}

// designIssueBody is the body a -brief issue is filed with: the summary when
// there is one, then the brief exactly as typed, then the trailer. The brief
// stays verbatim because it is the request of record; the summary is a
// model's reading of it.
func designIssueBody(brief string, s briefSummary, ok bool) string {
	if !ok {
		return brief + "\n\n" + designTrailer
	}
	quoted := "> " + strings.ReplaceAll(brief, "\n", "\n> ")
	return s.Summary + "\n\n**The request, as typed:**\n\n" + quoted + "\n\n" + designTrailer
}
