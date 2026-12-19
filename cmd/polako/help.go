package main

// Each verb's -h, from one table (issue #931). Go's own flag help prints
// every flag alphabetically with no examples — 88 lines for work, with the
// -tools default alone near 600 characters — so a verb's -h leads with what
// it does and how it is typed, then groups its flags by job: the common ones
// with their text, the rest by name. `polako help <verb>` prints every flag
// in full, still grouped. help_test.go holds every flag to exactly one group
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

// The shared per-issue groups work and design both carry.
var (
	issueWaitGroup = flagGroup{"Waiting and limits",
		[]string{"max-issue-time"},
		[]string{"poll", "stall", "retries", "retry-wait", "heartbeat"}}
	intakeAdvancedGroup = flagGroup{"Advanced", nil,
		[]string{"tools", "add-tools", "permission-mode", "claude", "skill", "stall"}}
	intakeModelGroup  = flagGroup{"Models and cost", []string{"model"}, []string{"effort", "max-cost"}}
	intakeOutputGroup = flagGroup{"Output", []string{"dry-run"}, []string{"notify", "metrics", "run-tag"}}
)

var verbHelps = map[string]verbHelpSpec{
	"work": {
		summary: "Work the backlog to zero, one issue and one PR at a time. Nothing here merges.",
		usage:   "polako work [flags]",
		examples: []helpExample{
			{"polako work -label ready", "Work open issues labelled ready, lowest number first."},
			{"polako work -label ready -once", "Take one issue to a merge, a park or a question, then exit."},
			{"polako work -label ready -max-session-cost 20", "Stop between issues once this shift's runs cost $20."},
			{"polako work -label ready -dry-run", "Show the next issue and the claude command it would get."},
		},
		env: "POST_SUMMARY=1",
		groups: []flagGroup{
			{"Choosing issues", []string{"label"},
				[]string{"once", "skip", "strict-order", "ungated", "dir"}},
			{"Models and cost", []string{"model", "max-session-cost"},
				[]string{"effort", "remediation-model", "remediation-effort", "model-by-size", "effort-by-size",
					"max-cost", "max-session-usage", "max-week-usage"}},
			issueWaitGroup,
			{"Output", []string{"dry-run"},
				[]string{"notify", "verbose", "live", "log", "metrics", "run-tag", "post-summary", "remote",
					"visual-evidence"}},
			{"Advanced", []string{"add-tools"},
				[]string{"tools", "permission-mode", "claude", "skill", "branch-prefix", "ignore-skew", "version"}},
		},
	},
	"design": {
		summary: "Turn one design request into a design doc, behind a PR you merge.",
		// -brief "<idea>" is the bare idea spelled as a flag; it is left out
		// here so the line fits 80 columns.
		usage: `polako design ("<idea>" | -issue N | -refresh <doc>) [flags]`,
		examples: []helpExample{
			{`polako design "a retry budget per issue"`, "File the idea as a design issue, then write its doc."},
			{"polako design -issue 42", "Work issue 42. A question exits 0: reply there and rerun."},
			{"polako design -refresh docs/designs/retries.md", "Bring a draft up to date with the code."},
			{"polako design -issue 42 -dry-run", "Show the claude command the run would get."},
		},
		env: "POST_SUMMARY=1",
		groups: []flagGroup{
			{"Choosing the request", []string{"issue", "brief"},
				[]string{"refresh", "wait", "dir"}},
			{"Models and cost", []string{"model"}, []string{"effort", "max-cost"}},
			issueWaitGroup,
			{"Output", []string{"dry-run"},
				[]string{"notify", "verbose", "live", "log", "metrics", "run-tag", "post-summary", "remote"}},
			{"Advanced", nil,
				[]string{"tools", "add-tools", "permission-mode", "claude", "skill", "branch-prefix", "ignore-skew"}},
		},
	},
	"plan": {
		summary: "File proposed issues from a design doc or a brief. You lift the label.",
		usage:   `polako plan (-design <doc> | -brief "<text>" | -retire <doc>) [flags]`,
		examples: []helpExample{
			{"polako plan -design docs/VISION.md", "File epics and one-PR issues from the doc, labelled proposed."},
			{`polako plan -brief "a -json flag for status"`, "Plan from a line of text instead. Only an idea? Use design."},
			{"polako plan -design docs/VISION.md -dry-run", "Show the claude command the run would get."},
			{"polako plan -retire docs/designs/retries.md", "File the issue that moves a finished design to done/."},
		},
		env: "MAX_ISSUES=5",
		groups: []flagGroup{
			{"Choosing the source", []string{"design", "brief"}, []string{"retire", "dir", "focus"}},
			{"Proposals", []string{"max-issues"}, []string{"milestone", "yes"}},
			intakeModelGroup,
			intakeOutputGroup,
			intakeAdvancedGroup,
		},
	},
	"health": {
		summary: "File proposed issues for what looks off in the repo's own code.",
		usage:   "polako health [flags]",
		examples: []helpExample{
			{"polako health", "Audit the repo in -dir and file what looks off, labelled proposed."},
			{"polako health -focus cmd/polako -max-issues 5", "Look at one part only, and file at most five."},
			{"polako health -dry-run", "Show the claude command the run would get."},
		},
		env: "MAX_ISSUES=5",
		groups: []flagGroup{
			{"Scope", []string{"focus", "max-issues"}, []string{"dir"}},
			intakeModelGroup,
			intakeOutputGroup,
			intakeAdvancedGroup,
		},
	},
	"status": {
		summary: "Show where the backlog stands and what waits on you. Reads only.",
		usage:   "polako status [flags]",
		examples: []helpExample{
			{"polako status", "Report on the repo in this directory."},
			{"polako status -repo owner/name -label ready", "Report on another repo, scoped as polako work -label would."},
			{"polako status -json", "Print one JSON document instead."},
		},
		env: "REPO=owner/name",
		groups: []flagGroup{
			{"Repository", []string{"repo", "label"}, []string{"dir", "branch-prefix", "strict-order"}},
			{"Output", []string{"json", "design"}, []string{"metrics"}},
		},
	},
	"stats": {
		summary: "Report what past runs cost and how they went, from this machine's run data.",
		usage:   "polako stats [flags]",
		examples: []helpExample{
			{"polako stats", "Every recorded run, summed."},
			{"polako stats -since 168h -by model", "The last week, broken down by model."},
			{"polako stats -shift last -runs", "The newest shift, run by run."},
			{"polako stats -window month -html stats.html", "This month, also as an HTML file."},
		},
		env: "REPO=owner/name",
		groups: []flagGroup{
			{"Choosing records", []string{"repo", "since"}, []string{"window", "shift", "metrics"}},
			{"Output", []string{"by"}, []string{"runs", "json", "html"}},
			{"Advanced", nil, []string{"branch-prefix"}},
		},
	},
	"tidy": {
		summary: "Reclaim finished issues' worktrees and branches. Only reports unless -apply.",
		usage:   "polako tidy [flags]",
		examples: []helpExample{
			{"polako tidy", "Say what would be reclaimed, and what is skipped and why."},
			{"polako tidy -apply", "Remove them. This can't be undone."},
		},
		env: "REPO=owner/name",
		groups: []flagGroup{
			{"Repository", []string{"dir", "repo", "branch-prefix"}, nil},
			{"Acting", []string{"apply"}, nil},
		},
	},
	"unpark": {
		summary: "List parked issues and why; -apply clears the ones you approve.",
		usage:   "polako unpark [flags] [issue]",
		examples: []helpExample{
			{"polako unpark", "List every needs-human issue with its reason."},
			{"polako unpark -apply 42", "Ask before clearing issue 42, then print the work line to rerun."},
		},
		env: "REPO=owner/name",
		groups: []flagGroup{
			{"Repository", []string{"dir", "repo", "branch-prefix"}, nil},
			{"Acting", []string{"apply", "yes"}, nil},
		},
	},
	"update": {
		summary: "Move the plugin and the binary to the published release.",
		usage:   "polako update [flags]",
		examples: []helpExample{
			{"polako update -check", "Print what would change, and change nothing."},
			{"polako update", "Update both halves."},
		},
		env: "GH=/opt/homebrew/bin/gh",
		groups: []flagGroup{
			{"Acting", []string{"check"}, nil},
			{"Advanced", []string{"claude", "gh", "skill"}, nil},
		},
	},
	"setup": {
		summary: "Report what this repo still needs for polako; -apply fixes what it can.",
		usage:   "polako setup [flags]",
		examples: []helpExample{
			{"polako setup -label ready", "Check the repo, gate label included. Reads only."},
			{"polako setup -label ready -apply", "Make the fixes, asking before each. See docs/setup.md."},
		},
		env: "REPO=owner/name",
		groups: []flagGroup{
			{"Repository", []string{"dir", "repo", "label"}, nil},
			{"Acting", []string{"apply", "yes", "policy-labels"}, nil},
		},
	},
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
	"update": func(out io.Writer) error { return runUpdate(context.Background(), config{}, []string{"-h"}, out) },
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
