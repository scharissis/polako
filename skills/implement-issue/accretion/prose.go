package main

import (
	"fmt"
	"io"
	"os"

	"github.com/scharissis/polako/internal/prose"
)

// runProse is -prose: the file's word count against limit, then a line per
// broken writing rule. Only the count decides over. A hit is a sentence to
// reword, and some, a required line full of commands say, are right to stay.
func runProse(w io.Writer, path string, limit int) (over bool, err error) {
	if limit <= 0 {
		return false, fmt.Errorf("-prose needs -max, the word limit; for a PR body pass -max 200")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return false, fmt.Errorf("reading the text to check: %w; -prose takes an absolute path", err)
	}
	r := prose.Check(string(b))
	if over = r.Words > limit; over {
		fmt.Fprintf(w, "%d words, %d over the limit of %d\n", r.Words, r.Words-limit, limit)
	} else {
		fmt.Fprintf(w, "%d words, within the limit of %d\n", r.Words, limit)
	}
	for _, h := range r.Hits {
		fmt.Fprintf(w, "line %d: %s\n", h.Line, h.Problem)
	}
	return over, nil
}
