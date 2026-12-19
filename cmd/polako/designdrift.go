package main

// A draft design names the code it was measured against — `file.go`,
// `file.go:func` — and that code moves on without it. docs/designs/reconcile.md
// had five of the files it proposes built by hand the day it merged, and
// status kept saying to plan it (issue #878). This compares a draft's
// pointers at the sha it was measured on against HEAD, with git reads only,
// and calls a draft stale when something it relied on is gone or something it
// proposes already exists.

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// designDrift is what changed under one draft since its baseline. Each list
// holds pointers as the doc spells them, in doc order. A pointer at neither
// the baseline nor HEAD is a file the design proposes, and in no list.
type designDrift struct {
	baseline         string
	moved, gone, new []string
}

var (
	// measuredSha is a sha in backticks. design-plan's template line is
	// "Measured on this worktree at `<sha7>`, <date>."; a doc re-checked
	// later names a second sha on the same line, and the last one wins.
	measuredSha  = regexp.MustCompile("`([0-9a-f]{7,40})`")
	backtickSpan = regexp.MustCompile("`([^`\n]+)`")
	// pointerPath is a path with an extension. A name before the dot is
	// required, so a bare `.go` or `.github/` isn't one.
	pointerPath = regexp.MustCompile(`^[A-Za-z0-9_./-]*[A-Za-z0-9_-]\.[A-Za-z0-9]+$`)
	identifier  = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)
)

// measuredBaseline is the last backticked sha on the doc's first line
// starting "Measured" that has one, or "" when none does. A line with no sha
// is prose that wrapped there, not the measured line.
func measuredBaseline(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "Measured") {
			continue
		}
		if m := measuredSha.FindAllStringSubmatch(line, -1); len(m) > 0 {
			return m[len(m)-1][1]
		}
	}
	return ""
}

// designPointer is one backticked `path.ext[:symbol]` span.
type designPointer struct {
	text, path, symbol string
}

// designPointers is every span in text that looks like a path, deduped by
// spelling. A URL, a flag, and a `file:42` line reference are skipped: a line
// number moves with every edit and says nothing about whether the code did.
// So is another design doc: docs move by hand, and this is about the code.
func designPointers(text string) []designPointer {
	var out []designPointer
	seen := map[string]bool{}
	for _, m := range backtickSpan.FindAllStringSubmatch(text, -1) {
		s := m[1]
		if seen[s] || strings.Contains(s, "://") || strings.HasPrefix(s, "-") {
			continue
		}
		seen[s] = true
		p, rest, hasSymbol := strings.Cut(s, ":")
		var symbol string
		if hasSymbol {
			if rest == "" || rest[0] >= '0' && rest[0] <= '9' {
				continue
			}
			ids := identifier.FindAllString(rest, -1)
			if len(ids) == 0 {
				continue
			}
			symbol = ids[len(ids)-1] // `(*shift).pick` is pick
		}
		p = strings.TrimPrefix(p, "./")
		if !pointerPath.MatchString(p) || strings.HasPrefix(p, planDocsDir+"/") {
			continue
		}
		out = append(out, designPointer{text: s, path: p, symbol: symbol})
	}
	return out
}

// gitTree is one commit's file list, indexed for designPointer resolution.
type gitTree struct {
	files []string
	has   map[string]bool
}

func readGitTree(ctx context.Context, cfg config, rev string) (gitTree, error) {
	out, err := git(ctx, cfg, "ls-tree", "-r", "-z", "--name-only", rev)
	if err != nil {
		return gitTree{}, err
	}
	t := gitTree{has: map[string]bool{}}
	for _, f := range strings.Split(string(out), "\x00") {
		if f == "" {
			continue
		}
		t.files = append(t.files, f)
		t.has[f] = true
	}
	return t, nil
}

// resolve is every file p names in t: the exact path, else every path ending
// in it. Docs write `stats.go` as often as `cmd/polako/stats.go`, so a bare
// name finds its file that way. A pointer with a directory never falls back
// to its base name alone: a proposed `skills/new/SKILL.md` would find every
// existing SKILL.md, and then never read as new.
func (t gitTree) resolve(p string) []string {
	if t.has[p] {
		return []string{p}
	}
	var out []string
	for _, f := range t.files {
		if strings.HasSuffix(f, "/"+p) {
			out = append(out, f)
		}
	}
	return out
}

