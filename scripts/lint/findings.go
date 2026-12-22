package main

import (
	"encoding/json"
	"fmt"
	"go/build"
	"path/filepath"
	"sort"
)

type finding struct {
	file      string // repo-relative, slash-separated
	line, col int
	name      string
}

// key leaves the line out, so an allowlist entry survives edits above it.
func (f finding) key() string { return f.file + ": " + f.name }

// parseDeadcode reads deadcode -json's package list.
func parseDeadcode(raw []byte, root string) ([]finding, error) {
	var pkgs []struct {
		Funcs []struct {
			Name     string
			Position struct {
				File      string
				Line, Col int
			}
		}
	}
	if err := json.Unmarshal(raw, &pkgs); err != nil {
		return nil, fmt.Errorf("reading its -json output: %v", err)
	}
	var out []finding
	for _, p := range pkgs {
		for _, fn := range p.Funcs {
			file := fn.Position.File
			if filepath.IsAbs(file) {
				if rel, err := filepath.Rel(root, file); err == nil {
					file = rel
				}
			}
			out = append(out, finding{file: filepath.ToSlash(file), line: fn.Position.Line, col: fn.Position.Col, name: fn.Name})
		}
	}
	return out, nil
}

// builds reports whether t's build includes file, by its name and build
// constraints.
func builds(t target, file string) bool {
	ctx := build.Default
	ctx.GOOS, ctx.GOARCH = t.goos, t.goarch
	native := filepath.FromSlash(file)
	ok, err := ctx.MatchFile(filepath.Dir(native), filepath.Base(native))
	// A file deadcode just parsed can't fail to open; if it somehow does,
	// count it as built, so the finding needs that target's report too.
	return err != nil || ok
}

// unreached is what no target reaches: a finding stays only if every target
// whose build includes its file reported it. So a function only a
// _windows.go file calls passes, since the windows run reaches it, and dead
// code inside a _windows.go file still fails, since only windows builds it.
func unreached(reports map[target][]finding, builds func(target, string) bool) []finding {
	found := map[string]finding{}
	by := map[string]map[target]bool{}
	for t, fs := range reports {
		for _, f := range fs {
			k := f.key()
			found[k] = f
			if by[k] == nil {
				by[k] = map[target]bool{}
			}
			by[k][t] = true
		}
	}
	var out []finding
	for k, f := range found {
		dead := true
		for t := range reports {
			if builds(t, f.file) && !by[k][t] {
				dead = false
				break
			}
		}
		if dead {
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].file != out[j].file {
			return out[i].file < out[j].file
		}
		return out[i].line < out[j].line
	})
	return out
}

// applyAllowlist drops allowed findings, and returns the entries that matched
// none, sorted.
func applyAllowlist(fs []finding, allow map[string]string) (kept []finding, stale []string) {
	used := map[string]bool{}
	for _, f := range fs {
		if _, ok := allow[f.key()]; ok {
			used[f.key()] = true
			continue
		}
		kept = append(kept, f)
	}
	for k := range allow {
		if !used[k] {
			stale = append(stale, k)
		}
	}
	sort.Strings(stale)
	return kept, stale
}
