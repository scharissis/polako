package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// designTestConfig is drainConfig pinned the way designConfig pins it, so
// processIssue runs as a design run against the fake CLIs.
func designTestConfig(t *testing.T, mode string, st *ghState) (config, string) {
	t.Helper()
	cfg, path := drainConfig(t, mode, st)
	cfg.skill = defaultDesignSkill
	cfg.verb = designVerb
	cfg.visualEvidence = true
	return cfg, path
}

func TestVerbUsageListsDesign(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	verbUsage(&b)
	if !strings.Contains(b.String(), "\n  design ") {
		t.Errorf("verbUsage does not list `design`:\n%s", b.String())
	}
}

// design takes work's per-issue flags and its own two, and nothing that
// belongs to a queue, a session or the size/remediation policy.
func TestDesignRegistersOnlyPerIssueFlags(t *testing.T) {
	t.Parallel()
	var cfg config
	var opt designOptions
	var local localFlags
	fs := designFlagSet(io.Discard, &cfg, &opt, &local)

	for name, def := range map[string]string{
		"skill": defaultDesignSkill, "tools": designTools, "model": "opus",
		"issue": "0", "brief": "", "refresh": "", "wait": "false", "max-issue-time": defaultMaxIssueTime.String(),
	} {
		f := fs.Lookup(name)
		if f == nil {
			t.Errorf("-%s is not registered", name)
			continue
		}
		if f.DefValue != def {
			t.Errorf("-%s defaults to %q, want %q", name, f.DefValue, def)
		}
	}
	for _, name := range []string{"dir", "claude", "branch-prefix", "add-tools", "permission-mode", "effort",
		"poll", "retries", "retry-wait", "stall", "heartbeat", "max-cost", "notify", "remote", "run-tag",
		"post-summary", "metrics", "log", "verbose", "ignore-skew", "dry-run"} {
		if fs.Lookup(name) == nil {
			t.Errorf("-%s is not registered", name)
		}
	}
	for _, name := range []string{"label", "ungated", "skip", "once", "strict-order", "max-session-cost",
		"max-session-usage", "max-week-usage", "visual-evidence", "effort-by-size", "model-by-size",
		"remediation-model", "remediation-effort"} {
		if fs.Lookup(name) != nil {
			t.Errorf("-%s is registered, but it is a queue, session or policy flag design has no use for", name)
		}
	}
	for _, grant := range []string{"Bash(gh issue list:*)", "Bash(gh search issues:*)"} {
		if !strings.HasPrefix(designTools, defaultTools+",") || !strings.Contains(designTools, grant) {
			t.Errorf("designTools should be defaultTools plus %s: %s", grant, designTools)
		}
	}
}

