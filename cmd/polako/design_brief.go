package main

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// briefNamesAFile catches the operator who typed a path and forgot $(cat …)
// (issue #904): filed as is, the path became the request and leaked a home
// directory onto a public issue. It refuses rather than reads the file — a
// mistyped path could post a private file to a public thread. A quoted `~`
// never met the shell, so it is expanded here. A directory found by stat isn't
// refused: the $(cat) hint wouldn't fit it, and a one-word idea may share a
// name with one. One line, not one word: a path can hold a space ("My Notes"),
// and a stat of a one-line idea finds nothing. One word anchored like a path
// is refused even when nothing is there — a typo'd name leaks the home
// directory just the same, and no idea starts with `/` or `./`.
func briefNamesAFile(brief string) bool {
	if brief == "" || strings.ContainsAny(brief, "\r\n") {
		return false
	}
	if !strings.ContainsFunc(brief, unicode.IsSpace) && briefAnchoredLikeAPath(brief) {
		return true
	}
	p := brief
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		p = filepath.Join(home, rest)
	}
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func briefAnchoredLikeAPath(brief string) bool {
	if filepath.IsAbs(brief) {
		return true
	}
	for _, prefix := range []string{"/", "~/", "./", "../", `.\`, `..\`} {
		if strings.HasPrefix(brief, prefix) {
			return true
		}
	}
	return false
}
