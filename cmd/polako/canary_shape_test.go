package main

// The canary's shape check: the JSON paths polako reads from the Claude CLI's
// stream-json and from gh, and the kind each must have. canary_live_test.go
// runs both tools and feeds their output here; canary_test.go feeds saved
// output and a changed copy. A problem names the path that moved, so a red
// canary says which parser to look at.
//
// New fields are fine. Only a path polako reads going missing, or changing
// kind, is a problem.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// shapeWant is one path and the kind it must have. The path is dot-separated
// keys: `key[]` walks every element of an array, `key[k=v]` only the elements
// whose k is the string v, and `*` every value of an object. The kind is
// string, number, bool, array or object, or several joined by |; a trailing
// ? lets it be null. Below a null, nothing is checked: the null's own want
// says whether it may be one.
type shapeWant struct {
	path string
	kind string
}

func checkShape(at string, v any, wants []shapeWant) []string {
	problems, _ := checkShapeReach(at, v, wants)
	return problems
}

// checkShapeReach is checkShape that also says which wants reached a value,
// or already failed on the way. A `key[]` over an empty array, a filter
// nothing matched, or a path below a null passes having checked nothing,
// and a caller that needs the path seen reads that here.
func checkShapeReach(at string, v any, wants []shapeWant) (problems []string, reached map[string]bool) {
	reached = map[string]bool{}
	for _, w := range wants {
		hit := false
		got := shapeAt(at, v, strings.Split(w.path, "."), w.kind, &hit)
		if hit || len(got) > 0 {
			reached[w.path] = true
		}
		problems = append(problems, got...)
	}
	return problems, reached
}

func shapeAt(at string, v any, segs []string, kind string, hit *bool) []string {
	if len(segs) == 0 {
		*hit = true
		return kindProblem(at, v, kind)
	}
	if v == nil {
		return nil
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return []string{fmt.Sprintf("%s: was object, now %s", at, jsonKind(v))}
	}
	seg := segs[0]
	if seg == "*" {
		var out []string
		for _, k := range slices.Sorted(maps.Keys(obj)) {
			out = append(out, shapeAt(at+"."+k, obj[k], segs[1:], kind, hit)...)
		}
		return out
	}
	key, filter, each := seg, "", false
	if i := strings.IndexByte(seg, '['); i >= 0 && strings.HasSuffix(seg, "]") {
		key, filter, each = seg[:i], seg[i+1:len(seg)-1], true
	}
	child, ok := obj[key]
	if !ok {
		return []string{at + "." + key + ": missing"}
	}
	at += "." + key
	if !each {
		return shapeAt(at, child, segs[1:], kind, hit)
	}
	arr, ok := child.([]any)
	if !ok {
		return []string{fmt.Sprintf("%s: was array, now %s", at, jsonKind(child))}
	}
	fk, fv, _ := strings.Cut(filter, "=")
	var out []string
	for i, el := range arr {
		if fk != "" {
			if m, ok := el.(map[string]any); !ok || m[fk] != fv {
				continue
			}
		}
		out = append(out, shapeAt(fmt.Sprintf("%s[%d]", at, i), el, segs[1:], kind, hit)...)
	}
	return out
}

func kindProblem(at string, v any, kind string) []string {
	want, nullable := strings.CutSuffix(kind, "?")
	got := jsonKind(v)
	if slices.Contains(strings.Split(want, "|"), got) || (got == "null" && nullable) {
		return nil
	}
	return []string{fmt.Sprintf("%s: was %s, now %s", at, want, got)}
}

func jsonKind(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "bool"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return fmt.Sprintf("%T", v)
}

// usageWants is the token block streamUsage reads, under prefix.
func usageWants(prefix string) []shapeWant {
	var out []shapeWant
	for _, k := range []string{"input_tokens", "output_tokens", "cache_read_input_tokens", "cache_creation_input_tokens"} {
		out = append(out, shapeWant{prefix + k, "number"})
	}
	return out
}

