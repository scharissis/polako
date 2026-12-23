package main

// The canary itself (.github/workflows/canary.yml): one tiny claude run and
// the gh calls polako makes, against whatever versions are installed, checked
// for the shapes polako parses (canary_shape_test.go). It needs the network,
// a Claude login and gh signed in, so like TestRefreshSnapshot it runs only
// with its flag: check.sh and CI never reach either tool through it.
//
// It reuses polako's own pieces wherever one exists — buildArgs for the
// claude flags, the source's own --json fields, prQuery for the stats query,
// observe for the fold — so it checks what polako sends, not a copy of it.
//
// The claude half also checks what keeps a shift on one plugin version (issue
// #1096): `plugin list --json` names the plugin's folder, and --plugin-dir
// loads it.
//
// Not covered: the gh api REST reads (issue comments, labels, milestones, merge settings),
// retire.go's and plandoclinks.go's GraphQL, and claude's auth status. #1013
// asked for the --json calls and stats' query.

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

var (
	canaryLive = flag.Bool("canary", false,
		"run the Claude CLI and gh and check the shapes polako parses (canary_live_test.go; needs both, signed in, and the network)")
	canarySkipClaude = flag.Bool("canary-skip-claude", false,
		"with -canary, check gh alone (canary.yml sets it when the repo has no Claude secret)")
	canarySave = flag.String("canary-save", "",
		"with -canary, also write each raw output into this directory, to read what moved or refresh testdata/canary")
)

// canaryPrompt asks for one tool call, so the stream carries a tool_use and
// its tool_result as well as the events every run has. The file's word is
// one the name doesn't give away, so the reply proves the Read ran.
const (
	canaryPrompt = "Use the Read tool on canary.txt in the current directory, then reply with its one word and nothing else."
	canaryWord   = "sparrow"
)

