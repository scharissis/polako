package main

// The stream-json event stream: streamEvent is the single parse every consumer
// shares, runReport is what one invocation folds down to as the stream arrives
// (valid even for a run that crashed before reporting), and eventLog renders the
// milestones a watching terminal sees. Spawning the process is claude.go;
// classifying its refusal text is refusals.go.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// streamEvent is one stream-json line. Every consumer — the progress log and
// the run report — reads this single parse: the stream carries whole file
// contents, so unmarshalling each line once per consumer was never free.
type streamEvent struct {
	Type      string `json:"type"`
	Subtype   string `json:"subtype"`
	Model     string `json:"model"`
	SessionID string `json:"session_id"`
	// SlashCommands is the init event's inventory of every command the
	// session can invoke — the only early sign of a -skill this installation
	// does not have. CLIs before 2.1.85 do not send it.
	SlashCommands []string `json:"slash_commands"`
	// ClaudeCodeVersion is the init event's own CLI version: the one that
	// actually ran, where the preflight snapshot goes stale on a mid-shift
	// update.
	ClaudeCodeVersion string        `json:"claude_code_version"`
	Message           streamMessage `json:"message"`
	// ToolUseID is the call a permission_denied event refused — the id its
	// tool_use block carried, and the tool_result answering it will echo.
	ToolUseID     string                      `json:"tool_use_id"`
	DurationMS    int64                       `json:"duration_ms"`
	DurationAPIMS int64                       `json:"duration_api_ms"`
	NumTurns      int                         `json:"num_turns"`
	TotalCost     float64                     `json:"total_cost_usd"`
	IsError       bool                        `json:"is_error"`
	Result        string                      `json:"result"` // the result event's final text
	Usage         streamUsage                 `json:"usage"`
	ModelUsage    map[string]streamModelUsage `json:"modelUsage"`
	// RateLimitInfo is a rate_limit_event's payload, the CLI's own word on
	// the plan's limits (SDKRateLimitInfo in the published Agent SDK types).
	// Error is an assistant event's error class, "rate_limit" on the message
	// the CLI writes for a request the API refused with a 429. Both raw, so a
	// shape this build doesn't expect costs the field rather than the event.
	RateLimitInfo json.RawMessage `json:"rate_limit_info"`
	Error         json.RawMessage `json:"error"`
	// Response carries a control_response event's own payload — the CLI's
	// reply to the control_request a -remote invocation writes to stdin.
	// Unconfirmed by any doc or the published Agent SDK types (issue #471
	// probed it by hand); observe treats anything it cannot make sense of the
	// same as no reply at all, rather than guessing at a shape.
	Response *controlResponse `json:"response"`

	// ParentToolUseID is set on a subagent's own messages: the Task call
	// they answer to. Empty on the main loop's.
	ParentToolUseID string `json:"parent_tool_use_id"`
}

// streamMessage is an event's "message": an object holding content blocks and
// usage on assistant and user events, but a plain string on a
// permission_denied event. The string has to parse too, or the whole line
// fails and the scanner drops the event unread. Its words are left to the
// refused tool_result that follows, which repeats them.
type streamMessage struct {
	Content []struct {
		Type  string          `json:"type"`
		Text  string          `json:"text"`
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
		// ID identifies a tool_use block (assistant); ToolUseID is
		// the same value echoed back on the tool_result (user) that
		// answers it, so the two can be correlated.
		ID         string          `json:"id"`
		ToolUseID  string          `json:"tool_use_id"`
		IsError    bool            `json:"is_error"`
		ResultText json.RawMessage `json:"content"`
	} `json:"content"`
	Usage streamUsage `json:"usage"`
	// ID is the API response the message came from. One response with
	// several content blocks streams as several assistant events, each
	// carrying the same ID and the same usage.
	ID string `json:"id"`
}

func (m *streamMessage) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		return nil
	}
	type object streamMessage // the same fields without this method, so no recursion
	return json.Unmarshal(b, (*object)(m))
}

// controlResponse is a control_response event's payload: a success carries a
// session URL to watch the run from, an error carries the CLI's own reason
// (an unsupported subtype, Remote Control disabled, and the like).
type controlResponse struct {
	Subtype   string `json:"subtype"`
	RequestID string `json:"request_id"`
	Error     string `json:"error"`
	Response  struct {
		SessionURL string `json:"session_url"`
	} `json:"response"`
}

