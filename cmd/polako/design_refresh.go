package main

// `polako design -refresh docs/designs/<name>.md` redoes a draft whose code
// moved under it (issue #881). It files the request the way -brief does —
// labelled design, never proposed — with a marker naming the doc, so the
// request survives a rerun and a work shift's resume. The skill takes the
// path as its second argument (design-plan's `$refresh`).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// refreshMarkerPattern reads the marker back. The path inside it has to pass
// plainDesignPath too: it reaches the skill's prompt as typed.
var refreshMarkerPattern = regexp.MustCompile(`(?m)^<!-- polako:refresh=(\S+) -->$`)

// plainDesignName is the skill's own rule for a refresh path's file name:
// letters, digits, -, _ and . only, so it goes into a command unquoted.
var plainDesignName = regexp.MustCompile(`^[A-Za-z0-9._-]+\.md$`)

// refreshMarker ties a refresh request to its doc, on its own line.
func refreshMarker(doc string) string {
	return "<!-- polako:refresh=" + doc + " -->"
}

// parseRefreshMarker is the doc a body's marker names, "" when it has none or
// names something no refresh could take.
func parseRefreshMarker(body string) string {
	m := refreshMarkerPattern.FindStringSubmatch(strings.ReplaceAll(body, "\r\n", "\n"))
	if m == nil || plainDesignPath(m[1]) != nil {
		return ""
	}
	return m[1]
}

// plainDesignPath refuses a -refresh path that isn't a doc directly under
// docs/designs/, each with what to pass instead. A done design gets its own
// answer: it's history, not a draft.
func plainDesignPath(p string) error {
	dir, name := path.Split(p)
	switch {
	case strings.HasPrefix(p, planDocsDoneDir+"/"):
		return refreshDoneError(p)
	case dir != planDocsDir+"/" || !plainDesignName.MatchString(name) || p == designsReadmePath:
		return fmt.Errorf("-refresh takes a draft design doc, docs/designs/<name>.md — got %q", p)
	}
	return nil
}

func refreshDoneError(doc string) error {
	return fmt.Errorf("%s is done: done is history. `polako design \"<idea>\"` starts a new design and finds this one as prior art", doc)
}

// cleanRefreshPath is -refresh as typed, made the forward-slash, -dir-relative
// form footers and the skill use.
func cleanRefreshPath(p string) string {
	return strings.TrimPrefix(path.Clean(filepath.ToSlash(strings.TrimSpace(p))), "./")
}

// refreshDraft is doc's row in the design docs snapshot, or why it can't be
// refreshed. Read off the main checkout, which preflight has just synced to
// origin: the same read status makes.
func refreshDraft(ctx context.Context, cfg config, doc string, drift bool) (planDocStatus, error) {
	plans, err := readPlanDocs(ctx, cfg)
	if err != nil {
		return planDocStatus{}, refreshReadError{fmt.Errorf("could not read which design docs are drafts: %w", err)}
	}
	if drift {
		markStaleDrafts(&plans, time.Now())
		markDriftedDrafts(ctx, cfg, &plans)
	}
	i := slices.IndexFunc(plans.docs, func(d planDocStatus) bool { return d.path == doc })
	if !plans.checkout || i < 0 {
		return planDocStatus{}, fmt.Errorf("%s isn't on the default branch in %s — check the path, or merge its design PR first", doc, cfg.dir)
	}
	d := plans.docs[i]
	switch {
	case d.nameTaken:
		return d, fmt.Errorf("%s shares its name with a done design, so their issues can't be told apart — rename it first: git mv %s %s",
			doc, doc, d.renameTo)
	case d.state == planDone:
		return d, refreshDoneError(doc)
	case d.state != planDraft:
		return d, fmt.Errorf("%s is %s: its issues are filed. Edit the doc by hand, and `polako plan -design %s` carries the change to them",
			doc, d.state, doc)
	}
	if plans.truncated || plans.linksIncomplete {
		// Said, not refused: past a search's bound this holds on every run, and
		// a refresh ends in a PR a human merges, unlike a second plan run,
		// which files tickets twice.
		cfg.narrate(sevWarning, "could not read every issue naming %s (a search failed or hit its bound) — "+
			"treating it as the draft it looks like", doc)
	}
	return d, nil
}

