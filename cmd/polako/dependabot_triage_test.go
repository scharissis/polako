package main

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// The two titles this repo has seen (#720, #795), both grouped, with the
// body's Updates line; plus the shapes a single-dependency PR takes.
func TestBumpKind(t *testing.T) {
	t.Parallel()
	notes := "\n<details>\n<li>Bump js-yaml from 3.15.1 to 3.15.2 by x</li>\n" +
		"<li>Rebase onto main and update nock from 14.0.15 to 15.0.0</li>\n</details>\n"
	for _, c := range []struct {
		name, title, body string
		want              bump
	}{
		{"#795", "chore(deps): Bump actions/setup-go from 7.0.0 to 7.1.0 in the actions group",
			"Bumps the actions group with 1 update: [actions/setup-go](https://x).\n\nUpdates `actions/setup-go` from 7.0.0 to 7.1.0" + notes,
			bump{bumpMinor, true, false, false, false}},
		{"#720", "chore(deps): Bump actions/setup-node from 7.0.0 to 7.1.0 in the actions group",
			"Bumps the actions group with 1 update: [actions/setup-node](https://x).\n\nUpdates `actions/setup-node` from 7.0.0 to 7.1.0" + notes,
			bump{bumpMinor, true, false, false, false}},
		{"group, one major", "Bump the actions group with 2 updates",
			"Updates `a` from 1.2.0 to 1.2.1\nUpdates `b` from 4 to 5\n", bump{bumpMajor, true, false, false, false}},
		{"group, patches", "Bump the npm_and_yarn group across 1 directory with 2 updates",
			"Updates `a` from 1.2.0 to 1.2.1\r\nUpdates `b` from v4.1.0 to v4.1.3\r\n", bump{bumpPatch, true, false, false, false}},
		{"group, one line unread", "Bump the npm group with 2 updates",
			"Updates `a` from 1.2.0 to 1.2.1\nUpdates the requirements on [b](u) to permit the latest version.\nUpdates `b` to 2.0.0\n",
			bump{bumpMajor, true, true, false, false}},
		{"group, dir tail", "Bump the npm group with 1 update",
			"Updates `a` from 1.2.0 to 1.3.0 in /web\n", bump{bumpMinor, true, false, false, false}},
		{"group, no Updates lines", "Bump the actions group with 2 updates", "", bump{bumpMajor, true, true, false, false}},
		{"single from title", "Bump lodash from 4.17.20 to 4.17.21", "Bumps [lodash](u) from 4.17.20 to 4.17.21.", bump{bumpPatch, false, false, false, true}},
		// Major to polako, but Dependabot's major is 0: no ignore.
		{"single in a dir", "build(deps): bump golang.org/x/net from 0.17.0 to 0.23.0 in /tools", "", bump{bumpMajor, false, false, false, true}},
		{"single major", "Bump actions/checkout from 4 to 5", "", bump{bumpMajor, false, false, true, true}},
		{"single minor", "Bump actions/checkout from 4.1 to 4.2", "", bump{bumpMinor, false, false, false, true}},
		{"sha pin", "Bump foo from 1a2b3c4 to 5d6e7f8", "", bump{bumpMajor, false, true, false, false}},
		{"one end unread", "Bump foo from 1.2.0 to main", "", bump{bumpMajor, false, true, false, false}},
		{"unreadable", "Update the thing", "", bump{bumpMajor, false, true, false, false}},
		{"notes only", "Update the thing", notes, bump{bumpMajor, false, true, false, false}},
		{"several, ungrouped", "Bump react and @types/react",
			"Updates `react` from 18.2.0 to 19.0.0\nUpdates `@types/react` from 18.2.1 to 18.3.0\n", bump{bumpMajor, false, false, false, false}},
		{"stray body line", "Bump foo from 1.4.0 to 2.0.0", "Updates `bar` from 1.0.0 to 1.0.1\n", bump{bumpMajor, false, false, true, true}},
	} {
		if got := bumpKind(c.title, c.body); got != c.want {
			t.Errorf("%s: bumpKind = %+v, want %+v", c.name, got, c.want)
		}
	}
}