// driftBaseline is the commit a draft was measured on: its Measured sha if
// git knows it, else the commit that added the doc. "" when neither reads.
func driftBaseline(ctx context.Context, cfg config, doc, text string) string {
	if sha := measuredBaseline(text); sha != "" {
		if out, err := git(ctx, cfg, "rev-parse", "--verify", "--quiet", sha+"^{commit}"); err == nil {
			return strings.TrimSpace(string(out))
		}
	}
	out, err := git(ctx, cfg, "log", "--follow", "--diff-filter=A", "--format=%H", "--", doc)
	if err != nil {
		return ""
	}
	lines := strings.Fields(string(out))
	if len(lines) == 0 {
		return ""
	}
	return lines[len(lines)-1] // oldest first add, if it was ever re-added
}

// readRenames is every file renamed or deleted between base and HEAD. -l0
// lifts diff.renameLimit: past it git quietly reports a rename as a delete,
// and an old baseline on a busy repo would read every move as gone. -M90%
// over git's 50%: small Go files share enough boilerplate that a deleted one
// and a proposed one added later pair up, and then neither is reported.
func readRenames(ctx context.Context, cfg config, base string) (renamed map[string]string, deleted map[string]bool, err error) {
	out, err := git(ctx, cfg, "diff", "-M90%", "-l0", "-z", "--name-status", "--diff-filter=RD", base, "HEAD")
	if err != nil {
		return nil, nil, err
	}
	renamed, deleted = map[string]string{}, map[string]bool{}
	tok := strings.Split(string(out), "\x00")
	for i := 0; i < len(tok); i++ {
		switch {
		case strings.HasPrefix(tok[i], "R") && i+2 < len(tok):
			renamed[tok[i+1]] = tok[i+2]
			i += 2
		case tok[i] == "D" && i+1 < len(tok):
			deleted[tok[i+1]] = true
			i++
		}
	}
	return renamed, deleted, nil
}

// readBlobs is each "<rev>:<path>" object's content, from one
// `git cat-file --batch`. A missing object is left out.
func readBlobs(ctx context.Context, cfg config, objects []string) (map[string][]byte, error) {
	blobs := map[string][]byte{}
	if len(objects) == 0 {
		return blobs, nil
	}
	out, err := captureIn(ctx, cfg.dir, cfg.env, strings.NewReader(strings.Join(objects, "\n")+"\n"),
		"git", "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	for _, obj := range objects {
		header, rest, ok := bytes.Cut(out, []byte("\n"))
		if !ok {
			break
		}
		fields := strings.Fields(string(header))
		if len(fields) != 3 {
			out = rest // "<obj> missing"
			continue
		}
		size, err := strconv.Atoi(fields[2])
		if err != nil || size > len(rest) {
			break
		}
		blobs[obj] = rest[:size]
		out = bytes.TrimPrefix(rest[size:], []byte("\n"))
	}
	return blobs, nil
}

