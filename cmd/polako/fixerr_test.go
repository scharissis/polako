package main

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// sentenceCase reports whether a headline reads as a sentence: a capital
// first letter, and no later word capitalised like a title ("Public Repo").
// A word with a capital past its first letter (GitHub) or none lowercase
// (PATH) is a name, not title case.
func sentenceCase(s string) bool {
	words := strings.Fields(s)
	if len(words) == 0 {
		return false
	}
	first, _ := utf8.DecodeRuneInString(words[0])
	if !unicode.IsUpper(first) {
		return false
	}
	for _, w := range words[1:] {
		r, size := utf8.DecodeRuneInString(w)
		if !unicode.IsUpper(r) {
			continue
		}
		rest := w[size:]
		if rest != "" && strings.ToLower(rest) == rest && strings.IndexFunc(rest, unicode.IsLetter) >= 0 {
			return false
		}
	}
	return !strings.HasSuffix(s, ".")
}

// refusalCase is one converted refusal: the error, and the exact sentence it
// printed before it had a block (issue #930). prefix marks a plain whose
// tail is git's own words, which vary by git version.
type refusalCase struct {
	name   string
	err    error
	plain  string
	prefix bool
}

// refusalCases builds every converted refusal from its real constructor.
func refusalCases(t *testing.T) []refusalCase {
	t.Helper()
	ctx := context.Background()

	skewCfg := config{skill: pluginName + ":implement-issue", pluginVersion: "0.1.0"}
	envCfg := fakeClaudeConfig(t, "stream")
	setFakeEnv(&envCfg, effortEnv, "max")
	envCfg.effort = "low"

	_, lookErr := exec.LookPath("definitely-not-a-program-on-this-machine")
	notFound := errors.New(`exec: "claude": executable file not found in $PATH`)

	_, checkout := upstream(t)
	ghErr := errors.New("HTTP 401: Bad credentials\n(https://api.github.com/graphql)\nTry authenticating with: gh auth login")

	noRepo := t.TempDir()
	notClone := t.TempDir()

	return []refusalCase{
		{name: "public repo", err: queueGate("PUBLIC", "", false, "ready"),
			plain: "this repository is public, so anyone who can open an issue can queue work for an unattended agent. " +
				"Pass -label ready to work only issues a maintainer labelled (see docs/security.md), " +
				"or -ungated to work every open issue anyway"},
		{name: "missing gate label", err: labelGate("typo", false),
			plain: `this repository has no "typo" label — -label only scopes the queue to issues that carry it, ` +
				"and one the repository doesn't have scopes it to nothing. Create it (`gh label create typo`, or " +
				"`polako setup -apply -label typo`) or point -label at a label that exists"},
		{name: "versions apart", err: versionSkewGate("0.2.0", skewCfg),
			plain: "the installed polako plugin (0.1.0) is behind this binary (0.2.0) — they are meant to ship " +
				"together, and a shift on a stale skill is not only a branch-naming risk: it is the shift #239 ran, " +
				"missing the polling floor (#217), the review-gate resume point (#216) and the diff-scaled review " +
				"level (#225), and spending well more per issue for it. Pass -ignore-skew to run anyway, or run `polako update`"},
		{name: "gh not signed in", err: repoViewError(ctx, config{dir: checkout}, ghErr, ""),
			plain: "gh isn't logged in, or GitHub refused its token — run `gh auth login`, then rerun — gh said: " + ghErr.Error()},
		{name: "-dir not a repo", err: checkoutError(ctx, config{dir: noRepo}),
			plain: "-dir " + noRepo + " isn't a git repo yet — run `git init`, commit, then " +
				"`gh repo create <name> --private --source . --push` and `git remote set-head origin -a`; " +
				"or point -dir at a checkout — the error was: ", prefix: true},
		{name: "-dir not a clone", err: checkoutError(ctx, config{dir: notClone, repo: "o/r"}),
			plain:  "-dir " + notClone + " isn't a checkout of o/r — run `gh repo clone o/r` and point -dir at it — the error was: ",
			prefix: true},
		{name: "claude not found", err: missingBinError("claude", true, notFound),
			plain: `"claude" not found on PATH: ` + notFound.Error()},
		{name: "queue held", err: &queueOverlap{holder: "pid 42 on host"},
			plain: "another polako work shift (pid 42 on host) is already working this queue in this checkout, and two " +
				"shifts on one queue pick the same issue — stop that shift, or give this one a -label disjoint from it"},
		{name: "effort env wins", err: effortFlagGate(ctx, envCfg),
			plain: "-effort low is set, but " + effortEnv + "=max is exported and the CLI lets it win over --effort — " +
				"unset " + effortEnv + ", or drop it"},
		{name: "plugin missing", err: skillMissingError(errNoWork, "polako:nope"),
			plain: errNoWork.Error() + ` — check that -skill "polako:nope" names a skill this installation has; ` +
				"plugin skills are namespaced <plugin>:<skill>"},
		{name: "-notify missing", err: checkNotifyCommand("definitely-not-a-program-on-this-machine --loud"),
			plain: `-notify names "definitely-not-a-program-on-this-machine", which is not on PATH (` + lookErr.Error() +
				") — fix the command or drop the flag; note that it is run directly rather than through a shell, " +
				"so a pipeline or a $VARIABLE has to live in a script"},
		{name: "unknown verb", err: verbError([]string{"wrk"}), plain: `unknown verb "wrk"`},
		{name: "needs a verb", err: verbError([]string{"-label", "ready"}),
			plain: "polako needs a verb before any flags — did you mean `polako work -label ready`?"},
	}
}

