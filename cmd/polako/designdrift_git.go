package main

// The git reads designdrift.go judges a draft with.

import (
	"bytes"
	"context"
	"strconv"
	"strings"
)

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
//
// A file renamed and then edited past 10% reads as a delete in that diff, so
// each delete is then followed through the renames commit by commit
// (followRenames): a chain that ends at a file head has is a rename.
func readRenames(ctx context.Context, cfg config, base string, head gitTree) (renamed map[string]string, deleted map[string]bool, err error) {
	renamed, deleted, err = readDirectRenames(ctx, cfg, base)
	if err != nil || len(deleted) == 0 {
		return renamed, deleted, err
	}
	steps, err := readRenameSteps(ctx, cfg, base)
	if err != nil {
		return nil, nil, err
	}
	for from, to := range followRenames(deleted, steps) {
		if head.has[to] {
			delete(deleted, from)
			renamed[from] = to
		}
	}
	return renamed, deleted, nil
}

func readDirectRenames(ctx context.Context, cfg config, base string) (renamed map[string]string, deleted map[string]bool, err error) {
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

// readRenameSteps is each commit's renames and deletes from base to HEAD,
// oldest first; a delete maps to "". Each commit is judged on its own, so a
// delete in one and a look-alike add in a later one never pair up.
// --topo-order: by date, clock skew or a merged branch can put b->c before
// a->b and break the chain.
func readRenameSteps(ctx context.Context, cfg config, base string) ([]map[string]string, error) {
	out, err := git(ctx, cfg, "log", "--topo-order", "--reverse", "--format=%x01", "-M90%", "-l0", "-z",
		"--name-status", "--diff-filter=RD", base+"..HEAD")
	if err != nil {
		return nil, err
	}
	var steps []map[string]string
	tok := strings.Split(string(out), "\x00")
	for i := 0; i < len(tok); i++ {
		t := strings.TrimLeft(tok[i], "\n")
		switch {
		case t == "\x01":
			steps = append(steps, map[string]string{})
		case strings.HasPrefix(t, "R") && i+2 < len(tok) && len(steps) > 0:
			steps[len(steps)-1][tok[i+1]] = tok[i+2]
			i += 2
		case t == "D" && i+1 < len(tok) && len(steps) > 0:
			steps[len(steps)-1][tok[i+1]] = ""
			i++
		}
	}
	return steps, nil
}

// followRenames is where each path ends up after steps, for the paths some
// step renamed. A step applies at once, so a swap in one commit is no chain.
// A delete ends a chain: a later file under the same name is a new one.
func followRenames(paths map[string]bool, steps []map[string]string) map[string]string {
	cur := map[string]string{}
	for p := range paths {
		cur[p] = p
	}
	for _, step := range steps {
		for p, at := range cur {
			switch to, ok := step[at]; {
			case !ok:
			case to == "":
				delete(cur, p)
			default:
				cur[p] = to
			}
		}
	}
	for p, at := range cur {
		if at == p {
			delete(cur, p)
		}
	}
	return cur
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
