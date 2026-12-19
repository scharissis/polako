package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A brief that is the path of a file is the operator forgetting $(cat …):
// refused with that hint, for -brief and a bare idea, a quoted `~` included,
// and never read. A one-word brief that names no file still files.
func TestDesignRefusesABriefThatIsAFilePath(t *testing.T) {
	home := homeDir(t)
	file := filepath.Join(home, "brief.txt")
	spaced := filepath.Join(home, "My Notes.txt")
	for _, f := range []string{file, spaced} {
		if err := os.WriteFile(f, []byte("a dating app for horses"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"-brief", file},
		{"-brief", "~/brief.txt"},
		{"-brief", spaced},
		{"-brief", "~/breif.txt"},               // a typo: nothing there, still a path
		{"-brief", filepath.Join(home, "gone")}, // moved away
		{"-brief", "./notes.md"},
		{file},
		{"~/brief.txt"},
	} {
		_, _, err := parseDesignFlags(append(args, "-metrics", "off", "-log", "off"), io.Discard)
		if err == nil || !strings.Contains(err.Error(), `polako design -brief "$(cat `) {
			t.Errorf("parseDesignFlags(%q) = %v, want the $(cat …) refusal", args, err)
		}
	}
	for _, brief := range []string{"dependabot", "and/or", "/ for search, like vim"} {
		_, opt, err := parseDesignFlags([]string{"-brief", brief, "-metrics", "off", "-log", "off"}, io.Discard)
		if err != nil || opt.brief != brief {
			t.Errorf("-brief %q: err %v, brief %q — want it filed as is", brief, err, opt.brief)
		}
	}
}

// The title call restates the brief; it must not invent a request (#904).
func TestBriefTitlePromptForbidsAddedIntent(t *testing.T) {
	t.Parallel()
	for _, want := range []string{
		"Only restate what the request says",
		"Never add a goal, topic or reason it does not name",
		"say so in the summary instead of guessing",
	} {
		if !strings.Contains(briefTitlePrompt, want) {
			t.Errorf("briefTitlePrompt is missing %q", want)
		}
	}
}
