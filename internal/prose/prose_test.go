package prose

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func words(n int) string { return strings.TrimSpace(strings.Repeat("word ", n)) }

func TestCheckFindsEachKindOfHit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, text string
		words      int
		want       []string // "line: start of the problem", in order
	}{
		{"35 words is fine", words(35) + ".", 35, nil},
		{"36 words is not", words(36) + ".", 36, []string{"1: a 36-word sentence"}},
		{"long sentence over a line end", "Short one. " + words(20) + "\n" + words(20) + ".", 42, []string{"1: a 40-word sentence"}},
		{"a hit names its sentence's line", "One.\nTwo here.\nIt simply works.", 6, []string{`3: "simply" is filler`}},
		{"a third code names", "Now `a` works.", 3, []string{"1: code names are 1 of 3 words"}},
		{"under a third", "Now `a` works well.", 4, nil},
		{"code counts in its own sentence", "This one has no code. Then `a` and `b`.", 9, []string{"1: code names are 2 of 4 words"}},
		{"a span is one word, whatever is in it", "It runs `go test ./... -run X` for you.", 5, nil},
		{"a span over a line end", "This runs `go test -run X -- a\n-> b` and it simply passes for `me` too.", 10, []string{`1: "simply" is filler`}},
		{"a span ending its paragraph's second line", "This one runs `go\ntest`\nand then some more words here.", 10, nil},
		{"a span opening its line", words(20) + "\n`go\ntest` " + words(20) + ".", 41, []string{"1: a 41-word sentence"}},
		{"a span closing at its second line's start", "This runs `go ->\n` for all of us today.", 8, nil},
		{"a rule on its own", "Two words.\n\n---\n", 2, nil},
		{"a rule on the first line", "---\nTwo words.", 2, nil},
		{"a table on the last line", "Two words.\n\n| A |\n| --- |\n| x |", 2, nil},
		{"a stray backtick", "This ` is stray here.\n\nAnd `so` is this one.", 9, nil},
		{"a stray backtick before a list", "This ` is stray here.\n- And ` so is this one.", 9, nil},
		{"a backtick inside a longer span", "You can write ``a`b`` in here.", 6, nil},
		{"arrow", "It grew from 566→586 today.", 5, []string{"1: an arrow"}},
		{"arrow between code spans", "The name went from `a`→`b` in this one change.", 9, []string{"1: an arrow"}},
		{"typed arrow", "The count went up -> good.", 5, []string{"1: an arrow"}},
		{"arrow in code", "The body holds the `a -> b` text.", 6, nil},
		{"em dash", "It fails — no token.", 4, []string{"1: a dash"}},
		{"unspaced em dash", "It fails—no token at all.", 5, []string{"1: a dash"}},
		{"en dash and hyphens", "It fails – no token.\n\nIt fails -- no token.\n\nIt fails - no token.", 12, []string{"1: a dash", "3: a dash", "5: a dash"}},
		{"two dashes in one sentence are one hit", "A shift — a long one — ends.", 6, []string{"1: a dash"}},
		{"ranges and compounds", "Wait 2–4 well-timed minutes.", 4, nil},
		{"list markers are not dashes", "- one thing\n  - nested thing\n> - quoted thing\n\n1. first\n2) second", 8, nil},
		{"misspelt brand", "Open it on Github.", 4, []string{`1: "Github" is misspelt`}},
		{"brand over a line end", "Run Claude\nCode first.", 4, nil},
		{"two hits in one sentence", "It just works — really.", 4, []string{"1: a dash", `1: "just" is filler`}},
		{"heading ends without a stop", "## Summary\n" + words(35) + ".", 36, nil},
		{"links and comments", "See [the page](https://example.com/a-b) <!-- a → b --> and https://example.com/just.", 5, nil},
		{"empty", "", 0, nil},
		{"only whitespace", " \n\t\n", 0, nil},
	} {
		r := Check(tc.text)
		if r.Words != tc.words {
			t.Errorf("%s: %d words, want %d", tc.name, r.Words, tc.words)
		}
		if len(r.Hits) != len(tc.want) {
			t.Errorf("%s: got hits %+v, want %q", tc.name, r.Hits, tc.want)
			continue
		}
		for i, h := range r.Hits {
			if got := fmt.Sprintf("%d: %s", h.Line, h.Problem); !strings.HasPrefix(got, tc.want[i]) {
				t.Errorf("%s: hit %d is %q, want it to start %q", tc.name, i, got, tc.want[i])
			}
		}
	}
}

