package main

import (
	"bytes"
	"context"
	"io"
	"slices"
	"strings"
	"testing"
)

// refreshTestConfig is a design config on a checkout holding commitDrafts'
// two drafts: stale.md, whose proposed file now exists, and fresh.md.
func refreshTestConfig(t *testing.T, st *ghState) (config, string) {
	t.Helper()
	_, checkout := upstream(t)
	commitDrafts(t, checkout)
	cfg, path := designTestConfig(t, "design", st)
	cfg.dir = checkout
	return cfg, path
}

// -refresh files one request — labelled design and nothing else, carrying
// the drift and the marker — and runs the skill with the path after the
// issue number.
func TestDesignRefreshFilesOneRequestAndPassesThePath(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := refreshTestConfig(t, &ghState{})
	args := watchClaudeArgs(t, &cfg)

	if err := runDesign(context.Background(), cfg, designOptions{refresh: "docs/designs/stale.md"}, io.Discard); err != nil {
		t.Fatalf("runDesign -refresh: %v", err)
	}
	st := finalGhState(t, path)
	is := st.Issues["1"]
	if len(st.Issues) != 1 || is == nil {
		t.Fatalf("issues after the run = %v, want exactly #1", st.Issues)
	}
	if !slices.Equal(is.Labels, []string{designLabel}) {
		t.Errorf("labels = %v, want exactly [%s] — never proposed\n%s", is.Labels, designLabel, buf.String())
	}
	if is.Title != "design: refresh stale" {
		t.Errorf("title = %q", is.Title)
	}
	for _, want := range []string{
		"Refresh the draft design `docs/designs/stale.md`",
		"- exists now: `cmd/built.go`",
		"\n<!-- polako:refresh=docs/designs/stale.md -->\n",
		designTrailer,
	} {
		if !strings.Contains(is.Body, want) {
			t.Errorf("body is missing %q:\n%s", want, is.Body)
		}
	}
	if got := parseRefreshMarker(is.Body); got != "docs/designs/stale.md" {
		t.Errorf("parseRefreshMarker(body) = %q", got)
	}
	got := args()
	if !slices.ContainsFunc(got, func(a string) bool { return strings.Contains(a, "/"+defaultDesignSkill+" 1 docs/designs/stale.md") }) {
		t.Errorf("claude argv = %v, want the path as the skill's second argument", got)
	}
	if !strings.Contains(buf.String(), "filed issue #1 to refresh docs/designs/stale.md") {
		t.Errorf("log is missing the filed line:\n%s", buf.String())
	}
}

// A second -refresh reuses the open request a trusted author holds; a
// stranger's marker doesn't count, so a dry run would file a fresh one.
func TestDesignRefreshReusesATrustedOpenRequest(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		association string
		reuse       bool
	}{{"OWNER", true}, {"COLLABORATOR", true}, {"NONE", false}} {
		t.Run(tc.association, func(t *testing.T) {
			t.Parallel()
			buf := captureLog(t)
			cfg, path := refreshTestConfig(t, &ghState{Issues: map[string]*fakeIssue{
				"7": {Open: true, Labels: []string{designLabel}, Association: tc.association,
					Body: "redo it\n\n" + refreshMarker("docs/designs/stale.md") + "\n"},
			}})
			cfg.dryRun = true
			var out bytes.Buffer
			if err := runDesign(context.Background(), cfg, designOptions{refresh: "docs/designs/stale.md"}, &out); err != nil {
				t.Fatalf("runDesign -refresh -dry-run: %v", err)
			}
			if n := len(finalGhState(t, path).Issues); n != 1 {
				t.Errorf("issues = %d, want the one we started with", n)
			}
			reused := strings.Contains(out.String(), "/"+defaultDesignSkill+" 7 docs/designs/stale.md")
			if reused != tc.reuse {
				t.Errorf("reused #7 = %v, want %v\nout:\n%s\nlog:\n%s", reused, tc.reuse, out.String(), buf.String())
			}
			if !tc.reuse && !strings.Contains(buf.String(), `would file "design: refresh stale"`) {
				t.Errorf("log is missing the would-file line:\n%s", buf.String())
			}
		})
	}
}

// A doc whose issues are filed, or that is done, is refused with its fix, and
// nothing is filed.
func TestDesignRefreshRefusesAFiledOrDoneDoc(t *testing.T) {
	t.Parallel()
	footer := planFooterLine("docs/designs/stale.md")
	for _, tc := range []struct {
		name  string
		issue *fakeIssue
		want  string
	}{
		{"proposed", &fakeIssue{Open: true, Labels: []string{proposedLabel}, Body: footer},
			"docs/designs/stale.md is proposed: its issues are filed. Edit the doc by hand, and `polako plan -design docs/designs/stale.md` carries the change to them"},
		{"active", &fakeIssue{Open: true, Body: footer},
			"docs/designs/stale.md is active: its issues are filed."},
		{"done", &fakeIssue{Body: footer},
			"docs/designs/stale.md is done: done is history. `polako design \"<idea>\"` starts a new design"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			captureLog(t)
			cfg, path := refreshTestConfig(t, &ghState{Issues: map[string]*fakeIssue{"5": tc.issue}})
			_, err := designPreflight(context.Background(), &cfg, designOptions{refresh: "docs/designs/stale.md"})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("designPreflight = %v, want %q", err, tc.want)
			}
			if n := len(finalGhState(t, path).Issues); n != 1 {
				t.Errorf("issues = %d, want nothing filed", n)
			}
		})
	}
}