// renderRefusal is what refuse prints for err, piped and on a TTY.
func renderRefusal(err error, tty bool) string {
	var buf bytes.Buffer
	u := &ui{terminal: &buf, stamp: stampOff, tty: tty, style: styler{on: tty}}
	u.refuse("Stopping", err)
	return buf.String()
}

// Piped, each refusal prints exactly what it always did; on a TTY it gets
// the block — headline under the red mark, each command cyan, no prefix.
func TestRefusalsRenderBothWays(t *testing.T) {
	t.Parallel()
	for _, c := range refusalCases(t) {
		if c.err == nil {
			t.Errorf("%s: constructor returned nil", c.name)
			continue
		}
		if c.prefix {
			if !strings.HasPrefix(c.err.Error(), c.plain) {
				t.Errorf("%s: Error() = %q, want it to start %q", c.name, c.err.Error(), c.plain)
			}
		} else if c.err.Error() != c.plain {
			t.Errorf("%s: Error() = %q, want today's text %q", c.name, c.err.Error(), c.plain)
		}
		if got, want := renderRefusal(c.err, false), "Stopping: "+c.err.Error()+"\n"; got != want {
			t.Errorf("%s: piped = %q, want %q", c.name, got, want)
		}
		fe, ok := asRefusal(c.err)
		if !ok {
			t.Errorf("%s: no fixError in the chain", c.name)
			continue
		}
		tty := renderRefusal(c.err, true)
		if !strings.HasPrefix(tty, "\x1b[31m"+markError+"\x1b[0m "+fe.headline+"\n") {
			t.Errorf("%s: TTY block should open with the marked headline, got %q", c.name, tty)
		}
		if strings.Contains(tty, "Stopping:") {
			t.Errorf("%s: TTY block should drop the prefix, got %q", c.name, tty)
		}
		for _, f := range fe.fixes {
			if !strings.Contains(tty, "\x1b[36m"+f.cmd+"\x1b[0m") {
				t.Errorf("%s: TTY block should show %q in cyan, got %q", c.name, f.cmd, tty)
			}
		}
	}
}

// A headline is sentence case and short, and every fix has words and a
// command — the shape the block promises an operator.
func TestRefusalShape(t *testing.T) {
	t.Parallel()
	for _, c := range refusalCases(t) {
		fe, ok := asRefusal(c.err)
		if !ok {
			continue // TestRefusalsRenderBothWays reports it
		}
		if !sentenceCase(fe.headline) {
			t.Errorf("%s: headline %q isn't sentence case", c.name, fe.headline)
		}
		if n := utf8.RuneCountInString(fe.headline); n >= 70 {
			t.Errorf("%s: headline %q is %d characters, want under 70", c.name, fe.headline, n)
		}
		if len(fe.fixes) == 0 {
			t.Errorf("%s: no fixes", c.name)
		}
		for _, f := range fe.fixes {
			if strings.TrimSpace(f.say) == "" || strings.TrimSpace(f.cmd) == "" {
				t.Errorf("%s: fix %+v needs both words and a command", c.name, f)
			}
		}
	}
}

func TestSentenceCase(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]bool{
		"Refusing to work a public repo's whole queue": true,
		"Not signed in to GitHub":                      true,
		"Can't find claude on PATH":                    true,
		"refusing to work":                             false,
		"Refusing To Work":                             false,
		"Ends with a period.":                          false,
		"":                                             false,
	} {
		if got := sentenceCase(s); got != want {
			t.Errorf("sentenceCase(%q) = %v, want %v", s, got, want)
		}
	}
}

