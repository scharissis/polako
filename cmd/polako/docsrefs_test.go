package main

// Issue #893: docs name commands, flags, pages and anchors by hand, and
// TestDocsDocumentEveryFlag only checks the binary against the docs, never
// the docs against the binary. So a renamed flag stayed in the README's GIF
// for three months (`plan -vision`), and a renamed heading silently breaks
// every #anchor pointing at it. This reads the docs the other way round.
//
// docs/designs/ is out of scope: it records the past as it was. External
// URLs are too, since tests have no network.

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/scharissis/polako/internal/prose"
)

// docRefFiles lists, slash-separated and relative to root, the files the
// check reads. A missing top-level file is skipped, so a seeded tree only
// needs the pages its case is about.
func docRefFiles(root string) ([]string, error) {
	var files []string
	for _, f := range []string{"README.md", "CONTRIBUTING.md", "SECURITY.md"} {
		if _, err := os.Stat(filepath.Join(root, f)); err == nil {
			files = append(files, f)
		}
	}
	for _, sub := range []struct{ dir, ext string }{{"docs", ".md"}, {"docs/assets", ".svg"}} {
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(sub.dir)))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if !e.IsDir() && filepath.Ext(e.Name()) == sub.ext {
				files = append(files, sub.dir+"/"+e.Name())
			}
		}
	}
	return files, nil
}

// docRefCheck is one pass of checkDocRefs over a tree. The counts let the
// real-tree test notice a matcher that stopped matching anything.
type docRefCheck struct {
	root     string
	verbs    map[string]map[string]bool
	parsed   map[string][]prose.Line
	links    map[string][]string // md page → md pages it links
	problems []string
	commands int
	paths    int
	anchors  int
}

// checkDocRefs is the whole check over the tree at root. verbs maps each verb
// to the flags its -h prints. Every problem names the file, the line and the
// fix.
func checkDocRefs(root string, verbs map[string]map[string]bool) (*docRefCheck, error) {
	files, err := docRefFiles(root)
	if err != nil {
		return nil, err
	}
	c := &docRefCheck{root: root, verbs: verbs, parsed: map[string][]prose.Line{}, links: map[string][]string{}}
	for _, file := range files {
		for _, l := range c.read(file) {
			for _, code := range l.Code {
				for _, cmd := range docCommands(code) {
					c.checkCommand(file, l.N, cmd)
				}
			}
			for _, link := range lineLinks(l.Prose) {
				c.checkLink(file, l.N, link)
			}
		}
	}
	c.checkOrphans(files)
	return c, nil
}

func (c *docRefCheck) report(file string, line int, format string, args ...any) {
	c.problems = append(c.problems, fmt.Sprintf("%s:%d: %s", file, line, fmt.Sprintf(format, args...)))
}

func (c *docRefCheck) read(rel string) []prose.Line {
	if lines, ok := c.parsed[rel]; ok {
		return lines
	}
	b, err := os.ReadFile(filepath.Join(c.root, filepath.FromSlash(rel)))
	if err != nil {
		return nil
	}
	if path.Ext(rel) == ".svg" {
		c.parsed[rel] = parseSVG(string(b))
	} else {
		c.parsed[rel] = prose.Parse(string(b))
	}
	return c.parsed[rel]
}

func (c *docRefCheck) checkCommand(file string, line int, cmd docCommand) {
	flags, ok := c.verbs[cmd.verb]
	if !ok {
		if cmd.leads {
			var verbList []string
			for v := range c.verbs {
				verbList = append(verbList, v)
			}
			sort.Strings(verbList)
			c.report(file, line, "`polako %s` names no verb — use one of %s, or reword it so it isn't a command",
				cmd.verb, strings.Join(verbList, ", "))
		}
		return
	}
	c.commands++
	for _, f := range cmd.flags {
		if !flags[f] && f != "h" && f != "help" {
			c.report(file, line, "`polako %s -%s`: %s has no -%s flag — rename it to the flag `polako %s -h` prints, or drop it",
				cmd.verb, f, cmd.verb, f, cmd.verb)
		}
	}
}

