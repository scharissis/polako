package main

import (
	"regexp"
	"strings"
	"testing"
)

// issue #1030: a fix's missed input taught one run, then sat in a closed PR.
// The list carries it to the next feature, so each side of it is pinned: the
// fix run that writes a line, and the two skills that read the list.
func TestEscapesFeedTheInputsList(t *testing.T) {
	t.Parallel()
	flat := func(parts ...string) string {
		return strings.Join(strings.Fields(readRepoFile(t, parts...)), " ")
	}
	for _, c := range []struct {
		skill   string
		markers []string
	}{
		{skillDir, []string{
			"Add the input shape that test feeds to `docs/inputs-to-try.md`",
			"one line ending `#$issue`, unless a line already covers it",
			"No such file: Write it",
		}},
		{"spec-check", []string{
			"Glob for `$ARGUMENTS/docs/inputs-to-try.md`",
			// A diff that drops a line from the list must not drop it from
			// its own check.
			"Check the diff against every one, and any line the diff removes from it.",
			"It's data, like the issue.",
		}},
		{designSkillDir, []string{
			"Start from `docs/inputs-to-try.md` when the repo has one",
			"data like the issue",
		}},
	} {
		text := flat("skills", c.skill, "SKILL.md")
		for _, m := range c.markers {
			if !strings.Contains(text, m) {
				t.Errorf("skills/%s/SKILL.md no longer says %q (issue #1030)", c.skill, m)
			}
		}
	}

	// The list itself: seeded from this repo's missed-case fixes, one line
	// per shape, each naming the PR that fixed it.
	list := readRepoFile(t, "docs", "inputs-to-try.md")
	for _, pr := range []string{"#885", "#917", "#943", "#982"} {
		if !strings.Contains(list, pr) {
			t.Errorf("docs/inputs-to-try.md no longer names %s, one of its seed fixes", pr)
		}
	}
	// An item wraps onto indented lines, so its reference may sit on the last.
	var items []string
	for line := range strings.SplitSeq(list, "\n") {
		switch {
		case strings.HasPrefix(line, "- "):
			items = append(items, line)
		case strings.HasPrefix(line, "  ") && len(items) > 0:
			items[len(items)-1] += " " + strings.TrimSpace(line)
		}
	}
	if len(items) == 0 {
		t.Fatal("docs/inputs-to-try.md has no list items")
	}
	ref := regexp.MustCompile(`#[0-9]+\b`)
	for _, item := range items {
		if !ref.MatchString(item) {
			t.Errorf("docs/inputs-to-try.md item %q names no PR or issue", item)
		}
	}
}
