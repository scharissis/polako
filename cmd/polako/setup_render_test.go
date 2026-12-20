package main

import (
	"strings"
	"testing"
)

// A fresh repo: the binaries are there, the labels and files aren't. Built
// by hand, the way readSetup leaves them, so the layout is pinned without a
// fake gh behind it.
var freshSetupRows = []setupRow{
	{name: "claude", status: setupOK, required: true},
	{name: "gh", status: setupOK, required: true},
	{name: "gh repo view", status: setupOK, required: true, detail: "PRIVATE"},
	{name: "plugin", status: setupOK, required: true, detail: "0.51.0"},
	{name: ".gitignore", status: setupMissing,
		detail: "missing /.worktrees/ — `polako setup -apply` proposes it through a PR"},
	{name: "sub-issue support", status: setupUnknown, detail: "the repository could not be read"},
	{name: visionMdPath, status: setupMissing, optional: true,
		detail: "missing docs/VISION.md — " + visionScaffoldable},
	{name: claimsRowName, status: setupOK, optional: true, detail: claimsOffDetail},
	{name: needsHumanLabel, status: setupMissing, required: true, isLabel: true,
		detail: `gh label create needs-human --color D93F0B --description "polako parked this issue for a human"`},
	{name: designLabel, status: setupMissing, isLabel: true, detail: "gh label create design"},
}

const freshNext = "Next: fix the needs-human row, then rerun `polako setup -dir /x`"

func TestSetupChecklistOnAFreshRepo(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	renderSetup(&out, report{tty: true}, config{repo: "example/repo"}, freshSetupRows, freshNext)
	want := `example/repo

Required
  ✓ claude
  ✓ gh
  ✓ gh repo view  PRIVATE
  ✓ Plugin  0.51.0
  X needs-human label
    gh label create needs-human --color D93F0B --description "polako parked this issue for a human"

Recommended
  ! .gitignore
    Missing /.worktrees/ — ` + "`polako setup -apply`" + ` proposes it through a PR
  ! Sub-issue support
    The repository could not be read
  ! design label
    gh label create design

Optional
  - docs/VISION.md
    Missing docs/VISION.md — ` + "`polako setup -apply`" + ` can scaffold them
  - Claims  Off

→ Next: fix the needs-human row, then rerun ` + "`polako setup -dir /x`" + `
`
	if got := out.String(); got != want {
		t.Errorf("checklist:\n%s\nwant:\n%s", got, want)
	}
}

func TestSetupChecklistOnAReadyRepo(t *testing.T) {
	t.Parallel()
	rows := []setupRow{
		{name: "claude", status: setupOK, required: true},
		{name: "origin/HEAD", status: setupOK, required: true},
		{name: "branch protection", status: setupOK},
		{name: claimsRowName, status: setupOK, optional: true, detail: "on"},
		{name: needsHumanLabel, status: setupOK, required: true, isLabel: true},
	}
	var out strings.Builder
	renderSetup(&out, report{tty: true}, config{repo: "example/repo"}, rows, "polako work -dir /x -dry-run")
	want := `example/repo

Required
  ✓ claude
  ✓ origin/HEAD
  ✓ needs-human label

Recommended
  ✓ Branch protection

Optional
  ✓ Claims  On

→ Next: polako work -dir /x -dry-run
  Shows which issue a shift would start on, and runs nothing. Drop -dry-run to start one.
`
	if got := out.String(); got != want {
		t.Errorf("checklist:\n%s\nwant:\n%s", got, want)
	}
}

// An ok row that still needs acting on — the public-repo gate, an unmarked
// gate label, claims off with a hint — is marked ! with its detail in full,
// never ✓ or a dimmed - .
func TestSetupChecklistMarksOkRowsThatWarn(t *testing.T) {
	t.Parallel()
	rows := []setupRow{
		{name: "gh repo view", status: setupOK, required: true, warn: true, detail: "PUBLIC — pass -label"},
		{name: claimsRowName, status: setupOK, optional: true, warn: true,
			detail: claimsOffDetail + " — turn on claims with `polako setup -apply`"},
	}
	var out strings.Builder
	rpt := report{tty: true, style: styler{on: true}}
	renderSetup(&out, rpt, config{repo: "example/repo"}, rows, "polako work -dir /x -dry-run")
	got := out.String()
	for _, want := range []string{
		"\x1b[33m!\x1b[0m gh repo view\n    PUBLIC — pass -label\n",
		"\x1b[33m!\x1b[0m Claims\n    Off — turn on claims with \x1b[36mpolako setup -apply\x1b[0m\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("checklist lacks %q:\n%q", want, got)
		}
	}
}

