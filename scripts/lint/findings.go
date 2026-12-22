package main

import (
	"sort"

	"github.com/scharissis/polako/internal/deadcode"
)

// applyAllowlist drops allowed findings, and returns the entries that matched
// none, sorted.
func applyAllowlist(fs []deadcode.Finding, allow map[string]string) (kept []deadcode.Finding, stale []string) {
	used := map[string]bool{}
	for _, f := range fs {
		if _, ok := allow[f.Key()]; ok {
			used[f.Key()] = true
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
