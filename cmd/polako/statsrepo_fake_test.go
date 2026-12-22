package main

// The fake gh's half of the stats-repo lookup, and the harness its tests share.

import (
	"bytes"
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