// readDesignDrift compares doc's pointers at its baseline against head. ok
// is false when git couldn't say, and then nothing is judged.
func readDesignDrift(ctx context.Context, cfg config, doc, text string, head gitTree) (designDrift, bool) {
	base := driftBaseline(ctx, cfg, doc, text)
	if base == "" {
		return designDrift{}, false
	}
	baseTree, err := readGitTree(ctx, cfg, base)
	if err != nil {
		return designDrift{}, false
	}
	renamed, deleted, err := readRenames(ctx, cfg, base)
	if err != nil {
		return designDrift{}, false
	}
	targets := map[string]bool{}
	for _, to := range renamed {
		targets[to] = true
	}

	type judged struct {
		p             designPointer
		then, now     []string
		moved, isGone bool
	}
	var all []judged
	var objects []string
	for _, p := range designPointers(text) {
		j := judged{p: p, then: baseTree.resolve(p.path)}
		for _, f := range j.then {
			switch to, ok := renamed[f]; {
			case deleted[f]:
			case ok:
				j.now, j.moved = append(j.now, to), true
			default:
				j.now = append(j.now, f)
			}
		}
		if len(j.then) > 0 && len(j.now) == 0 {
			j.isGone = true
		}
		if p.symbol != "" && len(j.now) > 0 {
			for _, f := range j.then {
				objects = append(objects, base+":"+f)
			}
			for _, f := range j.now {
				objects = append(objects, "HEAD:"+f)
			}
		}
		all = append(all, j)
	}
	blobs, err := readBlobs(ctx, cfg, objects)
	if err != nil {
		return designDrift{}, false
	}
	anyHas := func(rev string, files []string, symbol string) bool {
		for _, f := range files {
			if symbolPattern(f, symbol).Match(blobs[rev+":"+f]) {
				return true
			}
		}
		return false
	}

	d := designDrift{baseline: base}
	seen := map[string]bool{}
	add := func(list *[]string, key string, p designPointer) {
		if !seen[key] {
			seen[key] = true
			*list = append(*list, p.text)
		}
	}
	for _, j := range all {
		key := strings.Join(j.then, "\x00") + ":" + j.p.symbol
		switch {
		case len(j.then) == 0:
			var now []string
			for _, f := range head.resolve(j.p.path) {
				if !targets[f] {
					now = append(now, f)
				}
			}
			if len(now) > 0 {
				add(&d.new, "new:"+strings.Join(now, "\x00"), j.p)
			}
		case j.isGone:
			add(&d.gone, "gone:"+key, j.p)
		// A symbol the baseline didn't have is one the design proposes.
		case j.p.symbol != "" && anyHas(base, j.then, j.p.symbol) && !anyHas("HEAD", j.now, j.p.symbol):
			add(&d.gone, "gone:"+key, j.p)
		case j.moved:
			add(&d.moved, "moved:"+key, j.p)
		}
	}
	return d, true
}

// symbolPattern is what counts as file still having symbol. In Go it's a
// declaration — func, method, type, var, const, or a name opening a line in
// a grouped block or struct — since a comment or a caller still naming a
// deleted function would otherwise keep it alive. Elsewhere, a whole word.
func symbolPattern(file, symbol string) *regexp.Regexp {
	name := regexp.QuoteMeta(symbol)
	if !strings.HasSuffix(file, ".go") {
		return regexp.MustCompile(`\b` + name + `\b`)
	}
	return regexp.MustCompile(`(?m)^\s*(?:func\s+(?:\([^)]*\)\s*)?` + name + `\b|(?:type|var|const)\s+` + name +
		`\b|` + name + `(?:\s*=|\s+[A-Za-z*\[]))`)
}

// reasons is why this drift makes a draft stale. A move alone doesn't: the
// design's facts still hold, only a path changed.
func (d designDrift) reasons() []string {
	var out []string
	if n := len(d.gone); n > 0 {
		verb := "things it points at are gone"
		if n == 1 {
			verb = "thing it points at is gone"
		}
		out = append(out, fmt.Sprintf("%d %s (%s)", n, verb, someNames(d.gone)))
	}
	if n := len(d.new); n > 0 {
		verb := "files it proposes exist now"
		if n == 1 {
			verb = "file it proposes exists now"
		}
		out = append(out, fmt.Sprintf("%d %s (%s)", n, verb, someNames(d.new)))
	}
	return out
}

// someNames names at most two, then how many more.
func someNames(names []string) string {
	switch len(names) {
	case 1:
		return names[0]
	case 2:
		return names[0] + " and " + names[1]
	}
	return fmt.Sprintf("%s, %s and %d more", names[0], names[1], len(names)-2)
}

// markDriftedDrafts reads each draft's drift and adds its reasons to the
// ones markStaleDrafts set. Best-effort, like docCommitTimes: a draft git
// can't read is left as it was.
func markDriftedDrafts(ctx context.Context, cfg config, plans *planDocsSnapshot) {
	if !plans.checkout {
		return
	}
	var head *gitTree
	for i := range plans.docs {
		d := &plans.docs[i]
		if d.state != planDraft || d.path == designsReadmePath || d.nameTaken {
			continue
		}
		text, err := os.ReadFile(filepath.Join(cfg.dir, filepath.FromSlash(d.path)))
		if err != nil {
			continue
		}
		if head == nil {
			t, err := readGitTree(ctx, cfg, "HEAD")
			if err != nil {
				return
			}
			head = &t
		}
		drift, ok := readDesignDrift(ctx, cfg, d.path, string(text), *head)
		if !ok {
			continue
		}
		d.drift = &drift
		d.staleReasons = append(d.staleReasons, drift.reasons()...)
	}
}