// streamShapes is what streamEvent and observe read, by event: its type, or
// system/<subtype>. Only fields every such event carries are here; one an
// event carries only sometimes is in streamUnchecked with the reason.
var streamShapes = map[string][]shapeWant{
	"system/init": {
		{"session_id", "string"}, {"model", "string"}, {"claude_code_version", "string"},
		{"slash_commands", "array"},
	},
	"assistant": append([]shapeWant{
		{"session_id", "string"}, {"parent_tool_use_id", "string?"},
		{"message", "object"}, {"message.id", "string"}, {"message.content", "array"},
		{"message.content[].type", "string"},
		{"message.content[type=text].text", "string"},
		{"message.content[type=tool_use].id", "string"},
		{"message.content[type=tool_use].name", "string"},
		{"message.content[type=tool_use].input", "object"},
		{"message.usage", "object"},
	}, usageWants("message.usage.")...),
	// Not in streamRequired, but an ordinary run streams one too. limited()
	// reads it to tell a plan limit from a crash.
	"rate_limit_event": {
		{"rate_limit_info", "object"}, {"rate_limit_info.status", "string"},
		{"rate_limit_info.resetsAt", "number"}, {"rate_limit_info.rateLimitType", "string"},
	},
	"user": {
		{"message", "object"}, {"message.content", "array"},
		{"message.content[type=tool_result].tool_use_id", "string"},
		// toolResultContentText reads either.
		{"message.content[type=tool_result].content", "string|array"},
	},
	"result": append([]shapeWant{
		{"subtype", "string"}, {"is_error", "bool"}, {"result", "string"}, {"session_id", "string"},
		{"num_turns", "number"}, {"duration_ms", "number"}, {"duration_api_ms", "number"},
		{"total_cost_usd", "number"}, {"usage", "object"},
		{"modelUsage", "object"},
		{"modelUsage.*.inputTokens", "number"}, {"modelUsage.*.outputTokens", "number"},
		{"modelUsage.*.cacheReadInputTokens", "number"}, {"modelUsage.*.cacheCreationInputTokens", "number"},
		{"modelUsage.*.costUSD", "number"},
	}, usageWants("usage.")...),
}

// streamUnchecked is every json key on streamEvent the canary's one small
// run can't be relied on to show, and why. canary_test.go holds the two
// lists to the struct, so a key polako starts reading lands in one of them.
// By key name, not path: tool_use_id is checked on a tool_result block, so it
// counts as checked on a permission_denied event too, which needs a refusal.
var streamUnchecked = map[string]string{
	"error":       "an assistant event's error class, only on a refused request; also control_response's",
	"response":    "control_response only, which needs -remote",
	"request_id":  "control_response only, which needs -remote",
	"session_url": "control_response only, which needs -remote",
}

// streamRequired are the events the canary's run streams: the three every
// run has, and the user event carrying its Read's tool_result.
var streamRequired = []string{"system/init", "assistant", "user", "result"}

// checkStream checks every event of a stream-json transcript polako has a
// shape for, that each required event showed up at all, and that each path
// of an event that showed up was seen somewhere in the run. The last is what
// catches a renamed block type: content[type=tool_use] would match nothing,
// and a path that matches nothing passes.
func checkStream(raw []byte) []string {
	var out []string
	seen := map[string]bool{}
	said := map[string]bool{}
	reached := map[string]bool{}
	for i, line := range bytes.Split(raw, []byte("\n")) {
		if line = bytes.TrimSpace(line); len(line) == 0 {
			continue
		}
		var ev map[string]any
		if json.Unmarshal(line, &ev) != nil {
			out = append(out, fmt.Sprintf("line %d: not a JSON object", i+1))
			continue
		}
		key, _ := ev["type"].(string)
		if key == "system" {
			sub, _ := ev["subtype"].(string)
			key += "/" + sub
		}
		wants, ok := streamShapes[key]
		if !ok {
			continue
		}
		seen[key] = true
		problems, hit := checkShapeReach(key, ev, wants)
		for _, p := range problems {
			if !said[p] {
				said[p] = true
				out = append(out, p)
			}
		}
		for path := range hit {
			reached[key+"."+path] = true
		}
	}
	for _, key := range streamRequired {
		if !seen[key] {
			out = append(out, fmt.Sprintf("no %s event: the stream's event types moved", key))
		}
	}
	for _, key := range slices.Sorted(maps.Keys(seen)) {
		for _, w := range streamShapes[key] {
			if p := key + "." + w.path; !reached[p] {
				out = append(out, p+": never seen in the run, so its block or key moved")
			}
		}
	}
	return out
}