func TestCanary(t *testing.T) {
	t.Parallel()
	if !*canaryLive {
		t.Skip("run by hand or from canary.yml with -canary")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	// The outer t's, so the plugin is still on disk for the claude run.
	pluginConfig := t.TempDir()
	var plugin *pluginPin
	t.Run("plugin", func(t *testing.T) { plugin = canaryPlugin(ctx, t, pluginConfig) })
	t.Run("claude", func(t *testing.T) { canaryClaude(ctx, t, plugin) })
	t.Run("gh", func(t *testing.T) { canaryGH(ctx, t) })
}

// canaryPlugin installs the published plugin into configDir, a Claude config
// of its own, and checks a shift would find its folder there (pluginpin.go).
// It needs no login.
func canaryPlugin(ctx context.Context, t *testing.T, configDir string) *pluginPin {
	if *canarySkipClaude {
		t.Skip("-canary-skip-claude: gh alone is checked")
	}
	dir, env := t.TempDir(), []string{"CLAUDE_CONFIG_DIR=" + configDir}
	for _, args := range [][]string{
		{"plugin", "marketplace", "add", updateRepo},
		{"plugin", "install", pluginName + "@" + updateMarketplaceName},
	} {
		if _, err := captureAll(ctx, dir, env, nil, "claude", args...); err != nil {
			t.Fatalf("installing the plugin failed, so there's no installPath to check: %v", err)
		}
	}
	list, err := captureAll(ctx, dir, env, nil, "claude", "plugin", "list", "--json")
	canarySaveFile(t, "plugin-list.json", list)
	if err != nil {
		t.Fatalf("claude plugin list --json failed: %v", err)
	}
	p := installedCopy(list, pluginName)
	if p.Version == "" || p.ID == "" || p.Scope == "" || p.InstallPath == "" {
		t.Fatalf("claude plugin list --json lost a field polako reads: version %q, id %q, scope %q, installPath set: %v",
			p.Version, p.ID, p.Scope, p.InstallPath != "")
	}
	pin := newPluginPin(p)
	if pin == nil {
		t.Fatal("the installPath claude plugin list --json gives isn't a folder with a plugin manifest")
	}
	return pin
}

func canaryClaude(ctx context.Context, t *testing.T, plugin *pluginPin) {
	if *canarySkipClaude {
		t.Skip("-canary-skip-claude: no Claude secret, so gh alone is checked")
	}
	if plugin == nil {
		// The install failed and said so; this checkout still tests the flag.
		root, err := filepath.Abs(repoRoot())
		if err != nil {
			t.Fatal(err)
		}
		plugin = &pluginPin{dir: root}
	}
	// A temp dir, so the run loads no repo's CLAUDE.md and reads nothing real.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "canary.txt"), []byte(canaryWord+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config{permissionMode: "acceptEdits", model: "haiku", tools: "Read", plugin: plugin}
	args := append(buildArgs(cfg, canaryPrompt, ""), "--max-turns", "4")
	out, err := captureAll(ctx, dir, nil, nil, "claude", args...)
	canarySaveFile(t, "stream.jsonl", out)
	if err != nil {
		t.Fatalf("the claude run failed, so there's no stream to check: %v", err)
	}
	for _, p := range checkStream(out) {
		t.Error(p)
	}
	// polako's own fold over the same stream: a field that kept its shape but
	// lost its meaning shows here instead.
	rep := runReport{turns: -1}
	var commands []string
	for _, line := range bytes.Split(out, []byte("\n")) {
		if ev, ok := parseEvent(line); ok {
			rep.observe(ev)
			if ev.Type == "system" && ev.Subtype == "init" {
				commands = ev.SlashCommands
			}
		}
	}
	for want, ok := range map[string]bool{
		// Proves the flag only where polako isn't installed, as on CI.
		"--plugin-dir's own commands": slices.Contains(commands, defaultSkill),
		"an init event":               rep.started,
		"a result event":              rep.hasResult,
		"the model":                   rep.model != "",
		"the CLI version":             rep.claudeVer != "",
		"a session id":                rep.sessionID != "",
		"a cost":                      rep.costUSD > 0,
		"output tokens":               rep.usage.Out > 0,
		"a per-model breakdown":       len(rep.modelUsage) > 0,
		"a turn count":                rep.turns > 0,
		"a tool call":                 rep.toolUses > 0,
		"the file's word, replied":    strings.Contains(strings.ToLower(rep.lastResultText), canaryWord),
		"status ok":                   rep.status() == "ok",
		"its Read let through":        !rep.permissionRefused,
	} {
		if !ok {
			t.Errorf("polako's fold of the stream wanted %s and didn't get it", want)
		}
	}
	t.Logf("claude %s ran %s: %s, %d turns, %d tool calls", rep.claudeVer, rep.model, usd(rep.costUSD), rep.turns, rep.toolUses)
}

func canaryGH(ctx context.Context, t *testing.T) {
	fields, problems, err := polakoJSONFields(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
	root, err := filepath.Abs(repoRoot())
	if err != nil {
		t.Fatal(err)
	}
	run := func(file string, args ...string) []byte {
		t.Helper()
		out, err := captureAll(ctx, root, nil, nil, "gh", args...)
		canarySaveFile(t, file, out)
		if err != nil {
			t.Fatalf("gh failed: %v", err)
		}
		return out
	}
	reached := map[string]bool{} // "<cmd> <path>"
	ask := func(cmd string, extra ...string) []map[string]any {
		t.Helper()
		noun, verb, _ := strings.Cut(cmd, " ")
		raw, asked := canaryAskGH(ctx, t, root, append([]string{noun, verb}, extra...), fields[cmd])
		for _, f := range fields[cmd] {
			if !slices.Contains(asked, f) {
				for _, w := range ghFieldShapes[f] {
					reached[cmd+" "+w.path] = true // already an error, so not "unchecked" too
				}
			}
		}
		canarySaveFile(t, strings.Join(append([]string{noun, verb}, extra[:min(len(extra), 1)]...), "-")+".json", raw)
		var list []map[string]any
		if verb == "view" {
			list = []map[string]any{{}}
			canaryDecode(t, cmd, raw, &list[0])
		} else {
			canaryDecode(t, cmd, raw, &list)
		}
		if len(list) == 0 {
			t.Fatalf("gh %s listed nothing, so there's no shape to check", cmd)
		}
		for i, obj := range list {
			problems, hit := checkShapeReach(fmt.Sprintf("%s[%d]", cmd, i), obj, ghWants(asked))
			for _, p := range problems {
				t.Error(p)
			}
			for path := range hit {
				reached[cmd+" "+path] = true
			}
		}
		return list
	}
	repo := ask("repo view")[0]
	issues := ask("issue list", "--state", "all", "--limit", "5")
	ask("issue list", "--state", "closed", "--limit", "5") // closed by a PR, some of them
	ask("issue view", strconv.Itoa(canaryNumber(issues[0])))
	prs := ask("pr list", "--state", "all", "--limit", "20")
	ask("pr view", strconv.Itoa(canaryNumber(prs[0])))
	// The newest PR may have no reviews, comments or checks yet, and a path
	// into an empty list checks nothing. These have some.
	for _, search := range []string{"review:approved", "comments:>0", "status:failure"} {
		var found []map[string]any
		canaryDecode(t, "pr search", run("pr-search.json", "pr", "list", "--state", "all", "--search", search, "--limit", "1", "--json", "number"), &found)
		if len(found) > 0 {
			ask("pr view", strconv.Itoa(canaryNumber(found[0])))
		}
	}
	nameWithOwner, _ := repo["nameWithOwner"].(string)
	canaryStatsQuery(ctx, t, root, nameWithOwner, prs, run)
	// Data this repo lacks (a StatusContext, say) can't fail the canary, but
	// the log says it went unchecked rather than passing in silence.
	for _, cmd := range slices.Sorted(maps.Keys(fields)) {
		for _, w := range ghWants(fields[cmd]) {
			if !reached[cmd+" "+w.path] {
				t.Logf("gh %s: no %s in this repo's data, so it went unchecked", cmd, w.path)
			}
		}
	}
}

// canaryStatsQuery sends stats' own GraphQL query about the newest issue-N
// PR listed, checks the answer's shape, then reads it with polako's own ask.
func canaryStatsQuery(ctx context.Context, t *testing.T, root, repo string, prs []map[string]any,
	run func(string, ...string) []byte) {
	t.Helper()
	pr, n, head := 0, 0, ""
	for _, p := range prs {
		if fork, _ := p["isCrossRepository"].(bool); fork {
			continue // stats leaves it out, so it can't be the PR it finds
		}
		head, _ = p["headRefName"].(string)
		if rest, ok := strings.CutPrefix(head, "issue-"); ok {
			if v, err := strconv.Atoi(rest); err == nil {
				pr, n = canaryNumber(p), v
				break
			}
		}
	}
	if pr == 0 {
		t.Fatal("no issue-N PR among the newest 20 to send stats' query about")
	}
	is := &issueStats{key: issueKey{repo: repo, issue: n}, runs: []runRecord{{PR: pr}}}
	q := prQuery{repo: repo, issues: []*issueStats{is}, branches: []string{head}}
	var answer map[string]any
	canaryDecode(t, "the stats query", run("stats-query.json", q.args()...), &answer)
	for _, p := range checkShape("stats query", answer, statsQueryWants(pr, n)) {
		t.Error(p)
	}
	ans, _ := q.ask(ctx, config{ghBin: "gh", dir: root})
	if ans == nil || ans.byNumber[pr].Number != pr || ans.byBranch[head].Number != pr {
		t.Errorf("stats' own read of its query lost PR #%d (issue %d's branch %s): %+v", pr, n, head, ans)
	}
}

// ghUnknownField is gh's own refusal of a --json field it doesn't know.
var ghUnknownField = regexp.MustCompile(`Unknown JSON field: "([^"]+)"`)

// canaryAskGH runs one gh command with fields as its --json. Each field gh
// refuses is an error naming it, and the command runs again without it, so
// one moved field doesn't hide the shape of the rest. It returns the output
// and the fields it was asked with.
func canaryAskGH(ctx context.Context, t *testing.T, root string, args, fields []string) ([]byte, []string) {
	t.Helper()
	fields = slices.Clone(fields)
	for {
		out, err := captureAll(ctx, root, nil, nil, "gh", append(slices.Clone(args), "--json", strings.Join(fields, ","))...)
		if err == nil {
			return out, fields
		}
		m := ghUnknownField.FindStringSubmatch(err.Error())
		if m == nil || !slices.Contains(fields, m[1]) {
			t.Fatalf("gh %s failed: %v", strings.Join(args[:2], " "), err)
		}
		t.Errorf("gh %s doesn't know the --json field %s, which polako asks for", strings.Join(args[:2], " "), m[1])
		fields = slices.DeleteFunc(fields, func(f string) bool { return f == m[1] })
	}
}

func canaryNumber(obj map[string]any) int {
	n, _ := obj["number"].(float64)
	return int(n)
}

func canaryDecode(t *testing.T, what string, raw []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(raw, v); err != nil {
		t.Fatalf("%s: gh's output isn't the JSON shape polako decodes: %v", what, err)
	}
}

func canarySaveFile(t *testing.T, name string, raw []byte) {
	t.Helper()
	if *canarySave == "" {
		return
	}
	if err := os.MkdirAll(*canarySave, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(*canarySave, name), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}
