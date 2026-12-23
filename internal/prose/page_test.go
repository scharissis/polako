package prose

import "testing"

func TestLongSentences(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       int
	}{
		{"at the limit", words(MaxSentenceWords) + ".", 0},
		{"one over", words(MaxSentenceWords+1) + ".", 1},
		{"one over, opted out", words(MaxSentenceWords+1) + ". " + OptOut, 0},
		{"two short cells", "| a | b |\n| - | - |\n| " + words(20) + " | " + words(20) + " |", 0},
		{"one long cell", "| a | b |\n| - | - |\n| x | " + words(MaxSentenceWords+1) + " |", 1},
	} {
		if got := len(LongSentences(ParsePage(tc.text))); got != tc.want {
			t.Errorf("%s: %d long sentences, want %d", tc.name, got, tc.want)
		}
	}
}
