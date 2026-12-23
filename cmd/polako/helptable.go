package main

// verbHelps is the table every verb's -h prints from; help.go prints it.

// Groups more than one verb carries: issueWaitGroup is work and design's,
// the intake ones plan and health's.
var (
	issueWaitGroup = flagGroup{"Waiting and limits",
		[]string{"max-issue-time"},
		[]string{"poll", "stall", "retries", "retry-wait", "heartbeat"}}
	intakeAdvancedGroup = flagGroup{"Advanced", nil,
		[]string{"tools", "add-tools", "permission-mode", "claude", "skill", "stall"}}
	intakeModelGroup  = flagGroup{"Models and cost", []string{"model"}, []string{"effort", "max-cost"}}
	intakeOutputGroup = flagGroup{"Output", []string{"dry-run"}, []string{"notify", "metrics", "stats-repo", "run-tag"}}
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
				[]string{"once", "skip", "strict-order", "ungated", "dependabot", "dir"}},
			{"Models and cost", []string{"model", "max-session-cost"},
				[]string{"effort", "remediation-model", "remediation-effort", "model-by-size", "effort-by-size",
					"max-cost", "max-session-usage", "max-week-usage"}},
			issueWaitGroup,
			{"Output", []string{"dry-run"},
				[]string{"notify", "verbose", "live", "log", "metrics", "stats-repo", "run-tag", "post-summary", "remote",
					"visual-evidence"}},
			{"Advanced", []string{"add-tools"},
				[]string{"tools", "permission-mode", "claude", "skill", "branch-prefix", "git-auth", "ignore-skew", "version"}},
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
				[]string{"notify", "verbose", "live", "log", "metrics", "stats-repo", "run-tag", "post-summary", "remote"}},
			{"Advanced", nil,
				[]string{"tools", "add-tools", "permission-mode", "claude", "skill", "branch-prefix", "git-auth", "ignore-skew"}},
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
			{"polako status -watch", "Redraw the report every minute until Ctrl+C."},
		},
		env: "REPO=owner/name",
		groups: []flagGroup{
			{"Repository", []string{"repo", "label"}, []string{"dir", "branch-prefix", "strict-order"}},
			{"Output", []string{"json", "watch", "design"}, []string{"poll", "metrics"}},
		},
	},
	"stats": {
		summary: "Report what past runs cost and how they went, from the run data.",
		usage:   "polako stats [flags]",
		examples: []helpExample{
			{"polako stats", "Every recorded run, summed."},
			{"polako stats -since 168h -by model", "The last week, broken down by model."},
			{"polako stats -shift last -runs", "The newest shift, run by run."},
			{"polako stats -window month -html stats.html", "This month, also as an HTML file."},
		},
		env: "REPO=owner/name",
		groups: []flagGroup{
			{"Choosing records", []string{"repo", "since"}, []string{"window", "shift", "metrics", "stats-repo"}},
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
			{"Repository", []string{"dir", "repo", "label"}, []string{"stats-repo"}},
			{"Acting", []string{"apply", "yes", "policy-labels"}, nil},
		},
	},
}
