package main

// Health's memory (docs/designs/health-loop.md, ticket 3). The skill reads only
// the last 50 closed titles, a few days' worth on a busy repo, so a finding
// somebody closed came back within days. So before the run the binary hands it
// everything health ever filed, off the ledger (healthledger.go), by what
// became of it.
//
// A marker names a file, and files move. A declined finding whose file was
// renamed would no longer match the one the run is about to make, so each
// path is followed from the commit its issue was filed at.

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

// healthMemoryPath is where health writes the memory file, beside the history
// and dead-code files.
const healthMemoryPath = ".polako-scratch/health-memory.md"

// healthMemory is one issue per finding, newest first, by where it stands.
// skip is set, and nothing is handed to the run, when GitHub wouldn't say.
type healthMemory struct {
	declined, open, built []healthIssue
	truncated             bool
	skip                  string
}

// hand is whether there is anything to tell the run.
func (m healthMemory) hand() bool {
	return m.skip == "" && len(m.declined)+len(m.open)+len(m.built) > 0
}

// readHealthMemory never fails the run: the other lenses still work without
// it, and the skill still reads the open backlog itself.
func readHealthMemory(ctx context.Context, cfg config) healthMemory {
	led, err := readHealthLedger(ctx, cfg)
	if err != nil {
		return healthMemory{skip: err.Error()}
	}
	// Before the findings are told apart: one declined at the old path and
	// filed again at the new one is a single finding, and it's open.
	followFindingPaths(ctx, cfg, led.issues)
	m := healthMemory{truncated: led.truncated}
	for _, is := range led.findings() {
		switch is.state {
		case healthDeclined:
			m.declined = append(m.declined, is)
		case healthBuilt:
			m.built = append(m.built, is)
		default:
			m.open = append(m.open, is)
		}
	}
	return m
}

// followFindingPaths moves each marker's path to where its file is now. A path
// that's still in the tree, that git can't follow, or whose commit this clone
// lacks stays as it was filed.
func followFindingPaths(ctx context.Context, cfg config, issues []healthIssue) {
	// Markers count from the repo's root, and -dir may be a folder below it.
	if top, err := git(ctx, cfg, "rev-parse", "--show-toplevel"); err == nil {
		cfg.dir = filepath.FromSlash(strings.TrimSpace(string(top)))
	}
	head, err := readGitTree(ctx, cfg, "HEAD")
	if err != nil {
		return
	}
	bySHA := map[string]map[string]string{}
	for i := range issues {
		is := &issues[i]
		if is.marker == (findingMarker{}) || head.has[is.marker.path] {
			continue
		}
		renamed, ok := bySHA[is.sha]
		if !ok {
			// A failed read leaves nil, which moves nothing.
			renamed, _, _ = readRenames(ctx, cfg, is.sha, head)
			bySHA[is.sha] = renamed
		}
		if to := renamed[is.marker.path]; to != "" && historyPathIsPlain(to) {
			is.marker.path = to
		}
	}
}

// line is the one line health prints before its run.
func (m healthMemory) line() string {
	switch {
	case m.skip != "":
		return "Memory: skipped, so this run may propose something you closed — couldn't read what health filed before: " + m.skip
	case !m.hand() && !m.truncated:
		return "Memory: health has filed nothing here yet"
	}
	s := fmt.Sprintf("Memory: of the findings health filed before, %d declined, %d open, %d built",
		len(m.declined), len(m.open), len(m.built))
	if m.truncated {
		s += fmt.Sprintf(" (only the newest %d issues were read)", healthLedgerLimit)
	}
	return s
}

// file renders the memory file the run is handed.
func (m healthMemory) file() string {
	var b strings.Builder
	b.WriteString("# Memory\n\nWhat health filed in this repo before, newest first: the finding's marker,\n" +
		"its issue and the issue's title. A marker's path is where the file is now.\n")
	if m.truncated {
		fmt.Fprintf(&b, "Only the newest %d issues were read, so older findings are missing.\n", healthLedgerLimit)
	}
	for _, s := range []struct {
		head, means string
		issues      []healthIssue
	}{
		{"Declined", "A person closed these without building them.", m.declined},
		{"Open", "These wait on a person or on a run.", m.open},
		{"Built", "These were fixed.", m.built},
	} {
		fmt.Fprintf(&b, "\n## %s\n\n%s\n\n", s.head, s.means)
		if len(s.issues) == 0 {
			b.WriteString("None.\n")
		}
		for _, is := range s.issues {
			marker := healthUnmarked
			if is.marker != (findingMarker{}) {
				marker = "`" + safeTitle(is.marker.String()) + "`"
			}
			// Kept to one line, a title can't pass for a heading or another
			// entry.
			fmt.Fprintf(&b, "- %s #%d: %s\n", marker, is.number, safeTitle(is.title))
		}
	}
	return b.String()
}

// writeHealthMemory writes the file for the run and returns the path the
// prompt names, or "" when there's nothing to hand or it can't.
func writeHealthMemory(cfg config, m healthMemory) (prompt string, cleanup func()) {
	if !m.hand() {
		return "", func() {}
	}
	return writeHealthScratch(cfg, healthMemoryPath, m.file(), "memory")
}