// refreshTitle is the title a refresh request is filed under.
func refreshTitle(doc string) string {
	return "design: refresh " + strings.TrimSuffix(path.Base(doc), ".md")
}

// refreshIssueBody is fixed wording, the path, what drifted, the marker and
// the trailer. The pointers are the doc's own spelling, from a file a human
// merged.
func refreshIssueBody(d planDocStatus) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Refresh the draft design `%s`: measure it again against the code as it is now, and bring it up to date.\n\n", d.path)
	switch dr := d.drift; {
	case dr == nil:
		b.WriteString("polako couldn't read what changed since it was measured.\n")
	case len(dr.gone)+len(dr.new)+len(dr.moved) == 0:
		fmt.Fprintf(&b, "Nothing it points at has changed since it was measured at `%s`.\n", dr.baseline)
	default:
		fmt.Fprintf(&b, "Since it was measured at `%s`:\n", dr.baseline)
		for _, l := range []struct {
			say  string
			list []string
		}{{"gone", dr.gone}, {"exists now", dr.new}, {"moved", dr.moved}} {
			if len(l.list) > 0 {
				fmt.Fprintf(&b, "- %s: `%s`\n", l.say, strings.Join(l.list, "`, `"))
			}
		}
	}
	fmt.Fprintf(&b, "\n%s\n\n%s", refreshMarker(d.path), designTrailer)
	return b.String()
}

// findRefreshIssue is the open design issue already asking to refresh doc, 0
// when there is none. Only a trusted author's marker counts, so a stranger's
// issue can't stand in for the operator's request.
func findRefreshIssue(ctx context.Context, cfg config, doc string) (int, error) {
	out, err := retryRead(ctx, cfg, "listing design requests", func() ([]byte, error) {
		return gh(ctx, cfg, "issue", "list", "--state", "open", "--limit", "200",
			"--label", designLabel, "--json", "number,body")
	})
	if err != nil {
		return 0, err
	}
	var rows []struct {
		Number int    `json:"number"`
		Body   string `json:"body"`
	}
	if err := json.Unmarshal(out, &rows); err != nil {
		return 0, fmt.Errorf("unreadable `gh issue list` reply (is gh current?): %w", err)
	}
	var found []int
	for _, r := range rows {
		if parseRefreshMarker(r.Body) == doc {
			found = append(found, r.Number)
		}
	}
	if len(found) == 0 {
		return 0, nil
	}
	slices.Sort(found)
	facts, err := retireFacts(ctx, cfg, found)
	if err != nil {
		return 0, err
	}
	for _, n := range found {
		if facts[n].trusted {
			return n, nil
		}
	}
	return 0, nil
}

// fileRefreshIssue files the request and returns its number. Never proposed,
// for the reason fileDesignIssue gives; claimed when claims are on.
func fileRefreshIssue(ctx context.Context, cfg config, d planDocStatus) (int, error) {
	args := []string{"issue", "create", "--title", refreshTitle(d.path),
		"--body", refreshIssueBody(d), "--label", designLabel}
	if cfg.claims && cfg.claimsViewer != "" {
		args = append(args, "--assignee", "@me", "--label", claimsLabel)
	}
	raw, err := gh(ctx, cfg, args...)
	if err != nil {
		l := labelByName(designLabel)
		if cerr := ensureLabel(ctx, cfg, l.name, l.color, l.description); cerr == nil {
			raw, err = gh(ctx, cfg, args...)
		}
	}
	if err != nil {
		return 0, err
	}
	return issueNumberFromCreateOutput(raw)
}

