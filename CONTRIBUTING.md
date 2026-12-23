# Contributing

Bug reports and pull requests are welcome. Run the checks below before opening
one, and see [docs/releasing.md](docs/releasing.md) for how a release is cut.

Two things to know first. This project ships a
[Code of Conduct](CODE_OF_CONDUCT.md), and taking part means keeping to it. And
if what you have found is a security problem, please
[report it privately](SECURITY.md) rather than opening an issue — issues here
are public, and they are also the queue an unattended agent works.

## Checking your work

```bash
go test ./...
```

```bash
./scripts/check.sh
```

```powershell
.\scripts\check.ps1
```

`check` runs `gofmt`, `go vet`, staticcheck, deadcode and the full test suite —
the same things CI runs, on Linux, macOS and Windows. staticcheck and deadcode
run through `scripts/lint` at the versions pinned there, never through
`go.mod`; the first run downloads them. Both run once per release GOOS, and
deadcode fails on any function none of those builds reaches: delete it, move a
test-only helper into a `_test.go` file, or add it to the allowlist in
`scripts/lint/main.go` with its reason. `smoke` is its opposite number and is
not part of this loop: it needs the network, `gh` and a real `claude`, and it only
has anything to check once a release is tagged, so it runs as the publish PR's
own check — see
[Cutting a release](docs/releasing.md#cutting-a-release). The plugin side has its own validator,
which the release scripts and workflows all run for you:

```bash
claude plugin validate .
```

The suite is hermetic: no network, no `gh`, no real `claude`. Tests that need a
Claude process spawn a fake CLI — the test package built once, without the race
detector, then re-entered as a child — that streams canned `stream-json` events,
which covers the streaming, session-capture, crash and stall-watchdog paths for
real. A second group of tests keeps the repository honest — the plugin manifest,
the shipped skill and the documented flags all have to agree with the code.

The parsers that read text back — polako's own footers and markers, the CLI's
limit wording and stream events — have fuzz targets in
`cmd/polako/fuzz_test.go`. `go test` runs their seeds. CI's `fuzz` job runs
each target for three minutes, nightly or when CI is started by hand with its
`fuzz` box ticked (`gh workflow run ci.yml -f fuzz=true`). It finds the
targets with `go test -list '^Fuzz'`, so a new one needs no CI change. To fuzz
one locally:

```bash
go test ./cmd/polako -run '^$' -fuzz '^FuzzParsePlanFooter$' -fuzztime 1m
```

A crash leaves its input under `cmd/polako/testdata/fuzz/` (the CI job uploads
it). Commit that file with the fix, so `go test` keeps it as a seed.

## Replays on this repo's data

Fixtures are written by the same run that writes the code, so they test the
author's idea of GitHub. Real data broke status, reconcile and the retire
check anyway (#885, #943, #982). So `cmd/polako/snapshot_test.go` runs those
derivations, plus stats' PR lookup, over a snapshot of this repo's issues, PRs,
milestones and docs in `cmd/polako/testdata/snapshot/`, against golden output.
Still hermetic: the snapshot is committed, and nothing reads GitHub at test
time.

Refresh it by hand, from a checkout of the commit to take the docs at, with
`gh` signed in:

```bash
./scripts/snapshot.sh
```

That fetches the data and rewrites the golden files; commit both in a PR. A
renderer change that moves the golden output needs only the second half:

```bash
go test ./cmd/polako -run TestSnapshot -update
```

Read the diff before committing it: every changed line is a real issue or doc
that now reads differently. A case found broken in use adds its shape to the
snapshot in its fix PR, by refreshing it once the shape is on GitHub.

## The daily canary

polako parses what the Claude CLI and `gh` print, and both change without
asking: 13 fixes came from that, each found mid-shift. So
[`canary.yml`](.github/workflows/canary.yml) installs the latest of both every
day, runs one tiny `claude -p` on haiku and the `gh` calls polako makes, and
checks the shapes polako reads. A red run names the field that moved.

It also installs the published plugin into a throwaway Claude config, then
checks that `claude plugin list --json` names the plugin's folder and that
`--plugin-dir` loads it. A running shift relies on both to stay on the plugin
version it started with.

The `gh` half asks for exactly the `--json` fields polako's source does: the
test reads them off the source, so a field you add is checked too. It needs a
kind in `ghFieldShapes` (`cmd/polako/canary_shape_test.go`), and it has to be
in `testdata/canary/gh-fields.txt`, the fields `gh` really has; the hermetic
tests fail until both hold. A field you start reading from the stream needs a
line in `streamShapes`, or one in `streamUnchecked` saying why not.

It takes the secret `evals.yml` takes, `CLAUDE_CODE_OAUTH_TOKEN` or
`ANTHROPIC_API_KEY`. Without one it says so and checks `gh` alone. Run it by
hand from the Actions tab, or locally with both tools signed in:

```bash
go test ./cmd/polako -run '^TestCanary$' -count=1 -v -canary
```

Not covered yet: polako's `gh api` REST reads (issue comments, labels,
milestones, merge settings), the GraphQL in `retire.go` and
`plandoclinks.go`, and `claude auth status --json`. A run logs each `gh` path
its data never reached, say a StatusContext on a repo with none, rather than
passing it in silence.

`-canary-skip-claude` drops the claude run. `-canary-save <dir>` also writes
each raw output there, to see what moved or refresh `testdata/canary/`.

## CI jobs GitHub never started

When GitHub has no machine for a job, it gives up after 15 minutes. The job
ends cancelled with no runner and no steps, and the CI run goes red with
nothing wrong in the repo. [`retry-ci.yml`](.github/workflows/retry-ci.yml)
runs after each failed CI run and re-runs the failed jobs, but only when every
bad job ended that way.

It leaves the run red when any job really failed, a billing limit included;
when a newer CI run exists on the branch; and after the 10th attempt, about
two and a half hours of waiting. Its log prints which. GitHub runs this kind
of workflow only from `main`, so a change to it does nothing until it merges.
`retry_workflow_test.go` runs its `verdict()` under bash, so a change to the
rule goes there first.

Not seen yet: whether a re-run's own finish starts Retry CI again. The re-run
is asked for on the job token, and GitHub starts few workflows from what that
token does. If a second lost attempt stays red with no Retry CI run beside
it, it retries once, and the job has to wait on each attempt itself.

## Reviews on hand-made PRs

A polako run's PR has been through the skill's review gate. A PR from any
other session hasn't, and those needed about twice the fixes per line. So
[`review.yml`](.github/workflows/review.yml) runs `/code-review` on every
PR whose head branch isn't `issue-N`, `publish-X.Y.Z`, `release-X.Y.Z` or
`dependabot/...`, and comments what it finds. The level follows the gate's
bands: `low` under 30 changed lines, `medium` to 299, `high` from 300.

It takes the secret `evals.yml` takes, and skips fork PRs, which get no
secrets. It runs when a PR opens, reopens or leaves draft, not on every
push. To review again after fixes, close and reopen the PR: re-running the
job replays the old event, so it reviews the old checkout. The
decide step prints why it ran or skipped. When a review starts, the job
puts an 👀 reaction on the PR from its own step, on the job token, not
through the model. `review_workflow_test.go` runs both steps' own shell,
so a change to the filter goes there first.

## Inputs that broke this repo

[`docs/inputs-to-try.md`](docs/inputs-to-try.md) lists the input shapes a
feature here missed and a later fix caught: closed issues, another doc's
issues, a renamed file, a second shift. The review gate's spec check and
design-plan read it. A fix adds its shape in the same PR as its red test,
unless a line already covers it. That goes for a fix made by hand too.

## Measuring the codebase's shape

```bash
./scripts/health.sh
```

```powershell
.\scripts\health.ps1
```

Prints `cmd/polako`'s longest files, its longest functions (measured from
`go/ast`, not brace counting), the comment ratio per file, and the line totals.
It reports and enforces nothing — no exit code beyond "the script ran" — so it
is not part of `check.sh` or CI. It is the "did this get harder to work on"
question that `gofmt`, `go vet` and the suite all pass identically at 400 lines
and at 4,000.