// ghFieldShapes is the kind of every gh --json field polako asks for, and of
// what it reads inside one. canary_test.go fails on a field polako asks for
// that isn't here, so the source scan and this table can't drift apart.
var ghFieldShapes = map[string][]shapeWant{
	"additions":                      {{"additions", "number"}},
	"assignees":                      {{"assignees", "array"}, {"assignees[].login", "string"}},
	"author":                         {{"author", "object"}, {"author.login", "string"}},
	"autoMergeAllowed":               {{"autoMergeAllowed", "bool"}},
	"autoMergeRequest":               {{"autoMergeRequest", "object?"}},
	"baseRefName":                    {{"baseRefName", "string"}},
	"blockedBy":                      {{"blockedBy", "object"}, {"blockedBy.nodes", "array"}, {"blockedBy.nodes[].number", "number"}, {"blockedBy.nodes[].state", "string"}},
	"body":                           {{"body", "string"}},
	"changedFiles":                   {{"changedFiles", "number"}},
	"closedByPullRequestsReferences": {{"closedByPullRequestsReferences", "array"}, {"closedByPullRequestsReferences[].number", "number"}},
	"closingIssuesReferences":        {{"closingIssuesReferences", "array"}, {"closingIssuesReferences[].number", "number"}},
	"comments": {{"comments", "array"}, {"comments[].author", "object?"}, {"comments[].author.login", "string"},
		{"comments[].authorAssociation", "string"}, {"comments[].body", "string"}, {"comments[].createdAt", "string"},
		{"comments[].url", "string"}, {"comments[].reactionGroups", "array"},
		{"comments[].reactionGroups[].content", "string"}, {"comments[].reactionGroups[].users.totalCount", "number"}},
	"commits": {{"commits", "array"}, {"commits[].committedDate", "string"},
		{"commits[].authors", "array"}, {"commits[].authors[].login", "string"}},
	"createdAt":           {{"createdAt", "string"}},
	"deleteBranchOnMerge": {{"deleteBranchOnMerge", "bool"}},
	"deletions":           {{"deletions", "number"}},
	"files":               {{"files", "array"}, {"files[].path", "string"}},
	"hasIssuesEnabled":    {{"hasIssuesEnabled", "bool"}},
	"headRefName":         {{"headRefName", "string"}},
	"headRefOid":          {{"headRefOid", "string"}},
	"isCrossRepository":   {{"isCrossRepository", "bool"}},
	"labels":              {{"labels", "array"}, {"labels[].name", "string"}},
	"mergeCommitAllowed":  {{"mergeCommitAllowed", "bool"}},
	"mergeStateStatus":    {{"mergeStateStatus", "string"}},
	"mergeable":           {{"mergeable", "string"}},
	"mergedAt":            {{"mergedAt", "string?"}},
	"milestone":           {{"milestone", "object?"}, {"milestone.title", "string"}},
	"nameWithOwner":       {{"nameWithOwner", "string"}},
	"number":              {{"number", "number"}},
	"parent":              {{"parent", "object?"}, {"parent.number", "number"}},
	"rebaseMergeAllowed":  {{"rebaseMergeAllowed", "bool"}},
	"reviewDecision":      {{"reviewDecision", "string"}},
	"reviews":             {{"reviews", "array"}, {"reviews[].author", "object?"}, {"reviews[].author.login", "string"}, {"reviews[].authorAssociation", "string"}, {"reviews[].state", "string"}, {"reviews[].submittedAt", "string"}},
	"squashMergeAllowed":  {{"squashMergeAllowed", "bool"}},
	"state":               {{"state", "string"}},
	"stateReason":         {{"stateReason", "string"}},
	// checkNode reads both kinds the rollup mixes: a CheckRun by name, status
	// and conclusion, a StatusContext by context and state.
	"statusCheckRollup": {{"statusCheckRollup", "array"}, {"statusCheckRollup[].__typename", "string"},
		{"statusCheckRollup[__typename=CheckRun].name", "string"}, {"statusCheckRollup[__typename=CheckRun].status", "string"},
		{"statusCheckRollup[__typename=CheckRun].conclusion", "string"}, {"statusCheckRollup[__typename=CheckRun].completedAt", "string?"},
		{"statusCheckRollup[__typename=CheckRun].startedAt", "string?"}, {"statusCheckRollup[__typename=CheckRun].detailsUrl", "string"},
		{"statusCheckRollup[__typename=CheckRun].workflowName", "string"},
		{"statusCheckRollup[__typename=StatusContext].context", "string"}, {"statusCheckRollup[__typename=StatusContext].state", "string"},
		{"statusCheckRollup[__typename=StatusContext].startedAt", "string?"}},
	"subIssuesSummary": {{"subIssuesSummary", "object"}, {"subIssuesSummary.total", "number"}, {"subIssuesSummary.completed", "number"}},
	"title":            {{"title", "string"}},
	"updatedAt":        {{"updatedAt", "string"}},
	"url":              {{"url", "string"}},
	"viewerPermission": {{"viewerPermission", "string"}},
	"visibility":       {{"visibility", "string"}},
}

// ghWants is the shape of one object gh printed for --json fields.
func ghWants(fields []string) []shapeWant {
	var out []shapeWant
	for _, f := range fields {
		out = append(out, ghFieldShapes[f]...)
	}
	return out
}

// gqlPRKinds is the kind of each field prFields asks GitHub's GraphQL for.
// mergedAt and closedAt are null on a PR still open.
var gqlPRKinds = map[string]string{
	"number": "number", "state": "string", "mergedAt": "string?", "closedAt": "string?",
	"additions": "number", "deletions": "number", "changedFiles": "number", "isCrossRepository": "bool",
}

// statsQueryWants is the shape of the answer to a prQuery asking about PR pr
// by number and issue n by branch.
func statsQueryWants(pr, n int) []shapeWant {
	repo := "data.repository"
	out := []shapeWant{{"data", "object"}, {repo, "object"},
		{fmt.Sprintf("%s.p%d", repo, pr), "object"}, {fmt.Sprintf("%s.b%d.nodes", repo, n), "array"}}
	for _, f := range strings.Fields(prFields) {
		out = append(out,
			shapeWant{fmt.Sprintf("%s.p%d.%s", repo, pr, f), gqlPRKinds[f]},
			shapeWant{fmt.Sprintf("%s.b%d.nodes[].%s", repo, n, f), gqlPRKinds[f]})
	}
	return out
}