// refreshRequest is designPreflight's -refresh step: sync the mirror, check
// the doc is a draft, then reuse its open request or file one. 0 with a nil
// error is a dry run with nothing to reuse.
func refreshRequest(ctx context.Context, cfg config, doc string) (int, error) {
	if err := syncDefaultBranch(ctx, cfg, nil); err != nil {
		return 0, err
	}
	d, err := refreshDraft(ctx, cfg, doc, true)
	if err != nil {
		return 0, err
	}
	n, err := findRefreshIssue(ctx, cfg, doc)
	if err != nil {
		return 0, fmt.Errorf("could not look for an open refresh request for %s: %w", doc, err)
	}
	if n != 0 {
		cfg.logf("issue #%d already asks to refresh %s — working that one", n, doc)
		return n, nil
	}
	if cfg.dryRun {
		cfg.logf("would file %q labelled %s and work it — nothing filed on a dry run", refreshTitle(doc), designLabel)
		return 0, nil
	}
	n, err = fileRefreshIssue(ctx, cfg, d)
	if err != nil {
		return 0, fmt.Errorf("could not file the refresh request: %w — open it by hand and pass -issue", err)
	}
	cfg.logf("filed issue #%d to refresh %s, labelled %s — rerun with -issue %d if this run stops early", n, doc, designLabel, n)
	return n, nil
}

// refreshPathFor is the doc a design request's marker asks to refresh, for a
// run that names the issue rather than the doc: `design -issue N` and a work
// shift's resume. "" when there's no marker, a stranger opened the issue, or
// the doc is no longer a draft — each said, since the run then gets no path.
// err is a read that failed, so the answer is unknown and worth asking again.
// strict makes a doc that's no longer a draft an error too: `design -issue N`
// refuses it the way -refresh does, rather than spend a run on a request that
// no longer applies. A resume has already spent one, and the skill's own
// PLAN.md decides what to do with it.
func refreshPathFor(ctx context.Context, cfg config, issue int, strict bool) (string, error) {
	out, err := gh(ctx, cfg, "issue", "view", strconv.Itoa(issue), "--json", "body")
	if err != nil {
		return "", fmt.Errorf("could not read #%d's body to look for a refresh marker: %w", issue, err)
	}
	var v struct {
		Body string `json:"body"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return "", fmt.Errorf("unreadable `gh issue view` reply for #%d (is gh current?): %w", issue, err)
	}
	doc := parseRefreshMarker(v.Body)
	if doc == "" {
		return "", nil
	}
	facts, err := retireFacts(ctx, cfg, []int{issue})
	if err != nil {
		return "", fmt.Errorf("could not check who opened #%d: %w", issue, err)
	}
	if !facts[issue].trusted {
		cfg.logf("issue #%d names %s to refresh, but its author isn't an owner, member or collaborator — ignoring the marker", issue, doc)
		return "", nil
	}
	// Synced first: the request may come from another machine, about a doc
	// merged since this mirror last moved, and processIssue's own pickup sync
	// comes after this.
	if err := syncDefaultBranch(ctx, cfg, nil); err != nil {
		return "", fmt.Errorf("could not sync %s to check #%d's refresh doc: %w", cfg.dir, issue, err)
	}
	if _, err := refreshDraft(ctx, cfg, doc, false); err != nil {
		var read refreshReadError
		if errors.As(err, &read) {
			return "", err
		}
		if strict {
			return "", fmt.Errorf("issue #%d asks to refresh %s, which can't be refreshed now: %w", issue, doc, err)
		}
		cfg.logf("issue #%d asks to refresh %s, but not now: %v — running it without the path", issue, doc, err)
		return "", nil
	}
	return doc, nil
}

// refreshReadError is refreshDraft failing to read, as opposed to refusing.
type refreshReadError struct{ error }

func (e refreshReadError) Unwrap() error { return e.error }
