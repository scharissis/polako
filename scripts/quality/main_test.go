package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/scharissis/polako/internal/quality"
)

// The counting is internal/quality's, tested there; this is the tables.
func TestText(t *testing.T) {
	r := quality.Report{
		Ref:    "0123456789abcdef",
		Months: []quality.Row{{Period: "2026-01", PRs: 4, FixPRs: 2, Traced: 2, FixFix: 1, Old7: 2, Fixed7: 1}},
		All:    quality.Row{Period: "all", PRs: 4, FixPRs: 2, Traced: 2, FixFix: 1, Old7: 2, Fixed7: 1},
		Hotspots: []quality.Hotspot{
			{File: "app.go", PRs: 4, Fixes: 3, FixedBy: []int{2, 3, 9}},
		},
	}
	var out bytes.Buffer
	printReport(&out, r)
	for _, want := range []string{"quality: 0123456", "2026-01", "1/2 50%", "app.go", "3 of 4 PRs"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}

func TestReadingTable(t *testing.T) {
	feb := quality.Load{Period: "2026-02", Commit: "0123456789abcdef", Code: 12,
		Agent: quality.Text{Files: 1, Words: 111, Long: 2}, Docs: quality.Text{Files: 1}, Skills: quality.Text{Files: 3, Words: 40, Long: 1}}
	last := feb
	last.Period = "last"
	var out bytes.Buffer
	printReading(&out, quality.Reading{
		Months: []quality.Load{{Period: "2026-01", Commit: "fedcba9876543210", Code: 3}, feb},
		Last:   last,
	})
	var rows []string
	for _, ln := range strings.Split(out.String(), "\n") {
		rows = append(rows, strings.Join(strings.Fields(ln), " "))
	}
	got := strings.Join(rows, "\n")
	// A group with no file reads "-"; one whose file is empty reads 0.
	want := "month agent file long docs long skills long code lines\n" +
		"2026-01 - - - - - - 3\n" +
		"2026-02 111 2 0 0 40 1 12\n" +
		"0123456 111 2 0 0 40 1 12\n"
	if !strings.Contains(got, want) {
		t.Errorf("table:\n%s\nwant in it:\n%s", got, want)
	}
}

// One real run each way: the text ends in the second table, and -json keeps
// every key it had beside the new one.
func TestRunPrintsReading(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_COMMITTER_DATE", "2026-01-15T12:00:00Z")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("three short words\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"add", "-A"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "init"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "docs: more (#1)"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v\n%s", args, err, out)
		}
	}

	var out bytes.Buffer
	if err := run([]string{"-repo", dir}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "how much there is to read") {
		t.Errorf("no second table:\n%s", out.String())
	}

	out.Reset()
	if err := run([]string{"-repo", dir, "-json"}, &out); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Ref     string          `json:"ref"`
		All     quality.Row     `json:"all"`
		Reading quality.Reading `json:"reading"`
	}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.All.PRs != 1 || doc.Reading.Last.Commit != doc.Ref || doc.Reading.Last.Agent.Words != 3 || len(doc.Reading.Months) != 1 {
		t.Errorf("-json = %s", out.String())
	}
}

func TestBadSince(t *testing.T) {
	err := run([]string{"-since", "yesterday"}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "-since wants a date") {
		t.Errorf("run -since yesterday: err = %v, want the date hint", err)
	}
}