func TestDesignConfigPinsVerbEvidenceAndWait(t *testing.T) {
	t.Parallel()
	for _, wait := range []bool{false, true} {
		args := []string{"-issue", "7", "-metrics", "off", "-log", "off"}
		if wait {
			args = append(args, "-wait")
		}
		cfg, opt, err := parseDesignFlags(args, io.Discard)
		if err != nil {
			t.Fatalf("parseDesignFlags(%v): %v", args, err)
		}
		if opt.issue != 7 || cfg.verb != designVerb || !cfg.visualEvidence || cfg.strictOrder != wait {
			t.Errorf("wait=%v: issue %d, verb %q, visualEvidence %v, strictOrder %v", wait,
				opt.issue, cfg.verb, cfg.visualEvidence, cfg.strictOrder)
		}
		if cfg.ghBin != "gh" || cfg.shiftID == "" || !filepath.IsAbs(cfg.dir) {
			t.Errorf("designConfig did not pin what parseFlags pins: ghBin %q, shiftID %q, dir %q",
				cfg.ghBin, cfg.shiftID, cfg.dir)
		}
	}

	for _, bad := range [][]string{
		{},               // neither -issue nor -brief
		{"-issue", "0"},  // not an issue
		{"-brief", "  "}, // not a brief
		{"-issue", "7", "-brief", "a dating app for horses"},
		{"-brief", strings.Repeat("x ", planBriefMax)}, // an issue's worth, not a brief's
		{"-issue", "7", "extra"},                       // stray argument beside -issue
		{"-issue", "7", "-label", "x"},                 // a queue flag
		{"-issue", "7", "-effort", "ultracode"},
	} {
		if _, _, err := parseDesignFlags(bad, io.Discard); err == nil {
			t.Errorf("parseDesignFlags(%v) accepted it", bad)
		}
	}
	_, _, err := parseDesignFlags([]string{"-brief", strings.Repeat("x ", planBriefMax), "-metrics", "off", "-log", "off"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "put it in an issue") {
		t.Errorf("an over-long -brief = %v, want a refusal saying to put it in an issue", err)
	}
	_, opt, err := parseDesignFlags([]string{"-brief", "  a dating app for horses \n", "-metrics", "off", "-log", "off"}, io.Discard)
	if err != nil || opt.issue != 0 || opt.brief != "a dating app for horses" {
		t.Errorf("-brief alone: err %v, issue %d, brief %q", err, opt.issue, opt.brief)
	}
	for _, name := range []string{"issue", "brief"} {
		if !envExempt[name] {
			t.Errorf("POLAKO_%s would pick the request for a bare `polako design` — -%s must be in envExempt",
				strings.ToUpper(name), name)
		}
	}
	if _, _, err := parseDesignFlags([]string{"-h"}, io.Discard); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("-h = %v, want flag.ErrHelp", err)
	}
}

// After a merge, the hand-off names the doc the PR added, so the next command
// pastes as is; with nothing to read it falls back to pointing at status.
func TestDesignHandOffNamesTheDoc(t *testing.T) {
	t.Parallel()
	for name, files := range map[string][]string{
		"named":    {designsReadmePath, "docs/designs/done/old.md", "docs/designs/dependabot.md"},
		"fallback": nil,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			buf := captureLog(t)
			cfg, _ := designTestConfig(t, "design", &ghState{
				Issues: map[string]*fakeIssue{"1": {Open: false, Labels: []string{designLabel}}},
				PRs:    map[string]*fakePR{"issue-1": {Number: 42, State: "MERGED", Files: files}},
			})
			designHandOff(context.Background(), cfg, 1, &issueState{})
			want := "Issue #1: PR #42 merged — next: `polako plan -design docs/designs/dependabot.md` proposes its tickets"
			if files == nil {
				want = "`polako plan -design <that doc>` proposes its tickets"
			}
			if !strings.Contains(buf.String(), want) {
				t.Errorf("log is missing %q\ngot:\n%s", want, buf.String())
			}
		})
	}
}

// A bare quoted idea is -brief, with flags on either side of it.
func TestDesignTakesABareIdea(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"  a dating app for horses \n", "-metrics", "off", "-log", "off"},
		{"-metrics", "off", "a dating app for horses", "-log", "off"},
		{"-metrics", "off", "-log", "off", "a dating app for horses"},
	} {
		_, opt, err := parseDesignFlags(args, io.Discard)
		if err != nil || opt.issue != 0 || opt.brief != "a dating app for horses" {
			t.Errorf("parseDesignFlags(%q): err %v, issue %d, brief %q", args, err, opt.issue, opt.brief)
		}
	}
	for args, want := range map[string][]string{
		"one pair of quotes":   {"a", "dating", "app"},
		"mutually exclusive":   {"-issue", "7", "an idea"},
		"mutually exclusive ":  {"an idea", "-brief", "another"},
		"mutually exclusive  ": {"an idea", "-issue", "7"},
	} {
		_, _, err := parseDesignFlags(want, io.Discard)
		if err == nil || !strings.Contains(err.Error(), strings.TrimSpace(args)) {
			t.Errorf("parseDesignFlags(%q) = %v, want a refusal saying %q", want, err, strings.TrimSpace(args))
		}
	}
	if _, _, err := parseDesignFlags([]string{"an idea", "-h"}, io.Discard); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("an idea then -h = %v, want flag.ErrHelp", err)
	}
	_, _, err := parseDesignFlags([]string{strings.Repeat("x ", planBriefMax), "-metrics", "off", "-log", "off"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "put it in an issue") {
		t.Errorf("an over-long bare idea = %v, want the -brief length refusal", err)
	}
}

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