// A PR body's evidence, tables and polako's own blocks are not the writer's
// words, so neither the count nor the hits may see them.
func TestCheckLeavesOutFencesTablesAndMarkedBlocks(t *testing.T) {
	t.Parallel()
	const noise = "Github just works — a → b"
	for _, tc := range []struct{ name, block string }{
		{"fence", "```\n" + noise + "\n```"},
		{"fence with a language", "```bash\n" + noise + "\n```"},
		{"tilde fence", "~~~\n" + noise + "\n```\n~~~"},
		{"fence deep in a list", "    ```\n    " + noise + "\n    ```"},
		{"fence on a bullet's own line", "- ```bash\n  " + noise + "\n  ```"},
		{"fence on a numbered item's own line", "1. ```\n   " + noise + "\n   ```"},
		{"quoted fence", "> ```\n> " + noise + "\n> ```"},
		{"quoted fence nobody closed", "> ```\n> " + noise},
		{"table", "| A | B |\n| --- | :-: |\n| " + noise + " | x |"},
		{"table without outer pipes", "A | B\n--- | ---\n" + noise + " | x"},
		{"marked block", "<!-- polako:ran-on -->\n" + noise + "\n\n- " + noise + "\n<!-- /polako:ran-on -->"},
		{"marked block with an argument", "<!-- polako:gen verbs -->\n" + noise + "\n<!-- /polako:gen -->"},
		{"begin and end block", "<!-- polako:style:begin -->\n" + noise + "\n<!-- polako:style:end -->"},
		{"bare begin and end block", "<!-- polako:begin -->\n" + noise + "\n<!-- polako:end -->"},
		{"marked block holding a fence", "<!-- polako:cost -->\n```\n<!-- /polako:cost -->\n```\n" + noise + "\n<!-- /polako:cost -->"},
	} {
		body := "Two words.\n\n" + tc.block + "\n\nThree more words.\n"
		for ending, text := range map[string]string{"\\n": body, "\\r\\n": strings.ReplaceAll(body, "\n", "\r\n")} {
			if r := Check(text); r.Words != 5 || len(r.Hits) != 0 {
				t.Errorf("%s, %s: got %d words and hits %+v, want 5 and none", tc.name, ending, r.Words, r.Hits)
			}
		}
	}
}

// What only looks like an uncounted block still counts, or a stray marker
// would hide the rest of a body from the limit.
func TestCheckCountsWhatOnlyLooksLikeABlock(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, text string
		words      int
	}{
		{"marker with no end", "<!-- polako:cost -->\nTwo words.", 2},
		{"another block's end", "<!-- polako:cost -->\nTwo words.\n<!-- /polako:ran-on -->", 2},
		{"unclosed marker before a real block", "<!-- polako:cost -->\nTwo words.\n<!-- polako:cost -->\nhidden\n<!-- /polako:cost -->", 2},
		{"lone item marker", "<!-- polako:item=x/T2 -->\nTwo words.", 2},
		{"pipes and no table", "This | that is prose.\nMore of it.", 7},
		{"text after a table", "| A |\n| --- |\n| x |\n\nTwo words.", 2},
		{"heading right after a table", "| A |\n| --- |\n| x |\n## Two words", 2},
		{"list right after a table", "| A |\n| --- |\n| x |\n- two words", 2},
		{"code span that opens with three backticks", "```a``` is fine to say.\n\nTwo words.", 7},
	} {
		if r := Check(tc.text); r.Words != tc.words {
			t.Errorf("%s: %d words, want %d", tc.name, r.Words, tc.words)
		}
	}
}

func TestCheckReadsCRLFTheSame(t *testing.T) {
	t.Parallel()
	body := "## Summary\n\nIt simply works — a→b. " + words(20) + "\n" + words(20) + ".\n\n" +
		"```\nnot counted\n```\n\n| A |\n| --- |\n| not counted |\n\n" +
		"<!-- polako:ran-on -->\nnot counted\n<!-- /polako:ran-on -->\n\nRun `a`.\n"
	lf, crlf := Check(body), Check(strings.ReplaceAll(body, "\n", "\r\n"))
	if !reflect.DeepEqual(lf, crlf) {
		t.Errorf("line endings change the report:\n\\n:   %+v\n\\r\\n: %+v", lf, crlf)
	}
	if len(lf.Hits) != 5 {
		t.Errorf("got %d hits, want 5: %+v", len(lf.Hits), lf.Hits)
	}
}

func TestExcerptCutsOnlyPastEightWords(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]string{
		"a b c d e f g h":   `"a b c d e f g h"`,
		"a b c d e f g h i": `"a b c d e f g h …"`,
	} {
		if got := excerpt(s); got != want {
			t.Errorf("excerpt(%q) = %s, want %s", s, got, want)
		}
	}
}
