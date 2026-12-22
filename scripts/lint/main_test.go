package main

import (
	"slices"
	"testing"

	"github.com/scharissis/polako/internal/deadcode"
)

func TestApplyAllowlist(t *testing.T) {
	fs := []deadcode.Finding{{File: "a.go", Line: 3, Name: "kept"}, {File: "a.go", Line: 9, Name: "dead"}}
	kept, stale := applyAllowlist(fs, map[string]string{"a.go: kept": "why", "b.go: gone": "why"})
	var got []string
	for _, f := range kept {
		got = append(got, f.Name)
	}
	if !slices.Equal(got, []string{"dead"}) {
		t.Errorf("kept = %v, want [dead]", got)
	}
	if !slices.Equal(stale, []string{"b.go: gone"}) {
		t.Errorf("stale = %v, want the entry that matched nothing", stale)
	}
}