// Flags typed with no verb get a hint that names a command which parses:
// the verb that has the flag, with the arguments quoted to paste back.
func TestVerbHintNamesAVerbThatTakesTheFlag(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"-design", "add dependabot support? it'd help"},
			"`polako design 'add dependabot support? it'\\''d help'`"},
		{[]string{"-design", "docs/VISION.md", "-yes"}, "`polako plan -design docs/VISION.md -yes`"},
		{[]string{"--design=docs/designs/x.md"}, "`polako plan --design=docs/designs/x.md`"},
		{[]string{"-brief", "a horse app"},
			"`polako design 'a horse app'` (a design doc) or `polako plan -brief 'a horse app'` (issues)"},
		{[]string{"-label", "ready", "-once"}, "`polako work -label ready -once`"},
		{[]string{"-yes"}, "which verb takes -yes"},
		{[]string{"-design"}, "which verb takes -design"},
	} {
		got := verbHint(c.args)
		if !strings.Contains(got, c.want) {
			t.Errorf("verbHint(%q) = %q, want it to contain %q", c.args, got, c.want)
		}
		if strings.Contains(got, "polako work") && c.args[0] != "-label" {
			t.Errorf("verbHint(%q) = %q suggests work, which has no such flag", c.args, got)
		}
	}
}

// The startup recap names nothing a design run doesn't do.
func TestDesignPairsDropWhatOneIssueDoesNot(t *testing.T) {
	t.Parallel()
	cfg := config{shiftID: "s1", rec: newRecorder(t.TempDir()), notifyCmd: "tell-me", strictOrder: true}
	rows := map[string]string{}
	for _, p := range designPairs(cfg) {
		rows[p[0]] = p[1]
	}
	for _, gone := range []string{"Epics", "Shift"} {
		if _, ok := rows[gone]; ok {
			t.Errorf("design's recap has a %q row: %v", gone, rows)
		}
	}
	if rows["Model"] == "" || rows["Run data"] == "" {
		t.Errorf("design's recap lost the model or run data row: %v", rows)
	}
	if strings.Contains(rows["Notify"], "backlog") {
		t.Errorf("notify row promises a backlog event: %q", rows["Notify"])
	}
	if rows["Wait"] == "" {
		t.Errorf("-wait on, but no wait row: %v", rows)
	}
}

// Each refusal names the move that fixes it, and none writes the design label.
func TestDesignPreflightRefusesWithTheRemedy(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	for name, tc := range map[string]struct {
		issue fakeIssue
		want  string
	}{
		"closed":      {fakeIssue{Open: false}, "reopen it"},
		"container":   {fakeIssue{Open: true, SubIssues: 2}, "a design request has no sub-issues"},
		"needs-human": {fakeIssue{Open: true, Labels: []string{needsHumanLabel}}, "polako unpark -apply 1"},
		"proposed":    {fakeIssue{Open: true, Labels: []string{proposedLabel}}, "drop proposed first"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			is := tc.issue
			cfg, path := designTestConfig(t, "design", &ghState{Issues: map[string]*fakeIssue{"1": &is}})
			cfg.dir = checkout
			_, err := designPreflight(context.Background(), &cfg, designOptions{issue: 1})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("designPreflight = %v, want a refusal saying %q", err, tc.want)
			}
			st := finalGhState(t, path)
			if slices.Contains(st.Issues["1"].Labels, designLabel) {
				t.Error("a refused issue was labelled design anyway")
			}
			if len(st.Labels) != 0 {
				t.Errorf("a refusal declared labels on the repo: %v", st.Labels)
			}
		})
	}
}

