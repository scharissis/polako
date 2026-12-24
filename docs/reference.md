# Reference

Every flag `polako` takes, verb by verb. Flags also take defaults from the [environment](#setting-defaults-from-the-environment). See [setup.md](setup.md) for `polako setup`, the readiness report.

## Flags

These are `polako work`'s own; the other nine verbs take smaller sets —
[`status`](#where-the-backlog-stands-polako-status), [`tidy`](#reclaiming-finished-issues-polako-tidy) and [`unpark`](#clearing-a-permission-park-polako-unpark) below,
[`plan`](planning.md#planning-a-backlog-unattended-polako-plan), [`health`](planning.md#auditing-repository-health-unattended-polako-health) and [`design`](planning.md#writing-a-design-doc-polako-design) in planning.md,
[`stats`](run-data.md#reading-it-back-polako-stats), [`update`](install.md#update) and [`setup`](setup.md) beside what they describe.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-dir` | `.` | Path to the repository's main checkout. |
| `-claude` | `claude` | The Claude Code binary to invoke. No pass-through for extra `claude` arguments — point this at a wrapper script instead; see [Running both halves from a working tree](../CONTRIBUTING.md#running-both-halves-from-a-working-tree). |
| `-skill` | `polako:implement-issue` | Slash command run once per issue. Plugin skills are namespaced `<plugin>:<skill>`; pass `-skill implement-issue` if you copied the skill into `~/.claude/skills` instead. |
| `-branch-prefix` | `issue-` | Branch prefix the skill uses; how PRs are matched back to issues. |
| `-git-auth` | `auto` | How a shift's git signs in when `origin` is an SSH remote. `auto` uses gh's token over HTTPS when it has the `repo` and `workflow` scopes and can push, else keeps your key and says why. `gh` uses the token without reading its scopes, for a fine-grained one. `ssh` keeps your key. See [A locked SSH key can't stop a shift](behaviour.md#state-lives-in-github-not-on-disk). |
| `-label` | *(none)* | Only process issues carrying this label. Doubles as an access control — see [Security](security.md). A label the repository has never defined refuses at preflight, naming the fix, rather than draining an empty queue and reporting success. Two shifts in one checkout can't share a queue — see [One shift per queue](#one-shift-per-queue). |
| `-ungated` | `false` | Work a public repository without a `-label` gate. Without one or the other, `polako work` refuses to start on a public repo — see [Security](security.md). |
| `-ignore-skew` | `false` | Start even when the installed skill is older than this binary. Without it, that mismatch refuses to start — a stale skill risks missing fixes and the shared branch-name contract ([issue #239](https://github.com/scharissis/polako/issues/239)); see [Update](install.md#update). |
| `-tools` | *(see [setup.md](setup.md))* | `--allowedTools` for unattended runs. **Replaces** the default set. |
| `-add-tools` | *(none)* | Extra `--allowedTools` entries, **appended** to `-tools`. |
| `-permission-mode` | `acceptEdits` | Passed to `claude --permission-mode`. |
| `-model` / `-effort` | *(the CLI's own defaults)* | Passed to `claude --model` and `--effort` (one of `low`, `medium`, `high`, `xhigh`, `max`). Vary them between batches to compare — see [Run data & cost tracking](run-data.md). |
| `-remediation-model` / `-remediation-effort` | *(the `-model` / `-effort` cell)* | Model / effort for remediation runs against an open PR only — a rebase, a red-check fix, a review reply. Empty means a remediation run resolves the same as an implementation run. |
| `-effort-by-size` / `-model-by-size` | *(off)* | `--effort` / `--model` keyed off the issue body's `Estimate: S\|M\|L` line, e.g. `S=medium,L=max` / `S=sonnet,L=opus`. Implementation runs only; below the matching `effort:`/`model:` label, above `-effort`/`-model`. Empty reads no body text — the body only picks which cell here applies. Records the size on the terminal issue record. |
| `-poll` | `5m` | Interval between full GitHub checks while waiting on a PR or a reply. A free check (a conditional request, 304 when nothing changed) runs every 15s in between and triggers the full check at once when something did. See [Keeping an open PR green](behaviour.md#keeping-an-open-pr-green). |
| `-retries` | `3` | Consecutive *fruitless* resume attempts after a crash — one that got real work done resets the count instead of spending it. Also the bound on remediation runs against a conflicting, red, or changes-requested PR, and on failed runs answering a `/polako` comment, which then park as `comment_remediation` — see [Keeping an open PR green](behaviour.md#keeping-an-open-pr-green). A remediation run may comment on its own PR and no other — a per-run grant on top of `-tools`, see [security.md](security.md). Excludes an auth refusal and a session-limit refusal, which wait instead — see `-max-session-usage` below. |
| `-retry-wait` | `30s` | Wait before each resume attempt after a *crash*. A clean exit that left work behind resumes right away — nothing about it is transient. |
| `-stall` | `15m` | Kill and resume a run that has emitted no events for this long (`0` disables). |
| `-heartbeat` | `5m` | Terminal-only `Still working` note while the *terminal* is quiet (not the event stream `-stall` watches — a run can be busy for minutes with nothing shown), repeated on this interval (`0` disables); silent under `-verbose` and the live footer, which shows the same. The footer turns its "active" clock into a yellow "quiet" after this long. See [The shift log](#the-shift-log--log). |
| `-max-cost` | *(no limit)* | Park an issue once this shift's runs on it have cost this many dollars — see [Capping what a shift spends](run-data.md#capping-what-a-shift-spends). |
| `-max-issue-time` | `45m` | Park an issue once this shift's runs on it have taken this much *run time* — unlike `-stall`, regardless of whether events are arriving. `0` disables it, restoring the old unbounded behaviour. |
| `-max-session-cost` | *(no limit)* | End the shift cleanly, between issues, once its runs have cost this many dollars. |
| `-max-session-usage` | *(no limit)* | Pause the shift, between issues, once the plan's current-session usage hits this percent — waits out the reset, then carries on. Starting already over it waits rather than running nothing. See [Capping what a shift spends](run-data.md#capping-what-a-shift-spends). |
| `-max-week-usage` | *(no limit)* | Same, for the plan's current-week usage. A weekly reset can be days off, so the wait can be long; Ctrl+C is safe, state is on GitHub. |
| `-skip` | *(none)* | Comma-separated issue numbers to skip. Issues labelled `needs-human` are skipped anyway — see [How it works](behaviour.md). |
| `-once` | `false` | Process a single issue to a merge, a park or a question for you, then exit. |
| `-strict-order` | `false` | Work issues in strict ascending order: wait in place on an issue awaiting an answer instead of moving past it. |
| `-dry-run` | `false` | Resolve the next issue, print the `claude` invocation it would get, and exit. Runs nothing and writes nothing — see [Looking before you leap](#looking-before-you-leap--dry-run). |
| `-notify` | *(none)* | Command to run whenever polako needs a human, with context in `POLAKO_NOTIFY_*` — see [Being told when it needs you](#being-told-when-it-needs-you--notify). |
| `-remote` | `true` | Register each run with Remote Control, watchable and typeable from claude.ai/code or the app. See [Watching a shift from anywhere](#watching-a-shift-from-anywhere--remote). |
| `-visual-evidence` | `true` | Let the skill publish before/after screenshots to the `polako-evidence` ref, and let a review remediation shoot them when the review asks or its fix changes rendered files, linked in a PR comment. `false` appends `no-evidence` to the skill invocation and leaves the screenshot steps out of the review prompt. See [Security](security.md#the-evidence-ref). |
| `-dependabot` | `true` | An off switch. Once the queue empties, ask Dependabot to rebase each open Dependabot PR, once per head, wait on its checks, and name the green ones in the exit summary as ready to merge. A red one gets a `proposed` issue, a major bump one comment. In auto mode, a green minor or patch one gets GitHub auto-merge instead, and a single-dependency major an ignore. Runs only where `polako setup` turned the pass on; `true` does nothing elsewhere. `false` skips it for this shift. See [Dependabot](setup.md#dependabot-the-two-switches). |
| `-run-tag` | *(none)* | Freeform label recorded with every run, so one batch can be compared against another. |
| `-metrics` | `~/.polako/metrics` | Directory for run-data records, or `off` to write nothing. |
| `-stats-repo` | `<your login>/polako-stats` | The private GitHub repo to share run data through, `owner/name`, or `off`. No such repo means off, and says nothing — see [The stats repo](run-data.md#the-stats-repo--stats-repo). |
| `-log` | `~/.polako/logs` | Directory for the full per-shift log, or `off` to write none — see [The shift log](#the-shift-log--log). |
| `-verbose` | `false` | Mirror the full `[claude]` event stream to the terminal as well as the shift log. The default terminal shows milestones only. |
| `-live` | `true` | On a terminal, keep a footer under the shift that says what it's doing now and what it needs from you, with tab progress and history links where the terminal shows them — see [The live footer](getting-started.md#the-live-footer). Off by itself when stderr isn't a terminal, with `TERM=dumb`, and on Windows. |
| `-post-summary` | `false` | Keep a `## Cost` block in each PR's body: runs, dollars, tokens and run time, one line per shift. The only thing that shows run data to anybody but you — see [Run data & cost tracking](run-data.md#putting-it-on-the-pr--post-summary). |
| `-version` | `false` | Print which release this binary is, then exit. Use it when startup warns that the binary and the skill disagree — see [Update](install.md#update). |

### One shift per queue

A `work` shift locks its queue in the checkout it runs in. A second `work`
whose queue overlaps refuses before any run, naming the other shift's id,
pid and start time. Overlap means the same `-label` (any case), or either
shift with no `-label` at all. Two shifts on one queue both pick the same
issue the moment a PR merges, and one ends up parking the other's work.

Disjoint labels still run side by side. The lock is an OS file lock under
the checkout's git directory (`.git/polako/`), so it dies with the process:
a shift killed any way, `kill -9` included, never blocks the next one. It's
not state — nothing reads it but the next shift's refusal message. It
doesn't reach another clone or another machine; keep those shifts' labels
disjoint by hand. A `-dry-run` checks the lock but doesn't take it.

### Looking before you leap: `-dry-run`

Pointing an unattended agent at a new repository is a leap of faith. `-dry-run` takes it out:

```bash
$ polako work -dir ../my-project -dry-run
polako 0.42.0 · example/my-project — all open issues, /polako:implement-issue, polling every 5m
  Dry run  resolving the next issue only — no claude run, no GitHub write, no run data
  Model    Claude Code's default, effort default
  Remote   on — runs show in your claude.ai account to watch and type into (-remote=false keeps them local)
Ready: #12, #14, #19
Waiting on an answer: #9
Issue #12 would be worked next; the invocation follows on stdout
-remote is on, so the prompt travels on stdin, not argv: /polako:implement-issue 12
claude -p --input-format stream-json --permission-mode acceptEdits -n 'polako example/my-project#12' --allowedTools '…' --output-format stream-json --verbose
```

It resolves the next issue as a real shift would — same queue, `-skip`,
`needs-human` exclusions, same preference for an issue awaiting an answer —
then stops: every call is a read, no labels declared, run data and the shift
log both off. Narration goes to stderr, the shell-quoted invocation alone to
stdout, so `polako work -dry-run | pbcopy` gives you something to run by
hand; the real run passes those arguments to the CLI, never a shell.

If the next issue's branch already has a PR, you get what polako would
actually do with it instead — wait on an open one, close behind a merged
one, or park behind one closed unmerged:

```
Issue #12 already has PR #40 (OPEN) on branch issue-12 — it would wait on that PR rather than run claude: https://github.com/example/my-project/pull/40
```

### Being told when it needs you: `-notify`

A shift left running overnight goes quiet about what you most want to know —
an issue parks, or a run stops to ask something — leaving only a label on a
thread nobody's watching. `-notify` runs a command at each of those moments:

```bash
polako work -notify ~/bin/tell-me
```

It fires on seven states, and nothing else:

| `POLAKO_NOTIFY_EVENT` | What happened |
| --- | --- |
| `parked` | An issue was parked for a human — including a run that crashed and used up its resumes. |
| `awaiting-answer` | A run stopped to ask something on the issue thread. Reply there and the next shift folds it in. |
| `cleared` | The backlog is empty. Nothing is left to work. |
| `stuck` | Nothing is left to work this pass, but the backlog isn't empty — every remaining open issue is parked, whether this shift put it there or an earlier one did, or held back behind a blocker nobody can work yet. `REASON` names the parked count and the held-back issues. Distinct from `cleared` on purpose: a hook watching only for `cleared` must not read this as the work being done. |
| `stopped` | The shift ended before the backlog did: a fatal error, or `-max-session-cost` spent. (`-max-session-usage`/`-max-week-usage` does *not* fire this — the shift waits the reset out and carries on.) |
| `epic-done` | An epic's last child closed and the drain closed the container, with a comment saying so. Fires once, on the close; a container a human has held with `needs-human` or `proposed` is left open and fires nothing. |
| `proposed` | A [`polako plan`](planning.md#planning-a-backlog-unattended-polako-plan) run finished with proposals behind the `proposed` label. `ISSUE` is empty — it names the whole batch — and it fires only when the run actually proposed something. |

The context arrives in the environment, so the command needs no arguments:

| Variable | Value |
| --- | --- |
| `POLAKO_NOTIFY_EVENT` | One of the seven above. |
| `POLAKO_NOTIFY_ISSUE` | The issue number, or empty when the whole shift rather than one issue needs you. |
| `POLAKO_NOTIFY_REPO` | `owner/name`. |
| `POLAKO_NOTIFY_REASON` | One line of English saying what happened and what to do about it. |
| `POLAKO_NOTIFY_GRANTS` | Comma-separated `-add-tools` entries this park derived, empty otherwise — thread-safe entries only, the same set that issue's own thread footer and exit-summary line carry. |

So a hook is usually a three-line script:

```bash
#!/bin/sh
# ~/bin/tell-me
terminal-notifier -title "polako: $POLAKO_NOTIFY_EVENT" \
  -message "${POLAKO_NOTIFY_REPO} #${POLAKO_NOTIFY_ISSUE:-—}: $POLAKO_NOTIFY_REASON"
```

Three things about how the command runs: it's **not a shell** — program and
arguments only, no pipeline, redirection or `$VARIABLE` expansion, so put
that in a script; **a failing hook never breaks the shift** — a bad exit or
a 30-second hang costs that notification and gets logged (a `-notify` naming
a program not on `PATH` is caught at startup instead); and it carries
**numbers, identifiers and polako's own words only** — issue, comment and PR
text never reach it, attacker-controllable on a repo taking outside issues.
It stays quiet about the ordinary case too: a PR waiting to be merged
happens on every healthy issue, and a notifier that fires every time gets
muted.

### Watching a shift from anywhere: `-remote`

A shift's runs are unattended and invisible — output exists only in the
terminal that started it. `-remote` registers each one with Remote Control,
watchable and typeable from claude.ai/code and the mobile app — the
operator's own claude.ai account. It's a stream-json request over stdin,
probed by hand, confirmed by no doc ([issue #52](https://github.com/scharissis/polako/issues/52)
settled the argument, [issue #471](https://github.com/scharissis/polako/issues/471) found it;
see [security.md](security.md) for the trade). polako never waits on the
reply — a success or an error each log once, neither logs "stayed
unwatched" — `-remote=false` keeps runs to this machine.

### The shift log: `-log`

Each shift writes one complete log of itself to a file, named at startup:

```
  Log  ~/.polako/logs/example--my-project--3f9a1c02.log — full transcript, local (-log off)
```

The file holds everything the shift narrates, timestamped: every terminal
line, the full `[claude]` event stream, and `claude`'s own stderr. The
terminal shows milestones alone: the `implement-issue` phase reached, each
run's time and cost, PRs opened and merged, parks, warnings, the exit
summary ([marks](getting-started.md#reading-the-terminal)). Without the
[live footer](getting-started.md#the-live-footer), a healthy run narrates each phase once:

```
15:32:19   [claude] Reading the issue…
15:32:35   [claude] Preparing the branch…
15:33:00   [claude] Reading the code…
15:38:54   [claude] Writing the plan…
15:39:04   [claude] Implementing…
15:48:04   [claude] Running the review gate…
16:00:47   [claude] Opening the PR…
16:01:12 ✓ [claude] Finished · 28m57s · $14.03
16:01:13 → Your turn: review and merge PR #61 — https://github.com/you/your-repo/pull/61
```

— a run that ends in a question says `Asking on the issue thread…` instead; a
resumed run re-reads the issue and says so again. The session id, model,
turns and tokens are in the file. Between milestones, `-heartbeat` adds a
periodic `Still working — 12m in, 118 tool calls, implementing`. Under the
footer both go to the file alone. Read the file when a run did something surprising, and
`tail -f` it (or `-verbose`) to watch a shift live.

It's write-only, like the run-data records: nothing reads it back, deleting
it mid-shift changes no behaviour, and it never leaves this machine. Unlike
them it holds transcript text, hence the same `0700`/`0600` permissions, kept
outside any checkout. No rotation — one file per shift, yours to delete; a
restarted shift starts a fresh one, so sort by modification time to follow
an issue across restarts. `-log <dir>` moves it, `-log off` disables it, a
bad directory warns once and the shift continues on the terminal alone, and
`-dry-run` writes no log at all. The terminal wears its own timestamp
lightly — a dim `15:04:05` on a TTY (plain under `NO_COLOR` or Windows), the
full `2006/01/02 15:04:05` with no colour when piped. On a TTY the startup
block stamps only its first line. `[claude]` tool-call lines live in the
shift log, not stderr: grep it, or run `-verbose` to put them back.

### Setting defaults from the environment

Any flag can take its default from `POLAKO_<FLAG>`, so a preference you
always want lives in your shell profile instead of on every command line:

```bash
export POLAKO_POST_SUMMARY=1
```

The name uppercases and swaps `-` for `_`: `-post-summary` reads
`POLAKO_POST_SUMMARY`. An argument always wins — `-post-summary=false` on
one run, or `polako help work` to see the defaults in force. `POLAKO_METRICS`
covers both halves: where a shift writes, where `stats` reads.
`-version`/`-dry-run` are deliberately not settable this way — both are
actions, and leaving one in a profile would silently turn every shift into
an exit. `POLAKO_VERSION` pins a Dockerfile or CI install; `POLAKO_DRY_RUN`
previews a repo once, then forget.

A value a flag can't parse stops the run and names the variable and flag it
was setting — a preference that looks set and quietly does nothing is worse
than none at all. And `POLAKO_NOTIFY_*` sits clear of this namespace: none
of it is `POLAKO_<FLAG>`, so your hook's own `polako` runs aren't reconfigured.

## Planning and design: `plan`, `health`, `design`

The verbs that fill the backlog have their own page:
[planning.md](planning.md).

## Where the backlog stands: `polako status`

While a shift runs, the only view of it is its terminal. Everything worth
knowing is already on GitHub, but reassembling it means a queue page, a
label search and a PR tab — `status` prints the whole picture at once:

```bash
polako status
```

<!-- polako:gen status -->
```
you/your-repo
  Ready         3 issues — #14 Retry webhook sends on 5xx (opus, high), #19 Paginate search, #23 Rate-limit login
  Held back     1 issue — #33 Lock out after 5 tries (behind #23; max)
  Awaiting you  1 issue — #9 Dark mode (quiet 26h)
  Parked        1 issue — #5 Cache avatars (quiet 12d)
  Proposed      2 issues — #27 Split config.go (quiet 3d), #28 Drop Go 1.22 (quiet 3d)
  Design        1 issue — #31 Plugin API
  Containers    1 issue — #12 Search v2 (2/5 closed)
  Next          #14 — its branch already has PR #61, so it would wait on that rather than run the skill again

Open PRs on issue branches
  PR   Branch    Issue  Mergeable  Checks              Review                        URL
  #61  issue-14  #14    mergeable  failing (test-mac)  clear                         https://github.com/you/your-repo/pull/61
  #58  issue-19  #19    mergeable  passing             answered, awaiting re-review  https://github.com/you/your-repo/pull/58

Health         1 waiting, against a cap of 5 — docs: 1 built, 1 declined; shape: 1 waiting, 1 built
Health switch  Off — it's a polako-health label on GitHub, which `polako setup -apply` can add

Needs you
  - Reply on #9 Dark mode
  - Review and merge PR #58
  - Grant Bash(echo:*) or fix the skill, then clear the park:
      polako unpark -apply 5
  - Curate #27 Split config.go, #28 Drop Go 1.22 (drop proposed to queue them)
  - Write #31's design doc:
      polako design -issue 31
```
<!-- /polako:gen -->

A command sits on its own line under its ask, indented with spaces only, so
the whole line pastes into a shell as printed. On a terminal it's cyan. Each open issue shows its title after its number, cleaned first: no escape sequences, control or bidi characters, cut to 50 characters. A number inside brackets, a possessive (`#31's`) or a range stays bare. No row or ask runs past 120 columns, however big the backlog. A row that would drops its titles, folds issues filed back to back with the same note into a range, gives its quiet spans once as the longest, and past 120 counts the rest: `Proposed  21 issues, quiet up to 2h25m — #1000–#1014, #1030–#1035`. An ask that would lists its issues under it, one per line with as much title as fits, then `and 12 more: #1009–#1014, #1030–#1035` past ten lines. The `Next` row drops its title when it won't fit; the issue's own row above still names it. On a terminal the asks start with `→`, and each PR's checks carry a mark: `✓` passing, `X` failing, `*` pending, `!` a required check missing or a check that never started. On a terminal known to render OSC 8 links (iTerm2, WezTerm, kitty, Ghostty, VS Code, Windows Terminal, VTE 0.50 and up; not under tmux or screen), PR and issue numbers open on a click and the URL column goes. Piped, the columns stay as they are, URLs included, with no marks; only the words are sentence case. `-json` doesn't change: no issue titles, and its words stay lower case.

`held back` names an otherwise-ready issue behind an open `blockedBy`
dependency — recomputed every pass, so it clears itself once that blocker closes. Scoped to a gate label, the queues come from the same `--label` listing `work -label` drains, and one more unscoped listing finds what's outside it. Three things reach past the gate. `proposed` stays repo-wide, and a proposal without the gate label gets a clause naming both moves — `curate #7 (drop proposed, add ready)`. `design` stays repo-wide too, one clause per request: `write #N's design doc`, or `reply on #N — the next polako work shift picks it up, or resume it now` when it's awaiting an answer, each with `polako design -issue N` under it. An `outside the gate` row lists open issues with neither the gate label nor a hold (`needs-human`, `proposed`, `design`, `awaiting-answer`): numbers only, the first ten, then `and N more`, absent when empty. Out-of-gate containers are left out. With [claims](teams.md) on, a `taken` row lists issues someone else holds, with their assignees: `#12 (alice), #13 (carol, by hand)`; `next` puts your own claims first, a teammate's question still shows in `reply on`, and a teammate's broken PR gets the unattended clause with the hand-over: `PR #61 (alice's #12) has failed checks for 3h, nothing pushed — hand it to your shift`, with `gh issue edit 12 --remove-assignee alice --add-assignee @me` under it. Under the PR table, `Open Dependabot PRs` lists every open PR the Dependabot app opened on this repo, with its checks in the same words; a fork PR is left out, and with none the block is absent. One more `gh pr list --author app/dependabot`, best-effort: a failed read drops the block. With the `polako-dependabot` switch on, `work` looks after them; see [setup.md](setup.md#dependabot-the-two-switches). Under all the tables, the `Health` row says what became of everything `polako health` filed. It gives how many proposals wait on you, against a cap of 5, then counts the findings of each lens (one of the ways health looks at a repo, such as `shape` or `docs`). Health doesn't stop at the cap yet. `waiting` is open with `proposed` still on, and `approved` is open without it. `built` was closed by a merged PR or a commit. `declined` was closed any other way, so closing a proposal by hand is a no, unless a merged PR of this repo closes it too and you didn't pick "not planned". Two issues with the same hidden finding marker count as one finding, though each takes a place under the cap. An issue without a readable marker goes under `unmarked`. Duplicates, finished epics, and issues opened by anyone but an `OWNER`, `MEMBER` or `COLLABORATOR` are left out. An epic you closed as "not planned", or with `proposed` still on, is declined. The row covers the newest 500 issues and says so when there are more. With nothing filed, or when the read fails, there is no row. Below it, the `Health switch` row says whether the repo lets shifts run health on their own, and names the `polako-health` label that holds the answer. No shift reads it yet; see [setup.md](setup.md#health-a-switch-for-later). If the label can't be read, the row is left out.

Below that, `design docs` adds one row per file under `docs/designs/` still in progress: state derived from the naming issues (`docs/designs/done/plan-conventions.md`'s table), their `(completed/total closed)` container epics and open children (shape in the JSON example below; those two columns show only when some row has a container), and a `gone` line for a footer naming a deleted document. A file under `docs/designs/done/` is always `done`, and those fold into one `(N done, in docs/designs/done/)` line under the table; a `done` doc not yet moved there keeps its row, since it still needs the move, and so does one whose epics still have open children. With no checkout (`-repo` and no local `docs/designs/`) every `done` doc folds into `(N done)`. With nothing in progress the section is its header and that line. A name under `docs/designs/` is used once, `done/` included: footers name `docs/designs/<x>.md` for both, so a new doc whose name `done/` already has reads `name taken` (`-json` keeps the derived state and adds `"name_taken": true`). It is never a draft and never retired; `needs you` asks to rename it, with `git mv docs/designs/<x>.md docs/designs/<x>-2.md` (the next name free in both folders) under it. Rows sort `active`, `proposed`, `draft`, `done`, then path. A closed container renders `#321 (closed)`, not the open-container wording. The `gone` line names only a deleted document with an open issue still naming it, by that issue; one whose issues are all closed is left out of the text, and `-json` keeps every gone document with its full issue list and `open` count. A footer from `plan -brief` (its source has no `/` and no `.`) names no document, so it is neither a row nor gone. Nor is a footer naming a file outside `docs/designs/` that's on disk, such as `docs/VISION.md`. A `docs/plans/<x>.md` or older `plans/<x>.md` footer counts for `docs/designs/<x>.md`. A hand-filed issue that links the doc by path counts too, unless it's labelled `design`, is a retire issue, or wasn't opened by an `OWNER`, `MEMBER` or `COLLABORATOR`, but links never make a doc `done`. A doc with footer issues reads from those alone. With none, an open link lifts it out of `draft`; once every link is closed it reads `draft` again, and its plan ask names them: `propose tickets from this draft (#848 and #864 mention it: check they didn't plan it by hand)`. A path inside a fenced code block is quoted output, not a link. One capped `gh issue list` call for the footers and one GraphQL search for the links; a link search that fails or passes 100 issues prints a note and names no draft (`links_incomplete` in `-json`). A `done` document not yet under `done/` gets the work shift's own retire verdict, from one GraphQL query over its issues, skipped when no doc is done, under the gate label status scopes by. One the next shift retires reads `done, retires next shift` and needs nobody; one with a retire issue already needs nobody either. One an open PR changes reads `done, retire waits on #N` and needs nobody, since the PR merging or closing clears it. One with uncommitted edits in `-dir` reads `done, retire waits on local edits`, with the ask `stash your edits to docs/designs/foo.md in <dir>, or commit them on a branch of their own: its retire waits on them`. Those two cost one more `gh pr list` and a `git status` per doc, skipped when no done doc lacks a retire issue; a listing that fails makes `retires next shift` unknown. One no shift will retire gets a `needs you` clause naming why, with `polako plan -retire docs/designs/foo.md` under it: every trusted issue closed as not planned (`every issue on docs/designs/foo.md closed as not planned: retire it if it's dropped`), none carrying the gate label, only outside contributors' issues naming it, or the query failed or the footer search was cut short. No ask says `git mv`, which would race the shift's own retire PR. `-json` adds `retire` on each such doc: `next_shift`, `filed`, `not_shipped`, `no_gate_label`, `untrusted_only` or `unknown`, plus `retire_waits_on` (the PR number) or `"retire_local_edits": true` when one of the waits holds. Drafts share one clause, with a `polako plan -design <doc>` line per draft, newest first by last commit. A draft whose file hasn't changed in 14 days is stale and gets its own clause instead, saying why — `docs/designs/foo.md is stale: untouched for 26d. Refresh it, plan it as is, or retire it if it shipped` — with `polako design -refresh docs/designs/foo.md`, `polako plan -design docs/designs/foo.md` and `polako plan -retire docs/designs/foo.md` under it; `-json` puts the reasons on the doc as `stale_reasons`. A draft git has no commit time for counts as fresh. A draft is stale too when the code moved under it, and its row reads `draft, stale`. Its baseline is the last backticked sha on its first `Measured` line, or the commit that added it. Each backticked `path.ext` or `path.ext:symbol` (not a URL, flag, `:42` line or other design doc) is found by exact path or path suffix, at the baseline and at `HEAD`. Renamed since is moved, which is fine. Deleted, or its symbol gone from the file, is gone; absent at the baseline but there now, and not a rename target, is new. Any gone or new adds a reason, such as `5 files it proposes exist now (reconcile.go, planitems.go and 3 more)`, joined to the others by `; `. `-json` adds `"drift": {"baseline", "moved", "gone", "new"}` on every draft git can read. With no open issue at all, `next` and `work`'s last line say how to fill it, naming the newest draft no closed issue mentions.

What it prints is what a shift starting right now would do next, the same
thing a running shift is already doing. It reports **state, not liveness** —
never asking whether a shift is running — so it's useful from a laptop about
a shift running on a server. The closing `needs you` block, one ask per line, is the point of
the whole thing — items only a person can move. A PR polako would remediate
itself (conflicting, red, or an unanswered review) is deliberately not on it: that's still polako's job — until it has sat broken over an hour with nothing pushed and its issue isn't parked. A running shift would have fixed or parked it by then (`-max-issue-time` caps a fix run too), so it gets a clause: `PR #61 has failed checks for 3h, nothing pushed — a shift would fix it`, with `polako work` under it, or `a shift gets to it after #N` when a shift would take #N first and wait on it. A fork's PR on an `issue-N` branch stays in the table, but [it's never polako's](security.md#polako-work), so a broken one is yours straight away: `review or close PR #66 (from a fork, so no shift will fix it)`; a healthy one's ask says `(from a fork)`. Broken-since is the failing check's finish time (the last commit's when GitHub gives none), the review's, or for a conflict the last commit's — the earliest it could have started, so a conflict's age can read high. A parked issue's comment naming a category gets its own clause instead of the batched one; a hand-labelled park keeps today's line. `polako unpark`'s own read, reused. A PR ready to merge with [look-closely](getting-started.md#look-closely) reasons gets its own ask with them beside it: `review and merge PR #61 — look closely: cmd/polako/reconcile.go is a fix hotspot (4 of 7 PRs were fixes); changes skills/implement-issue/SKILL.md`. Worked out again from git at `-dir`'s `HEAD` and one `gh pr view --json files` per PR, never read off the body, so only those two reasons show here; a shallow clone drops the hotspots. A PR whose checks are green but for a required one that never reported reads `missing (CodeQL)` in the table, and once the PR's checks have been still for 10 minutes its ask is to get that one to run, not to merge. A check GitHub ended without starting it reads `never started (test-mac)`, and the ask names it, with `gh run rerun <run> --failed` under it; see [behaviour.md](behaviour.md#keeping-an-open-pr-green).

| Flag | Default | Meaning |
| --- | --- | --- |
| `-repo` | *(whatever `-dir` is a checkout of)* | Repository to report on, `owner/name`. Naming it is what lets the command run from anywhere — no checkout needed, only a `gh` authenticated for the repo. |
| `-dir` | `.` | Path to the repository's main checkout, used to resolve the repository when `-repo` is not given. |
| `-label` | *(none)* | Only count issues carrying this label, the same scoping `polako work`'s `-label` applies — `proposed` and the `outside the gate` row still reach past it, see above. `status` never refuses — it reads only — so a label the repository has never defined prints the same note `work`'s preflight would refuse with, on stdout under the header, and carries on. With neither this nor `POLAKO_LABEL` set, `status` looks for the one label carrying `setup`'s own gate-label marker and scopes itself to it, saying so in the header ("gate label, read from GitHub"); more than one marked label leaves it unscoped, with a note; still unscoped on a public repository notes the same refusal a real `work` run would make. Why the marker is safe to trust: [security.md](security.md). |
| `-branch-prefix` | `issue-` | Branch prefix the skill uses; how open PRs are matched back to issues. |
| `-strict-order` | `false` | Report as a work run with `-strict-order` would: an issue awaiting an answer keeps its place, so `next` can name it rather than the ready issue behind it. |
| `-json` | `false` | Print one JSON document to stdout instead of the text report — see [As JSON](#as-json--json) below. |
| `-metrics` | `~/.polako/metrics` | Directory holding the run-data records the `Last shift here` row, the ready row's price and the park reasons read, or `off` to read none and drop all three. Same directory `polako work` writes to. |
| `-design` | *(none)* | Print the reconciliation table for this plan doc instead of the snapshot — see [reconcile.md](reconcile.md). A path under `-dir`; needs a checkout, so not with `-repo`. |
| `-watch` | `false` | Redraw the report every `-poll` until Ctrl+C, on the alternate screen, under `Every 1m · updated 18:04 · Ctrl+C to stop`. On exit the last report prints once to the normal screen, so it stays in scrollback. A failed refresh keeps the last good report and adds `! Couldn't refresh: <reason>, trying again in 1m`; three in a row end the watch with the error. Needs a terminal on stdout; refused with `-json` or `-design`. |
| `-poll` | `1m` | How often `-watch` refreshes; 15s at least. Each refresh is one full `status` read: the listings, a call per issue awaiting an answer, a `gh pr view` per open issue PR (up to 20), two reads of what each base branch requires, the Dependabot listing, the health switch's label, the search for issues health filed, and the plan-usage probe. A minute stays well inside the API rate limit beside a running shift; near 15s, a backlog with many open PRs can get close to it. Ignored without `-watch`. |

They take environment defaults the way `polako work`'s do: a `POLAKO_LABEL` that scopes your work scopes the report too, named on the header. `-skip` isn't one — a one-off escape hatch, not a property of the backlog. Nor are `-watch` and `-poll`: `POLAKO_POLL` is work's PR wait, and a `POLAKO_WATCH` left in a profile would refuse every piped `status`.

**Reads only.** Every call is a read subcommand polako itself re-derives state with at startup — `gh issue list`, `gh pr list`, `gh pr view`, the REST read of a thread's comments and of the checks a PR's base requires, one lookup each of the claims and health switch labels, the search for issues health filed, plus, with no `-label`, the repository's label list and visibility — so nothing moves an issue, label or PR. The
only text it prints from GitHub is each open issue's and Dependabot PR's
cleaned title — no body, comment or other PR text; `-json` carries only the Dependabot titles. Three details come from this machine's run data, the records' third reader beside `stats` and the pricing line: the `Last shift here` row under the tables, beside the plan's `Usage` row, with the `polako stats -shift <id>` that opens it; the `ready` row's price, `about $38 at your median` — the median cost of a merged issue here times the ready issues with no open PR yet, the same median `plan` prices with; and a parked issue's reason, `#77 (budget)`, when its newest local record is a park. Nothing else in the report reads it, and which issue sits in which row stays GitHub's call. No local records, or `-metrics off`, and all three are absent.

Two things about the numbers. **Quiet** is the age of the newest comment on
a thread, a proxy for how long a question has waited — which comment is the
skill's own can't be told apart from here, since polako asks under your own
credentials. The PR table details the first twenty PRs on issue branches —
normally one per shift, since a shift has one issue in flight — anything past that
listed by number rather than dropped. Two more come free with the listing: a parked or proposed issue's `quiet` is GitHub's `updatedAt`, so any edit resets it, not only a comment; a ready or held-back issue shows its own `model:` and `effort:` labels, `#14 (opus, high)` — a malformed or doubled one shows nothing, the way a run falls through it, and an epic's inherited labels aren't shown, since that's a read per issue.

### As JSON: `-json`

```
polako status -json | jq .
```

```json
{
  "repo": "scharissis/polako",
  "scope": { "label": "", "strict_order": false },
  "queue": {
    "ready": [14, 19, 23],
    "held_back": [{ "issue": 33, "blockers": [30] }],
    "blocked": [{ "issue": 9, "quiet_seconds": 93600 }],
    "parked": [{ "issue": 5, "entries": ["Bash(echo:*)"], "category": "permission_refused" }],
    "proposed": [27, 28], "design": [{ "issue": 31, "awaiting_answer": false }],
    "containers": [{ "issue": 12, "total": 5, "completed": 2, "finished": false, "held": false, "closed": false }], "outside_gate": [], "ungated_proposed": [], "details": [{ "issue": 5, "idle_seconds": 1036800 }, { "issue": 14, "model": "opus", "effort": "high" }, { "issue": 27, "idle_seconds": 259200 }, { "issue": 28, "idle_seconds": 259200 }, { "issue": 33, "effort": "max" }]
  },
  "next": {
    "issue": 14,
    "reason": "#14 — its branch already has PR #61, so it would wait on that rather than run the skill again"
  },
  "prs": [
    {
      "number": 61, "branch": "issue-14", "issue": 14,
      "url": "https://github.com/scharissis/polako/pull/61",
      "mergeable": "mergeable", "checks": "failing (test-mac)", "review": "clear"
    }
  ],
  "undetailed_prs": [], "unattended": [], "dependabot": [{ "number": 64, "title": "Bump the actions group with 2 updates", "branch": "dependabot/github_actions/actions-4f2a", "url": "https://github.com/you/your-repo/pull/64", "checks": "passing" }],
  "needs_you": [
    "reply on #9",
    "review and merge PR #58",
    "grant Bash(echo:*) or fix the skill, then clear the park: `polako unpark -apply 5`",
    "curate #27, #28 (drop proposed to queue them)", "write #31's design doc: `polako design -issue 31`"
  ], "notes": [],
  "plans": { "docs": [{ "path": "docs/designs/backlog-fill.md", "state": "active", "open_children": 4, "containers": [{ "issue": 101, "total": 6, "completed": 2, "finished": false, "held": false, "closed": false }] }, { "path": "docs/designs/epic.md", "state": "done", "open_children": 0, "containers": [{ "issue": 202, "total": 3, "completed": 3, "finished": true, "held": false, "closed": true }] }], "gone": [{ "path": "docs/designs/dropped.md", "issues": [88, 91], "open": 1 }], "truncated": false, "links_incomplete": false },
  "plan": "plan: session 42%, week 52% (resets Sep 2, 6pm) — polako was 29% of the last 24h", "published": "0.24.0", "health_switch": "off — it's a polako-health label on GitHub, which `polako setup -apply` can add", "health": { "waiting": [27], "cap": 5, "lenses": [{ "lens": "shape", "waiting": 1, "approved": 0, "built": 1, "declined": 0 }], "truncated": false }, "last_shift": { "shift": "3f9a1c20", "started": "2026-09-21T02:10:00Z", "span_seconds": 22320, "merged": 4, "parked": 1, "cost_usd": 31.2, "models": ["claude-sonnet-5"] }
}
```

With `-json`, stdout carries exactly one document — no header, no `needs
you:` line — the same snapshot the text report renders, field for field:
`queue` holds the same lists, `next` names the issue a shift would pick
up and why, `prs` matches the text columns exactly (`not read` for a PR past
the twenty-PR cap; `unknown` means gh doesn't know), and `needs_you` is the
closing block's asks as an array, one line each, its commands in backticks after a colon; `notes` names a missing `-label`, or [claims](setup.md#claims-several-people-one-backlog) off while another account's polako PR is open.
`unattended` is `{ "pr", "issue", "reason", "broken_seconds" }` per PR broken over an hour with nothing pushed — `reason` is `"checks"`, `"conflict"`, `"review"` or `"comment"` — plus `holder` when a teammate's claim holds the issue. `dependabot` is `{ "number", "title", "branch", "url", "checks" }` per open Dependabot PR, `checks` the same cell the text prints; `[]` with none or when the read failed. `queue.taken` is `{ "issue", "holder", "assignees", "by_hand", "awaiting_answer" }`, the `taken` row's issues; `holder` is `""` when `by_hand`; `[]` with claims off. `health_switch` is the `Health switch` row's text, absent when the label can't be read. `health` is the `Health` row: `waiting` lists the issue numbers, `lenses` holds the counts, and `truncated` is `true` past 500 issues. It is absent when the read failed, and its lists are `[]` with nothing filed.
`scope.source` is `"flag"`, `"env"` or `"github"` — where `scope.label` came from, the last one meaning `status` found it itself via `setup`'s
gate-label marker; absent when the report is unscoped.
`queue.held_back` is `{ "issue", "blockers" }`, the `held back` row's own
issues with their still-open `blockedBy` dependencies. `queue.outside_gate` is the `outside the gate` row uncapped; `queue.ungated_proposed` is the part of `proposed` lacking the gate label; both `[]` when unscoped. `queue.design` is `{ "issue", "awaiting_answer" }`, the `design` row's issues. `queue.details` is `{ "issue", "idle_seconds", "model", "effort" }`, one per issue the text rows annotate, ascending — a sidecar, so `ready` and `proposed` stay bare numbers; each of the last three is absent with nothing to say, and `model` is `"default"` for `model:default`. `idle_seconds` is the `updatedAt` span, named apart from `quiet_seconds`, the newest comment's.
`plans` (plural — distinct from `plan`, the usage line below it) carries
every design doc, the done ones the table counts included; its `gone` is `{ "path", "issues", "open"
}` — `issues` is every naming issue, open or closed, unlike the text
report's own `gone` line, which only names the open ones; `open` is that count.

`queue.containers`, and `plans.docs[].containers` the same way, is objects,
not bare numbers — `{ "issue", "total", "completed", "finished", "held",
"closed" }` — so a caller can tell a finished container from one in
progress without a second call. For a finished, unclosed one, `held: false`
means the next shift is about to close it, `held: true` means it's the
caller's. `closed` is only ever true under `plans.docs[]` — `queue.containers`
is open issues alone — and means exactly that: already closed, nothing left
for anyone to do. `queue.parked` is `{ "issue", "entries", "category" }` the same way — `polako unpark`'s own read; `category` is one of the fixed identifiers in `metrics.go`, or `""` for a hand-labelled park.
Every array field is always `[]`, never `null`; `quiet_seconds`, `plan` and
`published` can be *absent* instead of a fake zero or empty string; `last_shift` (`started` in UTC) is `null` with no local run data, and its `models` is what the shift's fresh, inherited runs reported, `stats`' models rule — the text line's `, on <model>`, absent when `[]`. No
issue, PR or comment text, not even the titles the text report shows: only
numbers, branches, labels, states and URLs.

## Reclaiming finished issues: `polako tidy`

A shift runs this sweep itself — once at start, once after each merge it
observes (see [How polako works](behaviour.md)) — so a drained backlog needs
no follow-up. `tidy` is the same sweep pointed at a repository by hand:
after an interactive run, a killed shift, or to preview what's
reclaimable.

```bash
polako tidy
```

```
scharissis/polako

Would reclaim (-apply to do it)
  Issue  Branch     Why               Action
  #115   issue-115  Closed            Worktree removed, branch deleted
  #130   issue-130  Merged (PR #201)  Worktree removed, branch deleted

Skipped
  Issue  Branch     Reason
  #171   issue-171  Still open
  #178   issue-178  2 uncommitted files
```

Before touching anything it proves the branch safe to remove — **all** of
these, not any one:

- no human has put `needs-human` or `proposed` on the issue — a hold only a
  human clears, outranking even a merged PR;
- the issue is closed, or its PR is merged;
- the branch is merged into the default branch, after the same fast-forward
  refresh a shift does before picking up an issue — or its tip is exactly a
  merged PR's head, which covers a squash merge and a failed fetch;
- its worktree, if it has one, has no uncommitted or untracked changes
  (`PLAN.md` and `.polako-scratch/` don't count, in park messages either);
- nothing about it is unpushed.

Anything that fails is named and left alone — the feature, not a diagnostic.
Refusing is recoverable; removing wrongly isn't. A terminal marks `✓` reclaimed, `!` skipped.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-repo` | *(whatever `-dir` is a checkout of)* | Repository to reclaim in, `owner/name`. |
| `-dir` | `.` | Path to the repository's main checkout, used to resolve the repository when `-repo` is not given. |
| `-branch-prefix` | `issue-` | Branch prefix the skill uses; how a branch is matched back to an issue. |
| `-apply` | `false` | Actually remove worktrees and delete branches. Every other verb here defaults to acting; this is the one whose actions cannot be undone, so it defaults to only reporting what it would do. Cannot be set from the environment — see below. |

`-branch-prefix` and `-dir`/`-repo` take environment defaults the same way
every other verb's do; `-apply` deliberately doesn't, since a
`POLAKO_APPLY=1` in a shell profile would turn every future preview into a
live deletion run. A worktree is matched by the branch it has checked out,
not its directory name — so a sibling-folder worktree, or a
`.claude/worktrees/<slug>-<hash>` one from a desktop session, is reclaimed
exactly when it carries a finished `issue-N` branch, and left alone
otherwise, including a detached one.

A repository with nothing to reclaim prints one line and exits 0.

## Clearing a permission park: `polako unpark`

Clearing a park by hand is two steps in two places — edit the launch line,
remove a label. `unpark` (linked from the exit summary's own `grants` block,
see [Parks](parks.md)) does both: lists every `needs-human` issue with its
reason and `-add-tools` entries, `-apply` asks before clearing each, then
prints the rerun line. Ctrl+C stops the questions; the line still prints.

```bash
$ polako unpark -apply
scharissis/polako
Parked
  Issue  Work                        Reason                              -add-tools
  #16    PR #84, CI red              The run was refused Bash(echo:*)    Bash(echo:*)
Remove needs-human from #16? (grant them, then rerun with -add-tools) [y/N] y
  Cleared #16 — next shift: waits on PR #84 and remediates its red CI

polako work -dir . -add-tools "Bash(echo:*)"
POLAKO_ADD_TOOLS=Bash(echo:*)
```

Both the one-issue view and this per-issue print say what happens once the
label is gone, via the drain's own restart-safety call (`waitsOnPR`,
issue.go): `waits on PR #84` (`and remediates its red CI` if open and red),
`parks again — PR #90 is still closed`, `resumes issue-390 from its 4
commits` (pushed, no PR), or `starts over — nothing was pushed`. A red
`checks_remediation` park warns (`!` on a terminal; a clear is `✓`, a failed
one `X`) it will likely park again, so fix the branch first. Each names a
next step per category, `read the thread` with none. A parked `design`
request names its verb, `polako design -issue 7 resumes issue-7 from its 2
commits`; `status` lists `polako unpark -apply 7` and `polako design -issue 7`.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-repo` | *(whatever `-dir` is a checkout of)* | Repository to clear parks in, `owner/name`. |
| `-dir` | `.` | Path to the repository's main checkout, used to resolve the repository when `-repo` is not given. |
| `-apply` | `false` | Ask about each listed issue and remove `needs-human` from the ones you approve — the one write this verb makes. Needs a terminal, or `-yes`. Cannot be set from the environment, like `tidy`'s `-apply`. |
| `-yes` | `false` | With `-apply`, clear every listed issue without asking — the one flag that turns this into a script-safe batch clear. |
| `-branch-prefix` | `issue-` | Branch name prefix the skill uses — same meaning as `work`'s and `status`'s own, needed here to find each parked issue's branch and PR. |

A trailing issue number limits this to one issue, flags first: `polako
unpark -apply -yes 16`. The table clips a reason; `polako unpark 16` prints
it whole, sourced from polako's own latest comment — authored by the `gh`
account this runs as, a forged footer contributing nothing. An entry
`-add-tools` would never propose, or naming a never-grant command, renders
`(ignored)`; one with no tool named, or a hand-applied label, lists
`(none named)` — clearing it only removes the label. Every run re-lists
straight off GitHub: no drain, no grant, nothing stored.
