package main

// What the docs show polako printing, polako prints. A sample typed by hand
// is right the day it's written and wrong a week later: the README's status
// sample once held #33 back behind a #30 no row listed, a state readStatus
// can't produce, and the GIF above it listed seven verbs for three months
// after there were ten. So each sample is a generated block, rendered here
// from a fixture through the real renderers, and the terminal pictures come
// from the same fixtures.
//
// A block is a fenced code block between two markers, in README.md or a page
// directly under docs/ (docsbudget_test.go's walk, so never docs/designs/):
//
//	<!-- polako:gen NAME -->
//	<!-- /polako:gen -->
//
// After a change to what a renderer prints, rewrite every block and picture
// with
//
//	go test ./cmd/polako -run TestDocsGenerated -update
//
// and commit what it wrote. Without -update a stale one fails.

import (
	"context"
	"flag"
	"fmt"
	"html"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var updateDocs = flag.Bool("update", false, "rewrite the docs' generated blocks and pictures (docsgen_test.go)")

const docsUpdateHint = "run `go test ./cmd/polako -run TestDocsGenerated -update` and commit the result"

// docsGenerators are the blocks a page can ask for, by name.
var docsGenerators = map[string]func(t *testing.T) string{
	"verbs":  verbsBlock,
	"status": func(t *testing.T) string { return renderFixtureStatus(t, referenceStatusFixture, report{}) },
	"footer-run": func(t *testing.T) string {
		return footerSample(liveModel(footerWorkingFixture()))
	},
	"footer-merge": func(t *testing.T) string {
		return footerSample(liveModel(footerMergeFixture()))
	},
	"update":       func(t *testing.T) string { return updateSample(t, false) },
	"update-check": func(t *testing.T) string { return updateSample(t, true) },
	"setup":        func(t *testing.T) string { return setupSample(report{tty: true}) },
	"setup-pipe":   func(t *testing.T) string { return setupSample(report{}) },
	"setup-apply":  setupApplySample,
	"stats-read":   statsReadSample,
}

// updateSample is `polako update` on updateFixture, as a pipe prints it.
func updateSample(t *testing.T, check bool) string {
	var out strings.Builder
	if err := writeUpdate(&out, report{}, "0.52.0", check, updateFixture(), noopRun); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// footerSample is the live footer as a person reads it, plain, without the
// blank row that keeps it off the history.
func footerSample(n shiftNow) string {
	return strings.Join(footerRows(n, liveNow, styler{})[1:], "\n")
}

// docsPictures are the terminal pictures under docs/assets/, each the styled
// output of a fixture in one palette.
var docsPictures = []struct {
	path    string
	palette termPalette
}{
	{"docs/assets/status-light.svg", lightTerm},
	{"docs/assets/status-dark.svg", darkTerm},
}

func TestDocsGeneratedBlocksAreCurrent(t *testing.T) {
	t.Parallel()
	paths := []string{"README.md"}
	entries, err := os.ReadDir(filepath.Join(repoRoot(), "docs"))
	if err != nil {
		t.Fatalf("reading docs: %v", err)
	}
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".md" {
			paths = append(paths, "docs/"+e.Name())
		}
	}
	found := map[string]bool{}
	for _, path := range paths {
		old := readRepoFile(t, filepath.FromSlash(path))
		blocks, err := genBlocks(old)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		bodies := map[string]string{}
		for _, b := range blocks {
			gen, ok := docsGenerators[b.name]
			if !ok {
				t.Errorf("%s asks for a generated block %q that docsgen_test.go doesn't know — use one of %v",
					path, b.name, slices.Sorted(maps.Keys(docsGenerators)))
				continue
			}
			found[b.name] = true
			bodies[b.name] = gen(t)
		}
		writeIfStale(t, path, old, rewriteGenBlocks(old, blocks, bodies))
	}
	for name := range docsGenerators {
		if !found[name] {
			t.Errorf("no page has a %q block — remove the generator or put the block back", name)
		}
	}
}

func TestDocsGeneratedPicturesAreCurrent(t *testing.T) {
	t.Parallel()
	// A terminal, so the picture shows the marks a person sees, but no links:
	// an SVG has nowhere to click, and the URL column is what a reader of the
	// docs needs to see is there.
	styled := renderFixtureStatus(t, readmeStatusFixture, report{style: styler{on: true}, tty: true})
	for _, p := range docsPictures {
		want := terminalSVG("your-repo", "polako status", styled, p.palette)
		old, _ := os.ReadFile(filepath.Join(repoRoot(), filepath.FromSlash(p.path)))
		writeIfStale(t, p.path, string(old), want)
	}
}

func writeIfStale(t *testing.T, path, old, want string) {
	t.Helper()
	if old == want {
		return
	}
	if !*updateDocs {
		t.Errorf("%s is stale: %s", path, docsUpdateHint)
		return
	}
	if err := os.WriteFile(filepath.Join(repoRoot(), filepath.FromSlash(path)), []byte(want), 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}

type genBlock struct {
	name       string
	start, end int // the body: just after the open marker's line, up to the close marker
}

var (
	genOpen  = regexp.MustCompile(`<!-- polako:gen ([a-z0-9-]+) -->\n`)
	genClose = "<!-- /polako:gen -->"
)

// genBlocks finds every generated block in a page. A block opened and never
// closed, or a close with no open, is an error rather than a guess: a guess
// could rewrite the rest of the page.
func genBlocks(page string) ([]genBlock, error) {
	var blocks []genBlock
	pos := 0
	for {
		m := genOpen.FindStringSubmatchIndex(page[pos:])
		if m == nil {
			break
		}
		start := pos + m[1]
		end := strings.Index(page[start:], genClose)
		if end < 0 {
			return nil, fmt.Errorf("generated block %q is never closed with %s", page[pos+m[2]:pos+m[3]], genClose)
		}
		if next := genOpen.FindStringIndex(page[start : start+end]); next != nil {
			return nil, fmt.Errorf("generated block %q opens another before its %s", page[pos+m[2]:pos+m[3]], genClose)
		}
		blocks = append(blocks, genBlock{name: page[pos+m[2] : pos+m[3]], start: start, end: start + end})
		pos = start + end + len(genClose)
	}
	if strings.Count(page, genClose) != len(blocks) {
		return nil, fmt.Errorf("a %s has no <!-- polako:gen NAME --> before it", genClose)
	}
	return blocks, nil
}

// rewriteGenBlocks puts each block's output back as a fenced code block,
// leaving everything outside the markers byte for byte.
func rewriteGenBlocks(page string, blocks []genBlock, bodies map[string]string) string {
	var b strings.Builder
	last := 0
	for _, blk := range blocks {
		b.WriteString(page[last:blk.start])
		body, ok := bodies[blk.name]
		if !ok {
			b.WriteString(page[blk.start:blk.end])
		} else {
			b.WriteString("```\n" + strings.TrimRight(body, "\n") + "\n```\n")
		}
		last = blk.end
	}
	b.WriteString(page[last:])
	return b.String()
}

// verbsBlock is the verb table a bare `polako` prints, from its first group
// heading to its last verb: the lines above it repeat the README's opening,
// and the line below it says what the README's next sentence says. The
// example under each verb stays out, to keep the README in its budget.
func verbsBlock(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	verbUsage(&b)
	var lines []string
	for _, l := range strings.Split(b.String(), "\n") {
		if !strings.HasPrefix(l, "          polako ") {
			lines = append(lines, l)
		}
	}
	first, last := slices.Index(lines, "Get ready"), -1
	for i, l := range lines {
		if strings.HasPrefix(l, "  ") {
			last = i
		}
	}
	if first < 0 || last < first {
		t.Fatalf("verbUsage no longer starts its table with \"Get ready\" — fix verbsBlock:\n%s", b.String())
	}
	return strings.Join(lines[first:last+1], "\n")
}

// readmeStatusFixture is the backlog the README's picture shows: small, so
// the picture reads at README width, but a state readStatus really derives —
// every row comes out of the same listing a shift reads.
func readmeStatusFixture() (*ghState, string) {
	return &ghState{
		Issues: map[string]*fakeIssue{
			"5":  {Open: true, Labels: []string{needsHumanLabel}, Title: "Cache avatars"},
			"9":  {Open: true, Labels: []string{awaitingAnswerLabel}, Comments: 2, CommentedAt: statusNow.Add(-26 * time.Hour).Format(time.RFC3339), Title: "Dark mode"},
			"14": {Open: true, Title: "Retry webhook sends on 5xx"},
			"19": {Open: true, Title: "Paginate search"},
			"23": {Open: true, Title: "Rate-limit login"},
			"27": {Open: true, Labels: []string{proposedLabel}, Title: "Split config.go"},
			"28": {Open: true, Labels: []string{proposedLabel}, Title: "Drop Go 1.22"},
			"31": {Open: true, BlockedBy: []int{23}, Title: "Lock out after 5 tries"},
		},
		PRs: map[string]*fakePR{
			"issue-14": {Number: 61, State: "OPEN", Mergeable: "MERGEABLE", Checks: []string{"SUCCESS"},
				URL: "https://github.com/you/your-repo/pull/61"},
		},
	}, "you/your-repo"
}

// referenceStatusFixture is reference.md's fuller backlog: one of nearly
// every row, a red PR a shift would fix itself, an answered review, a park
// that names what it was refused, and a design request.
func referenceStatusFixture() (*ghState, string) {
	quiet := func(d time.Duration) string { return statusNow.Add(-d).Format(time.RFC3339) }
	return &ghState{
		Issues: map[string]*fakeIssue{
			"5": {Open: true, Labels: []string{needsHumanLabel}, UpdatedAt: quiet(12 * 24 * time.Hour), Comments: 1,
				Bodies: map[int]string{1: parkCommentBody(5, "the run was refused `Bash(echo:*)`", "", []string{"Bash(echo:*)"}, parkPermission)},
				Title:  "Cache avatars"},
			"9":  {Open: true, Labels: []string{awaitingAnswerLabel}, Comments: 2, CommentedAt: quiet(26 * time.Hour), Title: "Dark mode"},
			"12": {Open: true, SubIssues: 5, SubIssuesCompleted: 2, Title: "Search v2"},
			"14": {Open: true, Labels: []string{"model:opus", "effort:high"}, Title: "Retry webhook sends on 5xx"},
			"19": {Open: true, Title: "Paginate search"},
			"23": {Open: true, Title: "Rate-limit login"},
			"27": {Open: true, Labels: []string{proposedLabel}, UpdatedAt: quiet(3 * 24 * time.Hour), Title: "Split config.go",
				Body: healthBody("shape/split/config.go")},
			"28": {Open: true, Labels: []string{proposedLabel}, UpdatedAt: quiet(3 * 24 * time.Hour), Title: "Drop Go 1.22"},
			"31": {Open: true, Labels: []string{designLabel}, Title: "Plugin API"},
			// What health filed before: two built, one a person said no to.
			"2":  {Closer: "PullRequest", Body: healthBody("shape/split/server.go")},
			"3":  {Closer: "PullRequest", Body: healthBody("docs/sample/README.md:Install")},
			"4":  {Body: healthBody("docs/repeated/README.md:Usage")},
			"33": {Open: true, Labels: []string{"effort:max"}, BlockedBy: []int{23}, Title: "Lock out after 5 tries"},
		},
		PRs: map[string]*fakePR{
			"issue-14": {Number: 61, State: "OPEN", Mergeable: "MERGEABLE", Checks: []string{"test-linux:SUCCESS", "test-mac:FAILURE"},
				CommittedAt: quiet(20 * time.Minute), URL: "https://github.com/you/your-repo/pull/61"},
			"issue-19": {Number: 58, State: "OPEN", Mergeable: "MERGEABLE", Checks: []string{"SUCCESS"},
				Reviews:     []fakeReview{{Author: "you", State: "CHANGES_REQUESTED", SubmittedAt: quiet(5 * time.Hour)}},
				CommittedAt: quiet(2 * time.Hour), URL: "https://github.com/you/your-repo/pull/58"},
		},
	}, "you/your-repo"
}

// renderFixtureStatus runs `status`'s own read and renderer over a fixture
// backlog, as of statusNow.
func renderFixtureStatus(t *testing.T, fixture func() (*ghState, string), rpt report) string {
	t.Helper()
	st, repo := fixture()
	cfg, _ := statusConfigFor(t, st)
	snap, err := readStatus(context.Background(), cfg, statusNow)
	if err != nil {
		t.Fatalf("readStatus over a docs fixture: %v", err)
	}
	cfg.repo = repo
	var out strings.Builder
	renderStatus(&out, rpt, cfg, snap)
	return out.String()
}

// termPalette is one theme of a terminal picture: GitHub's own light and dark
// colours, so a picture sits on the page it's shown on.
type termPalette struct {
	bg, bar, border, fg, dim, bold, prompt string
	red, green, yellow, cyan               string
}

var (
	darkTerm = termPalette{bg: "#0d1117", bar: "#161b22", border: "#30363d", fg: "#c9d1d9", dim: "#7d8590",
		bold: "#f0f6fc", prompt: "#7d8590", red: "#ff7b72", green: "#3fb950", yellow: "#e3b341", cyan: "#39c5cf"}
	lightTerm = termPalette{bg: "#ffffff", bar: "#f6f8fa", border: "#d0d7de", fg: "#1f2328", dim: "#6e7781",
		bold: "#0d1117", prompt: "#6e7781", red: "#cf222e", green: "#1a7f37", yellow: "#9a6700", cyan: "#0e7c86"}
)

var sgrCode = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

// sgrClass is the class each SGR code the styler emits (ui.go) gets in the
// picture. A code missing here draws plain rather than failing, the way an
// old terminal would.
var sgrClass = map[string]string{"1": "b", "2": "d", "31": "r", "32": "g", "33": "y", "36": "c"}

// terminalSVG draws styled output as a terminal window: a title bar, a prompt
// line with the command, then the output. Static on purpose — a viewer that
// freezes an animation on its first frame would show an empty window.
func terminalSVG(title, command, ansi string, p termPalette) string {
	const (
		fontSize = 13
		lineH    = 20
		charW    = 7.83 // 0.602em, the advance of most monospace faces at 13px
		padX     = 20
		barH     = 36
		padTop   = 16
		padBot   = 18
	)
	lines := append([]string{"\x1b[90m$\x1b[0m " + command}, strings.Split(strings.TrimRight(ansi, "\n"), "\n")...)
	cols := 0
	for _, l := range lines {
		cols = max(cols, utf8.RuneCountInString(sgrCode.ReplaceAllString(l, "")))
	}
	w := padX*2 + int(float64(cols+2)*charW)
	h := barH + padTop + len(lines)*lineH + padBot
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" role="img" aria-label="Terminal: %s">`+"\n",
		w, h, w, h, html.EscapeString(command))
	fmt.Fprintf(&b, "<style>\ntext{font-family:ui-monospace,SFMono-Regular,\"SF Mono\",Menlo,Consolas,\"Liberation Mono\",monospace;font-size:%dpx;fill:%s;white-space:pre}\n"+
		".b{font-weight:700;fill:%s}.d{fill:%s}.r{fill:%s}.g{fill:%s}.y{fill:%s}.c{fill:%s}.p{fill:%s}\n"+
		".t{font-family:-apple-system,BlinkMacSystemFont,\"Segoe UI\",Helvetica,Arial,sans-serif;font-size:12px;fill:%s}\n</style>\n",
		fontSize, p.fg, p.bold, p.dim, p.red, p.green, p.yellow, p.cyan, p.prompt, p.dim)
	fmt.Fprintf(&b, `<rect x=".5" y=".5" width="%d" height="%d" rx="10" fill="%s" stroke="%s"/>`+"\n", w-1, h-1, p.bg, p.border)
	fmt.Fprintf(&b, `<path d="M.5 10.5a10 10 0 0 1 10-10h%da10 10 0 0 1 10 10v%.1fh-%dz" fill="%s"/>`+"\n", w-21, barH-10.5, w-1, p.bar)
	fmt.Fprintf(&b, `<line x1=".5" y1="%d" x2="%.1f" y2="%d" stroke="%s"/>`+"\n", barH, float64(w)-.5, barH, p.border)
	for i, c := range []string{"#ff5f57", "#febc2e", "#28c840"} {
		fmt.Fprintf(&b, `<circle cx="%d" cy="%d" r="6" fill="%s"/>`, 20+i*20, barH/2, c)
	}
	fmt.Fprintf(&b, "\n"+`<text class="t" x="%d" y="%d" text-anchor="middle">%s</text>`+"\n", w/2, barH/2+4, html.EscapeString(title))
	for i, l := range lines {
		fmt.Fprintf(&b, `<text x="%d" y="%d" xml:space="preserve">%s</text>`+"\n", padX, barH+padTop+i*lineH+fontSize, sgrSpans(l))
	}
	b.WriteString("</svg>\n")
	return b.String()
}

// sgrSpans turns one line's SGR runs into tspans. 90, the prompt's grey, is
// the picture's own code: polako never prints it.
func sgrSpans(line string) string {
	var b strings.Builder
	var on []string
	flush := func(s string) {
		switch {
		case s == "":
		case len(on) == 0:
			b.WriteString(html.EscapeString(s))
		default:
			fmt.Fprintf(&b, `<tspan class="%s">%s</tspan>`, strings.Join(on, " "), html.EscapeString(s))
		}
	}
	pos := 0
	for _, m := range sgrCode.FindAllStringSubmatchIndex(line, -1) {
		flush(line[pos:m[0]])
		pos = m[1]
		for _, code := range strings.Split(line[m[2]:m[3]], ";") {
			switch class, known := sgrClass[code]; {
			case code == "" || code == "0":
				on = nil
			case code == "90":
				on = append(on, "p")
			case known && !slices.Contains(on, class):
				on = append(on, class)
			}
		}
	}
	flush(line[pos:])
	return b.String()
}

func TestGenBlocksRewritesOnlyBetweenMarkers(t *testing.T) {
	t.Parallel()
	page := "intro\n<!-- polako:gen verbs -->\nold\n<!-- /polako:gen -->\noutro <b>\n"
	blocks, err := genBlocks(page)
	if err != nil || len(blocks) != 1 || blocks[0].name != "verbs" {
		t.Fatalf("genBlocks = %+v, %v; want one verbs block", blocks, err)
	}
	got := rewriteGenBlocks(page, blocks, map[string]string{"verbs": "new\n"})
	want := "intro\n<!-- polako:gen verbs -->\n```\nnew\n```\n<!-- /polako:gen -->\noutro <b>\n"
	if got != want {
		t.Errorf("rewrite = %q, want %q", got, want)
	}
	current, err := genBlocks(got)
	if err != nil {
		t.Fatalf("genBlocks on its own output: %v", err)
	}
	if again := rewriteGenBlocks(got, current, map[string]string{"verbs": "new"}); again != got {
		t.Errorf("rewriting a current block changed it:\n%q\n%q", got, again)
	}
}

func TestGenBlocksRefusesBrokenMarkers(t *testing.T) {
	t.Parallel()
	for name, page := range map[string]string{
		"unclosed":    "<!-- polako:gen verbs -->\nbody\n",
		"stray close": "body\n<!-- /polako:gen -->\n",
		"nested":      "<!-- polako:gen verbs -->\n<!-- polako:gen status -->\n<!-- /polako:gen -->\n",
	} {
		if _, err := genBlocks(page); err == nil {
			t.Errorf("%s: genBlocks accepted %q", name, page)
		}
	}
}

func TestTerminalSVGEscapesAndStyles(t *testing.T) {
	t.Parallel()
	svg := terminalSVG("t", "polako status", "\x1b[1mrepo\x1b[0m <a & b>\n\x1b[33mparked\x1b[0m\n", darkTerm)
	for _, want := range []string{
		`<tspan class="b">repo</tspan> &lt;a &amp; b&gt;`,
		`<tspan class="y">parked</tspan>`,
		`<tspan class="p">$</tspan> polako status`,
	} {
		if !strings.Contains(svg, want) {
			t.Errorf("picture lacks %q:\n%s", want, svg)
		}
	}
	if strings.Contains(svg, "\x1b") {
		t.Errorf("picture kept a raw escape:\n%s", svg)
	}
	if svg != terminalSVG("t", "polako status", "\x1b[1mrepo\x1b[0m <a & b>\n\x1b[33mparked\x1b[0m\n", darkTerm) {
		t.Error("the same input drew two different pictures")
	}
}
