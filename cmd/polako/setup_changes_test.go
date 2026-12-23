package main

// -apply's own section (setupPrompt in setup_apply.go): its questions and
// results laid out like the report above them, the gate label found by its
// marker rather than asked for again, the Next line said once, and a note on
// where the answers are kept.

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// echoAnswers stands in for a person at a terminal: each Read hands the
// Scanner one line and echoes it to out, as a terminal echoes what's typed,
// so a test sees the transcript a person would. One line per Read keeps the
// echo in step with the questions: the Scanner reads again only when it has
// no line left.
type echoAnswers struct {
	lines []string
	out   io.Writer
}

func (e *echoAnswers) Read(p []byte) (int, error) {
	if len(e.lines) == 0 {
		return 0, io.EOF
	}
	line := e.lines[0] + "\n"
	e.lines = e.lines[1:]
	io.WriteString(e.out, line)
	return copy(p, line), nil
}

// publicSetupState is a public repo with polako's three required labels and
// nothing else: no gate label, no design label, no switches, auto-merge not
// allowed.
func publicSetupState() *ghState {
	return &ghState{Visibility: "PUBLIC", URL: "https://github.com/example/repo",
		Labels: []string{needsHumanLabel, proposedLabel, awaitingAnswerLabel}}
}

// The whole -apply section on a terminal, answered by a person: a heading,
// the hint on what Enter does, each question behind →, each result marked
// under it, the note on where switches live, and the Next line once, last.
func TestSetupApplyLaysOutTheChangesSection(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	cfg := setupCfg(t, publicSetupState(), checkout)
	cfg.env = append(cfg.env, gitIdentity...) // the setup PR's commit
	var out strings.Builder
	in := &echoAnswers{out: &out, lines: []string{
		"",  // gate label name: ready
		"",  // create it
		"n", // no design label
		"",  // claims: no
		"y", // the Dependabot pass
		"y", // auto-merge
		"y", // the health switch
		"",  // .gitignore
		"y", // CLAUDE.md
		"",  // scaffold: no
	}}
	if err := runSetupChecks(context.Background(), cfg, setupOptions{apply: true}, in, &out, report{tty: true}); err != nil {
		t.Fatalf("runSetupChecks: %v", err)
	}
	got := out.String()
	_, section, ok := strings.Cut(got, "\nChanges\n")
	if !ok {
		t.Fatalf("no Changes section:\n%s", got)
	}
	section, next, _ := strings.Cut(section, "\n→ Next: ")
	want := `  Enter takes the default: the capital letter in [Y/n].
  → This repo is public: name the label that lets polako work an issue [ready]
  → Create the "ready" label? [Y/n]
    ✓ Created "ready"
  → Create the "design" label? [Y/n] n
  → Will several people run polako here? Yes turns on claims. [y/N]
  → Let polako look after Dependabot PRs here? [Y/n] y
    ✓ Turned the Dependabot pass on (the "polako-dependabot" label)
  → Let GitHub auto-merge green minor and patch bumps? [y/N] y
    ✓ Turned auto-merge on (the "polako-automerge" label)
    ! example/repo doesn't allow auto-merge yet, so bumps still wait for you. Turn on "Allow auto-merge" at https://github.com/example/repo/settings
  → Once a polako release can, may shifts run health here on their own? [y/N] y
    ✓ Turned the health switch on (the "polako-health" label). No shift reads it yet
  → Propose the missing .gitignore lines in a PR? [Y/n]
  → Add the CLAUDE.md polako block to that PR? [Y/n] y
  → Add a starter docs/VISION.md and docs/designs/README.md to that PR? [y/N]
    ✓ Opened the setup PR for you to merge: https://example.invalid/pr/1

  Switches are labels on GitHub, not a file, so everyone who runs polako here shares them.
  See them at https://github.com/example/repo/labels. Deleting one turns it off.
`
	// A question leaves a blank after itself for the answer, which a file
	// can't hold at a line's end, so trailing blanks aren't what this pins.
	if got := trimLineEnds(section); got != want {
		t.Errorf("Changes section:\n%s\nwant:\n%s", got, want)
	}
	if n := strings.Count(got, "Next:"); n != 1 {
		t.Errorf("Next: printed %d times, want once, after the answers:\n%s", n, got)
	}
	if strings.Contains(next, "\n\n") || strings.TrimSpace(next) == "" {
		t.Errorf("Next line = %q, want one line, last", next)
	}
}

