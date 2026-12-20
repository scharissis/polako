package main

// Each verb's -h, from one table (issue #931). Go's own flag help prints
// every flag alphabetically with no examples — 88 lines for work, with the
// -tools default alone near 600 characters — so a verb's -h leads with what
// it does and how it is typed, then groups its flags by job: the common ones
// with their text, the rest by name. `polako help <verb>` prints every flag
// in full, still grouped. help_groups_test.go holds every flag to exactly one group
// and parses every example with the verb's own flag set.

import (
	"context"
	"flag"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"time"
)

// helpWidth is the terminal width every short help line fits.
const helpWidth = 80

type helpExample struct {
	cmd  string // what you type, starting "polako <verb>"
	does string // what it does, one line
}

type flagGroup struct {
	name  string
	shown []string // flags -h prints with their text
	named []string // flags -h only names
}

type verbHelpSpec struct {
	summary  string
	usage    string // after "Usage: "
	examples []helpExample
	// env is FLAG=value for envUsage — a flag this verb has, which
	// help_test.go checks.
	env    string
	groups []flagGroup
}

// fullHelpWriter marks a flag set's output as `polako help <verb>`'s: the
// same -h, every flag in full. A writer type rather than a parameter because
// fs.Usage takes none, and each verb builds its flag set inside its own run
// function — this reaches them all without pulling ten flag sets apart.
type fullHelpWriter struct{ io.Writer }

func (fullHelpWriter) fullHelp() {}

// flagSetReceiver is the test seam: an output that implements it is handed
// the flag set, so help_test.go checks the groups and examples against the
// verb's real flags.
type flagSetReceiver interface{ receiveFlagSet(*flag.FlagSet) }

// verbHelpers prints each verb's -h to out. work's flags live on
// flag.CommandLine in production, so its entry builds the same set fresh.
// Every other verb returns at the parse, before it reads or writes anything.
var verbHelpers = map[string]func(out io.Writer) error{
	"work": func(out io.Writer) error {
		fs := flag.NewFlagSet("work", flag.ContinueOnError)
		fs.SetOutput(out)
		var cfg config
		var w workFlags
		var local localFlags
		registerWorkFlags(fs, &cfg, &w, &local)
		// As parseFlags does, so the defaults printed are the ones in force.
		if err := applyEnvDefaults(fs); err != nil {
			return err
		}
		return helpParse(fs.Parse([]string{"-h"}))
	},
	"design": func(out io.Writer) error {
		_, _, err := parseDesignFlags([]string{"-h"}, out)
		return helpParse(err)
	},
	"plan":   func(out io.Writer) error { return runPlan(context.Background(), []string{"-h"}, nil, false, out) },
	"health": func(out io.Writer) error { return runHealth(context.Background(), []string{"-h"}, out) },
	"stats": func(out io.Writer) error {
		return runStatsWith(config{}, []string{"-h"}, out, io.Discard, time.Time{}, report{})
	},
	"status": func(out io.Writer) error {
		return runStatus(context.Background(), []string{"-h"}, out, time.Time{}, report{})
	},
	"tidy": func(out io.Writer) error { return runTidy(context.Background(), []string{"-h"}, out, report{}) },
	"unpark": func(out io.Writer) error {
		return runUnpark(context.Background(), []string{"-h"}, strings.NewReader(""), false, out, report{})
	},
	"update": func(out io.Writer) error {
		return runUpdate(context.Background(), config{}, []string{"-h"}, out, report{})
	},
	"setup": func(out io.Writer) error {
		return runSetup(context.Background(), []string{"-h"}, strings.NewReader(""), false, out, report{})
	},
}

func helpParse(err error) error {
	if err == flag.ErrHelp {
		return nil
	}
	return err
}

// runHelp is `polako help [verb]`.
func runHelp(args []string, out io.Writer) error {
	if len(args) == 0 {
		verbUsage(out)
		return nil
	}
	help, ok := verbHelpers[args[0]]
	if !ok {
		return &fixError{
			plain:    fmt.Sprintf("help: unknown verb %q", args[0]),
			headline: fmt.Sprintf("Unknown verb %q", args[0]),
			reason:   "polako help takes one verb, or none for the list.",
			fixes:    []fixStep{{"See every verb", "polako help"}},
		}
	}
	return help(fullHelpWriter{out})
}

