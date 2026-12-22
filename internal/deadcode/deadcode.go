// Package deadcode reads x/tools' deadcode across the platforms a Go repo
// builds for. scripts/lint runs it on this repo, and `polako health` on the
// repo it audits; both take the tool at Pkg, so the two can't drift apart.
//
// An unused function counts only if every GOOS that builds its file finds
// it unused, so a helper only a _windows.go file calls passes on Linux.
package deadcode

import (
	"encoding/json"
	"fmt"
	"go/build"
	"path/filepath"
	"sort"
	"strings"
)

// Pkg is the pinned tool, installed by version so it never enters go.mod.
const Pkg = "golang.org/x/tools/cmd/deadcode@v0.54.0"

// Version is Pkg's version, for messages.
func Version() string {
	_, v, _ := strings.Cut(Pkg, "@")
	return v
}

// Target is one platform a run is for.
type Target struct{ GOOS, GOARCH string }

func (t Target) String() string { return t.GOOS + "/" + t.GOARCH }

// Targets is one target per GOOS polako's release.yml builds. The tool only
// sees the files a target's build includes, so each GOOS gets its own run.
// No file polako has is tagged by arch, so one arch per GOOS is enough.
// TestTargets holds this list to release.yml. Health runs the same list on
// other repos, as issue #1045 asked; a caller in a file only another
// platform builds is unseen there, which its file says.
var Targets = []Target{{"linux", "amd64"}, {"darwin", "arm64"}, {"windows", "amd64"}}

// Finding is one function deadcode reported.
type Finding struct {
	File      string // relative to the root Parse was given, slash-separated
	Line, Col int
	Name      string // deadcode's name: "Func", or "Type.Method" for a method
	Pkg       string // the package's import path
	PkgName   string // the package's name: "main" for a command
}

// Key leaves the line out, so a finding is the same one across platforms
// and across edits above it.
func (f Finding) Key() string { return f.File + ": " + f.Name }

// Parse reads deadcode -json's package list. Paths under root come back
// relative to it; others stay as deadcode printed them.
func Parse(raw []byte, root string) ([]Finding, error) {
	var pkgs []struct {
		Name, Path string
		Funcs      []struct {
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
	roots := []string{root}
	// go list may name files by the resolved path, /private/var for macOS's
	// /var, while the caller holds the one it was given.
	if real, err := filepath.EvalSymlinks(root); err == nil && real != root {
		roots = append(roots, real)
	}
	var out []Finding
	for _, p := range pkgs {
		for _, fn := range p.Funcs {
			file := fn.Position.File
			if filepath.IsAbs(file) {
				for _, r := range roots {
					if rel, err := filepath.Rel(r, file); err == nil && !strings.HasPrefix(rel, "..") {
						file = rel
						break
					}
				}
			}
			out = append(out, Finding{File: filepath.ToSlash(file), Line: fn.Position.Line, Col: fn.Position.Col,
				Name: fn.Name, Pkg: p.Path, PkgName: p.Name})
		}
	}
	return out, nil
}

// Builds reports whether t's build includes file, a path under root, by its
// name and build constraints.
func Builds(root string) func(Target, string) bool {
	return func(t Target, file string) bool {
		ctx := build.Default
		ctx.GOOS, ctx.GOARCH = t.GOOS, t.GOARCH
		native := filepath.FromSlash(file)
		if !filepath.IsAbs(native) {
			native = filepath.Join(root, native)
		}
		ok, err := ctx.MatchFile(filepath.Dir(native), filepath.Base(native))
		// A file deadcode just parsed can't fail to open; if it somehow does,
		// count it as built, so the finding needs that target's report too.
		return err != nil || ok
	}
}

// Unreached is what no target reaches: a finding stays only if every target
// whose build includes its file reported it. So a function only a
// _windows.go file calls passes, since the windows run reaches it, and dead
// code inside a _windows.go file still counts, since only windows builds it.
func Unreached(reports map[Target][]Finding, builds func(Target, string) bool) []Finding {
	found := map[string]Finding{}
	by := map[string]map[Target]bool{}
	for t, fs := range reports {
		for _, f := range fs {
			k := f.Key()
			found[k] = f
			if by[k] == nil {
				by[k] = map[Target]bool{}
			}
			by[k][t] = true
		}
	}
	var out []Finding
	for k, f := range found {
		dead := true
		for t := range reports {
			if builds(t, f.File) && !by[k][t] {
				dead = false
				break
			}
		}
		if dead {
			out = append(out, f)
		}
	}
	Sort(out)
	return out
}

// Sort orders findings by file, then line.
func Sort(fs []Finding) {
	sort.Slice(fs, func(i, j int) bool {
		if fs[i].File != fs[j].File {
			return fs[i].File < fs[j].File
		}
		return fs[i].Line < fs[j].Line
	})
}