// An unlabelled issue whose branch already has a PR is work's, and a design
// run must not take that PR over. A labelled one's PR is a design run's own.
func TestDesignPreflightRefusesAWorkPR(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	for name, labels := range map[string][]string{"unlabelled": nil, "labelled": {designLabel}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			captureLog(t)
			cfg, path := designTestConfig(t, "design", &ghState{
				Issues: map[string]*fakeIssue{"1": {Open: true, Labels: labels}},
				PRs:    map[string]*fakePR{"issue-1": {Number: 40, State: "OPEN"}},
			})
			cfg.dir = checkout
			_, err := designPreflight(context.Background(), &cfg, designOptions{issue: 1})
			if labels == nil {
				if err == nil || !strings.Contains(err.Error(), "PR #40") {
					t.Fatalf("designPreflight = %v, want a refusal naming PR #40", err)
				}
				if st := finalGhState(t, path); len(st.Labels) != 0 || len(st.Issues["1"].Labels) != 0 {
					t.Errorf("refusal wrote labels: repo %v, issue %v", st.Labels, st.Issues["1"].Labels)
				}
			} else if err != nil {
				t.Fatalf("designPreflight refused a design issue's own PR: %v", err)
			}
		})
	}
}

// Naming an issue is the human act; preflight labels it so work stays off it,
// and declares both labels a run can write. A dry run does neither.
func TestDesignPreflightLabelsAnUnlabelledIssue(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	for name, dry := range map[string]bool{"real": false, "dry-run": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			buf := captureLog(t)
			cfg, path := designTestConfig(t, "design", &ghState{Issues: map[string]*fakeIssue{"1": {Open: true}}})
			cfg.dir = checkout
			cfg.dryRun = dry
			if _, err := designPreflight(context.Background(), &cfg, designOptions{issue: 1}); err != nil {
				t.Fatalf("designPreflight: %v", err)
			}
			st := finalGhState(t, path)
			labelled := slices.Contains(st.Issues["1"].Labels, designLabel)
			declared := slices.Contains(st.Labels, designLabel) && slices.Contains(st.Labels, awaitingAnswerLabel)
			if labelled == dry || declared == dry {
				t.Errorf("issue labels %v, repo labels %v", st.Issues["1"].Labels, st.Labels)
			}
			want := `added the "design" label`
			if dry {
				want = "a real run would add it"
			}
			if !strings.Contains(buf.String(), want) {
				t.Errorf("log is missing %q\ngot:\n%s", want, buf.String())
			}
		})
	}
}