// streamUsage is the token block the CLI hangs off both assistant messages and
// the final result event.
type streamUsage struct {
	Input      int64 `json:"input_tokens"`
	Output     int64 `json:"output_tokens"`
	CacheRead  int64 `json:"cache_read_input_tokens"`
	CacheWrite int64 `json:"cache_creation_input_tokens"`
}

// streamModelUsage is the per-model breakdown on the result event. Two things
// to honour: camelCase keys, unlike the snake_case block above, and older CLI
// versions omit it entirely.
type streamModelUsage struct {
	Input      int64   `json:"inputTokens"`
	Output     int64   `json:"outputTokens"`
	CacheRead  int64   `json:"cacheReadInputTokens"`
	CacheWrite int64   `json:"cacheCreationInputTokens"`
	CostUSD    float64 `json:"costUSD"`
}

// salvageSessionID reads the one field worth recovering from a line the full
// schema rejected.
func salvageSessionID(line []byte) string {
	var v struct {
		SessionID string `json:"session_id"`
	}
	if json.Unmarshal(line, &v) != nil {
		return ""
	}
	return v.SessionID
}

func parseEvent(line []byte) (streamEvent, bool) {
	var ev streamEvent
	if json.Unmarshal(line, &ev) != nil {
		return streamEvent{}, false // not an event we understand
	}
	return ev, true
}

// pendingTool is a tool_use event's name and raw input, kept only until its
// matching tool_result arrives — see runReport.pendingTools.
type pendingTool struct {
	name  string
	input json.RawMessage
}

