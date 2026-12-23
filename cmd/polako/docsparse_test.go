package main

// The parsing half of docsrefs_test.go: how an SVG splits into commands, which
// links a line holds, and the anchors GitHub gives headings. A markdown page is
// split by internal/prose.

import (
	"fmt"
	"html"
	"regexp"
	"strings"
	"unicode"

	"github.com/scharissis/polako/internal/prose"
)

var (
	underscores = regexp.MustCompile(`(^|[^\pL\pN])_+|_+([^\pL\pN]|$)`)
	svgText     = regexp.MustCompile(`(?s)<text\b[^>]*>(.*?)</text>`)
	xmlTag      = regexp.MustCompile(`<[^>]*>`)
)

// parseSVG keeps only `$ `-prompted text: an SVG's other lines are prose
// ("polako works unattended"), not commands.
func parseSVG(text string) []prose.Line {
	var lines []prose.Line
	for _, idx := range svgText.FindAllStringSubmatchIndex(text, -1) {
		inner := html.UnescapeString(xmlTag.ReplaceAllString(text[idx[2]:idx[3]], ""))
		inner = strings.TrimSpace(inner)
		if rest, ok := strings.CutPrefix(inner, "$ "); ok {
			lines = append(lines, prose.Line{N: 1 + strings.Count(text[:idx[0]], "\n"), Code: []string{rest}})
		}
	}
	return lines
}

// commandAt finds `polako <word>`, optionally behind a path (./polako,
// ./cmd/polako). A `polako` inside a module path or a plugin id has no space
// after it, so it never matches.
var commandAt = regexp.MustCompile(`(?:^|[\s"'(=$&|;])((?:[\w.~-]*/)*polako)[ \t]+([a-z][\w-]*)(.*)`)

var (
	quoted    = regexp.MustCompile(`"[^"]*"|'[^']*'`)
	cmdEnd    = regexp.MustCompile(`\s(?:\||;|&&|\|\||#|>)|[;)]|(?:^|\s)(?:[\w.~-]*/)*polako\s`)
	flagToken = regexp.MustCompile(`^-{1,2}([a-z][\w-]*)`)
)

// docCommand is one `polako <word> ...` a code string names. leads is true
// when it sits where a shell would run it — the start of the text, after a
// `$` prompt or after a shell separator. Output blocks hold prose too ("what
// polako still needs"), so only a leading one can be a misspelt verb; a
// known verb's flags are checked wherever it appears.
type docCommand struct {
	verb  string
	flags []string
	leads bool
}

func docCommands(code string) []docCommand {
	var cmds []docCommand
	for code != "" {
		m := commandAt.FindStringSubmatchIndex(code)
		if m == nil {
			break
		}
		before := strings.TrimSpace(code[:m[2]])
		cmd := docCommand{verb: code[m[4]:m[5]], leads: before == "" || before == "$"}
		for _, sep := range []string{"&&", "||", ";", "|", "$(", "("} {
			cmd.leads = cmd.leads || strings.HasSuffix(before, sep)
		}
		// Quoted arguments are blanked first, so neither a separator nor a
		// `-v` inside one (`-notify "say -v Alex polako done"`) counts.
		rest := quoted.ReplaceAllStringFunc(code[m[6]:m[7]], func(s string) string { return strings.Repeat("x", len(s)) })
		// A second invocation on the same line (`polako plan && polako work`)
		// is its own command; the loop picks it up next.
		if end := cmdEnd.FindStringIndex(rest); end != nil {
			rest = rest[:end[0]]
		}
		for _, tok := range strings.Fields(rest) {
			if f := flagToken.FindStringSubmatch(strings.TrimLeft(tok, "[")); f != nil {
				cmd.flags = append(cmd.flags, f[1])
			}
		}
		cmds = append(cmds, cmd)
		code = code[m[4]:]
	}
	return cmds
}

// githubSlug is the anchor GitHub gives a heading: rendered text, lowercased,
// everything but letters, digits, marks, spaces, hyphens and underscores
// dropped, spaces turned to hyphens.
func githubSlug(heading string) string {
	s := markdownLink.ReplaceAllString(heading, "$1")
	s = xmlTag.ReplaceAllString(s, "")
	// Underscores at a word's edge are emphasis, gone once rendered; inside a
	// word, or inside a code span, they are text and stay.
	parts := strings.Split(s, "`")
	for i := 0; i < len(parts); i += 2 {
		parts[i] = strings.ReplaceAll(underscores.ReplaceAllString(parts[i], "$1$2"), "*", "")
	}
	s = strings.Join(parts, "")
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case r == ' ':
			b.WriteRune('-')
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

var (
	markdownLink = regexp.MustCompile(`!?\[([^\]]*)\]\(\s*<?([^)\s>]*)>?(?:\s+"[^"]*")?\s*\)`)
	referenceDef = regexp.MustCompile(`^ {0,3}\[[^\]]+\]:\s*<?(\S+?)>?(?:\s|$)`)
	htmlLink     = regexp.MustCompile(`\b(?:href|src|srcset)="([^"]+)"`)
	htmlAnchor   = regexp.MustCompile(`\b(?:id|name)="([^"]+)"`)
	urlScheme    = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)
)

func lineLinks(prose string) []string {
	var links []string
	for _, m := range markdownLink.FindAllStringSubmatch(prose, -1) {
		links = append(links, m[2])
	}
	if m := referenceDef.FindStringSubmatch(prose); m != nil {
		links = append(links, m[1])
	}
	for _, m := range htmlLink.FindAllStringSubmatch(prose, -1) {
		// srcset may list several candidates, each "url [descriptor]".
		for _, cand := range strings.Split(m[1], ",") {
			if f := strings.Fields(cand); len(f) > 0 {
				links = append(links, f[0])
			}
		}
	}
	return links
}

// anchorsOf is every #fragment a page answers to: its headings' slugs, with
// GitHub's -1, -2 suffixes on repeats, plus explicit id= and name= anchors.
func anchorsOf(lines []prose.Line) map[string]bool {
	anchors := map[string]bool{}
	seen := map[string]int{}
	for _, l := range lines {
		if l.Heading != "" {
			slug := githubSlug(l.Heading)
			if n := seen[slug]; n > 0 {
				anchors[fmt.Sprintf("%s-%d", slug, n)] = true
			} else {
				anchors[slug] = true
			}
			seen[slug]++
		}
		for _, m := range htmlAnchor.FindAllStringSubmatch(l.Prose, -1) {
			anchors[strings.ToLower(m[1])] = true
		}
	}
	return anchors
}