func TestDesignRunsALabelledIssueToMerge(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := designTestConfig(t, "design", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true, Labels: []string{designLabel}}},
		Labels: []string{designLabel, awaitingAnswerLabel},
	})
	metrics := t.TempDir()
	cfg.rec = newRecorder(metrics)
	cfg.shiftID = "shift-design"
	args := watchClaudeArgs(t, &cfg)

	if err := designRun(context.Background(), cfg, 1); err != nil {
		t.Fatalf("designRun: %v", err)
	}
	if finalGhState(t, path).Issues["1"].Open {
		t.Error("issue 1 is still open after its PR merged")
	}
	if got := args(); len(got) != 1 {
		t.Errorf("claude ran %d times, want once: %v", len(got), got)
	}
	kinds := map[string]bool{}
	for _, line := range readRecords(t, metrics, cfg.repo) {
		var rec struct {
			Kind string `json:"kind"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("record is not JSON: %v\n%s", err, line)
		}
		kinds[rec.Kind] = true
	}
	if !kinds["design-run"] || !kinds["design-issue"] || kinds["run"] || kinds["issue"] {
		t.Errorf("record kinds = %v, want design-run and design-issue only", kinds)
	}
	out := buf.String()
	for _, want := range []string{
		"Could not sweep finished worktrees", // the sweep ran (against a non-checkout)
		"Issue #1: PR #42 merged",
		"polako plan -design",
		"Summary: 1 issue merged, 0 issues parked, $0.50 spent",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
}

// -brief files exactly one issue — open, labelled `design` and nothing else,
// the brief plus the trailer as its body — and then works it to merge the
// way -issue does. The repository starts with no labels at all, so the create
// goes through fileDesignIssue's declare-and-retry. The run data carries the
// number and never the brief's text.
func TestDesignBriefFilesOneIssueAndWorksIt(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	_, checkout := upstream(t)
	cfg, path := designTestConfig(t, "design", &ghState{})
	cfg.dir = checkout
	metrics := t.TempDir()
	cfg.rec = newRecorder(metrics)
	const brief = "a dating app for horses, with a paddock-side pickup flow"

	if err := runDesign(context.Background(), cfg, designOptions{brief: brief}, io.Discard); err != nil {
		t.Fatalf("runDesign -brief: %v", err)
	}
	st := finalGhState(t, path)
	if len(st.Issues) != 1 {
		t.Fatalf("issues after the run = %d, want exactly the one -brief filed: %v", len(st.Issues), st.Issues)
	}
	is := st.Issues["1"]
	if is == nil {
		t.Fatalf("no issue #1 filed: %v", st.Issues)
	}
	if !slices.Equal(is.Labels, []string{designLabel}) {
		t.Errorf("filed issue labels = %v, want exactly [%s] — never proposed", is.Labels, designLabel)
	}
	if want := "design: a dating app for horses, with a paddock-side"; is.Title != want {
		t.Errorf("filed issue title = %q, want %q", is.Title, want)
	}
	if !strings.HasPrefix(is.Body, brief) || !strings.HasSuffix(is.Body, designTrailer) {
		t.Errorf("filed issue body = %q, want the brief then the trailer %q", is.Body, designTrailer)
	}
	if is.Open {
		t.Error("the filed issue is still open after its PR merged")
	}
	for _, line := range readRecords(t, metrics, cfg.repo) {
		if strings.Contains(line, "horses") {
			t.Errorf("a run-data record carries the brief's text:\n%s", line)
		}
		if !strings.Contains(line, `"issue":1`) && strings.Contains(line, `"kind":"design-issue"`) {
			t.Errorf("the design-issue record does not name the filed issue:\n%s", line)
		}
	}
	out := buf.String()
	for _, want := range []string{
		"Filed issue #1 for the brief, labelled design",
		"Issue #1: PR #42 merged",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
}

// With a usable reply from the titling call, the issue is filed under the
// model's title, the summary on top and the brief verbatim below it.
func TestDesignBriefFilesUnderTheModelsTitle(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, path := designTestConfig(t, "design", &ghState{})
	setFakeEnv(&cfg, fakeTitleEnv, "ok")
	const brief = "should we build a dating app for horses?\nmaybe with a paddock-side pickup flow"
	n, err := fileDesignIssue(context.Background(), cfg, brief)
	if err != nil {
		t.Fatalf("fileDesignIssue: %v", err)
	}
	is := finalGhState(t, path).Issues[strconv.Itoa(n)]
	if is == nil {
		t.Fatalf("no issue #%d filed", n)
	}
	if want := "design: Horse dating app"; is.Title != want {
		t.Errorf("title = %q, want %q", is.Title, want)
	}
	want := "A dating app for horses. Owners meet at the paddock.\n\n**The request, as typed:**\n\n" +
		"> should we build a dating app for horses?\n> maybe with a paddock-side pickup flow\n\n" + designTrailer
	if is.Body != want {
		t.Errorf("body = %q\nwant   %q", is.Body, want)
	}
}

// A reply that isn't a short title and a summary is no reply: the brief is
// filed the old way, and the verb carries on.
func TestDesignBriefFallsBackOnABadTitle(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"", "long", "prose"} {
		buf := captureLog(t)
		cfg, path := designTestConfig(t, "design", &ghState{})
		if mode != "" {
			setFakeEnv(&cfg, fakeTitleEnv, mode)
		}
		const brief = "a dating app for horses, with a paddock-side pickup flow"
		n, err := fileDesignIssue(context.Background(), cfg, brief)
		if err != nil {
			t.Fatalf("%q: fileDesignIssue: %v", mode, err)
		}
		is := finalGhState(t, path).Issues[strconv.Itoa(n)]
		if is == nil || is.Title != "design: a dating app for horses, with a paddock-side" || is.Body != brief+"\n\n"+designTrailer {
			t.Errorf("%q: filed %+v, want the brief's opening words and the brief as the body", mode, is)
		}
		if !strings.Contains(buf.String(), "filing it under its opening words") {
			t.Errorf("%q: no log line saying the titling failed:\n%s", mode, buf.String())
		}
	}
}

func TestParseBriefSummaryShapes(t *testing.T) {
	t.Parallel()
	for reply, ok := range map[string]bool{
		`{"title":"Horse app","summary":"Two lines."}`:              true,
		`{"title":"design: Horse app","summary":"Two lines."}`:      true,
		"```json\n{\"title\":\"Horse app\",\"summary\":\"x\"}\n```": true,
		`{"title":"","summary":"x"}`:                                false,
		`{"title":"a\nb","summary":"x"}`:                            false,
		`{"title":"Horse app","summary":""}`:                        false,
		`no json here`:                                              false,
	} {
		s, got := parseBriefSummary(reply)
		if got != ok {
			t.Errorf("parseBriefSummary(%q) ok = %v, want %v", reply, got, ok)
		}
		if got && strings.HasPrefix(s.Title, "design:") {
			t.Errorf("parseBriefSummary(%q) kept the design: prefix: %q", reply, s.Title)
		}
	}
}

// A dry run from a brief says what it would file and files nothing: no
// issue, no label, no claude run.
func TestDesignBriefDryRunFilesNothing(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	_, checkout := upstream(t)
	cfg, path := designTestConfig(t, "design", &ghState{})
	cfg.dir = checkout
	cfg.dryRun = true
	ghLog := filepath.Join(t.TempDir(), "gh.log")
	setFakeEnv(&cfg, fakeGhLogEnv, ghLog)
	args := watchClaudeArgs(t, &cfg)

	var out bytes.Buffer
	if err := runDesign(context.Background(), cfg, designOptions{brief: "a dating app for horses"}, &out); err != nil {
		t.Fatalf("runDesign -brief -dry-run: %v", err)
	}
	if want := `or else "design: a dating app for horses"`; !strings.Contains(buf.String(), want) {
		t.Errorf("log is missing %q\ngot:\n%s", want, buf.String())
	}
	if out.Len() != 0 {
		t.Errorf("a brief dry run printed an invocation with no issue to name: %q", out.String())
	}
	st := finalGhState(t, path)
	if len(st.Issues) != 0 || len(st.Labels) != 0 {
		t.Errorf("dry run wrote to GitHub: issues %v, labels %v", st.Issues, st.Labels)
	}
	b, err := os.ReadFile(ghLog)
	if err != nil {
		t.Fatal(err)
	}
	for _, write := range []string{"issue create", "label create", "issue edit"} {
		if strings.Contains(string(b), write) {
			t.Errorf("dry run made a %q call:\n%s", write, b)
		}
	}
	for _, a := range args() {
		if strings.Contains(a, "design-plan") {
			t.Errorf("dry run started a claude run: %s", a)
		}
	}
}

// Restart safety: a PR already on the branch means the skill never runs.
func TestDesignWithAnOpenPRSkipsTheClaudeRun(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, path := designTestConfig(t, "design", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true, Labels: []string{designLabel}}},
		PRs:    map[string]*fakePR{"issue-1": {Number: 42, State: "OPEN", Mergeable: "MERGEABLE", MergeOnRead: 1}},
	})
	args := watchClaudeArgs(t, &cfg)

	if err := designRun(context.Background(), cfg, 1); err != nil {
		t.Fatalf("designRun: %v", err)
	}
	if got := args(); len(got) != 0 {
		t.Errorf("claude ran with a PR already open: %v", got)
	}
	if finalGhState(t, path).Issues["1"].Open {
		t.Error("issue 1 is still open after its PR merged")
	}
}

