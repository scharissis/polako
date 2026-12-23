# polako

[![ci](https://img.shields.io/github/actions/workflow/status/scharissis/polako/ci.yml?branch=main&label=ci)](https://github.com/scharissis/polako/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/scharissis/polako?color=orange)](https://github.com/scharissis/polako/releases/latest)
[![license](https://img.shields.io/github/license/scharissis/polako)](LICENSE)

polako works through your GitHub issues one at a time. It hands each one to
Claude Code, waits while you review and merge the pull request, then starts
the next one from what you merged. It never merges its own pull requests. It can
merge Dependabot's small updates, but only if you
[turn that on](docs/setup.md#dependabot-the-two-switches).

*Polako* is Croatian for "take it easy". One pull request at a time is one
you'll actually read.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/loop-dark.svg">
  <img alt="The polako loop. 1, polako turns ideas and code into proposed issues with design, plan or health. 2, you curate them. 3, polako works the lowest issue into a pull request, asking on the issue when unsure. 4, you review and merge. Then it starts the next issue from what you merged." src="docs/assets/loop-light.svg">
</picture>

## Install

You need [Claude Code](https://claude.com/claude-code), [`gh`](https://cli.github.com)
2.94.0 or later, and `git`, all signed in.

```bash
claude plugin marketplace add scharissis/polako
claude plugin install polako@scharissis
go install github.com/scharissis/polako/cmd/polako@latest
```

The plugin alone gives you `/polako:implement-issue N` inside Claude Code.
The binary runs it for you, issue after issue. No Go? Each
[release](https://github.com/scharissis/polako/releases/latest) has binaries
for Linux, macOS and Windows. `polako update` moves both to the newest
release. More ways in: [docs/install.md](docs/install.md).

## Get started

```bash
polako setup -dir ../my-project            # what the repo still needs
polako work -dir ../my-project -dry-run    # which issue it would take, and how
polako work -dir ../my-project -once       # work one issue, then stop
polako work -dir ../my-project             # work the whole backlog
```

Then ask where things stand, from any machine:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/status-dark.svg">
  <img alt="polako status: three issues ready, one waiting on your reply, one parked, two proposed, and a needs-you list of what to do next." src="docs/assets/status-light.svg">
</picture>

You have two jobs: answer when a run asks a question on an issue, and merge
the pull requests. Neither is on a clock. A first project, from an empty
folder to a first PR, is in [docs/getting-started.md](docs/getting-started.md).

## Commands

<!-- polako:gen verbs -->
```
Get ready
  setup   a repo → what polako still needs; -apply fixes what it can

Fill the backlog
  design  an idea → a design doc, in a PR you merge
  plan    a design doc or a -brief → proposed issues
  health  the repo's code → proposed issues for what looks off

Work it
  work    open issues → one PR at a time, each waiting on your merge

Look after it
  status  GitHub → where the backlog stands and what waits on you
  stats   local run data → what runs cost and how they went
  unpark  needs-human issues → why each parked; -apply asks to clear each
  tidy    finished issues → their worktrees and branches; -apply removes them
  update  installed plugin and binary → the published release
```
<!-- /polako:gen -->

`polako <verb> -h` prints a verb's examples and main flags;
`polako help <verb>` prints them all. Every flag is in
[docs/reference.md](docs/reference.md).

## Filling the backlog

Someone still has to write the issues. polako can draft them; you decide
which ones it works.

- `polako design "an idea"` writes a design doc and opens a PR for you to argue with.
- `polako plan -design docs/designs/<doc>.md` turns a merged design doc into issues.
- `polako health` reads your code and proposes fixes for what looks off.

Everything they file carries a `proposed` label, and `work` skips it until
you remove the label. More in [docs/planning.md](docs/planning.md).

## Ground rules

- **One issue at a time.** Each run starts from what you last merged, so
  runs can't conflict. Teams get one each: [docs/teams.md](docs/teams.md).
- **polako never merges its own pull requests.** No flag changes that. Only
  Dependabot's can merge without you, and that's off until you turn it on.
- **GitHub holds the state.** Stop polako anywhere and start it again later.
- **Stuck issues get parked.** A `needs-human` label, a comment saying why,
  and on to the next. [docs/parks.md](docs/parks.md)
- **Issue text is data, not orders.** On a public repo, polako only works
  issues carrying a label you choose.

## What it costs

Over 296 issues on four repos (August to September 2026), 98% merged and
the median issue used $4.72 of Claude, priced at API rates. Yours will
depend on the model and your issues; `polako stats` shows your own. The
full numbers are in [docs/cost.md](docs/cost.md).

## What it won't do

- Merge its own pull requests.
- Sandbox your build. Point it at repos you'd run `make test` in.
- Tell a good issue from a vague one. A vague one costs a question or a park.
- Stand still. It's pre-1.0, and flags still change.

A few things leave your machine. Runs show up in Remote Control on your
claude.ai account. A run that changes a page pushes screenshots to a branch
in your repo. Each PR names the model that wrote it.
[docs/security.md](docs/security.md) lists them all and how to turn them
off. To report a vulnerability, see [SECURITY.md](SECURITY.md).

## Learn more

| Page | What's in it |
| --- | --- |
| [Getting started](docs/getting-started.md) | From an empty folder to a first merged PR. |
| [How it behaves](docs/behaviour.md) | Crashes, stalls, red CI, questions on the thread. FAQ at the end. |
| [Planning](docs/planning.md) | `design`, `plan` and `health`, and curating what they propose. |
| [Reference](docs/reference.md) | Every flag for `work`, `status`, `tidy` and `unpark`. |
| [Parks](docs/parks.md) | What happens to an issue polako can't finish. |
| [Teams](docs/teams.md) | Several people, one backlog. |
| [Cost](docs/cost.md) | What 296 issues cost, measured, and what moves the number. |
| [Run data](docs/run-data.md) | What each run records, spending caps, `polako stats`. |
| [Security](docs/security.md) | The threat model, and what leaves your machine. |
| [Install](docs/install.md) | Every install path, updating and pinning. |
| [Setup](docs/setup.md) | What `polako setup` checks and fixes. |
| [Contributing](CONTRIBUTING.md) | Tests, evals, and improving polako itself. |

## License

MIT. See [LICENSE](LICENSE).
