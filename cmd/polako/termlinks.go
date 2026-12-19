package main

// OSC 8 hyperlinks: a number on screen that opens its PR or issue on a click.
// A terminal that doesn't know the sequence prints its bytes or drops the
// text, and nothing in-band says which, so links go only to terminals known
// to render them. Unknown means no links: the URL column stays, and nothing
// is lost but a click.

import (
	"strconv"
	"strings"
	"unicode"
)

// termLinks reports whether the terminal getenv describes renders OSC 8
// links. The one place that decides it, so every caller agrees. tmux and
// screen sit between polako and the real terminal and pass the sequence on
// only when set up to, so either one means no.
func termLinks(getenv func(string) string) bool {
	term := getenv("TERM")
	if getenv("TMUX") != "" || strings.HasPrefix(term, "screen") || strings.HasPrefix(term, "tmux") {
		return false
	}
	switch getenv("TERM_PROGRAM") {
	case "iTerm.app", "WezTerm", "vscode", "ghostty", "Hyper", "rio":
		return true
	}
	if getenv("KITTY_WINDOW_ID") != "" || getenv("WT_SESSION") != "" || getenv("WEZTERM_EXECUTABLE") != "" {
		return true
	}
	if term == "xterm-kitty" || term == "xterm-ghostty" || term == "foot" || strings.HasPrefix(term, "foot-") {
		return true
	}
	// VTE (GNOME Terminal, Tilix and the rest) has rendered them since 0.50.
	if v, err := strconv.Atoi(getenv("VTE_VERSION")); err == nil && v >= 5000 {
		return true
	}
	return false
}

// oscLink wraps text in an OSC 8 link to url. url is GitHub's own PR URL or
// one built from the repo's name and a number, never issue text; a control
// character in it, which could end the sequence early, drops the link.
func oscLink(url, text string) string {
	if url == "" || strings.ContainsFunc(url, unicode.IsControl) {
		return text
	}
	return "\x1b]8;;" + url + "\x1b\\" + text + "\x1b]8;;\x1b\\"
}
