package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// designCheckout makes dir a git checkout with docs/designs/foo.md committed,
// so a later write to it reads as a local edit.
func designCheckout(t *testing.T, dir string) {
	t.Helper()
	gitAt(t, dir, "init", "-q")
	writeDesign(t, dir, "foo.md")
	gitAt(t, dir, "add", ".")
	gitAt(t, dir, "commit", "-q", "-m", "design")
}

// editDesign leaves an uncommitted change to docs/designs/foo.md in dir.
func editDesign(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "docs", "designs", "foo.md"), []byte("# design, edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// An open PR changing the doc holds the filing, and the log says which. Once
// it merges, the next sweep files.
func TestRetireWaitsOnAnOpenPRChangingTheDoc(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	st := &ghState{
		Issues: map[string]*fakeIssue{"10": {Body: planFooterLine("docs/designs/foo.md")}},
		PRs: map[string]*fakePR{
			"issue-30": {Number: 30, State: "OPEN", Files: []string{"docs/designs/other.md"}},
			// A fork's PR never holds, however low its number.
			"fork":     {Number: 5, State: "OPEN", CrossRepo: true, Files: []string{"docs/designs/foo.md"}},
			"issue-21": {Number: 21, State: "OPEN", Files: []string{"README.md", "docs/designs/foo.md"}},
			"issue-20": {Number: 20, State: "OPEN", Files: []string{"docs/designs/foo.md"}},
		},
	}
	cfg, path := drainConfig(t, "stream", st)
	writeDesign(t, cfg.dir, "foo.md")

	got, err := retireFinishedDocs(context.Background(), cfg, nil, nil, map[string]bool{})
	if err != nil || len(got) != 0 || len(finalGhState(t, path).Issues) != 1 {
		t.Fatalf("retireFinishedDocs = %v, %v, want nothing filed while PR #20 is open", got, err)
	}
	if want := "Not retiring docs/designs/foo.md yet: PR #20 changes it"; !strings.Contains(buf.String(), want) {
		t.Errorf("log is missing %q:\n%s", want, buf.String())
	}

	st = finalGhState(t, path)
	st.PRs["issue-20"].State, st.PRs["issue-21"].State = "MERGED", "CLOSED"
	if err := writeGhState(path, st); err != nil {
		t.Fatal(err)
	}
	got, err = retireFinishedDocs(context.Background(), cfg, nil, nil, map[string]bool{})
	if err != nil || len(got) != 1 {
		t.Errorf("retireFinishedDocs = %v, %v, want one filed once the PRs closed", got, err)
	}
}

// Uncommitted edits to the doc in -dir hold the filing; stashing them
// clears it.
func TestRetireWaitsOnLocalEdits(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"10": {Body: planFooterLine("docs/designs/foo.md")}},
	})
	cfg.env = append(cfg.env, gitIdentity...)
	designCheckout(t, cfg.dir)
	editDesign(t, cfg.dir)

	got, err := retireFinishedDocs(context.Background(), cfg, nil, nil, map[string]bool{})
	if err != nil || len(got) != 0 || len(finalGhState(t, path).Issues) != 1 {
		t.Fatalf("retireFinishedDocs = %v, %v, want nothing filed over local edits", got, err)
	}
	if want := "Not retiring docs/designs/foo.md yet: it has local edits in " + cfg.dir; !strings.Contains(buf.String(), want) {
		t.Errorf("log is missing %q:\n%s", want, buf.String())
	}

	gitAt(t, cfg.dir, "stash", "-q")
	got, err = retireFinishedDocs(context.Background(), cfg, nil, nil, map[string]bool{})
	if err != nil || len(got) != 1 {
		t.Errorf("retireFinishedDocs = %v, %v, want one filed once the edits are stashed", got, err)
	}
}

// A PR listing that fails files nothing this pass, and says so.
func TestRetireFilesNothingWhenThePRReadFails(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", &ghState{
		Issues:   map[string]*fakeIssue{"10": {Body: planFooterLine("docs/designs/foo.md")}},
		FailWith: map[string]*fakeFailure{"pr list": {Times: 100, Stderr: "HTTP 500"}},
	})
	writeDesign(t, cfg.dir, "foo.md")

	got, err := retireFinishedDocs(context.Background(), cfg, nil, nil, map[string]bool{})
	if err != nil || len(got) != 0 || len(finalGhState(t, path).Issues) != 1 {
		t.Errorf("retireFinishedDocs = %v, %v, want nothing filed", got, err)
	}
	if want := "Could not list open PRs to check none changes a finished design"; !strings.Contains(buf.String(), want) {
		t.Errorf("log is missing %q:\n%s", want, buf.String())
	}
}

