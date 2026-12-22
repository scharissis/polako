package main

// The fake gh's half of the stats-repo lookup, and the harness its tests share.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// answerStatsRepoQuery answers resolveStatsRepo's query the way GitHub does:
// a repo it can't find is null beside a NOT_FOUND, over which gh exits 1 with
// the body still on stdout.
func answerStatsRepoQuery(st *ghState, args []string) (out string, changed bool, code int) {
	if st.StatsRepoHangs {
		time.Sleep(5 * time.Second)
	}
	vars := map[string]string{}
	for i, a := range args {
		if a == "-f" && i+1 < len(args) {
			k, v, _ := strings.Cut(args[i+1], "=")
			vars[k] = v
		}
	}
	owner, wrap := vars["owner"], `{"data":{"repository":%s}%s}`
	if strings.Contains(vars["query"], "viewer") {
		owner, wrap = viewerLogin(st), `{"data":{"viewer":{"login":"`+viewerLogin(st)+`","repository":%s}}%s}`
	}
	repo := owner + "/" + vars["name"]
	visibility, ok := st.StatsRepos[repo]
	if !ok {
		fmt.Fprintf(os.Stderr, "gh: Could not resolve to a Repository with the name '%s'.\n", repo)
		return fmt.Sprintf(wrap, "null", `,"errors":[{"type":"NOT_FOUND"}]`), false, 1
	}
	return fmt.Sprintf(wrap, fmt.Sprintf(`{"nameWithOwner":%q,"visibility":%q}`, repo, visibility), ""), false, 0
}

// statsPut is one upload the fake GitHub took.
type statsPut struct {
	Path    string `json:"path"`
	SHA     string `json:"sha"` // as sent: empty on a create
	Content string `json:"content"`
}

// statsContentsPath is the stats repo file a contents call names, as
// repos/<repo>/contents/<file>.jsonl; empty for any other contents call.
func statsContentsPath(args []string) string {
	for _, a := range args {
		if strings.Contains(a, "/contents/") && strings.HasSuffix(a, ".jsonl") {
			return a
		}
	}
	return ""
}

// answerStatsPut is the contents API's PUT: 422 for a file that exists with no
// sha sent, 409 for a sha that isn't the file's, else the new blob's sha. The
// body has to come in on stdin.
func answerStatsPut(st *ghState, args []string) (out string, changed bool, code int) {
	if st.StatsPutHangs {
		time.Sleep(5 * time.Second)
	}
	fail := func(msg string) (string, bool, int) {
		fmt.Fprintln(os.Stderr, "gh: "+msg)
		return "", false, 1
	}
	if !strings.Contains(strings.Join(args, " "), "--input - --jq .content.sha") {
		return fail("fake gh: a stats PUT takes --input - --jq .content.sha")
	}
	var body struct {
		Message, SHA string
		Content      []byte
	}
	if err := json.NewDecoder(os.Stdin).Decode(&body); err != nil || body.Message == "" {
		return fail(fmt.Sprintf("Invalid request (%v) (HTTP 400)", err))
	}
	path := statsContentsPath(args)
	switch have := st.StatsFiles[path]; {
	case have != "" && body.SHA == "":
		return fail(`Invalid request. "sha" wasn't supplied. (HTTP 422)`)
	case have != body.SHA:
		return fail(path + " does not match " + body.SHA + " (HTTP 409)")
	}
	st.StatsPuts = append(st.StatsPuts, statsPut{path, body.SHA, string(body.Content)})
	if st.StatsFiles == nil {
		st.StatsFiles = map[string]string{}
	}
	st.StatsFiles[path] = fmt.Sprintf("blob%d", len(st.StatsPuts))
	return st.StatsFiles[path] + "\n", true, 0
}

// answerStatsSHA is the read after a 409.
func answerStatsSHA(st *ghState, args []string) (out string, changed bool, code int) {
	sha := st.StatsFiles[statsContentsPath(args)]
	if sha == "" {
		fmt.Fprintln(os.Stderr, "gh: Not Found (HTTP 404)")
		return "", false, 1
	}
	return sha + "\n", false, 0
}

// answerStatsTarball is stats' download. What GitHub answers for a repo with
// no commit isn't known; any failure will do, since readStatsRepo asks isEmpty.
func answerStatsTarball(st *ghState) (out string, changed bool, code int) {
	if st.StatsTarballHangs {
		time.Sleep(5 * time.Second)
	}
	if st.StatsTarball == nil {
		fmt.Fprintln(os.Stderr, "gh: HTTP 404")
		return "", false, 1
	}
	return string(st.StatsTarball), false, 0
}

// statsRepoCfg is a config on a fake gh holding st, with its narration and
// its gh calls captured.
func statsRepoCfg(t *testing.T, st *ghState) (cfg config, log *bytes.Buffer, calls func() []string) {
	t.Helper()
	cfg = ghStateCfg(t, st)
	log = captureLog(t)
	cfg.ui = testUI(t)
	ghLog := filepath.Join(t.TempDir(), "gh.log")
	setFakeEnv(&cfg, fakeGhLogEnv, ghLog)
	return cfg, log, func() []string { return statsRepoCalls(t, ghLog) }
}

// statsRepoCalls is each stats-repo lookup a gh log holds.
func statsRepoCalls(t *testing.T, ghLog string) []string {
	t.Helper()
	b, err := os.ReadFile(ghLog)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var got []string
	for line := range strings.Lines(string(b)) {
		if strings.Contains(line, "nameWithOwner visibility") {
			got = append(got, line)
		}
	}
	return got
}