// Under -yes there are no questions to sit under, so each result lines up
// with the heading's rows, and the hint about Enter stays out.
func TestSetupApplyYesListsResultsOnly(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	st := publicSetupState()
	st.Issues = map[string]*fakeIssue{"7": {Open: true}}
	cfg := setupCfg(t, st, checkout)
	cfg.env = append(cfg.env, gitIdentity...)
	var out strings.Builder
	if err := runSetupChecks(context.Background(), cfg, setupOptions{apply: true, yes: true},
		strings.NewReader(""), &out, report{tty: true}); err != nil {
		t.Fatalf("runSetupChecks: %v", err)
	}
	got := out.String()
	for _, want := range []string{
		"\nChanges\n  ✓ Created \"ready\"\n  ✓ Created \"design\"\n",
		"  ✓ Turned the Dependabot pass on (the \"polako-dependabot\" label)\n",
		"  ✓ Opened the setup PR for you to merge: ",
		"\n  Switches are labels on GitHub",
		"→ Next: polako work -dir " + checkout + " -label ready -dry-run\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
	for _, unwanted := range []string{setupDefaultHint, "→ Create", "auto-merge on", healthLabel} {
		if strings.Contains(got, unwanted) {
			t.Errorf("-yes printed %q:\n%s", unwanted, got)
		}
	}
}

func trimLineEnds(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.Join(lines, "\n")
}

// A run with nothing to change prints no section at all, and no note: the
// report, then Next.
func TestSetupApplyWithNothingToDoPrintsNoSection(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	st := publicSetupState()
	st.Labels = append(st.Labels, "ready", designLabel, dependabotLabel, automergeLabel)
	st.LabelDescriptions = map[string]string{"ready": gateLabelDescription,
		dependabotLabel: dependabotLabelDescription, automergeLabel: automergeLabelDescription}
	if err := os.WriteFile(filepath.Join(checkout, ".gitignore"),
		[]byte(strings.Join(setupGitignoreLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeClaudeMdBlock(checkout); err != nil {
		t.Fatal(err)
	}
	if err := writeScaffold(checkout); err != nil {
		t.Fatal(err)
	}
	cfg := setupCfg(t, st, checkout)
	var out strings.Builder
	// -yes: claims' question defaults to no, so nothing is asked or changed.
	if err := runSetupChecks(context.Background(), cfg, setupOptions{apply: true, yes: true},
		strings.NewReader(""), &out, report{tty: true}); err != nil {
		t.Fatalf("runSetupChecks: %v", err)
	}
	if got := out.String(); strings.Contains(got, "Changes") || strings.Contains(got, "Switches are labels") {
		t.Errorf("a run with nothing to change printed a section:\n%s", got)
	}
}

// The point of the gate label's marker: a repo set up once isn't told it
// has no gate label every run after. setup finds it the way status does,
// checks it as a row, and names it in the last line, since `work` still
// needs -label.
func TestSetupFindsTheMarkedGateLabel(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	st := publicSetupState()
	st.Labels = append(st.Labels, "ready")
	st.LabelDescriptions = map[string]string{"ready": gateLabelDescription}
	cfg := setupCfg(t, st, checkout)

	cfg, rows, defs := readSetup(context.Background(), cfg, false)
	if cfg.label != "ready" {
		t.Errorf("cfg.label = %q, want the marked label", cfg.label)
	}
	repo := findSetupRow(t, rows, "gh repo view")
	if repo.warn || repo.detail != "PUBLIC — gated by the ready label" {
		t.Errorf("repo row = %+v, want plain ok naming the gate label", repo)
	}
	if r := findSetupRow(t, rows, "ready"); r.status != setupOK || !r.required {
		t.Errorf("ready row = %+v, want a required ok row", r)
	}
	if got := suggestedWorkLine(cfg); !strings.Contains(got, " -label ready ") {
		t.Errorf("work line = %q, want -label ready", got)
	}

	var out strings.Builder
	_, gate := applySetup(context.Background(), newSetupPrompt(strings.NewReader(""), &out, false), cfg, rows, defs)
	if gate != "" || strings.Contains(out.String(), "name the label") {
		t.Errorf("applySetup asked for a gate label the repo already has: %q", out.String())
	}
}

// Two marked labels: setup can't pick, so it names both and says how to
// choose, rather than guessing or claiming there is none.
func TestSetupNamesEveryMarkedGateLabel(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	st := publicSetupState()
	st.Labels = append(st.Labels, "ready", "go")
	st.LabelDescriptions = map[string]string{"ready": gateLabelDescription, "go": gateLabelDescription}
	cfg := setupCfg(t, st, checkout)

	cfg, rows, _ := readSetup(context.Background(), cfg, false)
	if cfg.label != "" {
		t.Errorf("cfg.label = %q, want none picked", cfg.label)
	}
	repo := findSetupRow(t, rows, "gh repo view")
	if !repo.warn || !strings.Contains(repo.detail, "(ready, go)") || !strings.Contains(repo.detail, "pass -label") {
		t.Errorf("repo row = %+v, want a warning naming both", repo)
	}
}

// The answer that makes a repo auto can't take effect while the repo
// doesn't allow auto-merge. The row would say so, but the row was printed
// before the question, so the result does.
func TestSetupApplyWarnsWhenTheRepoRefusesAutoMerge(t *testing.T) {
	t.Parallel()
	for _, allowed := range []bool{false, true} {
		_, checkout := upstream(t)
		st := publicSetupState()
		st.AutoMergeAllowed = allowed
		cfg := setupCfg(t, st, checkout)
		cfg, rows, _ := readSetup(context.Background(), cfg, false)
		var out strings.Builder
		applyDependabot(context.Background(), newSetupPrompt(strings.NewReader("y\ny\n"), &out, false), cfg, rows)
		warned := strings.Contains(out.String(), "doesn't allow auto-merge yet")
		if warned == allowed {
			t.Errorf("allowed=%v: warned=%v:\n%s", allowed, warned, out.String())
		}
	}
}

// Dependabot off reads like claims off: the same - , not a ✓.
func TestSetupMarksBothSwitchesOffTheSameWay(t *testing.T) {
	t.Parallel()
	for _, name := range []string{claimsRowName, dependabotRowName} {
		r := setupRow{name: name, status: setupOK, optional: true, detail: "off"}
		if got := setupMark(report{tty: true}, r); got != markAside {
			t.Errorf("%s off marked %q, want %q", name, got, markAside)
		}
	}
	warned := setupRow{name: dependabotRowName, status: setupOK, optional: true, detail: "off", warn: true}
	if got := setupMark(report{tty: true}, warned); got != markWarning {
		t.Errorf("an off row with a warning marked %q, want %q", got, markWarning)
	}
}

// -dir is left out of a suggestion when the bare command would find the
// same folder: run from it, with no POLAKO_DIR pointing elsewhere.
func TestSetupDirFlagLeavesOutTheFolderYouAreIn(t *testing.T) {
	t.Parallel()
	here, other := t.TempDir(), t.TempDir()
	for _, c := range []struct {
		dir, wd, env, want string
	}{
		{here, here, "", ""},
		{here, other, "", " -dir " + here},
		{here, here, other, " -dir " + here},
		{here, other, here, ""},
		{here, filepath.Dir(here), filepath.Base(here), ""},
	} {
		if got := dirFlagFrom(c.dir, c.wd, c.env); got != c.want {
			t.Errorf("dirFlagFrom(%q, wd %q, POLAKO_DIR %q) = %q, want %q", c.dir, c.wd, c.env, got, c.want)
		}
	}
}

// A dry-run suggestion says what the dry run is for, on a terminal only: a
// pipe keeps the one bare line scripts read.
func TestSetupNextSaysWhatADryRunDoes(t *testing.T) {
	t.Parallel()
	for next, want := range map[string]string{
		"polako work -label ready -dry-run":               "Drop -dry-run to start one.",
		"polako plan -design docs/VISION.md -dry-run":     "Drop -dry-run to file the issues.",
		"Next: fix the gh row, then rerun `polako setup`": "",
	} {
		if got := setupNextWhy(next); !strings.HasSuffix(got, want) || (want == "") != (got == "") {
			t.Errorf("setupNextWhy(%q) = %q, want it to end %q", next, got, want)
		}
	}
	var piped strings.Builder
	writeSetupNext(&piped, report{}, "polako work -dry-run")
	if piped.String() != "\npolako work -dry-run\n" {
		t.Errorf("piped Next = %q, want the bare line", piped.String())
	}
}

// With colour on, a question's → takes the commands' cyan and each result
// its mark's colour, as in the report; the hint is dim. The words stay
// uncoloured.
func TestSetupChangesSectionColours(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	p := newSetupPrompt(strings.NewReader("y\n"), &out, false)
	p.rpt = report{tty: true, style: styler{on: true}}
	p.ask(context.Background(), `Create the "ready" label?`, true)
	p.done(`Created "ready"`)
	p.warn("Could be better")
	p.fail("Could not")
	got := out.String()
	for _, want := range []string{
		"\x1b[1mChanges\x1b[0m\n",
		"\x1b[2m  " + setupDefaultHint + "\x1b[0m\n",
		"  \x1b[36m→\x1b[0m Create the \"ready\" label? [Y/n] ",
		"    \x1b[32m✓\x1b[0m Created \"ready\"\n",
		"    \x1b[33m!\x1b[0m Could be better\n",
		"    \x1b[31mX\x1b[0m Could not\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("section lacks %q:\n%q", want, got)
		}
	}
}
