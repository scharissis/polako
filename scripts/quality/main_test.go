package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/scharissis/polako/internal/quality"
)

// The counting is internal/quality's, tested there; this is the tables.
func TestText(t *testing.T) {
	r := quality.Report{
		Ref:    "0123456789abcdef",
		Months: []quality.Row{{Period: "2026-01", PRs: 4, FixPRs: 2, Traced: 2, FixFix: 1, Old7: 2, Fixed7: 1}},
		All:    quality.Row{Period: "all", PRs: 4, FixPRs: 2, Traced: 2, FixFix: 1, Old7: 2, Fixed7: 1},
		Hotspots: []quality.Hotspot{
			{File: "app.go", PRs: 4, Fixes: 3, FixedBy: []int{2, 3, 9}},
		},
	}
	var out bytes.Buffer
	printReport(&out, r)
	for _, want := range []string{"quality: 0123456", "2026-01", "1/2 50%", "app.go", "3 of 4 PRs"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}

func TestBadSince(t *testing.T) {
	err := run([]string{"-since", "yesterday"}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "-since wants a date") {
		t.Errorf("run -since yesterday: err = %v, want the date hint", err)
	}
}