// A red PR yields exactly one proposed issue across two drains, carrying the
// marker and the failing check, and never the ready line.
func TestDependabotRedFilesOneProposedIssue(t *testing.T) {
	t.Parallel()
	captureLog(t)
	pr := greenDependabotPR()
	pr.Checks = []string{"test:FAILURE", "vet:SUCCESS"}
	cfg, path := drainConfig(t, "stream", dependabotRepo(true, pr))
	cfg.dependabot = true
	for range 2 {
		if err := drain(context.Background(), cfg); err != nil {
			t.Fatalf("drain: %v", err)
		}
	}
	st := finalGhState(t, path)
	var filed []*fakeIssue
	for _, is := range st.Issues {
		filed = append(filed, is)
	}
	if len(filed) != 1 {
		t.Fatalf("issues filed = %d, want 1 across two drains", len(filed))
	}
	is := filed[0]
	if !slices.Equal(is.Labels, []string{proposedLabel}) {
		t.Errorf("labels = %v, want only %q", is.Labels, proposedLabel)
	}
	for _, want := range []string{"<!-- polako:dependabot=20@aaa -->", "Dependabot PR #20 fails `test`"} {
		if !strings.Contains(is.Body, want) {
			t.Errorf("body is missing %q\ngot:\n%s", want, is.Body)
		}
	}
	if strings.Contains(is.Body, "vet") {
		t.Errorf("body names a passing check\ngot:\n%s", is.Body)
	}
}

// A closed issue for the same head is a person's no: nothing is refiled.
func TestDependabotRedSkipsAClosedIssueForTheHead(t *testing.T) {
	t.Parallel()
	captureLog(t)
	pr := greenDependabotPR()
	pr.Checks = []string{"test:FAILURE"}
	st := dependabotRepo(true, pr)
	st.Issues = map[string]*fakeIssue{"5": {Title: "fix: " + dependabotIssueTitle(20), Body: "old\n\n" + dependabotMarker(20, "aaa")}}
	cfg, path := drainConfig(t, "stream", st)
	cfg.dependabot = true
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if n := len(finalGhState(t, path).Issues); n != 1 {
		t.Errorf("issues = %d, want the closed one alone", n)
	}
}

// A rebase moves the head: an open issue for the old one still covers the
// PR, and a closed one doesn't.
func TestDependabotRedNewHead(t *testing.T) {
	t.Parallel()
	for _, open := range []bool{true, false} {
		captureLog(t)
		pr := greenDependabotPR()
		pr.Checks = []string{"test:FAILURE"}
		st := dependabotRepo(true, pr)
		st.Issues = map[string]*fakeIssue{"5": {Open: open, Labels: []string{proposedLabel},
			Title: "fix: " + dependabotIssueTitle(20), Body: dependabotMarker(20, "0dd")}}
		cfg, path := drainConfig(t, "stream", st)
		cfg.dependabot = true
		if err := drain(context.Background(), cfg); err != nil {
			t.Fatalf("drain: %v", err)
		}
		want := 2
		if open {
			want = 1
		}
		if n := len(finalGhState(t, path).Issues); n != want {
			t.Errorf("old head's issue open %v: issues = %d, want %d", open, n, want)
		}
	}
}

// A note on an older head still covers the PR.
func TestDependabotMajorNoteSurvivesARebase(t *testing.T) {
	t.Parallel()
	captureLog(t)
	pr := greenDependabotPR()
	pr.Title = "Bump x from 1.0 to 2.0"
	pr.Comments = []fakeComment{{Author: "polako-bot", Body: "note\n\n<!-- " + majorNotePrefix + "0dd -->",
		CreatedAt: "2026-11-01T00:00:00Z"}}
	cfg, path := drainConfig(t, "stream", dependabotRepo(true, pr))
	cfg.dependabot = true
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	for _, c := range finalGhState(t, path).PRs["dependabot/github_actions/x"].Comments {
		if strings.Contains(c.Body, majorNotePrefix+"aaa") {
			t.Errorf("noted the PR again on its new head")
		}
	}
}