// A gh error behind a refusal shows its first line on a TTY and stays whole
// piped; the shift log keeps the plain line either way.
func TestRefusalCauseAndShiftLog(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	ghErr := errors.New("HTTP 401: Bad credentials\nsecond line of gh's error")
	err := repoViewError(context.Background(), config{dir: checkout}, ghErr, "")

	if piped := renderRefusal(err, false); !strings.Contains(piped, "second line") {
		t.Errorf("piped output should keep gh's whole error, got %q", piped)
	}
	var term, file bytes.Buffer
	u := &ui{terminal: &term, file: &file, stamp: stampOff, tty: true, style: styler{on: true}}
	u.refuse("Stopping", err)
	if !strings.Contains(term.String(), "gh said: HTTP 401: Bad credentials") || strings.Contains(term.String(), "second line") {
		t.Errorf("TTY block should carry only gh's first line, got %q", term.String())
	}
	if !strings.HasSuffix(file.String(), "Stopping: "+err.Error()+"\n") {
		t.Errorf("shift log = %q, want the plain line", file.String())
	}
}

// The caller's hint (status & co's "-repo owner/name") reaches the TTY block
// too, not only the plain line.
func TestRefusalKeepsTheCallersHint(t *testing.T) {
	t.Parallel()
	err := gapError(setupCheckoutGap(context.Background(), config{dir: t.TempDir()}, true), "; or name one with -repo owner/name")
	if tty := renderRefusal(err, true); !strings.Contains(tty, "Or name one with -repo owner/name.") {
		t.Errorf("TTY block should keep the hint, got %q", tty)
	}
}

// A marked label with a space pastes back as one argument.
func TestPublicRepoFixQuotesTheLabel(t *testing.T) {
	t.Parallel()
	fe, _ := asRefusal(queueGate("PUBLIC", "", false, "good first issue"))
	if got, want := fe.fixes[0].cmd, "polako work -label 'good first issue'"; got != want {
		t.Errorf("fix = %q, want %q", got, want)
	}
}

// An error with no fixError in it reads the way it always has, TTY or not.
func TestRefusePlainErrorOnATTY(t *testing.T) {
	t.Parallel()
	if got := renderRefusal(errors.New("boom"), true); !strings.Contains(got, "Stopping: boom") {
		t.Errorf("a plain error on a TTY = %q, want today's line", got)
	}
}

// The verb errors print through writeRefusal: piped, today's sentence.
func TestWriteRefusal(t *testing.T) {
	t.Parallel()
	var piped, tty bytes.Buffer
	e := verbError([]string{"wrk"})
	writeRefusal(&piped, false, e)
	if piped.String() != "unknown verb \"wrk\"\n" {
		t.Errorf("piped = %q", piped.String())
	}
	writeRefusal(&tty, true, e)
	if !strings.Contains(tty.String(), `Unknown verb "wrk"`) || !strings.Contains(tty.String(), "polako help") {
		t.Errorf("TTY = %q, want the headline and the help command", tty.String())
	}
}

// A CLI with no --effort, kept out of the table because it spawns the fake
// CLI.
func TestEffortHelpRefusalRendersBothWays(t *testing.T) {
	t.Parallel()
	cfg := fakeClaudeConfig(t, "stream")
	setFakeEnv(&cfg, fakeEffortHelpEnv, "0")
	cfg.effort = "medium"
	err := effortFlagGate(context.Background(), cfg)
	want := "-effort medium is set, but claude (2.1.99) does not list --effort in `claude --help` — " +
		"update the CLI, or drop it"
	if err == nil || err.Error() != want {
		t.Fatalf("Error() = %v, want today's text %q", err, want)
	}
	if got := renderRefusal(err, false); got != "Stopping: "+want+"\n" {
		t.Errorf("piped = %q", got)
	}
	fe, _ := asRefusal(err)
	if !sentenceCase(fe.headline) || len(fe.headline) >= 70 {
		t.Errorf("headline %q breaks the shape", fe.headline)
	}
	if tty := renderRefusal(err, true); !strings.Contains(tty, fe.headline) || !strings.Contains(tty, "\x1b[36mclaude update\x1b[0m") {
		t.Errorf("TTY = %q, want the headline and claude update in cyan", tty)
	}
}

// A design run's skew refusal names design, not work, in its fix.
func TestSkewFixNamesTheVerb(t *testing.T) {
	t.Parallel()
	err := versionSkewGate("0.2.0", config{skill: pluginName + ":design-plan", pluginVersion: "0.1.0", verb: designVerb})
	fe, ok := asRefusal(err)
	if !ok || fe.fixes[1].cmd != "polako design -ignore-skew" {
		t.Errorf("skew fix = %+v, want polako design -ignore-skew", fe)
	}
}