The part that *does* fail is `cmd/polako/sizebudget_test.go`, an ordinary test
in the suite: a non-test source file over 1,000 lines, or a function over 130,
breaks the build. Diff-scoped review never catches accretion — every PR can be
fine and the file still grows — so the check looks at the result. It measures
the same way the script does. Today's offenders sit in an allowlist whose
entries only ever come off: as debt is paid an entry is removed, nothing new
goes on, and a fresh violation is split rather than listed.

## Scripts read JSON or exit codes

A script under `scripts/`, `.github/workflows/` or `evals/` decides on a
command's `-json`, its `--jq` output or its exit code, never on the text it
prints: printed text changes for good reasons, and the script breaks quietly.
`cmd/polako/printedtext_test.go` fails on a new `grep`, `-match` or
`Select-String` there. A match on a file or on `--jq` output goes in its
`notPrintedText` list. A match on printed text with no structured form goes
in `printedTextMatches`, with why. That list only shrinks.

## Writing the docs

[docs/writing.md](docs/writing.md) has the house style for README.md and
`docs/`, and which test checks what. `prose_test.go` holds the part a word
list can see.

## Output samples and pictures

What the docs show polako printing is printed by polako. Output samples sit
between `<!-- polako:gen NAME -->` markers, and the terminal pictures under
`docs/assets/` come from the same fixtures, through the real renderers
(`cmd/polako/docsgen_test.go`). After changing what a renderer prints:

```bash
go test ./cmd/polako -run TestDocsGenerated -update
```