// runReport is what one claude invocation yielded: the session to resume, the
// numbers it reported, and how it ended. It is filled in as the stream
// arrives, so it stays valid — and worth recording — for a run that crashed,
// stalled or was interrupted before it could report anything itself.
type runReport struct {
	sessionID  string
	model      string // what actually ran, which -model only requests
	claudeVer  string // the init event's claude_code_version; empty on CLIs that omit it
	subtype    string
	isError    bool
	hasResult  bool
	turns      int // -1 until a result event says otherwise
	toolUses   int
	wallMS     int64
	apiMS      int64
	costUSD    float64
	usage      tokenCounts
	modelUsage map[string]modelTokens
	// reported is the session total the result event carried, before ownSpend
	// cut costUSD and modelUsage to this process's share — the base the next
	// resume of this session subtracts. Zero without a result.
	reported runningTotal

	// Observed as the run streamed: the only numbers a crash, a stall or an
	// interrupt leaves behind, since none of the three emits a result event.
	// Approximate by construction — turns counts assistant messages, and cost
	// stays zero because pricing belongs to the CLI, never to this binary.
	// observed is the main loop's tokens, each API response counted once
	// (observedIDs): the scope of the result's own usage block, which it
	// stands in for. Its Out is only what each response reported as it
	// began, a placeholder; the real output count comes with the result.
	observed      tokenCounts
	observedIDs   map[string]bool
	observedTurns int
	// issueCreates counts the `gh issue create` tool calls the run completed —
	// on the tool_result, not the tool_use, so a create still in flight when
	// the cap is reached is never counted (issue #340: counting the dispatch
	// let the Nth create be killed mid-flight, so N filed N-1). The one
	// action `polako plan` caps: dispatchClaude kills the run the way it
	// kills a stalled one once it reaches cfg.maxIssues; see capped below.
	issueCreates int

	// started says the session got going at all: the CLI announces itself with
	// an init event before it does anything else, so a run that emitted none
	// never reached a model. On a --resume that is the tell for a session the
	// CLI cannot honour — see processIssue, which stops resuming it.
	started bool
	// stage is how far the stage map (stages.go) saw this run get. Narration,
	// like every stage: it decides nothing, and a park only quotes it.
	stage stage

	exitCode     int
	stalled      bool
	capped       bool // `polako plan` hit -max-issues and dispatchClaude killed the run
	interrupted  bool
	skillMissing bool // the session's command list lacks the skill the prompt invokes
	authFailed   bool // the result text is the CLI reporting refused credentials
	// rateLimit is the last rate_limit_event the run streamed, if any: the
	// CLI's structured word on the plan's limits, which a wording change to
	// the refusal can't break. apiRateLimited is whether the run's last
	// assistant message carried the "rate_limit" error class. Both are
	// last-wins, so a limit the run got past says nothing; limited reads
	// them, with the result text, once the run is over.
	rateLimit      rateLimitInfo
	hasRateLimit   bool
	apiRateLimited bool
	// permissionRefused is the third clean-exit case a park has to tell apart
	// from "decided nothing": either the run's own final words asked the
	// operator to approve a tool this allowlist never granted and got nobody
	// to answer (permissionRefusal, on every result event), or — issue #209 —
	// the CLI itself reported a refused tool_result mid-run (toolResultRefusal,
	// or deniedCalls for words it doesn't know; latched and never cleared by
	// a later ordinary result: see the OR in the result case below). A clean
	// exit used to have its final text read once (for authFailed and the
	// limit check, both gated on IsError) and otherwise dropped, which is
	// what let a park assert "no questions" over a run whose final message
	// was verbatim one.
	permissionRefused bool
	// refusals is every refusal the stream reported, in the CLI's own words —
	// issue #430: #390 drew five, and permissionRefusedDetail (even after
	// issue #461 made it last-wins instead of the first-wins string it
	// started as) still kept only one at a time, and kept the whole compound
	// command where the CLI had already named the one part it refused.
	// Deduplicated and capped at refusalCap, so a run stuck looping on the
	// same refusal cannot grow this without bound. May hold a local absolute
	// path (a worktree path in a Bash command), so — like leftWork.where() —
	// it belongs in a park's aside, never its reason.
	refusals []refusal
	// toolSucceededAfterRefusal reports whether a tool_result completed
	// without error after refusals' *last* entry — issue #461's #402/#318
	// shape, where the run hit a refusal, found another way, and kept
	// working. Reset to false every time a new refusal latches, so it only
	// ever answers for the most recent one. refusalWorkedAround pairs it with
	// len(refusals) > 0 — the structural #209 signal alone — rather than
	// permissionRefused, which a final message can also set on its own (the
	// #138 shape, with nothing to work around).
	toolSucceededAfterRefusal bool
	// lastResultIsAsk is permissionRefusal(ev.Result) for the most recent
	// result event only — assigned, not OR'd, unlike permissionRefused above.
	// refusalWorkedAround needs the run's *final* word specifically: #126
	// showed a refusal that was still the blocker despite an innocuous last
	// message, so this alone is not the whole test, but a final message that
	// does read as an ask is disqualifying on its own.
	lastResultIsAsk bool
	// lastResultText is the most recent result event's own text, kept so a
	// park that blames a worked-around refusal (issue #461, and the eventual
	// wording issue #432 gives it)
	// can still show the run's own last words: #390's carried the real tell
	// (an unreachable SSH agent) that the generic permission wording hid.
	lastResultText string
	// pendingTools tracks each in-flight tool_use's id to enough of it to name
	// later, so a refused tool_result — which the CLI reports as flat prose
	// with no command of its own for a single-command refusal — can still be
	// named. The raw pieces, not toolDetail's formatted string: that call
	// parses the input JSON, and the near-totality of tool calls are never
	// refused, so paying for it up front on every one would be waste — it
	// only runs once a refusal is actually confirmed, below. Cleared as each
	// id's result arrives; an id still in-flight when the run ends is simply
	// never read.
	pendingTools map[string]pendingTool
	// deniedCalls holds the ids of calls a permission_denied event named
	// whose tool_result has not arrived yet: the CLI's own structured word
	// that the call was refused, so a refusal counts even in words
	// refusalWordings doesn't know. That list has gone stale before — on
	// 2.1.312 a `$VAR`, a `$(…)`, a `cd` before git and WebFetch outside the
	// allowlist were each refused in words it didn't hold, and none counted.
	deniedCalls map[string]bool
	// permissionAsked is the weaker sibling: some assistant turn along the way
	// — not necessarily the last — read as a request to use a tool this
	// allowlist never granted, even though the final result text did not (or
	// permissionRefused above would have caught it). It does not pre-empt a
	// resume the way permissionRefused does, because the run's closing words
	// were something else and it may have found a way round; it only sharpens
	// the park reason if the run parks anyway. Issue #182: on #169 the ask
	// ("This requires user confirmation to proceed") landed mid-run and the
	// run then wrapped up on a sentence the head anchor could not match, so
	// the issue parked as "no PR and no questions".
	permissionAsked bool
	overBudget      bool // -max-issue-time ran out while this run was still going
	// stderrTail is the last few KB the child wrote to stderr — for a crashed
	// run, often the only cause on record and worth a terminal line, since the
	// full copy is off in the shift log.
	stderrTail string
	// remoteRegistered and remoteError are a -remote invocation's own
	// control_response, if one ever arrived: success sets the first (and
	// remoteURL alongside it), an error subtype sets the second to the CLI's
	// own reason. Both stay unset for a run that got no reply either way —
	// see claudeVerdict, which reports that case once at the end.
	remoteRegistered bool
	remoteURL        string
	remoteError      string
}

