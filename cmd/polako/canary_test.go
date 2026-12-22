package main

// The canary's own tests, hermetic: saved output passes, and a copy with one
// field moved fails naming that field. The saved output under
// testdata/canary/ is trimmed from a real run (claude 2.1.353, gh's answer
// for #1061); refresh it with -canary -canary-save <dir>.

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func readCanaryFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "canary", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// canaryMove is one changed copy of a saved output: old becomes new, once,
// and the check must report want.
type canaryMove struct{ old, new, want string }

func checkCanaryMoves(t *testing.T, saved string, check func(string) []string, moves []canaryMove) {
	t.Helper()
	if got := check(saved); len(got) != 0 {
		t.Fatalf("the saved output fails its own check:\n%s", strings.Join(got, "\n"))
	}
	for _, m := range moves {
		if !strings.Contains(saved, m.old) {
			t.Errorf("the saved output has no %q to change", m.old)
			continue
		}
		got := check(strings.Replace(saved, m.old, m.new, 1))
		if !slices.Contains(got, m.want) {
			t.Errorf("%q → %q: want %q among the problems, got:\n%s", m.old, m.new, m.want, strings.Join(got, "\n"))
		}
	}
}

func TestCanaryNamesTheStreamFieldThatMoved(t *testing.T) {
	t.Parallel()
	checkCanaryMoves(t, readCanaryFixture(t, "stream.jsonl"), func(s string) []string { return checkStream([]byte(s)) }, []canaryMove{
		{`"total_cost_usd":`, `"cost_usd":`, "result.total_cost_usd: missing"},
		{`"input_tokens":4,`, `"input_tokens":"4",`, "result.usage.input_tokens: was number, now string"},
		{`"costUSD":0.00301643}`, `"cost_usd":0.00301643}`, "result.modelUsage.claude-haiku-5-5.costUSD: missing"},
		{`"is_error":false`, `"is_error":0`, "result.is_error: was bool, now number"},
		{`"claude_code_version"`, `"version"`, "system/init.claude_code_version: missing"},
		{`"name":"Read"`, `"tool":"Read"`, "assistant.message.content[0].name: missing"},
		{`"id":"msg_1"`, `"message_id":"msg_1"`, "assistant.message.id: missing"},
		{`"output_tokens":17`, `"output_tokens":null`, "assistant.message.usage.output_tokens: was number, now null"},
		{`"tool_use_id":"toolu_1"`, `"toolUseId":"toolu_1"`, "user.message.content[0].tool_use_id: missing"},
		{`"type":"tool_use"`, `"type":"tool_call"`, "assistant.message.content[type=tool_use].name: never seen in the run, so its block or key moved"},
		{`"type":"tool_result"`, `"type":"result_block"`, "user.message.content[type=tool_result].tool_use_id: never seen in the run, so its block or key moved"},
		{`{"type":"user"`, `{"type":"human"`, "no user event: the stream's event types moved"},
		{`"type":"result"`, `"type":"final"`, "no result event: the stream's event types moved"},
		{`"status":"allowed"`, `"state":"allowed"`, "rate_limit_event.rate_limit_info.status: missing"},
		{`"subtype":"init"`, `"subtype":"start"`, "no system/init event: the stream's event types moved"},
	})
}