Commit what it rewrote. Without `-update` the suite fails on a stale block or
picture, so a renderer change can't leave the docs behind. The loop diagram,
`docs/assets/loop-light.svg` and `loop-dark.svg`, is drawn by hand: change
both, and `readme_test.go` checks they still say the same words.

## Evaluating the skill

The hermetic suite can only check that
[`SKILL.md`](skills/implement-issue/SKILL.md) still *says* what the supervisor
depends on: that the review gate is there and names a branch, that the label
command is spelled the one way the allowlist grants, that the PR body ends by
closing the issue. Whether a run *keeps* those promises is what
[`evals/`](evals) is for:

```bash
evals/run.sh clear-issue
```

Twelve cases, each one a real run against a scratch repo and a stand-in `gh`,
covering all four shipped skills — [`evals/README.md`](evals/README.md) has the
table. This one is not part of `check.sh` and not in CI. It needs the network,
a real `claude` and money, roughly $0.30–$1.60 a case — a deliberate exception
to the hermetic rule, argued in that README. Every case has passed once
(issue #77), though not yet all in one run.

When to run it, in short. A PR that changes a shipped `SKILL.md` runs the
cases its change touches and quotes each verdict and the spend in its body. An
unattended `implement-issue` run does this itself —
`evals/run.sh --plugin-dir <worktree> --max-cost 5`, where `--plugin-dir` aims
the main checkout's script at the run's own worktree. A PR that changes
`evals/` itself runs the cases it touches by hand, from its own branch, since
an unattended run can only grade with main's copy. From a branch checkout it is
just `evals/run.sh <case>`. See `CLAUDE.md`, "The suite is the verification",
and the README's "When to run it".

`evals/plugin-eval.sh` runs the same cases through `claude plugin eval`, the
CLI's own runner, and the two runners should agree on every verdict. Read the
README's "Running it" before you try it, not after: by default the CLI runs
every case twice — `--ablation` adds a no-plugin baseline arm — and publishes
an HTML report of the prompts and grader verdicts to claude.ai.

## Running both halves from a working tree

The hermetic suite never runs the skill, and the eval cases run it against a
scratch repo rather than a real backlog, so a change to
[`SKILL.md`](skills/implement-issue/SKILL.md) is still worth proving by driving
a real issue with it. That means running your working tree, not an install — and
an install is what every marketplace path gives you, because the entry pins a
`ref` ([Publishing and versioning](docs/releasing.md)).

`--plugin-dir` is the way in. It loads a plugin from a directory for one
session:

```bash
claude --plugin-dir /path/to/polako
```

Two things make it the right tool rather than a workaround. The skill keeps its
namespaced form, `/polako:implement-issue` — the same name the
supervisor's `-skill` default already expects — so nothing needs telling. And it
replaces an installed plugin of the same name for that session, so you do not
have to uninstall your working copy to test tip and reinstall it afterwards.
To confirm which one a session actually loaded, the `init` event names the path
and version it came from:

```bash
claude --plugin-dir /path/to/polako -p "hi" --output-format stream-json --verbose | head -1
```

The supervisor has no pass-through for extra `claude` arguments, so a shift
cannot ask for `--plugin-dir` itself. Wrap it instead — save one of these as
`~/bin/claude-tip`, or `claude-tip.cmd` on Windows — and point `-claude` at it:

```sh
#!/bin/sh
exec claude --plugin-dir /path/to/polako "$@"
```

```cmd
@echo off
claude --plugin-dir C:\path\to\polako %*
```

```bash
chmod +x ~/bin/claude-tip && polako -claude ~/bin/claude-tip
```

The startup probes are ordinary `claude` invocations — `claude --version`,
`claude auth status --json` (only its `apiProvider` is kept) and `claude plugin
list --json` — so a wrapper that `exec`s the real thing carries them through —
and the last one then lists the tree's copy at `session` scope
beside whatever is installed. That session copy is the version the supervisor
reports and records, because it is the one replacing the install for the run; a
stale install left behind does not shadow it. The `init` event above still names
the directory it came from. Build the binary from the same tree and both halves
are tip:

```bash
go build -o polako ./cmd/polako && ./polako -claude ~/bin/claude-tip -once
```

Which path when:

| Path | What it runs | Use it for |
| --- | --- | --- |
| `claude --plugin-dir <clone>` | the working tree, for one session | Developing against `main`. |
| `claude plugin install polako@scharissis` | the tagged release | Smoke-testing a release, and normal use — see [Smoke-testing the skill](docs/releasing.md#smoke-testing-the-skill). |
| [Hand install](docs/install.md#by-hand) | a copy you made | Not involving the plugin system at all. Remember `-skill implement-issue`. |

## Improving polako

Every run records what it did, and those records are only worth keeping if
something reads them, on a cadence: measure, review, change one thing, tag the
next batch. That loop runs through you and the backlog, never through the
supervisor reading its own telemetry.
[docs/continuous-improvement.md](docs/continuous-improvement.md) has the retro
checklist, the tagging rule, and the recipes for reading run data back.