// status maps a run to exactly one value, most specific first: a run stopped
// over a missing skill was killed deliberately, so was one the budget stopped,
// an interrupted run is a nonzero exit too, and so is a stalled one — and so is
// a run the API refused to authenticate, which is the one worth telling apart
// from a crash.
func (r runReport) status() string {
	switch {
	case r.skillMissing:
		return "no-skill"
	case r.overBudget:
		return "budget"
	case r.interrupted:
		return "interrupted"
	case r.stalled:
		return "stalled"
	case r.authFailed:
		return "auth"
	case r.limited():
		return "limit"
	case r.exitCode != 0:
		return "crash"
	case r.isError:
		return "error"
	case r.hasResult && r.turns == 0:
		return "no-turns"
	}
	return "ok"
}

// progressed reports whether a run got real work done before it ended. Only
// the observed counters can answer that: a run that crashed, stalled or was
// interrupted never emitted a result event, so its own turns and cost stay at
// nothing however long it actually ran.
//
// What it decides is whether a crash spent the -retries budget. That budget
// exists for a session that resumes and dies straight back; a run that worked
// for an hour and was cut off by a host going to sleep is not that, and
// charging it for one is how a healthy issue gets parked after four naps.
//
// Evidence of work, not evidence of an event: observedTurns counts every
// assistant event, and a --resume the CLI kills on arrival emits exactly
// one, with an empty usage block and no tool use — the CLI's death rattle,
// indistinguishable from real progress if an event were enough. Output
// tokens actually observed, or a tool use, are not.
func (r runReport) progressed() bool { return r.observed.Out > 0 || r.toolUses > 0 }

// notePermissionDenied marks the call a permission_denied event names, for
// observeToolResults to judge when its tool_result arrives. The event came
// first in every 2.1.312 probe — main loop and subagent, -remote or not,
// acceptEdits and dontAsk alike — so only a call still pending is marked:
// a mark nothing will consume would sit there for the rest of the run. A
// hook's denial sends no event, by exit code or by permissionDecision.
func (r *runReport) notePermissionDenied(ev streamEvent) {
	if _, pending := r.pendingTools[ev.ToolUseID]; !pending {
		return
	}
	if r.deniedCalls == nil {
		r.deniedCalls = make(map[string]bool)
	}
	r.deniedCalls[ev.ToolUseID] = true
}

// observeToolResults folds a "user" event's tool_result content into the
// report: the CLI's own fact that a tool was refused, not the model's later
// retelling of it — one toolResultRefusal recognises by its words, or any
// other a permission_denied event marked, except a working-directory block.
// The CLI sends the event for that too, but #209 keeps it out, since no
// grant reaches a path outside the session; it is told apart here, by the
// tool_result's own words, because every refusal carries them. Latched: it
// survives a later ordinary result event the same way permissionRefused
// does. Unlike permissionAsked it still pre-empts an *immediate* resume in
// the caller — replaying the identical session against the identical
// allowlist hits the same wall again — unless refusalWorkedAround says
// otherwise (issue #461): successful tool calls after this refusal's last
// trip, with a final word that is not itself an ask, mean the run may have
// found another way and is worth letting try to finish before parking on
// this.
func (r *runReport) observeToolResults(ev streamEvent) {
	for _, c := range ev.Message.Content {
		if c.Type != "tool_result" {
			continue
		}
		tool, hadTool := r.pendingTools[c.ToolUseID]
		delete(r.pendingTools, c.ToolUseID)
		denied := r.deniedCalls[c.ToolUseID]
		delete(r.deniedCalls, c.ToolUseID)
		// Counted here, not on the tool_use above: a create still in flight
		// when -max-issues is reached must not count, or the kill lands
		// before it returns and N files N-1 (issue #340). A rejected create
		// the skill retries still counts — see ghIssueCreate's comment on
		// that coarseness.
		if hadTool && isIssueCreate(tool.name, tool.input) {
			r.issueCreates++
		}
		if !c.IsError {
			// A success anywhere before the first refusal is moot —
			// refusalWorkedAround also requires refusals non-empty, so this
			// only ever matters once a refusal has actually latched.
			r.toolSucceededAfterRefusal = true
			continue
		}
		if text := toolResultContentText(c.ResultText); toolResultRefusal(text) || (denied && !workingDirBlock(text)) {
			r.permissionRefused = true
			// Scoped to *this* refusal's aftermath, not the whole run's.
			r.toolSucceededAfterRefusal = false
			r.addRefusals(newRefusals(tool, hadTool, text))
		}
	}
}

