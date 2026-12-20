package main

import (
	"strings"
	"testing"
)

// Two repos, each with an issue #1, so a key that dropped the repo would
// merge them. b/b costs more and sorts first; a/a's issue #1 merged.
const fixtureRepos = `{"v":1,"kind":"run","ts":"2026-09-01T09:00:00Z","repo":"a/a","issue":1,"reason":"implement","status":"ok","cost_usd":1}
{"v":1,"kind":"run","ts":"2026-09-02T09:00:00Z","repo":"a/a","issue":1,"reason":"remediate","status":"ok","cost_usd":0.5}
{"v":1,"kind":"issue","ts":"2026-09-02T10:00:00Z","repo":"a/a","issue":1,"outcome":"merged"}
{"v":1,"kind":"run","ts":"2026-09-03T09:00:00Z","repo":"b/b","issue":1,"reason":"implement","status":"ok","cost_usd":4}
{"v":1,"kind":"run","ts":"2026-09-04T09:00:00Z","repo":"b/b","issue":2,"reason":"implement","status":"ok","cost_usd":2}
`

func TestStatsByRepoText(t *testing.T) {
	t.Parallel()
	out := stats(t, "-metrics", writeRecords(t, fixtureRepos), "-by", byRepo)
	want := `By repo
  Repo  Issues  Merged  Runs   Cost  $/merged  Tokens
  b/b        2       0     2  $6.00         —       0
  a/a        1       1     2  $1.50     $1.50       0
`
	if !hasLine(out, want) {
		t.Errorf("-by repo table differs\n--- got ---\n%s\n--- want ---\n%s", out, want)
	}
	if strings.Contains(out, "more than one repo") {
		t.Errorf("-by repo printed a spanning footnote:\n%s", out)
	}
}

func TestStatsByRepoInJSONAndHTML(t *testing.T) {
	t.Parallel()
	dir := writeRecords(t, fixtureRepos)
	var doc statsDoc
	mustUnmarshal(t, stats(t, "-metrics", dir, "-json", "-by", byRepo), &doc)
	if doc.By == nil || doc.By.Kind != byRepo {
		t.Fatalf("by = %+v, want kind %q", doc.By, byRepo)
	}
	var names []string
	for _, g := range doc.By.Groups {
		names = append(names, g.Name)
	}
	if got, want := strings.Join(names, " "), "b/b a/a"; got != want {
		t.Errorf("group order = %q, want %q", got, want)
	}
	if doc.By.Spanning != 0 {
		t.Errorf("spanning = %d, want 0", doc.By.Spanning)
	}

	page := htmlReportOf(t, dir, "-by", byRepo)
	for _, want := range []string{"By repo", "b/b", "a/a"} {
		if !strings.Contains(page, want) {
			t.Errorf("-html -by repo page lacks %q", want)
		}
	}
	if strings.Contains(page, "more than one repo") {
		t.Error("-html -by repo page has a spanning footnote")
	}
}