func TestCanaryNamesTheGHFieldThatMoved(t *testing.T) {
	t.Parallel()
	fields, _, err := polakoJSONFields(".")
	if err != nil {
		t.Fatal(err)
	}
	saved := readCanaryFixture(t, "pr-view.json")
	var obj map[string]any
	if err := json.Unmarshal([]byte(saved), &obj); err != nil {
		t.Fatal(err)
	}
	for _, f := range fields["pr view"] {
		if _, ok := obj[f]; !ok {
			t.Fatalf("testdata/canary/pr-view.json has no %s, which polako now asks pr view for: refresh it with -canary -canary-save <dir>", f)
		}
	}
	check := func(s string) []string {
		var v any
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			t.Fatal(err)
		}
		return checkShape("pr view", v, ghWants(fields["pr view"]))
	}
	checkCanaryMoves(t, saved, check, []canaryMove{
		{`"headRefOid":`, `"headSha":`, "pr view.headRefOid: missing"},
		{`"files":[{"path":`, `"files":[{"name":`, "pr view.files[0].path: missing"},
		{`"autoMergeRequest":null`, `"autoMergeRequest":"off"`, "pr view.autoMergeRequest: was object, now string"},
		{`"committedDate":`, `"date":`, "pr view.commits[0].committedDate: missing"},
		{`"state":"APPROVED"`, `"state":["APPROVED"]`, "pr view.reviews[0].state: was string, now array"},
		{`"is_bot":false,"login":`, `"is_bot":false,"user":`, "pr view.author.login: missing"},
		{`"conclusion":"SUCCESS"`, `"result":"SUCCESS"`, "pr view.statusCheckRollup[0].conclusion: missing"},
		{`"authors":[{"login":`, `"authors":[{"user":`, "pr view.commits[0].authors[0].login: missing"},
		{`"reactionGroups":[]`, `"reactionGroups":{}`, "pr view.comments[0].reactionGroups: was array, now object"},
	})
}

func TestCanaryNamesTheStatsQueryFieldThatMoved(t *testing.T) {
	t.Parallel()
	check := func(s string) []string {
		var v any
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			t.Fatal(err)
		}
		return checkShape("stats query", v, statsQueryWants(1061, 1012))
	}
	checkCanaryMoves(t, readCanaryFixture(t, "stats-query.json"), check, []canaryMove{
		{`"mergedAt":`, `"merged_at":`, "stats query.data.repository.p1061.mergedAt: missing"},
		{`"b1012":{"nodes":`, `"b1012":{"edges":`, "stats query.data.repository.b1012.nodes: missing"},
		{`"isCrossRepository":false}]`, `"isCrossRepository":"no"}]`, "stats query.data.repository.b1012.nodes[0].isCrossRepository: was bool, now string"},
	})
}

