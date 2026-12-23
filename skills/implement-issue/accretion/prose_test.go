package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunProse(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "PR_BODY.md")
	body := "## Summary\n\nIt simply works for you.\n\n```\nnot counted — at all\n```\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	const hit = "line 3: \"simply\" is filler; cut it, or say what it stands for: \"It simply works for you.\"\n"
	for _, tc := range []struct {
		limit int
		over  bool
		want  string
	}{
		{6, false, "6 words, within the limit of 6\n" + hit}, // a hit alone isn't over
		{5, true, "6 words, 1 over the limit of 5\n" + hit},
	} {
		var out strings.Builder
		over, err := runProse(&out, path, tc.limit)
		if err != nil {
			t.Fatal(err)
		}
		if over != tc.over || out.String() != tc.want {
			t.Errorf("limit %d: over = %v, output:\n%s\nwant over = %v, output:\n%s", tc.limit, over, out.String(), tc.over, tc.want)
		}
	}
}

func TestRunProseSaysWhatToFix(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		path  string
		limit int
		want  string
	}{
		{"x.md", 0, "pass -max 200"},
		{filepath.Join(t.TempDir(), "gone.md"), 200, "-prose takes an absolute path"},
	} {
		if _, err := runProse(&strings.Builder{}, tc.path, tc.limit); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("runProse(%q, %d) = %v, want an error saying %q", tc.path, tc.limit, err, tc.want)
		}
	}
}
