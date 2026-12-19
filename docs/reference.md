# Reference

Every flag `polako` takes, verb by verb. Flags also take
defaults from the [environment](#setting-defaults-from-the-environment). See [setup.md](setup.md) for `polako setup`, the readiness report.

## Flags

These are `polako work`'s own; the other nine verbs take smaller sets —
[`plan`](#planning-a-backlog-unattended-polako-plan), [`health`](#auditing-repository-health-unattended-polako-health), [`design`](#writing-a-design-doc-polako-design), [`status`](#where-the-backlog-stands-polako-status), [`tidy`](#reclaiming-finished-issues-polako-tidy) and [`unpark`](#clearing-a-permission-park-polako-unpark) below,
[`stats`](run-data.md#reading-it-back-polako-stats), [`update`](install.md#update) and [`setup`](setup.md) beside what they describe.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-dir` | `.` | Path to the repository's main checkout. |
| `-claude` | `claude` | The Claude Code binary to invoke. No pass-through for extra `claude` arguments — point this at a wrapper script instead; see [Running both halves from a working tree](../CONTRIBUTING.md#running-both-halves-from-a-working-tree). |
| `-skill` | `polako:implement-issue` | Slash command run once per issue. Plugin skills are namespaced `<plugin>:<skill>`; pass `-skill implement-issue` if you copied the skill into `~/.claude/skills` instead. |
| `-branch-prefix` | `issue-` | Branch prefix the skill uses; how PRs are matched back to issues. |
| `-label` | *(none)* | Only process issues carrying this label. Doubles as an access control — see [Security](security.md). A label the repository has never defined refuses at preflight, naming the fix, rather than draining an empty queue and reporting success. |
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
| `-heartbeat` | `5m` | Terminal-only `still working` note while the *terminal* is quiet (not the event stream `-stall` watches — a run can be busy for minutes with nothing shown), repeated on this interval (`0` disables); silent under `-verbose`. See [The shift log](#the-shift-log--log). |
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
| `-run-tag` | *(none)* | Freeform label recorded with every run, so one batch can be compared against another. |
| `-metrics` | `~/.polako/metrics` | Directory for run-data records, or `off` to write nothing. |
| `-log` | `~/.polako/logs` | Directory for the full per-shift log, or `off` to write none — see [The shift log](#the-shift-log--log). |
| `-verbose` | `false` | Mirror the full `[claude]` event stream to the terminal as well as the shift log. The default terminal shows milestones only. |
| `-post-summary` | `false` | Comment one line of run numbers on each merged PR. The only thing that shows run data to anybody but you — see [Run data & cost tracking](run-data.md). |
| `-version` | `false` | Print which release this binary is, then exit. Use it when startup warns that the binary and the skill disagree — see [Update](install.md#update). |

### Looking before you leap: `-dry-run`

Pointing an unattended agent at a repository you have not worked before is a
leap of faith. `-dry-run` takes it out:

```bash
$ polako work -dir ../my-project -dry-run
polako 0.42.0 · example/my-project — all open issues, /polako:implement-issue, polling every 5m
  dry-run  resolving the next issue only — no claude run, no GitHub write, no run data
  model    Claude Code's default, effort default
  remote   on — runs show in your claude.ai account to watch and type into (-remote=false keeps them local)
ready: #12, #14, #19
waiting on an answer: #9
issue #12 would be worked next; the invocation follows on stdout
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
issue #12 already has PR #40 (OPEN) on branch issue-12 — it would wait on that PR rather than run claude: https://github.com/example/my-project/pull/40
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
| `stuck` | Nothing is left to work this pass, but the backlog isn't empty — every remaining open issue is parked, whether this shift put it there or an earlier one did. `REASON` names the count. Distinct from `cleared` on purpose: a hook watching only for `cleared` must not read this as the work being done. |
| `stopped` | The shift ended before the backlog did: a fatal error, or `-max-session-cost` spent. (`-max-session-usage`/`-max-week-usage` does *not* fire this — the shift waits the reset out and carries on.) |
| `epic-done` | An epic's last child closed and the drain closed the container, with a comment saying so. Fires once, on the close; a container a human has held with `needs-human` or `proposed` is left open and fires nothing. |
| `proposed` | A [`polako plan`](#planning-a-backlog-unattended-polako-plan) run finished with proposals behind the `proposed` label. `ISSUE` is empty — it names the whole batch — and it fires only when the run actually proposed something. |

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
  log  ~/.polako/logs/example--my-project--3f9a1c02.log — full transcript, local (-log off)
```

The file holds everything the shift narrates, timestamped: every terminal
line, the full `[claude]` event stream, and `claude`'s own stderr. The
terminal shows milestones alone: start/finish with cost, the
`implement-issue` phase reached, PR opened and merged, parks, warnings, the
exit summary. A healthy run narrates each phase once:

```
15:32:18 [claude] session started (model claude-sonnet-5, inherited, session b0f87c49-…)
15:32:19 [claude] reading the issue…
15:32:35 [claude] preparing the branch…
15:33:00 [claude] reading the code…
15:38:54 [claude] writing the plan…
15:39:04 [claude] implementing…
15:48:04 [claude] running the review gate…
16:00:47 [claude] opening the PR…
16:01:12 [claude] finished (ok) — 223 turns, 28m57s, $14.03
```

— a run that ends in a question says `asking on the issue thread…` instead; a
resumed run re-reads the issue and says so again. Between milestones,
`-heartbeat` adds a periodic `still working — 12m in, 118 tool calls,
implementing` so a long phase isn't silence. Read the file when a run did
something surprising, and `tail -f` it (or `-verbose`) to watch a shift live.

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
one run, or `polako work -h` to see the defaults in force. `POLAKO_METRICS`
covers both halves: where a shift writes, where `stats` reads.
`-version`/`-dry-run` are deliberately not settable this way — both are
actions, and leaving one in a profile would silently turn every shift into
an exit. `POLAKO_VERSION` pins a Dockerfile or CI install; `POLAKO_DRY_RUN`
previews a repo once, then forget.

A value a flag can't parse stops the run and names the variable and flag it
was setting — a preference that looks set and quietly does nothing is worse
than none at all. And `POLAKO_NOTIFY_*` sits clear of this namespace: none
of it is `POLAKO_<FLAG>`, so a notification can't reconfigure a `polako` run
from inside your own hook.

## Planning a backlog unattended: `polako plan`

`polako plan` runs the [`plan-backlog`](../README.md#planning-a-backlog) skill
the way `polako work` runs `implement-issue`: point it at a design doc (a
vision doc counts) and it proposes a backlog — epics and one-PR issues —
behind the `proposed` label a human lifts to queue. The layout travels:
`docs/VISION.md` the long-range doc, one design doc per file in `docs/designs/`,
no `Status:`/`Tracking:` line, `polako status` the index, done docs leave.

One `claude` invocation, bracketed by two mechanisms that keep the curation
gate structural, not something the model has to remember:

- **The cap.** Counts a finished `gh issue create` call and kills the run at
  `-max-issues`, epics included — loud, never destructive; N filed, never N-1.
- **The label pass.** Snapshots the open backlog before the run; after it —
  always, even on a crash, the cap kill, or Ctrl+C — every issue this `gh`
  account created since is normalised to **exactly** the `proposed` label
  and its milestone. A labelling failure is loud and exits nonzero.

The honest edge: an operator hand-filing an issue from the same account
while a run is going gets caught in the sweep too — rare, but logged. When it
ends — clean finish, cap, crash, or Ctrl+C — a plan run leaves one
`kind:"plan"` line in [run data](run-data.md), and, if it proposed something,
one `proposed` [notification](#being-told-when-it-needs-you--notify).

A run names each issue as `gh` confirms it (`[claude] filed #399`), and one
that proposed something ends on three lines — what, what it costs, where:

```
plan: filed 7 issues — #399–#405, all labelled proposed, 1 epic, milestone "visual-evidence"
plan: working the 6 that aren't epics would cost about $16 and 4h — a merged issue here runs $2.70 and 38m (median of your last 14)
plan: review them at https://github.com/you/repo/issues?q=is%3Aopen+label%3Aproposed+milestone%3A%22visual-evidence%22 — remove the proposed label to queue them
```

The estimate is your own history — a merged issue's median cost and run
time — times the issues a drain would work; epics never are. Rounded coarse
on purpose: curation fuel, not a quote. With no history, or none ever priced
(`-metrics off`, or only crashed runs), it says so instead:

```
plan: no run history to price against — work a few issues and future plans will estimate themselves
```

`-dry-run` prints the exact `claude` invocation a run would make and touches
nothing — no label, no milestone, no process, no record, no notification. A
doc with milestones or drafted tickets is [reconciled](reconcile.md) first.

```bash
polako plan -design docs/VISION.md -dry-run
polako plan -design docs/VISION.md            # the real thing
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `-design` | *(none)* | Path, resolved under `-dir`, to the design doc to plan from — `docs/VISION.md` for the long-range one, `docs/designs/<topic>.md` for a single batch. Exactly one of `-design` / `-brief` is required — never a does-the-file-exist guess, so a typo fails loudly. |
| `-brief` | *(none)* | Inline design text in place of `-design`; the run files proposed issues straight from it, no design doc in between. E.g. `-brief "a CLI that renames photos by EXIF date"` — the greenfield story, same trust tier as a doc. Past ~2000 characters, put it in a file. |
| `-focus` | *(none)* | Free-text steer for the run, e.g. `-focus "only the observability section"`. |
| `-milestone` | *(derived)* | Batch milestone title, created idempotently and attached to every issue the run files by the label pass. With `-design`, defaults to the design file's name, created at preflight. With `-brief`, the run names it: the skill's report ends `Milestone: <2–5 words>` summing up the batch, and the milestone is created after the run, capped at 50 characters. No such line falls back to the brief itself, capped the same way and cut at a word boundary. `-milestone off` skips the milestone entirely. A doc with milestones gets one GitHub milestone per milestone instead, unless this names a batch: [reconcile.md](reconcile.md). |
| `-yes` | `false` | For a doc with items: make the reconciliation's changes without asking. Guessed matches stay unconfirmed, so their items are neither marked nor filed. Without it, and with no terminal, plan refuses to change anything. |
| `-max-issues` | `10` | Ceiling on the issues a run may create, epics included. A ceiling, not a target — fewer, sharper issues beat coverage. On a doc with items the default is the number of items to file plus 10: you approved the list, so the cap only leaves room for epics. Set it, or `POLAKO_MAX_ISSUES`, and that number is used as is: [reconcile.md](reconcile.md). |
| `-model` / `-effort` | `opus` / *(CLI default)* | Passed to `claude --model` / `--effort`. `-model` is an alias, not a pinned id: a plan run happens once per batch and steers every run downstream, so it defaults to a strong tier (`best` is the strongest). |
| `-skill` | `polako:plan-backlog` | Slash command the run invokes. |
| `-tools` / `-add-tools` | *(the plan allowlist)* | `--allowedTools` for the run. The default is a fraction of `work`'s: repo reads, `gh issue list` / `view` / `search`, `Write`, and `gh issue create` — nothing that commits, pushes, opens a PR, edits a thread, or reaches `gh api`. |
| `-stall` | `15m` | Kill a run with no output events for this long — the same silence watchdog `polako work` uses. `0` disables it. |
| `-max-cost` | `0` | Warn once the run has cost this many dollars. Advisory only: a plan run is one `claude` invocation with no next run to decline, so unlike `polako work` there is nothing for the cap to stop — it is reported, not enforced. |
| `-dir`, `-claude`, `-permission-mode`, `-dry-run` | | Same meaning as `polako work`'s flags above. |
| `-metrics` | `~/.polako/metrics` | Directory for the one `kind:"plan"` record the run writes, or `off`. Same meaning and default as `polako work`'s. |
| `-run-tag` | *(none)* | Label recorded with the `plan` record, so one batch's plan run can be compared against another. `stats` skips plan records; compare them with the `jq` line in [experiments.md](experiments.md#plan-and-health-runs). |
| `-notify` | *(none)* | Command run when the plan run finishes with proposals to curate — the `proposed` event above. Checked at preflight like `polako work`'s. |

## Auditing repository health unattended: `polako health`

`polako health` runs the [`review-health`](../README.md#planning-a-backlog)
skill the way `polako plan` runs `plan-backlog`: point it at a repository via
`-dir` and it measures that repo's own shape (file and function sizes,
duplicated helpers, abstractions nothing uses). If it has prompts and the
CLI ships `/claude-api prompt-audit`, it audits those too. Findings become
**proposals** under `plan`'s curation gate and sizing contract; the audit's
diff is never applied, and polako's own `CLAUDE.md` block is left out.

It differs from `plan` only in what it plans from and what it attaches: no
`-design` / `-brief` / `-milestone`, no milestone; `-focus` is the only
free-text steer. The default `-tools` allowlist is narrower: three `gh` call
shapes (two `issue list` reads, one `issue create`), repo reads, `git blame`,
the scratch body file and `Skill(claude-api)`. Otherwise the shape is
identical to [`polako plan`](#planning-a-backlog-unattended-polako-plan)'s,
cap and label pass included.

```bash
polako health -dir ~/code/some-repo -dry-run
polako health -dir ~/code/some-repo            # the real thing
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `-focus` | *(none)* | Free-text steer for the run, e.g. `-focus "only cmd/polako"`. |
| `-max-issues` | `10` | Ceiling on the issues a run may create, epics included. |
| `-model` / `-effort` | `opus` / *(CLI default)* | Passed to `claude --model` / `--effort` — a health run happens periodically and steers every run downstream, so `-model` defaults to a strong tier, the same reasoning `plan` uses. |
| `-skill` | `polako:review-health` | Slash command the run invokes. |
| `-tools` / `-add-tools` | *(the health allowlist)* | `--allowedTools` for the run — see above. |
| `-stall` | `15m` | Kill a run with no output events for this long. `0` disables it. |
| `-max-cost` | `0` | Warn once the run has cost this many dollars. Advisory only, the same reasoning `plan`'s carries. |
| `-dir`, `-claude`, `-permission-mode`, `-dry-run` | | Same meaning as `polako work`'s flags above. |
| `-metrics` | `~/.polako/metrics` | Directory for the one `kind:"health"` record the run writes, or `off`. |
| `-run-tag` | *(none)* | Label recorded with the `health` record, so one run can be compared against another. `stats` skips health records; compare them with the `jq` line in [experiments.md](experiments.md#plan-and-health-runs), `"plan"` swapped for `"health"`. |
| `-notify` | *(none)* | Command run when the health run finishes with proposals to curate — the `proposed` event. Checked at preflight like `polako work`'s. |

## Writing a design doc: `polako design`

`polako design -issue N` runs the `design-plan` skill on one design request
and waits for its PR — one new file under `docs/designs/` — to merge. It is
`polako work`'s per-issue path on one named issue: restart safety, parks, PR
supervision, the worktree sweep. No queue, so no `-label` gate, even on a
public repo: naming the issue, or writing it in `-brief`, is the opt-in.
Preflight adds the `design` label if it's missing, so `polako work` leaves
the issue alone, and refuses a closed, container, parked (`needs-human`) or
still-`proposed` issue, naming the fix. `-brief "text"` files that issue
first — titled and summarized by one tool-less `haiku` call, the text kept
verbatim below (its opening words if the call fails), labelled `design`, never `proposed`. A question exits 0, flag up:

```
issue #12 is waiting on your answer — reply on the thread; the next polako work shift picks it up, or rerun polako design -issue 12
```

`-wait` holds the process instead, polling the thread until someone replies,
then runs again. On a merge it prints the hand-off — `polako plan -design <doc>`,
naming the doc the PR added, files its tickets — never run
for you: the merge is a human gate. Records `design-run`/`design-issue`; `stats` skips them.

```bash
polako design -issue 12 -dry-run
polako design "a dating app for horses"   # files the issue, then works it; same as -brief
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `-issue` | *(none)* | The design request: an open issue number. Exactly one of `-issue`, `-brief` or a bare idea is required. `POLAKO_ISSUE` and `POLAKO_BRIEF` are ignored — a request left in a profile would start runs nobody typed. |
| `-brief` | *(none)* | Inline request text in place of `-issue`: files it as a new `design` issue, then writes a design doc from it, e.g. `-brief "a dating app for horses"`. A bare quoted argument means the same. Past ~2000 characters, put it in an issue. A dry run says what it would file and files nothing. |
| `-wait` | `false` | When the run asks a question, wait on the thread for a reply instead of exiting 0. |
| `-model` / `-effort` | `opus` / *(CLI default)* | One design steers every ticket filed from it, so `-model` defaults to a strong tier, as `plan` does. |
| `-skill` | `polako:design-plan` | Slash command the run invokes. |
| `-tools` / `-add-tools` | *(work's allowlist + two reads)* | `work`'s default plus `gh issue list` and `gh search issues`: a design cites the open backlog. |
| `-max-issue-time` | `45m` | As `work`'s. Raise it for a design that measures a lot. |
| `-dry-run` | `false` | Print the invocation `-issue` would get (or the PR it would wait on) and touch nothing. |
| `-dir`, `-claude`, `-branch-prefix`, `-permission-mode`, `-poll`, `-retries`, `-retry-wait`, `-stall`, `-heartbeat`, `-max-cost`, `-notify`, `-remote`, `-run-tag`, `-post-summary`, `-metrics`, `-log`, `-verbose`, `-ignore-skew` | | Same meaning and default as `polako work`'s flags above. |

## Where the backlog stands: `polako status`

While a shift runs, the only view of it is its terminal. Everything worth
knowing is already on GitHub, but reassembling it means a queue page, a
label search and a PR tab — `status` prints the whole picture at once:

```bash
polako status
```

```
scharissis/polako
  ready         3 issues — #14 (opus, high), #19, #23
  held back     1 issue — #33 (behind #30; max)
  awaiting you  1 issue — #9 (quiet 26h)
  parked        1 issue — #5 (quiet 12d), labelled needs-human
  proposed      2 issues — #27 (quiet 3d), #28 (quiet 3d), labelled proposed
  design        1 issue — #31, labelled design
  containers    1 issue — #12 (2/5 closed)
  next          #14 — its branch already has PR #61, so it would wait on that rather than run the skill again

open prs on issue branches
  pr   branch    issue  mergeable  checks              review                       url
  #61  issue-14  #14    mergeable  failing (test-mac)  clear                        https://github.com/scharissis/polako/pull/61
  #58  issue-19  #19    mergeable  passing             answered, awaiting re-review  https://github.com/scharissis/polako/pull/58

needs you
  - reply on #9
  - review and merge PR #58
  - grant Bash(echo:*) or fix the skill, then polako unpark #5
  - curate #27, #28 (drop proposed to queue them)
  - run polako design -issue 31 to write its design doc
```

`held back` names an otherwise-ready issue behind an open `blockedBy`
dependency — recomputed every pass, so it clears itself once that blocker closes. Scoped to a gate label, the queues come from the same `--label` listing `work -label` drains, and one more unscoped listing finds what's outside it. Three things reach past the gate. `proposed` stays repo-wide, and a proposal without the gate label gets a clause naming both moves — `curate #7 (drop proposed, add ready)`. `design` stays repo-wide too, one clause per request: `run polako design -issue N to write its design doc`, or `reply on #N — the next polako work shift picks it up, or run polako design -issue N` when it's awaiting an answer. An `outside the gate` row lists open issues with neither the gate label nor a hold (`needs-human`, `proposed`, `design`, `awaiting-answer`): numbers only, the first ten, then `and N more`, absent when empty. Out-of-gate containers are left out. With [claims](teams.md) on, a `taken` row lists issues someone else holds, with their assignees: `#12 (alice), #13 (carol, by hand)`; `next` puts your own claims first, a teammate's question still shows in `reply on`, and a teammate's broken PR gets the unattended clause with the hand-over: ``PR #61 (alice's #12) has failed checks for 3h, nothing pushed — `gh issue edit 12 --remove-assignee alice --add-assignee @me` hands it to your shift``.

Below that table, `design docs` adds one row per file under `docs/designs/`: state derived from the naming issues (`docs/designs/done/plan-conventions.md`'s table), their `(completed/total closed)` container epics and open children (shape in the JSON example below), and a `gone` line for a footer naming a deleted document. A file under `docs/designs/done/` is always `done`. Rows sort `active`, `proposed`, `draft`, `done`, then path. A closed container renders `#321 (closed)`, not the open-container wording. The `gone` line names only a deleted document with an open issue still naming it, by that issue; the rest collapse into `(N deleted plans, every issue closed)` — `-json` always keeps the full issue list plus a per-document `open` count. A hand-filed issue that links the doc by path counts too, unless it's labelled `design`, is a retire issue, or wasn't opened by an `OWNER`, `MEMBER` or `COLLABORATOR`. One capped `gh issue list` call for the footers and one GraphQL search for the links; a link search that fails or passes 100 issues prints a note and names no draft (`links_incomplete` in `-json`). A `done` document not yet under `done/` gets a `needs you` clause: `git mv docs/designs/foo.md docs/designs/done/ and fix inbound links (every issue closed)`. A `draft` gets one naming `polako plan -design <doc>`, newest draft first by last commit. With no open issue at all, `next` and `work`'s last line say how to fill it, naming the newest draft.

What it prints is what a shift starting right now would do next, the same
thing a running shift is already doing. It reports **state, not liveness** —
never asking whether a shift is running — so it's useful from a laptop about
a shift running on a server. The closing `needs you` block, one ask per line, is the point of
the whole thing — items only a person can move. A PR polako would remediate
itself (conflicting, red, or an unanswered review) is deliberately not on it: that's still polako's job — until it has sat broken over an hour with nothing pushed and its issue isn't parked. A running shift would have fixed or parked it by then (`-max-issue-time` caps a fix run too), so it gets a clause: ``PR #61 has failed checks for 3h, nothing pushed — `polako work` would fix it``, or ``gets to it after #N`` when a shift would take #N first and wait on it. Broken-since is the failing check's finish time (the last commit's when GitHub gives none), the review's, or for a conflict the last commit's — the earliest it could have started, so a conflict's age can read high. A parked issue's comment naming a category gets its own clause instead of the batched one; a hand-labelled park keeps today's line. `polako unpark`'s own read, reused.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-repo` | *(whatever `-dir` is a checkout of)* | Repository to report on, `owner/name`. Naming it is what lets the command run from anywhere — no checkout needed, just a `gh` authenticated for the repo. |
| `-dir` | `.` | Path to the repository's main checkout, used to resolve the repository when `-repo` is not given. |
| `-label` | *(none)* | Only count issues carrying this label, the same scoping `polako work`'s `-label` applies — `proposed` and the `outside the gate` row still reach past it, see above. `status` never refuses — it reads only — so a label the repository has never defined prints the same note `work`'s preflight would refuse with, on stdout under the header, and carries on. With neither this nor `POLAKO_LABEL` set, `status` looks for the one label carrying `setup`'s own gate-label marker and scopes itself to it, saying so in the header ("gate label, read from GitHub"); more than one marked label leaves it unscoped, with a note; still unscoped on a public repository notes the same refusal a real `work` run would make. Why the marker is safe to trust: [security.md](security.md). |
| `-branch-prefix` | `issue-` | Branch prefix the skill uses; how open PRs are matched back to issues. |
| `-strict-order` | `false` | Report as a work run with `-strict-order` would: an issue awaiting an answer keeps its place, so `next` can name it rather than the ready issue behind it. |
| `-json` | `false` | Print one JSON document to stdout instead of the text report — see [As JSON](#as-json--json) below. |
| `-metrics` | `~/.polako/metrics` | Directory holding the run-data records the `last shift here` line, the ready row's price and the park reasons read, or `off` to read none and drop all three. Same directory `polako work` writes to. |
| `-design` | *(none)* | Print the reconciliation table for this plan doc instead of the snapshot — see [reconcile.md](reconcile.md). A path under `-dir`; needs a checkout, so not with `-repo`. |

They take environment defaults the way `polako work`'s do: a `POLAKO_LABEL`
that scopes your work scopes the report too, named on the header. `-skip`
isn't one — a one-off escape hatch, not a property of the backlog.

**Reads only.** Every call is a read subcommand polako itself re-derives
state with at startup — `gh issue list`, `gh pr list`, `gh pr view`, the REST
read of a thread's comments, plus, with no `-label`, the repository's label list and visibility — so nothing moves an issue, label or PR. It
prints no issue, PR or comment text. Three details come from this machine's run data, the records' third reader beside `stats` and the pricing line: the `last shift here: …` line; the `ready` row's price, `about $38 at your median` — the median cost of a merged issue here times the ready issues with no open PR yet, the same median `plan` prices with; and a parked issue's reason, `#77 (budget)`, when its newest local record is a park. Nothing else in the report reads it, and which issue sits in which row stays GitHub's call. No local records, or `-metrics off`, and all three are absent.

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
  "undetailed_prs": [], "unattended": [],
  "needs_you": [
    "reply on #9",
    "review and merge PR #58",
    "grant Bash(echo:*) or fix the skill, then polako unpark #5",
    "curate #27, #28 (drop proposed to queue them)", "run polako design -issue 31"
  ], "notes": [],
  "plans": { "docs": [{ "path": "docs/designs/backlog-fill.md", "state": "active", "open_children": 4, "containers": [{ "issue": 101, "total": 6, "completed": 2, "finished": false, "held": false, "closed": false }] }, { "path": "docs/designs/epic.md", "state": "done", "open_children": 0, "containers": [{ "issue": 202, "total": 3, "completed": 3, "finished": true, "held": false, "closed": true }] }], "gone": [{ "path": "docs/designs/dropped.md", "issues": [88, 91], "open": 1 }], "truncated": false, "links_incomplete": false },
  "plan": "plan: session 42%, week 52% (resets Sep 2, 6pm) — polako was 29% of the last 24h", "published": "0.24.0", "last_shift": { "shift": "3f9a1c20", "started": "2026-09-21T02:10:00Z", "span_seconds": 22320, "merged": 4, "parked": 1, "cost_usd": 31.2, "models": ["claude-sonnet-5"] }
}
```

With `-json`, stdout carries exactly one document — no header, no `needs
you:` line — the same snapshot the text report renders, field for field:
`queue` holds the same lists, `next` names the issue a shift would pick
up and why, `prs` matches the text columns exactly (`not read` for a PR past
the twenty-PR cap; `unknown` means gh doesn't know), and `needs_you` is the
closing line's clauses as an array; `notes` names a missing `-label`, or [claims](setup.md#claims-several-people-one-backlog) off while another account's polako PR is open.
`unattended` is `{ "pr", "issue", "reason", "broken_seconds" }` per PR broken over an hour with nothing pushed — `reason` is `"checks"`, `"conflict"`, `"review"` or `"comment"` — plus `holder` when a teammate's claim holds the issue. `queue.taken` is `{ "issue", "holder", "assignees", "by_hand", "awaiting_answer" }`, the `taken` row's issues; `holder` is `""` when `by_hand`; `[]` with claims off.
`scope.source` is `"flag"`, `"env"` or `"github"` — where `scope.label` came
from, the last one meaning `status` found it itself via `setup`'s
gate-label marker; absent when the report is unscoped.
`queue.held_back` is `{ "issue", "blockers" }`, the `held back` row's own
issues with their still-open `blockedBy` dependencies. `queue.outside_gate` is the `outside the gate` row uncapped; `queue.ungated_proposed` is the part of `proposed` lacking the gate label; both `[]` when unscoped. `queue.design` is `{ "issue", "awaiting_answer" }`, the `design` row's issues. `queue.details` is `{ "issue", "idle_seconds", "model", "effort" }`, one per issue the text rows annotate, ascending — a sidecar, so `ready` and `proposed` stay bare numbers; each of the last three is absent with nothing to say, and `model` is `"default"` for `model:default`. `idle_seconds` is the `updatedAt` span, named apart from `quiet_seconds`, the newest comment's.
`plans` (plural — distinct from `plan`, the usage line below it) mirrors the
design docs table row for row; its `gone` is `{ "path", "issues", "open"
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
`published` can be *absent* instead of a fake zero or empty string; `last_shift` (`started` in UTC) is `null` with no local run data, and its `models` is what the shift's fresh, inherited runs reported, `stats`' models rule — the text line's `, on <model>`, absent when `[]`. Same
rule as the text report: no issue, PR or comment text, only numbers,
branches, labels, states and URLs.

## Reclaiming finished issues: `polako tidy`

A shift runs this sweep itself — once at start, once after each merge it
observes (see [How polako works](behaviour.md)) — so a drained backlog needs
no follow-up. `tidy` is the same sweep pointed at a repository by hand:
after an interactive run, a killed shift, or just to preview what's
reclaimable.

```bash
polako tidy
```

```
scharissis/polako

would reclaim (-apply to do it)
  issue  branch     why               action
  #115   issue-115  closed            worktree removed, branch deleted
  #130   issue-130  merged (PR #201)  worktree removed, branch deleted

skipped
  issue  branch     reason
  #171   issue-171  still open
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

Anything that fails is named and left alone — the feature, not a
diagnostic. Refusing is recoverable; removing wrongly is not.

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
see [How polako works](behaviour.md)) does both from one place: lists every
`needs-human` issue with its reason and `-add-tools` entries, `-apply` asks
before clearing each, then prints the rerun line.

```bash
$ polako unpark -apply
scharissis/polako
parked
  issue  work                        reason                              add-tools
  #16    PR #84, CI red              the run was refused Bash(echo:*)    Bash(echo:*)
remove needs-human from #16? (grant them, then rerun with -add-tools) [y/N] y
  #16 next shift: waits on PR #84 and remediates its red CI

polako work -dir . -add-tools "Bash(echo:*)"
POLAKO_ADD_TOOLS=Bash(echo:*)
```

Both the one-issue view and this per-issue print say what happens once the
label is gone, via the drain's own restart-safety call (`waitsOnPR`,
issue.go): `waits on PR #84` (`and remediates its red CI` if open and red),
`parks again — PR #90 is still closed`, `resumes issue-390 from its 4
commits` (pushed, no PR), or `starts over — nothing was pushed`. A
`checks_remediation` park still red warns it will likely park again, so fix
the branch first. Each names a next step per category, `read the thread`
with none. A parked `design` request names the verb that works it, `polako
design -issue 7 resumes issue-7 from its 2 commits`; `status` ends `polako
unpark 7, then polako design -issue 7`.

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
`(none named)` — clearing it just removes the label. Every run re-lists
straight off GitHub: no drain, no grant, nothing stored.