// observeUsage adds an assistant event's usage to the streamed tally the
// way Claude Code's own docs sum it (agent-sdk/cost-tracking, "Track
// per-step usage"): once per response ID, since every content block of one
// response repeats the same usage, and the main loop only, since a
// subagent's messages are outside the result's usage block that this
// stands in for. An event with no ID still counts, as every event did
// before IDs were read.
func (r *runReport) observeUsage(ev streamEvent) {
	if ev.ParentToolUseID != "" {
		return
	}
	if id := ev.Message.ID; id != "" {
		if r.observedIDs[id] {
			return
		}
		if r.observedIDs == nil {
			r.observedIDs = make(map[string]bool)
		}
		r.observedIDs[id] = true
	}
	r.observed.add(ev.Message.Usage)
}

// spentTokens is what the run's record counts as its tokens: the result's
// usage block, or, when no result reported any, the tally seen streaming
// past (observed true). The live footer adds the same figure, so it agrees
// with the tally the next pickup rebuilds it from.
func (r runReport) spentTokens() (tokens tokenCounts, observed bool) {
	if r.usage != (tokenCounts{}) {
		return r.usage, false
	}
	return r.observed, true
}

// observe folds one event into the report.
func (r *runReport) observe(ev streamEvent) {
	if ev.SessionID != "" {
		r.sessionID = ev.SessionID
	}
	switch ev.Type {
	case "system":
		switch ev.Subtype {
		case "init":
			r.started = true
			if ev.Model != "" {
				r.model = ev.Model
			}
			if ev.ClaudeCodeVersion != "" {
				r.claudeVer = ev.ClaudeCodeVersion
			}
		case "permission_denied":
			r.notePermissionDenied(ev)
		}
	case "rate_limit_event":
		r.rateLimit, r.hasRateLimit = parseRateLimitInfo(ev.RateLimitInfo)
	case "assistant":
		r.observedTurns++
		r.observeUsage(ev)
		r.apiRateLimited = errorClass(ev.Error) == "rate_limit"
		for _, c := range ev.Message.Content {
			switch c.Type {
			case "tool_use":
				r.toolUses++
				if c.ID != "" {
					if r.pendingTools == nil {
						r.pendingTools = make(map[string]pendingTool)
					}
					r.pendingTools[c.ID] = pendingTool{name: c.Name, input: c.Input}
				}
			case "text":
				// A turn that opens by asking for approval is the run
				// narrating its own block, not a permissions issue quoted back
				// in a summary — the head anchor's guard against the latter
				// survives being read earlier. Latched: a later ordinary turn
				// does not unsay it.
				if permissionAskMidRun(c.Text) {
					r.permissionAsked = true
				}
			}
		}
	case "user":
		r.observeToolResults(ev)
	case "result":
		firstResult := !r.hasResult
		r.hasResult = true
		r.subtype, r.isError = ev.Subtype, ev.IsError
		r.lastResultText = ev.Result
		r.authFailed = ev.IsError && authFailure(ev.Result)
		// Computed once and read two ways. OR into permissionRefused, not
		// assign: a mid-run refused tool_result (above) must survive a clean
		// final result whose own text does not itself read as an ask — issue
		// #209, where every one of #126's three final messages was ordinary
		// prose despite the run having been refused a tool. Assigned into
		// lastResultIsAsk, not OR'd: refusalWorkedAround wants only the
		// *last* result event's own word, the multi-result-event sibling of
		// the last-wins fields below (issue #461).
		resultIsAsk := permissionRefusal(ev.Result)
		r.permissionRefused = r.permissionRefused || resultIsAsk
		r.lastResultIsAsk = resultIsAsk
		// The CLI emits one result event per dequeued prompt, not one per run:
		// a run woken by ten finished background subagents streams ten, all
		// flushed at exit (issue #227). num_turns, the two durations and the
		// top-level usage block are that prompt turn's alone, so they add up
		// across the events; total_cost_usd and modelUsage are
		// process-cumulative and already whole on every event, so they stay
		// last-wins. The two families are indistinguishable in the JSON — only
		// what the CLI puts in them differs — so treating them differently is
		// deliberate, not an oversight to "fix" back to matching assignments.
		//
		// Process-cumulative on CLIs before 2.1.277: the counter reset with
		// the process (measured on 2.1.252 for issue #258 — one session across
		// three processes billed $0.0695, then $0.0165, then $0.0091). From
		// 2.1.277 a --resume continues from the total its transcript saved, so
		// these are session totals; ownSpend (runningtotal.go) takes the
		// earlier total back off once the stream ends, so tally.add can still
		// sum records.
		if firstResult {
			r.turns = 0 // clear the -1 pre-result sentinel errNoWork reads
		}
		r.turns += ev.NumTurns
		r.wallMS += ev.DurationMS
		r.apiMS += ev.DurationAPIMS
		r.usage.add(ev.Usage)
		r.costUSD = ev.TotalCost
		for name, u := range ev.ModelUsage {
			if r.modelUsage == nil {
				r.modelUsage = make(map[string]modelTokens, len(ev.ModelUsage))
			}
			r.modelUsage[name] = modelTokens{
				tokenCounts: tokenCounts{In: u.Input, Out: u.Output,
					CacheRead: u.CacheRead, CacheWrite: u.CacheWrite},
				CostUSD: u.CostUSD,
			}
		}
	case "control_response":
		if ev.Response == nil || ev.Response.RequestID != remoteControlRequestID {
			return // not this run's own request — same as no reply
		}
		switch ev.Response.Subtype {
		case "success":
			r.remoteRegistered = true
			r.remoteURL = ev.Response.Response.SessionURL
		case "error":
			r.remoteError = ev.Response.Error
		}
	}
}