// A question ends the verb cleanly: exit 0, the label left up for a human,
// one notification, and the exact rerun line.
func TestDesignExitsZeroOnAQuestion(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := designTestConfig(t, "designasks", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true, Labels: []string{designLabel}}},
		Labels: []string{designLabel, awaitingAnswerLabel},
	})
	told := notifyLog(t, &cfg)

	if err := designRun(context.Background(), cfg, 1); err != nil {
		t.Fatalf("designRun: %v", err)
	}
	if got := finalGhState(t, path).Issues["1"].Labels; !slices.Contains(got, awaitingAnswerLabel) {
		t.Errorf("issue 1 labels = %v, want the question left flagged", got)
	}
	if got := told(); len(got) != 1 || !strings.Contains(got[0], notifyPrefix+"EVENT="+notifyAwaiting) {
		t.Errorf("notifications = %v, want exactly one %s", got, notifyAwaiting)
	}
	out := buf.String()
	for _, want := range []string{
		"Your turn: answer the question on #1 — the next polako work shift picks it up, or rerun polako design -issue 1",
		"1 issue awaiting an answer",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
}

// -wait is the opt-in: the same question is waited out in one process, and
// the rerun it dispatches ships.
func TestDesignWaitRunsToMergeInOneProcess(t *testing.T) {
	t.Parallel()
	captureLog(t)
	cfg, path := designTestConfig(t, "designasks", &ghState{
		Issues: map[string]*fakeIssue{"1": {Open: true, Labels: []string{designLabel}}},
		Labels: []string{designLabel, awaitingAnswerLabel},
	})
	cfg.strictOrder = true // what -wait sets

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := designRun(ctx, cfg, 1); err != nil {
		t.Fatalf("designRun: %v", err)
	}
	is := finalGhState(t, path).Issues["1"]
	if is.Open || slices.Contains(is.Labels, awaitingAnswerLabel) {
		t.Errorf("issue 1 open=%v labels=%v, want it merged and the flag cleared", is.Open, is.Labels)
	}
}