// verbUsageFunc is the fs.Usage every verb sets.
func verbUsageFunc(fs *flag.FlagSet, verb string) func() {
	return func() { printVerbHelp(fs, verb) }
}

func printVerbHelp(fs *flag.FlagSet, verb string) {
	out := fs.Output()
	if r, ok := out.(flagSetReceiver); ok {
		r.receiveFlagSet(fs)
	}
	_, full := out.(interface{ fullHelp() })
	spec := verbHelps[verb]
	var b strings.Builder
	b.WriteString(spec.summary + "\n\nUsage: " + spec.usage + "\n\nExamples:\n")
	for _, ex := range spec.examples {
		b.WriteString("  " + ex.cmd + "\n")
		writeWrapped(&b, ex.does, "      ")
	}
	grouped := map[string]bool{}
	for _, g := range spec.groups {
		b.WriteString("\n" + g.name + ":\n")
		var names []string
		for _, n := range append(append([]string(nil), g.shown...), g.named...) {
			grouped[n] = true
			f := fs.Lookup(n)
			if f == nil {
				continue
			}
			if full || slices.Contains(g.shown, n) {
				writeFlag(&b, f)
			} else {
				names = append(names, "-"+n)
			}
		}
		if len(names) > 0 {
			writeHanging(&b, "Also: "+strings.Join(names, ", "), "  ", "        ")
		}
	}
	// A flag nobody grouped still prints, so -h never hides one; the test
	// is what fails.
	var other []*flag.Flag
	fs.VisitAll(func(f *flag.Flag) {
		if !grouped[f.Name] {
			other = append(other, f)
		}
	})
	if len(other) > 0 {
		b.WriteString("\nOther:\n")
		for _, f := range other {
			writeFlag(&b, f)
		}
	}
	b.WriteString("\n" + envUsage(spec.env))
	if !full {
		b.WriteString("Every flag in full: polako help " + verb + "\n")
	}
	fmt.Fprint(out, b.String())
}

// writeFlag prints one flag the way flag.PrintDefaults does — the name line
// TestVerbHelpLines and the docs checks parse — with the text in sentence
// case and wrapped to helpWidth.
func writeFlag(b *strings.Builder, f *flag.Flag) {
	name, usage := flag.UnquoteUsage(f)
	b.WriteString("  -" + f.Name)
	if name != "" {
		b.WriteString(" " + name)
	}
	b.WriteString("\n")
	text := upperFirst(usage)
	if !isZeroValue(f) {
		if fmt.Sprintf("%T", f.Value) == "*flag.stringValue" {
			text += fmt.Sprintf(" (default %q)", f.DefValue)
		} else {
			text += fmt.Sprintf(" (default %v)", f.DefValue)
		}
	}
	writeWrapped(b, text, "      ")
}

// isZeroValue is flag's own unexported check, so a default prints exactly
// when PrintDefaults would print it.
func isZeroValue(f *flag.Flag) bool {
	typ := reflect.TypeOf(f.Value)
	var z reflect.Value
	if typ.Kind() == reflect.Pointer {
		z = reflect.New(typ.Elem())
	} else {
		z = reflect.Zero(typ)
	}
	v, ok := z.Interface().(flag.Value)
	return ok && f.DefValue == v.String()
}

// writeWrapped writes text at indent, broken at spaces to fit helpWidth. A
// word longer than the line — -tools's default — goes on a line of its own.
func writeWrapped(b *strings.Builder, text, indent string) {
	writeHanging(b, text, indent, indent)
}

// writeHanging is writeWrapped with a deeper indent after the first line, so
// a wrapped "Also:" list never starts a line with "  -" and reads as a flag.
func writeHanging(b *strings.Builder, text, first, rest string) {
	indent := first
	line := indent
	for _, word := range strings.Fields(text) {
		if line != indent && len([]rune(line))+1+len([]rune(word)) > helpWidth {
			b.WriteString(line + "\n")
			indent = rest
			line = indent
		}
		if line != indent {
			line += " "
		}
		line += word
	}
	b.WriteString(line + "\n")
}