// Past the cap the sweep checks the newest open PRs, warns, and still files:
// a busy repo mustn't stop retiring for good.
func TestRetireChecksTheNewestPRsPastTheCap(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	prs := map[string]*fakePR{}
	for n := 1; n <= retireOpenPRLimit+1; n++ {
		prs["issue-"+strconv.Itoa(1000+n)] = &fakePR{Number: 1000 + n, State: "OPEN"}
	}
	cfg, _ := drainConfig(t, "stream", &ghState{
		Issues: map[string]*fakeIssue{"10": {Body: planFooterLine("docs/designs/foo.md")}},
		PRs:    prs,
	})
	writeDesign(t, cfg.dir, "foo.md")

	got, err := retireFinishedDocs(context.Background(), cfg, nil, nil, map[string]bool{})
	if err != nil || len(got) != 1 {
		t.Errorf("retireFinishedDocs = %v, %v, want one filed", got, err)
	}
	if want := "More than 200 open PRs: checked the newest 200"; !strings.Contains(buf.String(), want) {
		t.Errorf("log is missing %q:\n%s", want, buf.String())
	}
}

// plan -retire refuses on each hold, saying which, and files nothing.
func TestPlanRetireRefusesWhileHeld(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		prs  map[string]*fakePR
		fail bool
		edit bool
		want string
	}{
		{name: "open PR", prs: map[string]*fakePR{"issue-20": {Number: 20, State: "OPEN", Files: []string{"docs/designs/foo.md"}}},
			want: "PR #20 changes docs/designs/foo.md"},
		{name: "PR moving it by hand", prs: map[string]*fakePR{"move": {Number: 22, State: "OPEN", Files: []string{"docs/designs/done/foo.md"}}},
			want: "PR #22 changes docs/designs/foo.md"},
		{name: "local edits", edit: true, want: "docs/designs/foo.md has local edits in "},
		{name: "PR read fails", fail: true, want: "could not list open PRs to check none changes docs/designs/foo.md"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			captureLog(t)
			st := &ghState{PRs: tc.prs}
			if tc.fail {
				st.FailWith = map[string]*fakeFailure{"pr list": {Times: 100, Stderr: "HTTP 500"}}
			}
			cfg, path, _ := retireTestConfig(t, st)
			if tc.edit {
				gitAt(t, cfg.dir, "pull", "-q", "--ff-only")
				editDesign(t, cfg.dir)
			}
			err := planRetire(context.Background(), cfg, "docs/designs/foo.md", io.Discard)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("planRetire = %v, want %q", err, tc.want)
			}
			if n := len(finalGhState(t, path).Issues); n != 0 {
				t.Errorf("issues = %d, want nothing filed", n)
			}
		})
	}
}

// status shows the wait: an open PR is a row and no ask, since its merge
// clears it; local edits are an ask to commit or stash them.
func TestStatusShowsTheRetireWait(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		prs  map[string]*fakePR
		edit bool
		row  string
		ask  string
	}{
		{name: "open PR", prs: map[string]*fakePR{"issue-20": {Number: 20, State: "OPEN", Files: []string{"docs/designs/foo.md"}}},
			row: "done, retire waits on #20"},
		{name: "local edits", edit: true, row: "done, retire waits on local edits",
			ask: "stash your edits to docs/designs/foo.md in %s, or commit them on a branch of their own: its retire waits on them"},
		{name: "neither", row: "done, retires next shift"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg, _ := statusConfigFor(t, &ghState{
				Issues: map[string]*fakeIssue{"1": {Labels: []string{"ready"}, Body: planFooterLine("docs/designs/foo.md")}},
				Labels: []string{"ready"},
				PRs:    tc.prs,
			})
			cfg.label = "ready"
			cfg.env = append(cfg.env, gitIdentity...)
			designCheckout(t, cfg.dir)
			if tc.edit {
				editDesign(t, cfg.dir)
			}

			snap, err := readStatus(context.Background(), cfg, statusNow)
			if err != nil {
				t.Fatalf("readStatus: %v", err)
			}
			var out strings.Builder
			printPlanDocs(&out, report{}, snap.plans)
			if !strings.Contains(out.String(), "docs/designs/foo.md  "+tc.row+"\n") {
				t.Errorf("row for foo.md isn't %q:\n%s", tc.row, out.String())
			}
			asks := needsYouFlat(planDocClauses(snap.plans))
			var want []string
			if tc.ask != "" {
				want = []string{strings.Replace(tc.ask, "%s", cfg.dir, 1)}
			}
			if !slices.Equal(asks, want) {
				t.Errorf("asks = %q, want %q", asks, want)
			}
			docs := statusDocFrom(cfg, snap).Plans.Docs
			if len(docs) != 1 || docs[0].RetireLocalEdits != tc.edit || (docs[0].RetireWaitsOn == 20) != (tc.prs != nil) {
				t.Errorf("-json docs = %+v", docs)
			}
		})
	}
}