func TestDesignDryRunWritesNothing(t *testing.T) {
	t.Parallel()
	captureLog(t)
	_, checkout := upstream(t)
	cfg, _ := designTestConfig(t, "design", &ghState{Issues: map[string]*fakeIssue{"1": {Open: true}}})
	cfg.dir = checkout
	cfg.dryRun = true
	ghLog := filepath.Join(t.TempDir(), "gh.log")
	setFakeEnv(&cfg, fakeGhLogEnv, ghLog)
	args := watchClaudeArgs(t, &cfg)

	var out bytes.Buffer
	if err := runDesign(context.Background(), cfg, designOptions{issue: 1}, &out); err != nil {
		t.Fatalf("runDesign -dry-run: %v", err)
	}
	if !strings.Contains(out.String(), "'/polako:design-plan 1'") {
		t.Errorf("dry run printed %q, want the design-plan invocation", out.String())
	}
	b, err := os.ReadFile(ghLog)
	if err != nil {
		t.Fatal(err)
	}
	for _, write := range []string{"label create", "issue edit", "issue comment", "issue close"} {
		if strings.Contains(string(b), write) {
			t.Errorf("dry run made a %q call:\n%s", write, b)
		}
	}
	for _, a := range args() {
		if strings.Contains(a, "design-plan") {
			t.Errorf("dry run started a claude run: %s", a)
		}
	}
}

// A gh that stops answering is fatal, and a fatal exit tells the operator.
func TestDesignFatalFiresStopped(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _ := designTestConfig(t, "design", &ghState{
		Issues:    map[string]*fakeIssue{"1": {Open: true, Labels: []string{designLabel}}},
		FailReads: map[string]int{"pr list": 100},
	})
	told := notifyLog(t, &cfg)

	if err := designRun(context.Background(), cfg, 1); err == nil {
		t.Fatal("designRun succeeded with gh unable to answer")
	}
	if got := told(); len(got) != 1 || !strings.Contains(got[0], notifyPrefix+"EVENT="+notifyStopped) {
		t.Errorf("notifications = %v, want exactly one %s", got, notifyStopped)
	}
	// Unfinished is not an outcome: no summary calls it merged.
	if strings.Contains(buf.String(), "summary:") {
		t.Errorf("a fatal exit printed a summary\ngot:\n%s", buf.String())
	}
}
