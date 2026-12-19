# polako

[![ci](https://img.shields.io/github/actions/workflow/status/scharissis/polako/ci.yml?branch=main&label=ci)](https://github.com/scharissis/polako/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/scharissis/polako?color=orange)](https://github.com/scharissis/polako/releases/latest)
[![license](https://img.shields.io/github/license/scharissis/polako)](LICENSE)
[![go](https://img.shields.io/github/go-mod/go-version/scharissis/polako)](go.mod)
[![claude code plugin](https://img.shields.io/badge/claude%20code-plugin-8A63D2)](#install)
[![docs](https://img.shields.io/badge/docs-polako-blue)](docs/)

**Autonomous code delivery between human gates.**

Polako works a GitHub issue backlog to zero. It takes the lowest open issue,
hands it to Claude Code, waits for you to merge the pull request, and moves on
to the next one. It runs unattended, one issue at a time. It never merges
anything itself. The Github issues and pull requests are reviewed by humans.

*Polako* is Croatian for "take it easy" or "slow and steady", which is the philosophy we follow here. We have engineered for correctness over speed. Polako takes its time so reviewers don't waste theirs.

![A bare polako printing its verbs, polako status printing the state of a backlog, then polako plan -dry-run and polako work -dry-run each printing the exact claude invocation they would run](docs/demo.gif)

## How it works

[![The polako loop: fill the backlog with polako plan or health, curate the proposals, polako work runs one issue through Claude Code to a pull request, you review and merge, polako advances to the next issue branched from what you just merged](docs/sdlc.svg)](docs/sdlc.svg)

Two halves, one release: the **`/implement-issue` skill** takes one issue
from research to a plan to a pull request, on its own or driven by the
**`polako` binary**, which supervises the queue — runs the skill, watches the
PR, repairs it when CI goes red, advances when you merge. Stdlib-only Go, no
dependencies.

Ten verbs, grouped by when you use them. New repo? Run `polako setup`.

**Get ready**

- **`setup`** — a repo → what polako still needs; `-apply` fixes what it can.

**Fill the backlog**

- **`design`** — an idea → a design doc, in a PR you merge.
- **`plan`** — a design doc or a `-brief` → proposed issues.
- **`health`** — the repo's code → proposed issues for what looks off.

`plan` and `health` file everything behind a `proposed` label a human has to
lift; `design` writes the document first — see
[Planning a backlog](#planning-a-backlog).

**Work it**

- **`work`** — open issues → one PR at a time, each waiting on your merge.

**Look after it**

- **`status`** — GitHub → where the backlog stands and what waits on you.
- **`stats`** — local run data → what runs cost and how they went.
- **`unpark`** — needs-human issues → why each parked; `-apply` asks to clear
  each.
- **`tidy`** — finished issues → their worktrees and branches; `-apply`
  removes them.
- **`update`** — installed plugin and binary → the published release.

`design`, `plan`, `health` and `work` start Claude runs; the rest run no
model. A bare `polako` prints this table; `polako <verb> -h` prints that
verb's flags.


```
lowest open issue with no sub-issues and no `needs-human`, `proposed`
or `awaiting-answer` label
   ↓
claude -p "/implement-issue N"        ← headless; milestones on your terminal,
   ↓                                    the full stream in a per-shift log
   ↓
PR opened?  ──no──►  issue labelled `awaiting-answer`?  ──yes──►  put it down, advance to the next
   │                          │                                  (re-run it when the reply lands)
   │                          └──no──►  crashed, or left work on the branch?
   │                                       │        resume the same session
   │                                       └──out of attempts──►  park it, advance to the next
   ↓ yes
wait for merge (-poll)               ← rebases if GitHub reports CONFLICTING,
   ↓                                   fixes + re-pushes if the checks go red
   ↓                                   or a reviewer requests changes
close the issue, remove the worktree, advance to the next
```

That is `work`'s loop. `design` is the same loop on one issue you name,
ending at a merged design doc instead of code. `plan` and `health` are
simpler: one `claude` run, filing proposals, then done — no PR, no polling.

You have two jobs, both on GitHub: answer a question when a run asks one on an
issue thread, and merge the pull requests. Neither is on a clock, and nothing
else needs you — see [The rules it follows](#the-rules-it-follows) and
[docs/behaviour.md](docs/behaviour.md) for the long version.

## Requirements

- [`claude`](https://claude.com/claude-code), authenticated
- [`gh`](https://cli.github.com) 2.94.0 or later, authenticated (`gh auth login`) —
  an older one still works, minus sub-issues, and says so
- `git`
- Go 1.26+, only if you build from source

polako checks for all three at startup, rather than failing an hour into an
unattended run.

## Install

The skill installs as a Claude Code plugin. This repository is its own
marketplace, so there is nothing to clone:

```bash
claude plugin marketplace add scharissis/polako
claude plugin install polako@scharissis
```

Restart Claude Code and `/polako:implement-issue 48` is available. Claude
prefixes plugin skills with the plugin name, so the command is not
`/implement-issue` on this path.

Then the binary:

```bash
go install github.com/scharissis/polako/cmd/polako@latest
```

Prebuilt binaries for Linux, macOS and Windows are attached to every release,
which is easier on a machine without Go.

Both halves come from the same release and are meant to move together.
Installing the skill by hand, updating, pinning a version and setting a project
up for your team are all in [docs/install.md](docs/install.md).

## Update

```bash
polako update
```

Run it between shifts, never during one — see
[docs/install.md#update](docs/install.md#update) for `-check`, pinning, and
the by-hand commands.

## Try it

Check the repository is ready first — what it has for polako and what's
missing, read-only:

```bash
polako setup -dir ../my-project
```

See [docs/setup.md](docs/setup.md) for what it checks and `-apply`.

Look first — `-dry-run` resolves the next issue and prints the command it
would run, nothing else:

```bash
polako work -dir ../my-project -dry-run
```

Work one issue and stop:

```bash
polako work -dir ../my-project -once
```

Trust it, and let it work the whole backlog, telling you when it needs you:

```bash
polako work -notify ~/bin/tell-me
```

Ask where things stand, from any machine, including about a shift running
somewhere else:

```bash
polako status -repo scharissis/polako
```

```
scharissis/polako
  ready         3 issues — #14, #19, #23
  held back     1 issue — #33 (behind #30)
  awaiting you  1 issue — #9 (quiet 26h)
  parked        1 issue — #5, labelled needs-human
  proposed      2 issues — #27, #28, labelled proposed
  containers    1 issue — #12 (2/5 closed)
  next          #14 — its branch already has PR #61, so it would wait on that rather than run the skill again

open prs on issue branches
  pr   branch    issue  mergeable  checks   review  url
  #61  issue-14  #14    mergeable  passing  clear   https://github.com/scharissis/polako/pull/61

needs you
  - reply on #9
  - review and merge PR #61
  - decide what to do about #5 (drop needs-human to requeue)
  - curate #27, #28 (drop proposed to queue them)
```

On a repository with design docs under `docs/designs/`, a `design docs` table
sits above the `needs you` block: one row per doc still in progress, and how
far along its issues are, with the finished ones counted on one line. A shift ends the same way — merged, parked and why, dollars
spent — see [docs/parks.md](docs/parks.md) for a worked example.

See what the runs cost, from the records every run leaves on your machine:

```bash
polako stats
```

A shift cleans up after itself. After a killed shift or a run by hand, preview
which finished worktrees and branches are safe to reclaim, then do it:

```bash
polako tidy
polako tidy -apply
```

`tidy` names whatever it refuses to touch and why — see
[docs/reference.md](docs/reference.md#reclaiming-finished-issues-polako-tidy).

### Starting a new project

Got a folder with a vision doc and no repo yet? Put the doc at
`docs/VISION.md` — that's the convention, though `-design` takes any path in
the repo. Then, from that folder:

```bash
git init
git add . && git commit -m "docs: vision"
gh repo create my-project --private --source . --push
git remote set-head origin -a
polako setup -apply                       # then merge the PR it opens
polako plan -design docs/VISION.md -dry-run
polako plan -design docs/VISION.md
gh issue edit 3 4 --remove-label proposed # the proposals you want
polako work -once
```

`gh repo create --source . --push` leaves `origin/HEAD` unset, and `setup`
then reports it missing; `git remote set-head origin -a` sets it. A private
repo needs no gate label. A public one needs `-label` on `work`, and the
same label added to each issue you approve — see [Security](#security).

## Planning a backlog

Somebody still has to write the issues polako works. `plan` runs
`/plan-backlog`: point it at a design doc (a vision doc counts) and it decomposes
the gap into issues sized to one PR each, groups anything cross-cutting under
an epic, and files the lot as **proposals**:

```
/polako:plan-backlog docs/VISION.md
```

`health` runs `/review-health` the same way, but reads the codebase itself
instead of a document — file and function sizes, duplicated helpers,
abstractions nothing uses — and proposes the outliers. Where the repo has
prompts (skills, `CLAUDE.md`, prompt code), it also runs Claude Code's own
prompt audit over them and proposes fixes for text written for older models.
Point it at any repository; it is not polako-specific:

```
/polako:review-health .
```

Both are documented in planning.md: [`plan`](docs/planning.md#planning-a-backlog-unattended-polako-plan),
[`health`](docs/planning.md#auditing-repository-health-unattended-polako-health).

### Designing first

Already have a doc (a vision doc counts)? Run `plan`. Only an idea? Run
`design` first. `plan` decomposes a design doc; it does not write one.
`design` runs `/design-plan` on the idea: it asks its questions on the
issue thread, then opens a PR adding one design doc under `docs/designs/`, and
the PR review is where the design gets argued. Name an open issue, or hand it
the text and it files the issue for you:

```
polako design -issue 31
polako design "a dating app for horses"
```

The hand-off is the merge. Once you merge the PR, `polako status` lists the
new design doc as `draft`, and `polako plan -design docs/designs/<doc>.md`
turns it into proposals — printed at the end of the run, never run for you.
`work` skips anything labelled `design`, so a request never gets coded
before it's designed. Flags in
[`design`](docs/planning.md#writing-a-design-doc-polako-design).

Every proposal carries a `proposed` label, and that label is the point:
`polako work` skips every issue that has one, so nothing a machine proposed
can reach an unattended run until you have looked at it. Each proposal
carries acceptance criteria, pointers into the code, what's out of scope, and
a size (`Estimate: M`) — the model's judgement of the work's shape, not a
price; what a run actually costs comes from your own history, via `polako
stats`. Curation is ordinary GitHub triage, and there are three moves:

- **Approve** — remove the `proposed` label. On a `-label`-gated repository, add
  the gate label in the same command:
  `gh issue edit 27 28 --remove-label proposed --add-label ready`
- **Reject** — close the issue.
- **Rework** — edit the text. A run reads the issue when it picks it up, so your
  edits *are* the spec; there is no further step.

`polako status` lists what is waiting on you, proposals included, so a forgotten
batch surfaces rather than rots.

## The rules it follows

- **One issue at a time, per person.** Never two. Solo, that is what makes the
  runs unable to conflict. A team that turns on claims gets one each, so
  teammates' PRs can conflict — see [docs/teams.md](docs/teams.md).
- **Nothing merges itself.** polako opens, updates and repairs pull requests. It
  never merges one, and it never commits to your default branch.
- **All the state is in GitHub** — issues, labels, comments, branches, PRs. Kill
  polako at any point and start it again later. It works out where things stand
  by asking GitHub, not by reading anything it saved.
- **An issue it cannot finish is parked, not retried forever.** It gets a
  `needs-human` label and a comment saying what happened, and the shift carries
  on with the rest of the backlog. The reason is recorded as one identifier
  too, so `polako stats` can rank what parks issues most — see
  [docs/run-data.md](docs/run-data.md).
- **Your checkout is never written to.** polako fast-forwards your default
  branch so a review has the right base, and refuses rather than rebase, reset
  or commit.
- **Issue text is data, not instructions.** On a repo that takes issues from
  outside your team, that text is written by strangers, and the skill is told to
  read it as a description of a change rather than as orders.

## Why "polako"?

In the Balkans, "polako!" is what you say to someone who's rushing. Slow
down, you'll get there — a good way to ship code, too: one pull request at a
time is one you'll actually read. "Wouldn't ten agents be faster?" They'd
open ten pull requests that all branched from a version of the code that
stopped being true the moment the first one merged; polako does one, and the
next starts from what you just merged.

## What it costs

Every run records what it used, so these are measured rather than estimated —
32 days of shifts (25 August to 26 September 2026) across four repositories,
most of it on polako itself: 296 issues, outcomes checked against GitHub.

| | |
| --- | --- |
| Issues that merged | 289 of 296 (98%); 22 were parked for a human first, and 20 of those still merged |
| Cost per issue | $6.12 mean, $4.72 median ($6.27 per merged PR, counting what the unmerged ones cost) |
| Runs per issue | 1.4 mean, 1 median |
| Size of the change | +194 / −24 across 5 files, median |
| Time from PR opened to merged | 6m median, because someone was usually watching |
| Model | Claude Code's default: Sonnet 5 on two runs in three, Opus 5 or 5.5 on nearly all the rest |

Dollars are Claude Code's own API-equivalent price for the tokens: $1,812 in
all. These shifts ran on a subscription, so none of it was billed per token.
The figure also undercounts: 54 of 428 runs ended before reporting a cost,
most of them in the first week. Your numbers will differ, and the ones
that move them most are the model, how big your issues are, and how often runs
crash — a crashed run's resume pays to read the context again. Run
`polako stats` for your own figures. `-max-issue-time` already defaults to a
ceiling; set `-max-cost` or `-max-session-cost` for one too.
[docs/run-data.md](docs/run-data.md) has the whole report.

## Improving polako

Every run records what it did, and those records are only worth keeping if
something reads them, on a cadence — measure, review, change one thing, tag
the next batch. That loop runs through you and the backlog, never through the
supervisor reading its own telemetry.
[docs/continuous-improvement.md](docs/continuous-improvement.md) has the
retro checklist, the tagging rule, and the recipes for reading run data back.

## What it will not do

- **It will not merge for you**, and there is no flag that changes that.
- **It is not a sandbox.** The tool allowlist narrows what a run can do, but
  build commands run whatever your repository's scripts contain. Point `-dir` at
  repositories you would run `make test` in yourself.
- **It is not finished.** This is pre-1.0. Flags and defaults still change, and
  the release notes say when.
- **It cannot tell a good issue from a bad one.** A vague issue produces either
  a question on the thread or a park, and both cost money to find out.
- **The skills' eval suite still owes one clean full pass.** Every case has
  passed on its own, but never all in one run, and some graders changed after
  their green runs. Each skill change runs the cases it touches. See
  [evals/README.md](evals/README.md).

## Flags

`polako work` takes nearly forty flags, and the other nine verbs have
their own smaller sets. [docs/reference.md](docs/reference.md) has `work`,
`status`, `tidy` and `unpark`, together with `-dry-run`, `-notify`,
`-remote` and the `POLAKO_*` environment defaults; `plan`, `health` and
`design` are in [docs/planning.md](docs/planning.md), `stats` in
[docs/run-data.md](docs/run-data.md), `setup` in
[docs/setup.md](docs/setup.md), and `update` in
[docs/install.md](docs/install.md#update), each beside what it describes.
Any flag can take its default from the environment, so a preference you always
want can live in your shell profile.

## Security

An unattended run is a Claude session whose only input is issue and comment
text. On a repository that accepts issues from outside your team, anyone writes
that input. Two things bound it. The tool allowlist is enforced by Claude Code
rather than by the model behaving well, and `-label` means a maintainer has to
opt each issue in before polako will touch it — required outright on a public
repository, unless you pass `-ungated` and mean it.

A few things do leave your machine. `-remote`, on by default, registers each
run with Remote Control on your own claude.ai account, so you can watch it from
claude.ai/code or the app; `-remote=false` keeps runs local. A run that changes
a rendered page pushes screenshots to a `polako-evidence` branch on your own
origin, unless you pass `-visual-evidence=false`. `-post-summary`, off by
default, comments one line of numbers on your own merged PR. And each PR body
names the model and effort that worked on it.
[docs/security.md](docs/security.md) has the full list, the reasoning and the
limits, [docs/hardening.md](docs/hardening.md) covers running a shift behind an
egress firewall you supply, and [SECURITY.md](SECURITY.md) says how to report a
vulnerability privately.

## Questions

The common ones — using the skill without the binary, running it on your
language, comparisons to a hosted coding agent — are answered in
[docs/behaviour.md](docs/behaviour.md#questions), which also covers what
happens when it breaks something at 3am.

## Documentation

| Page | What is in it |
| --- | --- |
| [docs/behaviour.md](docs/behaviour.md) | What polako does when a run crashes, an issue stalls, a PR goes red, or it needs a human. FAQ at the bottom. |
| [docs/install.md](docs/install.md) | Every install path, `polako update` and its flags, pinning, and using it on another project. |
| [docs/parks.md](docs/parks.md) | What happens to an issue a shift can't finish, the exit summary, and putting a parked issue back. |
| [docs/reference.md](docs/reference.md) | Every flag for `work`, `status`, `tidy` and `unpark`, plus `-dry-run`, `-notify`, `-remote` and environment defaults. |
| [docs/planning.md](docs/planning.md) | `plan`, `health` and `design`: the verbs that fill the backlog, and their flags. |
| [docs/setup.md](docs/setup.md) | `polako setup`, the report on whether a repository is ready, and `-apply` to fix what it's missing. |
| [docs/teams.md](docs/teams.md) | Several people, one backlog: claims, who holds an issue, routing and handing over. |
| [docs/run-data.md](docs/run-data.md) | What each run records (`work`, `plan` and `health` alike), spending caps, and the `polako stats` report. |
| [docs/security.md](docs/security.md) | The threat model, the tool allowlist, the `-label` gate, and what leaves your machine. |
| [docs/hardening.md](docs/hardening.md) | Wrapping a shift in an egress firewall of your own, and why polako does not ship one. |
| [docs/releasing.md](docs/releasing.md) | Cutting a release: the two tags, the two PRs, and what to bump. |
| [CONTRIBUTING.md](CONTRIBUTING.md) | Running the tests, the eval suite, and both halves from a working tree. |

## License

MIT — see [LICENSE](LICENSE).
