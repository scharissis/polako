package main

// Ctrl+C at a question (issue #1139): the read is blocked on a terminal that
// never answers, and the cancelled context has to end the command anyway.

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// ctrlCReader is a terminal whose operator types answers, then presses Ctrl+C
// at the next question: that read cancels the context and stays blocked, as a
// real one does.
type ctrlCReader struct {
	answers io.Reader
	cancel  context.CancelFunc
	release chan struct{}
}

func (r *ctrlCReader) Read(p []byte) (int, error) {
	if n, _ := r.answers.Read(p); n > 0 {
		return n, nil
	}
	r.cancel()
	<-r.release
	return 0, io.EOF
}

// interruptAfter runs verb on a ctrlCReader and wants the cancellation back.
func interruptAfter(t *testing.T, answers string, verb func(ctx context.Context, in io.Reader) error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	in := &ctrlCReader{answers: strings.NewReader(answers), cancel: cancel, release: make(chan struct{})}
	t.Cleanup(func() { cancel(); close(in.release) })
	done := make(chan error, 1)
	go func() { done <- verb(ctx, in) }()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled, which endReport calls an interrupt", err)
		}
	case <-ctx.Done():
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v, want context.Canceled, which endReport calls an interrupt", err)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("still waiting for an answer 20s after Ctrl+C")
		}
	}
}

// endsAtQuestion wants out to stop at question, then a newline, so the
// interrupted line doesn't land on the end of the question.
func endsAtQuestion(t *testing.T, out, question string) {
	t.Helper()
	if !strings.HasSuffix(out, question+" \n") {
		t.Errorf("output should end at %q and a new line:\n%s", question, out)
	}
}

func TestPlanCtrlCAtAQuestion(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ answers, question string }{
		"the guesses":       {"", "ID=#N points it at #N]"},
		"the guesses again": {"what\n", "ID=#N points it at #N]"},
		"the changes":       {"y\n", "Make these changes? [y/N]"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newReconPlanRig(t)
			opt := planOptions{intakeOptions: intakeOptions{maxIssues: defaultMaxIssues}, design: r.design}
			var out strings.Builder
			interruptAfter(t, tc.answers, func(ctx context.Context, in io.Reader) error {
				return planReconcile(ctx, r.cfg, opt, in, true, &out)
			})
			endsAtQuestion(t, out.String(), tc.question)
			if w := r.writes(t); len(w) > 0 {
				t.Errorf("Ctrl+C, yet plan wrote:\n  %s", strings.Join(w, "\n  "))
			}
		})
	}
}

// Ctrl+C at the second issue keeps the first one's clear, and still prints
// its rerun line: the next listing won't have that issue to read it from.
func TestUnparkCtrlCAtAQuestion(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "gh-state.json")
	if err := writeGhState(path, &ghState{Repo: "example/repo", Issues: map[string]*fakeIssue{
		"16": {Open: true, Labels: []string{needsHumanLabel}},
		"22": {Open: true, Labels: []string{needsHumanLabel}},
		"30": {Open: true, Labels: []string{needsHumanLabel}},
	}}); err != nil {
		t.Fatal(err)
	}
	cfg := unparkCfg(t, &ghState{})
	setFakeEnv(&cfg, fakeGhEnv, path)
	items := []parkListItem{{issue: 16, entries: []string{"Bash(echo:*)"}}, {issue: 22}, {issue: 30}}
	var out strings.Builder
	interruptAfter(t, "y\n", func(ctx context.Context, in io.Reader) error {
		return clearParks(ctx, in, false, &out, report{}, cfg, items)
	})
	if got := out.String(); !strings.Contains(got, `-add-tools "Bash(echo:*)"`) {
		t.Errorf("#16 was cleared, but its rerun line is missing:\n%s", got)
	} else if strings.Contains(got, "#30") {
		t.Errorf("asked about #30 after Ctrl+C:\n%s", got)
	}
	st, err := readGhState(path)
	if err != nil {
		t.Fatal(err)
	}
	for n, parked := range map[string]bool{"16": false, "22": true, "30": true} {
		if slices.Contains(st.Issues[n].Labels, needsHumanLabel) != parked {
			t.Errorf("#%s's labels = %v, want still parked: %v", n, st.Issues[n].Labels, parked)
		}
	}
}

// eofThenCancel is a Windows console at Ctrl+C: the read ends first, and the
// handler cancels the context a moment later.
type eofThenCancel struct{ cancel context.CancelFunc }

func (r eofThenCancel) Read([]byte) (int, error) {
	time.AfterFunc(10*time.Millisecond, r.cancel)
	return 0, io.EOF
}

func TestAnswersReadEndedByCtrlC(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out strings.Builder
	a := newAnswers(eofThenCancel{cancel}, &out)
	if _, ok := a.ask(ctx, "Sure? "); ok || ctx.Err() == nil {
		t.Errorf("ok = %v, ctx.Err() = %v, want no answer and an interrupt, not a Ctrl+D", ok, ctx.Err())
	}
	if _, ok := a.ask(ctx, "Really? "); ok || out.String() != "Sure? \n" {
		t.Errorf("printed %q, want nothing after the interrupted question", out.String())
	}
}

// Answers piped in at once each reach their own question, a last line needs
// no newline, and stdin's end is no answer to every question after it.
func TestAnswersInOrderThenEnded(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	a := newAnswers(strings.NewReader("y\n\nM2=#7"), &out)
	for i, want := range []struct {
		answer string
		ok     bool
	}{{"y", true}, {"", true}, {"M2=#7", true}, {"", false}, {"", false}} {
		if got, ok := a.ask(context.Background(), "? "); got != want.answer || ok != want.ok {
			t.Errorf("answer %d = %q, %v, want %q, %v", i+1, got, ok, want.answer, want.ok)
		}
	}
	if out.String() != strings.Repeat("? ", 5) {
		t.Errorf("printed %q, want each question once and nothing else", out.String())
	}
}

func TestSetupCtrlCAtAQuestion(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		visibility, answers, question string
	}{
		"a label":              {"PRIVATE", "", `Create the "needs-human" label? [Y/n]`},
		"the gate label":       {"PUBLIC", "", "name the label that lets polako work an issue [ready]"},
		"claims":               {"PRIVATE", "n\nn\nn\nn\n", "Yes turns on claims. [y/N]"},
		"dependabot":           {"PRIVATE", "n\nn\nn\nn\nn\n", "look after Dependabot PRs here? [Y/n]"},
		"a file after one yes": {"PRIVATE", "n\nn\nn\nn\nn\nn\ny\n", "Add the CLAUDE.md polako block to that PR? [Y/n]"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, checkout := upstream(t)
			cfg := setupCfg(t, &ghState{Visibility: tc.visibility}, checkout)
			ghLog := filepath.Join(t.TempDir(), "gh.log")
			setFakeEnv(&cfg, fakeGhLogEnv, ghLog)
			var out strings.Builder
			interruptAfter(t, tc.answers, func(ctx context.Context, in io.Reader) error {
				return runSetupChecks(ctx, cfg, setupOptions{apply: true}, in, &out, report{})
			})
			endsAtQuestion(t, out.String(), tc.question)
			b, err := os.ReadFile(ghLog)
			if err != nil {
				t.Fatal(err)
			}
			for _, write := range []string{"label create", "label edit", "pr create"} {
				if strings.Contains(string(b), write) {
					t.Errorf("Ctrl+C, yet setup ran gh %s:\n%s", write, b)
				}
			}
		})
	}
}