// ghIssueCreate matches a shell command that files a GitHub issue — the one
// tool call `polako plan` caps. Whitespace-flexible so `gh  issue create` and a
// leading `cd x && gh issue create` both count, and anchored on `gh` at a word
// boundary so a path ending in "gh" or a `gh issue create-foo` subcommand that
// never existed does not. A compound command that files two issues in one
// tool call still counts once — observe counts calls, not issues, the same
// coarseness every other counter here has — and the reason -max-issues is
// documented as a ceiling rather than an exact stop: a rejected create (an old
// gh refusing `--parent`, say) that the skill retries flat counts twice, so the
// cap can fire a create or two early. That is the safe direction to be wrong in.
var ghIssueCreate = regexp.MustCompile(`(^|[^\w./-])gh\s+issue\s+create(\s|$)`)

// isIssueCreate reports whether a tool_use is a Bash call that files an issue.
// A `--help` invocation is not one: it is the capability probe, and counting it
// against the cap would be absurd.
func isIssueCreate(name string, input json.RawMessage) bool {
	if name != "Bash" {
		return false
	}
	var in struct {
		Command string `json:"command"`
	}
	if json.Unmarshal(input, &in) != nil {
		return false
	}
	if strings.Contains(in.Command, "--help") {
		return false
	}
	return ghIssueCreate.MatchString(in.Command)
}

// eventLog carries the one thing rendering the stream needs to remember: that
// this invocation has already announced itself. The CLI emits a system/init
// event for every dequeued prompt, not once per process — so a review-gate
// subagent finishing and waking the main loop looks byte-for-byte like a
// session starting again (issue #224). The first init is the run's start;
// the rest are that wakeup, and are worded as one in the shift log. Per
// invocation, not per process: a genuine --resume is a new dispatchClaude
// call with a new eventLog, so it still announces itself, and the test
// assertions counting "Session started" per run stay exact. The stage narrator lives here for the same per-invocation reason —
// see stages.go.
type eventLog struct {
	u       *ui // where each line narrates — the dispatch's config.ui
	started bool
	stages  stageNarrator
	// requested is the --model this invocation passed, empty when it
	// inherited. The session line says which, and tierMismatch checks it
	// against the init event's model — this run's request against this run's
	// init, nothing remembered across runs.
	requested string
}