// TestCanaryAsksForEveryFieldPolakoDoes holds the gh half to the source: the
// scan reads every --json list polako has, and each field in one needs a
// kind in ghFieldShapes, so a field someone adds to polako is checked too.
func TestCanaryAsksForEveryFieldPolakoDoes(t *testing.T) {
	t.Parallel()
	fields, problems, err := polakoJSONFields(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
	asked := map[string]bool{}
	for _, cmd := range slices.Sorted(maps.Keys(fields)) {
		for _, f := range fields[cmd] {
			asked[f] = true
			if _, ok := ghFieldShapes[f]; !ok {
				t.Errorf("polako asks gh %s for %s, which ghFieldShapes has no kind for — add one", cmd, f)
			}
		}
	}
	for f := range ghFieldShapes {
		if !asked[f] {
			t.Errorf("ghFieldShapes has %s, which no polako gh call asks for any more — remove it", f)
		}
	}
	// A few the scan has to reach through a const, a closure or a +=.
	for cmd, f := range map[string]string{"issue list": "blockedBy", "issue view": "parent", "pr list": "closingIssuesReferences", "pr view": "reviews", "repo view": "viewerPermission"} {
		if !slices.Contains(fields[cmd], f) {
			t.Errorf("the scan missed %s on gh %s; it found %v", f, cmd, fields[cmd])
		}
	}
	for _, f := range strings.Fields(prFields) {
		if gqlPRKinds[f] == "" {
			t.Errorf("stats' query asks for %s, which gqlPRKinds has no kind for", f)
		}
	}
	if len(gqlPRKinds) != len(strings.Fields(prFields)) {
		t.Errorf("gqlPRKinds has %d fields, prFields %d: keep them the same", len(gqlPRKinds), len(strings.Fields(prFields)))
	}
}

// TestCanaryAsksOnlyForFieldsGHHas holds polako's --json fields to gh's own
// list before a merge, not on the next day's canary. The suite's fake gh
// answers whatever polako asks, so a field gh never had passed every test:
// autoMergeAllowed did, and auto mode never worked for it.
func TestCanaryAsksOnlyForFieldsGHHas(t *testing.T) {
	t.Parallel()
	has := map[string][]string{}
	for line := range strings.Lines(readCanaryFixture(t, "gh-fields.txt")) {
		if cmd, fields, ok := strings.Cut(line, ":"); ok && !strings.HasPrefix(line, "#") {
			has[cmd] = strings.Fields(fields)
		}
	}
	asked, _, err := polakoJSONFields(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range slices.Sorted(maps.Keys(asked)) {
		for _, f := range asked[cmd] {
			if !slices.Contains(has[cmd], f) {
				t.Errorf("polako asks gh %s for %s, which gh doesn't have: read it through gh api, "+
					"or add it to testdata/canary/gh-fields.txt if `gh %s --json` lists it now", cmd, f, cmd)
			}
		}
	}
}

func TestCanaryScanReadsEachWayAFieldListIsBuilt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := `package main

import "strings"

const base = "number,title"
const extra = "url"

func gh(args ...string) {}

func literal()  { gh("issue", "view", "1", "--json", "labels") }
func concat()   { gh("issue", "view", "1", "--json", base+","+extra) }
func appended(on bool) {
	fields := "state"
	if on {
		fields += ",body"
	}
	gh("pr", "view", "1", "--json", strings.TrimSuffix(fields, ",body"))
}
func closure() {
	list := func(f string) { gh("pr", "list", "--json", f) }
	list("headRefName")
	list(base)
}
func composite() { _ = []string{"repo", "view", "--json", "visibility"} }
func claudes()   { gh("plugin", "list", "--json") }
func param(f string) { gh("issue", "list", "--json", f) }
func checks()    { gh("pr", "checks", "1", "--json", "name") }
`
	if err := os.WriteFile(filepath.Join(dir, "src.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src_test.go"), []byte(`package main
func skipped() { gh("issue", "view", "--json", "milestone") }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	fields, problems, err := polakoJSONFields(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"issue view": {"labels", "number", "title", "url"},
		"pr view":    {"body", "state"},
		"pr list":    {"headRefName", "number", "title"},
		"repo view":  {"visibility"},
	}
	if !reflect.DeepEqual(fields, want) {
		t.Errorf("fields:\n got %v\nwant %v", fields, want)
	}
	wantProblems := []string{
		"src.go:26: can't work out the --json fields",
		"src.go:27: gh pr checks 1 --json is a command the canary doesn't run",
	}
	if !reflect.DeepEqual(problems, wantProblems) {
		t.Errorf("problems:\n got %q\nwant %q", problems, wantProblems)
	}
}

// TestCanaryStreamSpecMatchesStreamEvent holds the claude half to the
// parser: every json key streamEvent reads is checked or listed as
// unchecked with a reason, and neither list names a key it doesn't read.
func TestCanaryStreamSpecMatchesStreamEvent(t *testing.T) {
	t.Parallel()
	tags := map[string]bool{}
	// rate_limit_info is raw on streamEvent; parseRateLimitInfo decodes it.
	for _, typ := range []reflect.Type{reflect.TypeFor[streamEvent](), reflect.TypeFor[rateLimitInfo]()} {
		canaryJSONTags(typ, map[reflect.Type]bool{}, tags)
	}
	checked := map[string]bool{}
	for _, wants := range streamShapes {
		for _, w := range wants {
			for _, seg := range strings.Split(w.path, ".") {
				if key, _, _ := strings.Cut(seg, "["); key != "*" && key != "" {
					checked[key] = true
				}
			}
		}
	}
	for _, tag := range slices.Sorted(maps.Keys(tags)) {
		if !checked[tag] && streamUnchecked[tag] == "" {
			t.Errorf("streamEvent reads %q, which the canary neither checks (streamShapes) nor says why not (streamUnchecked)", tag)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(checked)) {
		if !tags[key] {
			t.Errorf("streamShapes checks %q, which streamEvent doesn't read", key)
		}
	}
	for key := range streamUnchecked {
		if !tags[key] || checked[key] {
			t.Errorf("streamUnchecked lists %q, which streamEvent doesn't read or streamShapes already checks", key)
		}
	}
}

func canaryJSONTags(t reflect.Type, seen map[reflect.Type]bool, out map[string]bool) {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Map {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || seen[t] {
		return
	}
	seen[t] = true
	for i := range t.NumField() {
		f := t.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "" || name == "-" {
			continue
		}
		out[name] = true
		canaryJSONTags(f.Type, seen, out)
	}
}