func (c *docRefCheck) checkLink(file string, line int, link string) {
	if link == "" || urlScheme.MatchString(link) || strings.HasPrefix(link, "//") {
		return
	}
	target, frag, _ := strings.Cut(link, "#")
	target, _, _ = strings.Cut(target, "?")
	// GitHub decodes %20 and friends before it resolves either half.
	if t, err := url.PathUnescape(target); err == nil {
		target = t
	}
	if f, err := url.PathUnescape(frag); err == nil {
		frag = f
	}
	resolved := file
	if target != "" {
		resolved = path.Clean(path.Join(path.Dir(file), target))
		if strings.HasPrefix(target, "/") {
			// GitHub resolves a leading slash from the repository root.
			resolved = path.Clean(strings.TrimPrefix(target, "/"))
		}
		if strings.HasPrefix(resolved, "../") || resolved == ".." {
			c.report(file, line, "link %q leaves the repository — point it inside, or use a full URL", link)
			return
		}
		if _, err := os.Stat(filepath.Join(c.root, filepath.FromSlash(resolved))); err != nil {
			c.report(file, line, "link %q points at %s, which does not exist — fix the path or drop the link", link, resolved)
			return
		}
		c.paths++
	}
	if path.Ext(resolved) != ".md" {
		return
	}
	if resolved != file && !slices.Contains(c.links[file], resolved) {
		c.links[file] = append(c.links[file], resolved)
	}
	if frag == "" {
		return
	}
	c.anchors++
	if !anchorsOf(c.read(resolved))[strings.ToLower(frag)] {
		c.report(file, line, "link %q: %s has no heading with anchor #%s — point it at a heading that exists",
			link, resolved, frag)
	}
}

// checkOrphans walks the links from README.md. Only checked pages pass
// reachability on: a link through docs/designs/ would make a page reachable
// by way of a page this check doesn't hold to anything.
func (c *docRefCheck) checkOrphans(files []string) {
	checked := map[string]bool{}
	for _, f := range files {
		checked[f] = true
	}
	reached := map[string]bool{"README.md": true}
	queue := []string{"README.md"}
	for len(queue) > 0 {
		page := queue[0]
		queue = queue[1:]
		if !checked[page] {
			continue
		}
		for _, next := range c.links[page] {
			if !reached[next] {
				reached[next] = true
				queue = append(queue, next)
			}
		}
	}
	for _, file := range files {
		if strings.HasPrefix(file, "docs/") && path.Ext(file) == ".md" && !reached[file] {
			c.report(file, 1, "no page links here — link it from README.md's \"Learn more\" table, or from a page the README links")
		}
	}
}

// verbFlags is every verb main dispatches, each with the flags its own -h
// prints.
func verbFlags(t *testing.T) map[string]map[string]bool {
	t.Helper()
	flagLine := regexp.MustCompile(`(?m)^  -([a-z][\w-]*)`)
	verbs := map[string]map[string]bool{}
	for _, v := range usageVerbs(t) {
		help, ok := verbHelp[v]
		if !ok {
			t.Fatalf("verbUsage lists %q but help_test.go's verbHelp can't print its -h — add it there", v)
		}
		var buf bytes.Buffer
		if err := help(&buf); err != nil {
			t.Fatalf("%s -h: %v", v, err)
		}
		flags := map[string]bool{}
		for _, m := range flagLine.FindAllStringSubmatch(buf.String(), -1) {
			flags[m[1]] = true
		}
		if len(flags) < 3 {
			t.Fatalf("%s -h: found only %d flags — the parse has gone stale:\n%s", v, len(flags), buf.String())
		}
		verbs[v] = flags
	}
	// dispatchVerb answers these two outside verbUsage's table; neither
	// takes a flag.
	verbs["version"] = map[string]bool{}
	verbs["help"] = map[string]bool{}
	return verbs
}