// With colour on, the marks take their colours and every command is cyan:
// a whole-command fix, a backticked span, and the next line.
func TestSetupChecklistColoursCommands(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	rpt := report{tty: true, style: styler{on: true}}
	renderSetup(&out, rpt, config{repo: "example/repo"}, freshSetupRows, freshNext)
	got := out.String()
	for _, want := range []string{
		"\x1b[31mX\x1b[0m needs-human label",
		"\x1b[36mgh label create design\x1b[0m",
		"Missing /.worktrees/ — \x1b[36mpolako setup -apply\x1b[0m proposes",
		"\x1b[36m→\x1b[0m Next: fix the needs-human row, then rerun \x1b[36mpolako setup -dir /x\x1b[0m",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("checklist lacks %q:\n%q", want, got)
		}
	}
}

// A pipe keeps its table; only the words go to sentence case. Status words
// and label names stay as they are, since scripts grep them.
func TestSetupPipedTable(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	renderSetup(&out, report{}, config{repo: "example/repo"}, freshSetupRows, freshNext)
	want := `example/repo

setup
  check              status         detail
  claude             ok
  gh                 ok
  gh repo view       ok             PRIVATE
  Plugin             ok             0.51.0
  .gitignore         missing        Missing /.worktrees/ — ` + "`polako setup -apply`" + ` proposes it through a PR
  Sub-issue support  couldn't tell  The repository could not be read
  docs/VISION.md     missing        Missing docs/VISION.md — ` + "`polako setup -apply`" + ` can scaffold them
  Claims             ok             Off
  needs-human        missing        gh label create needs-human --color D93F0B --description "polako parked this issue for a human"
  design             missing        gh label create design

Next: fix the needs-human row, then rerun ` + "`polako setup -dir /x`" + `
`
	// printTable pads every cell, the last one too; trailing blanks aren't
	// what this pins.
	lines := strings.Split(out.String(), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	if got := strings.Join(lines, "\n"); got != want {
		t.Errorf("table:\n%s\nwant:\n%s", got, want)
	}
}

// A login is a name: sentence case would misspell it.
func TestSetupKeepsALoginAsIs(t *testing.T) {
	t.Parallel()
	rows := []setupRow{{name: "can assign issues", status: setupOK, required: true, detail: "octocat", detailAsIs: true}}
	for _, rpt := range []report{{}, {tty: true}} {
		var out strings.Builder
		renderSetup(&out, rpt, config{repo: "example/repo"}, rows, "polako work -dir /x -dry-run")
		if got := out.String(); !strings.Contains(got, "octocat") || strings.Contains(got, "Octocat") {
			t.Errorf("tty=%v: login recased:\n%s", rpt.tty, got)
		}
	}
}

func TestCapitalFirst(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"issues enabled":           "Issues enabled",
		"sub-issue support":        "Sub-issue support",
		"gh label create x":        "gh label create x",
		"origin/HEAD":              "origin/HEAD",
		".gitignore":               ".gitignore",
		"-dir /x isn't a git repo": "-dir /x isn't a git repo",
		`"gh" not found on PATH`:   `"gh" not found on PATH`,
		"PUBLIC — anyone":          "PUBLIC — anyone",
		"":                         "",
	} {
		if got := capitalFirst(in); got != want {
			t.Errorf("capitalFirst(%q) = %q, want %q", in, got, want)
		}
	}
}

// An ok row's note is dim, but a command in it is still cyan, its
// backticks gone, like every other command in the report.
func TestSetupChecklistColoursACommandInANote(t *testing.T) {
	t.Parallel()
	rows := []setupRow{{name: visionMdPath, status: setupOK, optional: true,
		detail: "no docs/designs/README.md — `polako setup -apply` can scaffold it"}}
	var out strings.Builder
	renderSetup(&out, report{tty: true, style: styler{on: true}}, config{repo: "example/repo"}, rows, "")
	want := "    \x1b[2mNo docs/designs/README.md — \x1b[0m\x1b[36mpolako setup -apply\x1b[0m\x1b[2m can scaffold it\x1b[0m\n"
	if got := out.String(); !strings.Contains(got, want) {
		t.Errorf("note = %q, want %q", got, want)
	}
}