// modelTiers are the tier words tierMismatch checks. Any other request —
// opusplan, best, default, a gateway's own name — passes unchecked, the same
// way labelPolicy passes a model: value through without judging it.
var modelTiers = []string{"opus", "sonnet", "haiku", "fable"}

// tierMismatch reports whether a request named a tier the model that actually
// ran doesn't carry — ANTHROPIC_DEFAULT_OPUS_MODEL, a settings file or a
// gateway can each remap a tier with nothing else in the stream saying so.
// Both strings split on non-letters, so a [1m] suffix or a full id compares
// by its tier word alone.
func tierMismatch(requested, model string) bool {
	words := func(s string) []string {
		return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return r < 'a' || r > 'z' })
	}
	for _, w := range words(requested) {
		if slices.Contains(modelTiers, w) {
			return !slices.Contains(words(model), w)
		}
	}
	return false
}

// event renders one stream-json event as a single progress line. A run's
// finish is a milestone, emitted once by dispatchClaude from the whole run's
// standing (finishLine), because the CLI sends a result event per dequeued
// prompt and observe sums their per-turn fields into the one run total. Its
// start is detail: the session id and model are the shift log's to keep —
// the startup block already named the model the operator chose, and the
// first phase line says the run is under way. The turns between — every tool
// call and assistant message — are detail too, save for the stage narrator's
// one milestone per phase (stages.go): a watching terminal sees a run as its
// phases, and the shift log keeps the whole conversation.
func (el *eventLog) event(ev streamEvent) {
	el.stages.observe(el.u, ev)
	switch ev.Type {
	case "system":
		if ev.Subtype == "init" {
			// The id is the only handle that reopens this run in full, and the
			// stream is the only place it is ever announced. Omitted when the
			// event carries none, rather than logging an empty pair of
			// parentheses for a CLI that did not report one.
			session := ""
			if ev.SessionID != "" {
				session = ", session " + ev.SessionID
			}
			if el.started {
				// A later init is the main loop waking on a finished background
				// task, not a new session — same model, same id. To the shift
				// log, so a heavy review gate does not read as a crash loop.
				el.u.detailf("[claude] Resumed after a background task (model %s%s)", ev.Model, session)
				return
			}
			el.started = true
			origin := "inherited"
			if el.requested != "" {
				origin = "asked for " + el.requested
			}
			el.u.detailf("[claude] Session started (model %s, %s%s)", ev.Model, origin, session)
			if tierMismatch(el.requested, ev.Model) {
				el.u.narrate(sevWarning, "[claude] Asked for %s but the session runs %s — something remaps it: "+
					"check for an exported ANTHROPIC_DEFAULT_*_MODEL, Claude Code's settings, or a gateway", el.requested, ev.Model)
			}
		}
	case "assistant":
		for _, c := range ev.Message.Content {
			switch c.Type {
			case "text":
				if t := strings.TrimSpace(c.Text); t != "" {
					el.u.detailf("[claude] %s", clip(t, 160))
				}
			case "tool_use":
				el.u.detailf("[claude] → %s%s", c.Name, toolDetail(c.Input))
			}
		}
	case "result":
		// The result text: for a healthy run it restates the last assistant
		// message and is detail, but a result the CLI synthesized itself —
		// "Unknown skill: x" — appears nowhere else in the stream and is
		// usually the whole diagnosis, so an error's text is a milestone. The
		// "finished" line itself is not emitted here — see finishLine — because
		// a background-task wakeup ends with its own result event too, and ten
		// of those read as a run that cost ten times what it did.
		if t := strings.TrimSpace(ev.Result); t != "" {
			if ev.IsError {
				el.u.logf("[claude] %s", clip(t, 160))
			} else {
				el.u.detailf("[claude] %s", clip(t, 160))
			}
		}
	case "rate_limit_event":
		// To the shift log only: when the limit refuses the run, its own
		// words reach the terminal as the result line anyway.
		if info, ok := parseRateLimitInfo(ev.RateLimitInfo); ok && info.Status != "allowed" {
			el.u.detailf("[claude] %s", rateLimitLine(info))
		}
	case "control_response":
		// The reply to the control_request a -remote invocation's stdin
		// carries, see remoteStdin. A milestone either way: a success
		// says where to go watch the run, an error says why nowhere
		// exists to go watch it. Logged once, here, the moment it
		// arrives; claudeVerdict covers the case where neither ever does.
		if ev.Response == nil || ev.Response.RequestID != remoteControlRequestID {
			return // not this run's own request
		}
		switch ev.Response.Subtype {
		case "success":
			el.u.logf("[claude] Registered with Remote Control: %s", ev.Response.Response.SessionURL)
		case "error":
			// sevWarning, not logf's plain sevProgress: a confirmed
			// registration failure is worth more than the milder "no reply
			// at all" case claudeVerdict reports at sevWarning too.
			el.u.narrate(sevWarning, "[claude] Remote Control did not register: %s", ev.Response.Error)
		}
	}
}