// -issue N on a refresh request passes the path while the doc is a draft, and
// refuses once its issues are filed.
func TestDesignIssueOnARefreshRequest(t *testing.T) {
	t.Parallel()
	request := &fakeIssue{Open: true, Labels: []string{designLabel}, Body: refreshMarker("docs/designs/stale.md")}
	for name, filed := range map[string]bool{"draft": false, "filed": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			captureLog(t)
			issues := map[string]*fakeIssue{"7": request}
			if filed {
				issues["8"] = &fakeIssue{Open: true, Labels: []string{proposedLabel}, Body: planFooterLine("docs/designs/stale.md")}
			}
			cfg, _ := refreshTestConfig(t, &ghState{Issues: issues})
			cfg.dryRun = true
			var out bytes.Buffer
			err := runDesign(context.Background(), cfg, designOptions{issue: 7}, &out)
			if filed {
				if err == nil || !strings.Contains(err.Error(), "is proposed: its issues are filed") {
					t.Errorf("runDesign -issue 7 = %v, want the filed-doc refusal", err)
				}
				return
			}
			if err != nil || !strings.Contains(out.String(), "/"+defaultDesignSkill+" 7 docs/designs/stale.md") {
				t.Errorf("runDesign -issue 7: err %v, out:\n%s", err, out.String())
			}
		})
	}
}

// The path's shape is checked before anything runs: done/, the README,
// another folder and a shell character are each refused.
func TestDesignRefreshPathShape(t *testing.T) {
	t.Parallel()
	for p, want := range map[string]string{
		"docs/designs/done/old.md": "is done: done is history",
		"docs/designs/README.md":   "takes a draft design doc",
		"docs/other/x.md":          "takes a draft design doc",
		"docs/designs/a b.md":      "takes a draft design doc",
		"docs/designs/x;rm.md":     "takes a draft design doc",
	} {
		_, _, err := parseDesignFlags([]string{"-refresh", p, "-metrics", "off", "-log", "off"}, io.Discard)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("-refresh %q = %v, want %q", p, err, want)
		}
	}
	_, opt, err := parseDesignFlags([]string{"-refresh", "./docs/designs/x.md", "-metrics", "off", "-log", "off"}, io.Discard)
	if err != nil || opt.refresh != "docs/designs/x.md" {
		t.Errorf("-refresh ./docs/designs/x.md: err %v, refresh %q", err, opt.refresh)
	}
	for _, args := range [][]string{
		{"-refresh", "docs/designs/x.md", "-issue", "3"},
		{"-refresh", "docs/designs/x.md", "-brief", "an idea"},
		{"-refresh", "docs/designs/x.md", "an idea"},
	} {
		if _, _, err := parseDesignFlags(args, io.Discard); err == nil {
			t.Errorf("parseDesignFlags(%q) accepted two sources", args)
		}
	}
	if !envExempt["refresh"] {
		t.Error("POLAKO_REFRESH would pick the request for a bare `polako design` — -refresh must be in envExempt")
	}
	for _, body := range []string{
		"<!-- polako:refresh=docs/designs/done/x.md -->",
		"<!-- polako:refresh=../etc/x.md -->",
		"text <!-- polako:refresh=docs/designs/x.md --> inline",
	} {
		if got := parseRefreshMarker(body); got != "" {
			t.Errorf("parseRefreshMarker(%q) = %q, want none", body, got)
		}
	}
}

// A work shift resuming a refresh request passes the path; one a stranger
// opened runs without it. A failed read is asked again on the next pass.
func TestResumedRefreshPassesThePath(t *testing.T) {
	t.Parallel()
	captureLog(t)
	marker := "\n" + refreshMarker("docs/designs/stale.md") + "\n"
	cfg, _ := refreshTestConfig(t, &ghState{Issues: map[string]*fakeIssue{
		"3": {Open: true, Labels: []string{designLabel}, WasAsked: true, Body: marker},
		"4": {Open: true, Labels: []string{designLabel}, WasAsked: true, Body: marker, Association: "NONE"},
		"5": {Open: true, Labels: []string{designLabel}, WasAsked: true},
	}, FailReads: map[string]int{"issue view body": 1}})
	s := newShift(cfg)
	q := issueQueues{design: []designInfo{{number: 3}, {number: 4}, {number: 5}}}
	if ready, _ := s.resumableDesigns(context.Background(), q); !slices.Equal(ready, []int{3, 4, 5}) {
		t.Fatalf("ready = %v, want all three", ready)
	}
	if _, ok := s.refreshes[3]; ok {
		t.Fatal("a failed marker read was kept for the shift")
	}
	s.resumableDesigns(context.Background(), q) // the next pass asks again
	for issue, want := range map[int]string{
		3: "/" + defaultDesignSkill + " 3 docs/designs/stale.md",
		4: "/" + defaultDesignSkill + " 4",
		5: "/" + defaultDesignSkill + " 5",
	} {
		if _, prompt, _ := issueRun(s.issueConfig(issue), issue); prompt != want {
			t.Errorf("#%d prompt = %q, want %q", issue, prompt, want)
		}
	}
}