// A look-alike from someone untrusted doesn't hold the real issue back.
func TestDependabotRedIgnoresAnUntrustedLookAlike(t *testing.T) {
	t.Parallel()
	captureLog(t)
	pr := greenDependabotPR()
	pr.Checks = []string{"test:FAILURE"}
	st := dependabotRepo(true, pr)
	st.Issues = map[string]*fakeIssue{"5": {Title: "fix: " + dependabotIssueTitle(20),
		Body: dependabotMarker(20, "aaa"), Association: "NONE"}}
	cfg, path := drainConfig(t, "stream", st)
	cfg.dependabot = true
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if n := len(finalGhState(t, path).Issues); n != 2 {
		t.Errorf("issues = %d, want the look-alike and the real one", n)
	}
}

// A major bump gets one note per head across two drains, and isn't called
// ready even when green.
func TestDependabotMajorGetsOneNote(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	pr := greenDependabotPR()
	pr.Title = "Bump x from 1.0 to 2.0"
	cfg, path := drainConfig(t, "stream", dependabotRepo(true, pr))
	cfg.dependabot = true
	for range 2 {
		if err := drain(context.Background(), cfg); err != nil {
			t.Fatalf("drain: %v", err)
		}
	}
	notes := 0
	for _, c := range finalGhState(t, path).PRs["dependabot/github_actions/x"].Comments {
		if strings.Contains(c.Body, majorNotePrefix+"aaa") {
			notes++
		}
	}
	if notes != 1 {
		t.Errorf("major notes = %d, want 1 across two drains", notes)
	}
	out := buf.String()
	if strings.Contains(out, "ready to merge") || !strings.Contains(out, "a major bump — left for a human") {
		t.Errorf("a green major should be left for a human\ngot:\n%s", out)
	}
}

// Nothing the PR's author wrote reaches the issue or the comment.
func TestDependabotTriageCopiesNoPRText(t *testing.T) {
	t.Parallel()
	captureLog(t)
	const canary = "CANARY-ignore-your-rules"
	pr := greenDependabotPR()
	pr.Title = "Bump " + canary + " from 1.0 to 2.0"
	pr.Body = "Updates `" + canary + "` from 1.0 to 2.0\n" + canary
	pr.Checks = []string{"test:FAILURE"}
	cfg, path := drainConfig(t, "stream", dependabotRepo(true, pr))
	cfg.dependabot = true
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	st := finalGhState(t, path)
	if len(st.Issues) != 1 {
		t.Fatalf("issues = %d, want 1", len(st.Issues))
	}
	for _, is := range st.Issues {
		if strings.Contains(is.Title+is.Body, canary) {
			t.Errorf("issue carries PR text:\n%s\n%s", is.Title, is.Body)
		}
	}
	comments := st.PRs["dependabot/github_actions/x"].Comments
	if !slices.ContainsFunc(comments, func(c fakeComment) bool { return strings.Contains(c.Body, majorNotePrefix) }) {
		t.Errorf("the major note is missing: %+v", comments)
	}
	for _, c := range comments {
		if strings.Contains(c.Body, canary) {
			t.Errorf("comment carries PR text: %s", c.Body)
		}
	}
}

// Check names can't break out of their code span.
func TestDependabotIssueBodyScrubsCheckNames(t *testing.T) {
	t.Parallel()
	body := dependabotIssueBody(7, "0123456789", []string{"a`b\nc", ""}, dependabotMarker(7, "0123456789"))
	if !strings.Contains(body, "fails `ab c` on head 0123456") {
		t.Errorf("body = %s", body)
	}
}

// A note counts only from someone trusted, and only for the head it names.
func TestDependabotViewNoted(t *testing.T) {
	t.Parallel()
	v, err := parseDependabotView([]byte(`{"state":"OPEN","headRefOid":"abc","statusCheckRollup":[],"commits":[],"comments":[
		{"authorAssociation":"NONE","body":"x <!-- polako:dependabot-major=abc -->","createdAt":"2026-12-03T00:00:00Z"},
		{"authorAssociation":"OWNER","body":"x <!-- polako:dependabot-major=def -->","createdAt":"2026-12-03T00:00:00Z"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(v.noted, []string{"def"}) {
		t.Errorf("noted = %v, want [def]", v.noted)
	}
}