// finishLine renders a run's one finish milestone from the report observe
// built — wall time summed across every result event the run streamed, the
// same numbers the run record and the exit status carry. Its caller emits it
// once, after the stream ends, only when a result actually arrived: a crash,
// a stall or an interrupt is the caller's to report, not a finish. The
// milestone carries what an operator weighs — how long, how much — and
// finishDetail carries the rest to the shift log.
func finishLine(rep *runReport) (severity, string) {
	status, sev := "Finished", sevSuccess
	if rep.isError {
		// is_error is the authority, not the subtype: the CLI reports an
		// authentication failure as is_error with subtype "success", which
		// rendered as the self-contradicting "ERROR: success".
		status, sev = "Finished with an error", sevError
		if rep.subtype != "" && rep.subtype != "success" {
			status += " (" + rep.subtype + ")"
		}
	}
	return sev, fmt.Sprintf("[claude] %s · %s · %s", status,
		dur(time.Duration(rep.wallMS)*time.Millisecond), usd(rep.costUSD))
}

// finishDetail is the finish line's second half, for the shift log: turns
// and tokens. Tokens are rep.usage, the main-loop figure stats and
// -post-summary report, so all three agree. Output is split out because
// cache reads are most of the total, and "3.1M tokens" beside "$1.70" alone
// reads as a runaway. A result with no usage block (an auth failure, say)
// drops the part rather than print "0 tokens".
func finishDetail(rep *runReport) string {
	line := "[claude] " + plural(rep.turns, "turn")
	if total := rep.usage.total(); total > 0 {
		line += fmt.Sprintf(", %s tokens (%s out)", count(total), count(rep.usage.Out))
	}
	return line
}

// heartbeatLine is the "still working" note the heartbeat emits while the
// terminal is quiet: how long this claude invocation has run, how many tool
// calls it has made, and the phase the stage recognizer last named (dropped
// until one is recognised). Elapsed is rounded to the minute — this line is a
// reassurance, not a measurement, and the issue that asked for it renders it
// that way. Not cost: it reads zero until the result event, and a number
// that is always $0.00 mid-run is worse than no number. Not tokens either,
// though the streamed tally has them: they are the live footer's, and this
// line stays the short one it always was.
func heartbeatLine(elapsed time.Duration, toolUses int, phase stage) string {
	line := fmt.Sprintf("Still working — %s in, %s",
		dur(elapsed.Round(time.Minute)), plural(toolUses, "tool call"))
	if s := stagePhrase(phase); s != "" {
		line += ", " + s
	}
	return line
}

// toolDetail extracts the most human-useful field from a tool's input.
func toolDetail(raw json.RawMessage) string {
	v, ok := toolInputDetail(raw)
	if !ok {
		return ""
	}
	return ": " + clip(v, 120)
}

// toolInputDetail extracts the most human-useful field from a tool's input,
// raw and unclipped — the shared source both toolDetail (a log line, clipped
// above) and newRefusals (a refusal record, kept whole for a later ticket to
// derive an -add-tools entry from) read from, so the two never drift apart
// on which field counts as "the detail".
func toolInputDetail(raw json.RawMessage) (string, bool) {
	var in map[string]any
	if json.Unmarshal(raw, &in) != nil {
		return "", false
	}
	for _, k := range []string{"command", "file_path", "pattern", "query", "description"} {
		if v, ok := in[k].(string); ok && v != "" {
			return v, true
		}
	}
	// Skill carries none of those keys, so without this the review gate — the
	// most consequential tool call in an implement-issue run — reads as a bare
	// "→ Skill". Name the skill, and the arguments beside it when there are any.
	if v, ok := in["skill"].(string); ok && v != "" {
		if args, _ := in["args"].(string); args != "" {
			v += " " + args
		}
		return v, true
	}
	return "", false
}

// clip flattens text to one line and truncates it for log output.
func clip(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > max {
		return s[:max] + "…"
	}
	return s
}
