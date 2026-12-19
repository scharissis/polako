package main

import (
	"bytes"
	"flag"
	"io"
	"slices"
	"sort"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// fsGrab is a help output that keeps the flag set printVerbHelp was called
// with, so a test checks the table against a verb's real flags.
type fsGrab struct {
	io.Writer
	fs *flag.FlagSet
}

func (g *fsGrab) receiveFlagSet(fs *flag.FlagSet) { g.fs = fs }

func verbFlagSet(t *testing.T, verb string) *flag.FlagSet {
	t.Helper()
	g := &fsGrab{Writer: io.Discard}
	if err := verbHelpers[verb](g); err != nil {
		t.Fatalf("%s -h: %v", verb, err)
	}
	if g.fs == nil {
		t.Fatalf("%s -h never reached printVerbHelp — set fs.Usage = verbUsageFunc(fs, %q)", verb, verb)
	}
	return g.fs
}

// The three tables name the same verbs, and verbUsage lists exactly those.
func TestVerbHelpTablesAgree(t *testing.T) {
	t.Parallel()
	var specs, helpers []string
	for v := range verbHelps {
		specs = append(specs, v)
	}
	for v := range verbHelpers {
		helpers = append(helpers, v)
	}
	listed := usageVerbs(t)
	sort.Strings(specs)
	sort.Strings(helpers)
	sort.Strings(listed)
	if !slices.Equal(specs, helpers) || !slices.Equal(specs, listed) {
		t.Errorf("verbHelps %v, verbHelpers %v, verbUsage %v — each verb needs an entry in all three", specs, helpers, listed)
	}
}

// Issue #931: every flag sits in exactly one group, and a group names only
// flags the verb has.
func TestVerbHelpGroupsEveryFlagOnce(t *testing.T) {
	t.Parallel()
	for verb, spec := range verbHelps {
		t.Run(verb, func(t *testing.T) {
			t.Parallel()
			fs := verbFlagSet(t, verb)
			seen := map[string]string{}
			for _, g := range spec.groups {
				for _, n := range append(append([]string(nil), g.shown...), g.named...) {
					if fs.Lookup(n) == nil {
						t.Errorf("group %q names -%s, which %s does not have", g.name, n, verb)
					}
					if prev, dup := seen[n]; dup {
						t.Errorf("-%s is in group %q and group %q — pick one", n, prev, g.name)
					}
					seen[n] = g.name
				}
			}
			fs.VisitAll(func(f *flag.Flag) {
				if _, ok := seen[f.Name]; !ok {
					t.Errorf("-%s is in no group — add it to one in verbHelps[%q]", f.Name, verb)
				}
			})
		})
	}
}

// Issue #931: two to four examples per verb, each one that the verb's own
// flag set parses. Positional arguments are skipped the way their verbs take
// them: design reparses the flags after a bare idea, unpark ends on an issue.
func TestVerbHelpExamplesParse(t *testing.T) {
	t.Parallel()
	for verb, spec := range verbHelps {
		t.Run(verb, func(t *testing.T) {
			t.Parallel()
			if n := len(spec.examples); n < 2 || n > 4 {
				t.Errorf("%d examples, want two to four", n)
			}
			for _, ex := range spec.examples {
				fs := verbFlagSet(t, verb)
				fs.SetOutput(io.Discard)
				fs.Usage = func() {}
				words, err := splitExample(ex.cmd)
				if err != nil {
					t.Fatalf("%q: %v", ex.cmd, err)
				}
				if len(words) < 2 || words[0] != "polako" || words[1] != verb {
					t.Fatalf("%q doesn't start with \"polako %s\"", ex.cmd, verb)
				}
				args := words[2:]
				for {
					if err := fs.Parse(args); err != nil {
						t.Fatalf("%q doesn't parse: %v", ex.cmd, err)
					}
					if fs.NArg() == 0 {
						break
					}
					args = fs.Args()[1:]
				}
				if ex.does == "" || !unicode.IsUpper([]rune(ex.does)[0]) {
					t.Errorf("%q: what it does should be a sentence, got %q", ex.cmd, ex.does)
				}
			}
		})
	}
}

// splitExample splits a command the way a shell would, for the quoting the
// examples use: double and single quotes, no escapes.
func splitExample(cmd string) ([]string, error) {
	var words []string
	var cur strings.Builder
	inWord := false
	var quote rune
	for _, r := range cmd {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			cur.WriteRune(r)
		case r == '"' || r == '\'':
			quote, inWord = r, true
		case r == ' ':
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, io.ErrUnexpectedEOF
	}
	if inWord {
		words = append(words, cur.String())
	}
	return words, nil
}

// Issue #931: -h fits 80 columns, work's in about 50 lines, and ends by
// pointing at the full listing. Summaries, groups and flag text are in
// sentence case.
func TestVerbHelpShortFits(t *testing.T) {
	t.Parallel()
	for verb, spec := range verbHelps {
		t.Run(verb, func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			if err := verbHelpers[verb](&buf); err != nil {
				t.Fatal(err)
			}
			out := buf.String()
			lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
			for _, l := range lines {
				if n := utf8.RuneCountInString(l); n > helpWidth {
					t.Errorf("line is %d columns, over %d: %q", n, helpWidth, l)
				}
			}
			if verb == "work" && len(lines) > 52 {
				t.Errorf("work -h is %d lines, want about 50:\n%s", len(lines), out)
			}
			if want := "polako help " + verb; !strings.HasSuffix(lines[len(lines)-1], want) {
				t.Errorf("-h should end pointing at %q:\n%s", want, out)
			}
			for _, s := range []string{spec.summary} {
				if !unicode.IsUpper([]rune(s)[0]) {
					t.Errorf("summary %q isn't sentence case", s)
				}
			}
			for _, g := range spec.groups {
				if !unicode.IsUpper([]rune(g.name)[0]) || strings.ToLower(g.name[1:]) != g.name[1:] {
					t.Errorf("group %q isn't sentence case", g.name)
				}
			}
		})
	}
}

// `polako help <verb>` prints every flag with its text, and each text starts
// with a capital.
func TestHelpVerbPrintsEveryFlag(t *testing.T) {
	t.Parallel()
	for verb := range verbHelps {
		t.Run(verb, func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			if err := runHelp([]string{verb}, &buf); err != nil {
				t.Fatal(err)
			}
			out := buf.String()
			if strings.Contains(out, "Also:") || strings.Contains(out, "polako help "+verb) {
				t.Errorf("full help should list every flag, not point at itself:\n%s", out)
			}
			lines := strings.Split(out, "\n")
			verbFlagSet(t, verb).VisitAll(func(f *flag.Flag) {
				i := slices.IndexFunc(lines, func(l string) bool {
					return l == "  -"+f.Name || strings.HasPrefix(l, "  -"+f.Name+" ")
				})
				if i < 0 || i+1 >= len(lines) {
					t.Errorf("full help has no line for -%s", f.Name)
					return
				}
				text := strings.TrimSpace(lines[i+1])
				if text == "" || unicode.IsLower([]rune(text)[0]) {
					t.Errorf("-%s text %q isn't sentence case", f.Name, text)
				}
			})
		})
	}
}

func TestHelpUnknownVerbRefuses(t *testing.T) {
	t.Parallel()
	if err := runHelp([]string{"nope"}, io.Discard); err == nil {
		t.Fatal("polako help nope: no error")
	}
	var bare, usage strings.Builder
	if err := runHelp(nil, &bare); err != nil {
		t.Fatal(err)
	}
	verbUsage(&usage)
	if bare.String() != usage.String() {
		t.Error("bare polako help should print the verb table")
	}
}