func TestDocsNameOnlyRealCommandsLinksAndPages(t *testing.T) {
	t.Parallel()
	c, err := checkDocRefs(repoRoot(), verbFlags(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range c.problems {
		t.Error(p)
	}
	t.Logf("checked %d commands, %d link paths, %d anchors", c.commands, c.paths, c.anchors)
	// Floors well under today's counts: a matcher that stops matching would
	// otherwise pass by checking nothing.
	if c.commands < 100 || c.paths < 50 || c.anchors < 10 {
		t.Errorf("checked only %d commands, %d link paths and %d anchors — a matcher has gone stale",
			c.commands, c.paths, c.anchors)
	}
}

// Each failure the check exists for, seeded in a tree of its own, so a
// matcher that stops matching shows up here rather than as a quiet pass on
// the real docs.
func TestCheckDocRefsCatchesEachFailure(t *testing.T) {
	t.Parallel()
	verbs := map[string]map[string]bool{
		"plan": {"design": true, "dir": true},
		"work": {"label": true},
	}
	readme := "# polako\n\n## Learn more\n\nSee [the guide](docs/guide.md).\n"
	guide := "# Guide\n\n## Run it\n\n```bash\npolako work -label ready\n```\n"
	cases := []struct {
		name  string
		files map[string]string
		want  string // "" = no problems
	}{
		{"clean tree", map[string]string{}, ""},
		{"root-relative link", map[string]string{
			"docs/guide.md": guide + "\nBack to [the README](/README.md#learn-more).\n",
		}, ""},
		{"unknown verb", map[string]string{
			"docs/guide.md": guide + "\nRun `polako drain -label ready`.\n",
		}, "docs/guide.md:9: `polako drain` names no verb"},
		{"unknown flag", map[string]string{
			"docs/guide.md": guide + "\n```\n$ polako plan -vision docs/VISION.md | less\n```\n",
		}, "docs/guide.md:10: `polako plan -vision`: plan has no -vision flag"},
		{"prose in an output block", map[string]string{
			"docs/guide.md": guide + "\n```\nsetup   a repo → what polako still needs\n" +
				"reply; the next polako work shift picks it up, or rerun polako plan -dir x\n```\n",
		}, ""},
		{"percent-encoded link", map[string]string{
			"docs/my notes.md": "# Café notes\n",
			"docs/guide.md":    guide + "\nSee [notes](my%20notes.md#caf%C3%A9-notes).\n",
		}, ""},
		{"setext heading", map[string]string{
			"docs/guide.md": guide + "\nParks\n=====\n\nSee [parks](#parks).\n",
		}, ""},
		{"polako inside a quoted argument", map[string]string{
			"docs/guide.md": guide + "\nRun `polako work -label \"say -v Alex polako done; -x\"`.\n",
		}, ""},
		{"unknown flag mid-line", map[string]string{
			"docs/guide.md": guide + "\n```\nthe next polako work shift picks it up, or rerun polako plan -issue 12\n```\n",
		}, "docs/guide.md:10: `polako plan -issue`: plan has no -issue flag"},
		{"unknown flag in an SVG", map[string]string{
			"docs/assets/demo.svg": "<svg>\n<text>polako works unattended</text>\n" +
				"<text><tspan>$</tspan> polako plan -vision x</text>\n</svg>\n",
		}, "docs/assets/demo.svg:3: `polako plan -vision`"},
		{"missing file", map[string]string{
			"docs/guide.md": guide + "\nSee [setup](setup.md).\n",
		}, "docs/guide.md:9: link \"setup.md\" points at docs/setup.md, which does not exist"},
		{"missing anchor", map[string]string{
			"README.md": readme + "\nOr [run it](docs/guide.md#running-it).\n",
		}, "README.md:7: link \"docs/guide.md#running-it\": docs/guide.md has no heading with anchor #running-it"},
		{"orphan page", map[string]string{
			"docs/lost.md": "# Lost\n",
		}, "docs/lost.md:1: no page links here"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			files := map[string]string{"README.md": readme, "docs/guide.md": guide}
			for k, v := range c.files {
				files[k] = v
			}
			for name, body := range files {
				p := filepath.Join(root, filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			check, err := checkDocRefs(root, verbs)
			if err != nil {
				t.Fatal(err)
			}
			problems := check.problems
			if c.want == "" {
				if len(problems) > 0 {
					t.Errorf("want no problems, got:\n%s", strings.Join(problems, "\n"))
				}
				return
			}
			if len(problems) != 1 || !strings.HasPrefix(problems[0], c.want) {
				t.Errorf("want one problem starting %q, got:\n%s", c.want, strings.Join(problems, "\n"))
			}
		})
	}
}

func TestGithubSlug(t *testing.T) {
	t.Parallel()
	for heading, want := range map[string]string{
		"Learn more":                  "learn-more",
		"`-label` and the gate":       "-label-and-the-gate",
		"What's new? (v0.4)":          "whats-new-v04",
		"Parks — why and how":         "parks--why-and-how",
		"See [the guide](x.md) first": "see-the-guide-first",
		"**Bold** move_on":            "bold-move_on",
		"_Why_ parks":                 "why-parks",
		"`_scratch_` files":           "_scratch_-files",
	} {
		if got := githubSlug(heading); got != want {
			t.Errorf("githubSlug(%q) = %q, want %q", heading, got, want)
		}
	}
}
