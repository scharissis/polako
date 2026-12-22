# Run data and cost tracking

Every run writes one line of numbers, so you can answer what a cleared backlog
actually cost — and which settings are worth changing.

**What is written, in full:** for each `claude` invocation, one JSON object
with the repo and issue number, a random shift id, why the run happened and
what it left behind (a PR, questions, a closed issue, or neither), status,
exit code, turns, tool-use count, wall and API duration, tokens (in / out /
cache read / cache write, per model), dollars, and the configuration under
test (skill, the model and effort asked for, the API `provider`, permission
mode, `-run-tag`, a tool-allowlist hash, the strategy knobs, and the three
versions of binary, skill and Claude CLI in play). One more object per issue records how it ended (`merged`,
`closed_no_change`, `closed_unmerged`, `needs_human`, with a
`park_reason` when parked, or `handed_off` when a teammate took it
over) and, when GitHub can answer (one extra `gh pr view`, skipped
under `-metrics off`), the PR's additions, deletions, changed files, review count, and open/merge times. When
[the usage gate](#capping-what-a-shift-spends) is on, it also carries the
plan's week-usage percent at pickup and at the terminal state.

[`polako plan`](planning.md#planning-a-backlog-unattended-polako-plan) and
[`polako health`](planning.md#auditing-repository-health-unattended-polako-health)
each write their own kind, `plan` and `health` — one line per run, plus
`issues_created`, `epics_created`, `cap` (the cap it ran under) and
`labels_enforced`; `plan` also carries `design` and `milestone`, `health`
neither, and neither an issue or PR number. Design runs write their own
`design-run` and `design-issue`, not `run`/`issue`; `stats` skips all four.

**What is never written:** issue titles, bodies, PR titles, comment text,
review text, diffs, or anything the model said — reviews are counted, never
quoted. One exception: `plan -brief` with no `-milestone` records the short
milestone title the run picked. Records hold numbers, identifiers and labels you chose, which is
what makes one of these files safe to hand to a teammate unread. They live
at `~/.polako/metrics/<owner>--<repo>.jsonl` (directory `0700`, files
`0600`), one append-only file per repository, never inside your checkout.

**Run data never leaves your machine unless you ask it to** — no telemetry
endpoint, no phone-home. Creating [a stats repo](#the-stats-repo--stats-repo)
is one way to ask. The other is
[`-post-summary`](#putting-it-on-the-pr--post-summary), off by default,
which keeps a block of numbers in your own PR's body; the installed skill
itself collects nothing, it's a prompt.
[`-remote`](reference.md#watching-a-shift-from-anywhere--remote) is a separate
channel: each run registers with Remote Control, readable through the
operator's own claude.ai account — no run data, only the live session — see
[security.md](security.md#-remote) for what that channel actually
carries.

To write nothing at all, turn off both: `-metrics off` stops the local file,
`-stats-repo off` the upload to a stats repo.

```bash
polako work -metrics off -stats-repo off
```

Records are write-only, with exactly three readers — `stats`, the cost line
`plan` and `health` print, and `status`'s "last shift here", ready-row price
and park reasons. Deleting the directory mid-shift changes nothing about what
the supervisor does next. Writes are best-effort: a failure warns once.

## The stats repo: `-stats-repo`

Each machine keeps its own records. A private GitHub repo of yours is where
they meet. With one in place, a shift uploads its records there after each
issue ends and at exit, as one file,
`<owner>--<repo>/<YYYY-MM>/<shift>.jsonl`. They're the same lines the local
file gets. [`stats`](#reading-it-back-polako-stats) reads them back beside
the local files; nothing else does. It also uploads the older records this
machine has and the repo lacks.

An upload that fails warns once and the shift carries on. The next one sends
everything again. If the last one fails, the next `stats` on this machine
sends what's missing from the local file. A dry run uploads nothing.

`work`, `design`, `plan`, `health` and `stats` look for
`<your login>/polako-stats` at startup, in one call, 10s at most. polako
never creates it.

- **No such repo**, or one your token can't see: off, and nothing is printed.
  A name you typed wrong looks the same.
- **Public or internal:** not used, with one warning. Make it private, or
  pass `-stats-repo off`.
- **The repo you're working on:** not used either, since each upload is a
  commit to the default branch.
- **GitHub didn't answer**, or the value isn't `owner/name`: one warning,
  and the run carries on without it.

`-stats-repo owner/name` points at another repo, a team's say.
`-stats-repo off` skips the lookup. `POLAKO_STATS_REPO` sets either for good.
It's separate from `-metrics`: `-metrics off` alone still uploads.

## Capping what a shift spends

`-max-issue-time` defaults to `45m`; the rest are off unless you set one.

```bash
polako work -max-cost 15 -max-issue-time 90m -max-session-cost 200 \
  -max-session-usage 90 -max-week-usage 90
```

- **`-max-cost`** — dollars one issue may cost before it is parked.
- **`-max-issue-time`** — run time (not wall clock) one issue may consume
  before it is parked, so a slow reviewer never costs it the park. Catches
  what `-stall` can't: an agent looping productively but uselessly for
  hours still emits events, so that watchdog never fires; defaults to `45m`.
- **`-max-session-cost`** — dollars this shift may spend before it stops.
- **`-max-session-usage`** / **`-max-week-usage`** — the plan's own limits,
  read off `claude`'s `/usage` between issues. Unlike the cost caps these
  never park an issue: whichever pool is over its ceiling, the drain waits
  that pool's reset out and carries on (see [behaviour.md](behaviour.md), "A
  session limit is waited out, not retried against"); Ctrl+C is safe
  throughout, since all state is on GitHub. A probe that can't answer trips
  nothing.

The two per-issue caps read the tally of every run dispatched for the issue
— first attempt, resumes, remediation — and gate work about to be
dispatched, never work already done: an overspending run that *opens a PR*
isn't parked, since the work is on GitHub already. The reason goes on the
park comment and the exit summary:

```
! #16 Cache the rate-limit lookup — parked: this shift has spent $15.40 on it, the whole of its -max-cost of $15.00 ($15.40)
```

`-max-session-cost` is checked between issues, not inside one, so one issue
can carry the total past budget by whatever it costs; size it with a run's
worth of headroom. Nothing is parked when it trips — polako logs what it
spent and exits 0; starting again picks up exactly where it stopped.

One honest limitation: a crashed, stalled or interrupted run never emitted
a `result` event, so it reports zero cost, and a shift that keeps dying
spends more than the number admits:

```
Shift over: $9.10 spent (3 runs reported none, so that is an undercount), 5h40m of wall clock
```

## Putting it on the PR: `-post-summary`

Off by default. `polako work -post-summary` gives each PR's body a
`## Cost` section, beside `## Ran on`:

> - Shift 3fa2c1d0: 2 runs · $4.10 · 6.2M tokens · 11m of run time
> - Shift 9b1c04e2: 1 run · $1.92 · 3.1M tokens · 2m50s of run time
>
> **Total:** 3 runs · $6.02 · 9.3M tokens · 13m50s of run time

It's rewritten after the run that opens the PR, each fix it pushes, and at
merge, so you see it while you review. Each shift owns one line, by its
`stats -by shift` id, so a restart adds a line and the total covers the
PR's life; polako reads lines back only to add that total. A crashed run
reported no cost, so its line says the numbers are low. Dependabot PRs get
none: their fix runs share one tally.

Export `POLAKO_POST_SUMMARY=1` for a default — see
[Setting defaults from the environment](reference.md#setting-defaults-from-the-environment).
Independent of `-metrics`, so `-metrics off -post-summary` gives team
visibility with no local files. Best-effort: a body edit that fails is a
warning, never a failed shift.

## Reading it back: `polako stats`

`stats` is one of three readers. The pricing line after `plan` and `health`
is another; [`status`](reference.md#where-the-backlog-stands-polako-status)'s
last-shift line and row details, read after GitHub, are the third. A line
another file already held counts once: `Read` says `(N duplicate lines skipped)`, `-json` `source.duplicates`.

```bash
polako stats
```

```
Run data from /Users/you/.polako/metrics
  Read    2 files, 11 records (1 unreadable line skipped)
  Window  2026-08-20T09:00:00Z → 2026-08-24T11:03:11Z (4.1d)
  Repos   scharissis/polako, scharissis/other

Issues
  Terminal          4 — merged 3 (75%), needs human 1
  Park reasons      produced nothing 1
  In flight         1
  Runs per issue    1.5 mean, 1.5 median
  Cost per issue    $1.92 mean, $2.00 median
  Tokens per issue  4.6M mean, 3.9M median (in 2.2k, out 35.2k, cache read 4.4M, cache write 220.5k)

Runs
  Total         7 — ok 5, no-turns 1, crash 1
  Reasons       implement 4, resume 1, answers 1, remediate 1
  Outcomes      opened pr 3, posted questions 1, nothing 3
  Work          131 turns, 115 tool uses
  Approximated  1 of 7 runs priced from the streamed tally, not a result event
  Ran on        anthropic · claude-opus-5 · inherited, 5 runs; anthropic · claude-sonnet-5 · inherited, 2 runs
  Models        claude-opus-5 2026-08-20 → 2026-08-23, 4 runs; claude-sonnet-5 2026-08-22 → 2026-08-24, 2 runs

Cost
  Total          $8.10 over 4.1d ($1.98/day)
  Per merged PR  $2.70 across 3 merges
  Tokens         19.1M (in 9.4k, out 145.9k, cache read 18.1M, cache write 912k)

Human latency
  Blocked on answers  1 span — 3h10m median, 3h10m max
  PR open to merge    3 spans — 1h20m median, 2h max (human availability, not the tool)
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `-metrics` | `~/.polako/metrics` | Directory to read records from — the same path a shift writes to. |
| `-stats-repo` | `<your login>/polako-stats` | The private repo to share run data through, or `off` — see [The stats repo](#the-stats-repo--stats-repo). `stats` reads it beside `-metrics`, and sends it the records it lacks. |
| `-repo` | *(every repository)* | Only count records for one repository, `owner/name`. |
| `-since` | *(all of it)* | Only count records newer than this, e.g. `-since 168h`. |
| `-window` | *(off)* | Report a calendar-aligned window instead of `-since`: `today`, `week`, `month` or `session` — see [Calendar windows](#calendar-windows--window) below. Errors if `-since` is also given. |
| `-shift` | *(every shift)* | Only count records from one shift — its id, or `last` for the newest shift in scope. |
| `-by` | *(none)* | Add a breakdown table: `issue`, `model`, `tag`, `shift`, `reason`, `version` or `repo` — `reason` groups by why each run happened (`implement`, `resume`, `answers`, ...; see the `Reasons` line above) rather than by a configuration knob; `version` groups by the skill release that ran (`plugin_version`), oldest first rather than by cost; `repo` puts each repository's numbers side by side, where `-repo` narrows to one. Every table ends in a **Fixed later** column — see [On fixed later](#reading-it-back-polako-stats) below. |
| `-runs` | *(off)* | Add the run log: one row per run, with the session id that reopens it — see [Reopening a past run](#reopening-a-past-run--runs). |
| `-html` | *(off)* | Also write the report to this path, as one self-contained HTML file — see [Keeping a copy](#keeping-a-copy--html). |
| `-json` | `false` | Print one JSON document to stdout instead of the text report — see [As JSON](#as-json--json) below. |
| `-branch-prefix` | `issue-` | Branch prefix the skill uses; how a PR no run recorded is matched back to its issue. |

A window can keep an issue's terminal record while clipping the runs that
produced it — those issues still count toward the merge rate but can't be
priced, and the report says when that differs. Unreadable files (`0600`
records in a shared directory) are named rather than failing the report.

**On the stats repo:** with [one](#the-stats-repo--stats-repo) in place,
`stats` downloads it once, 30s at most, and counts its files beside the ones
in `-metrics`, so the report covers every machine that uploads there. `Read`
says how many files came from it:

<!-- polako:gen stats-read -->
```
  Read    3 files (2 from you/polako-stats), 11 records (11 duplicate lines skipped)
```
<!-- /polako:gen -->

The duplicates are this machine's own uploads, counted once. `-json` has the
repo as `source.stats_repo`. A download that fails prints one warning and the
report covers local records only. `-stats-repo off` reads `-metrics` alone.

After the report, `stats` uploads the local records the repo lacks, as
`<owner>--<repo>/backfill/<hash>.jsonl`, and the last line (on stderr under
`-json`) says how many: `Sent 212 records to you/polako-stats`. A rerun sends
nothing and says nothing.

- It sends every repo's records, whatever `-repo` or `-since` say, and kinds
  `Read` doesn't count, like `plan`'s. That includes a shift run with
  `-stats-repo off`; [security.md](security.md#the-stats-repo) says how to
  keep one out.
- It takes a minute at most, smallest file first. A failure warns once and
  stops; the next `stats` tries the rest.
- `-stats-repo off` sends nothing. Neither does a `-metrics` you type, since
  that folder may hold other people's records; typing your own is how to read
  a repo you can't write to. `POLAKO_METRICS` still sends.
- It won't send to a repo your records say polako has worked on.

**Blocked on answers** is the gap between the run that posted questions and
the re-run that folded the reply in; **PR open to merge** ends when somebody
pressed the button — elapsed time, not a property of the automation.

**On park reasons:** the line counts every park, merged since or not (below),
by an identifier chosen at the park itself (`budget 3, checks remediation 1`),
never the sentence posted to the thread. A park that can't say records
`unknown`. **On PR size:** **change per issue** is the median additions,
deletions, changed files and reviews of the PRs a drain sized, or else `stats`
did (below) without reviews; older records carry none.

**On issues merged off-shift:** a drain writes a terminal record only when it
sees the merge, so one merged while no shift watched reads in flight, or
parked if a human finished it. `stats` asks GitHub about each — the last PR
its runs recorded, and the newest on its `-branch-prefix` branch, never a
fork's — in GraphQL queries of 25 issues: state, times and size, no text, 10s
at most. A merge
or close ends one in flight; a park ends only in a merge after it, as
`merged 9 (90%, 2 after a park)`. The `Terminal` line's `(N from GitHub)`
counts both; `-json` has `from_github` and `merged_after_park`. Issues GitHub
won't answer for get a `Note` (`github_note`). Nothing is written back.

**On fixed later:** a cheaper model or a new skill version that ships more
bugs would look like a win on cost alone, so every `-by` table ends in a
**Fixed later** column. For each merged PR in scope, `stats` reads the git
checkout it runs in and asks whether a later `fix:` PR repaired that PR's
lines within 30 days — the blame `scripts/quality` uses. A group's cell is
`1/3 33%`: of its merged PRs 30 days old or more, how many needed one.
`-by issue` says `fixed`, `clean` or `too recent` per row. A PR younger
than 30 days is too recent, even one already fixed, so the share isn't
skewed by the young ones that broke fast; `—` means none is old enough.

```
By tag
  Tag         Issues  Merged  Runs    Cost  $/merged  Tokens  Fixed later
  baseline        14      12    20  $46.20     $3.85   52.1M     3/10 30%
  terse-plan       9       8    11  $19.80     $2.48   28.4M      1/6 17%
  Fixed later: of merged PRs 30 days old or more, how many a fix PR repaired within 30 days, traced in scharissis/polako's origin/main at 7d3e2a1. 4 PRs too recent to tell.
```

Run it from a full clone of the repo the runs worked, fetched lately: it
traces origin's default branch, whatever is checked out. The note names
the repo, branch and commit it traced, and counts
PRs too recent, missing from the checkout's history (pull, or it was
rebase-merged) and on other repos. A shallow clone, or a folder that isn't
a clone, skips the column and says why. It costs a `git blame` per fix
merged since the oldest PR in scope, so it runs only behind `-by` or
`-html`. No GitHub call, and nothing it works out is written anywhere.

**On resumed sessions:** a crashed run and the `--resume` that finishes its
work are two records, and `stats` sums both — including `unfinished`, a
`--resume` of a run that ended its turn without a PR rather than crashed.
Each record holds its own run's spend: from CLI 2.1.277 polako takes the
session's earlier total off a resume's report (#950; not across a restart).

**On `model_usage`:** it is the authoritative figure and `tokens` is not.
`tokens` is the main conversation loop alone; `model_usage` also counts
subagents and the CLI's sidecar models, so it never reads below `tokens`
(~1.3x median, 2x through the review gate) and its `cost_usd` entries sum to
the record's own exactly, in every record on hand. A run with subagents
streams several `result` events: `turns`, `wall_ms`, `api_ms` and `tokens`
sum across them, while `cost_usd` and `model_usage` take the last event's
process-cumulative figure (#227, which had undercounted sixfold). Neither
reconciles against a session transcript, which repeats one `usage` block
over several lines and omits subagent turns.

**On approximated runs:** a crashed, stalled or interrupted run's tokens
are the tally seen streaming past, dollars read zero — counted out
separately so a crash-prone configuration doesn't get to look cheap.

**On models:** `Ran on` counts every run by provider · model · effort, most
runs first, always printed. Provider is read once per shift from `claude auth
status` (`firstParty` shows as `anthropic`, a gateway too); effort is what was
asked for, `inherited` if nothing, since no event reports what ran. Older
records read `unrecorded`. The `Models` line lists each model *inherited*
runs resolved to — first and last day seen, run count, the CLI version it
first showed up on — only when there are two or more: a Claude Code release
can move the inherited model silently. It counts fresh runs that asked for
no model; a `--resume` is out too, as it can report the bare id where the
fresh run reported `[1m]`. `claude_version` comes from the init event,
falling back to the version read at shift start.

**On dollars:** `cost_usd` is the CLI's API-equivalent pricing — real money
on API-key auth, notional on a subscription plan. Tokens are the ground
truth; dollars are derived from them. For anything `stats` doesn't answer,
the files are JSONL, readable by jq, DuckDB or any spreadsheet.
[experiments.md](experiments.md) covers comparing configurations.

## Calendar windows: `-window`

`-since` looks back a fixed span from now. A plan's own limits reset on a
calendar boundary instead, so `-window` names one:

```bash
polako stats -window today    # local midnight to now
polako stats -window week     # the plan's own week, or Monday 00:00 local
polako stats -window month    # the 1st of the month, local, to now
polako stats -window session  # an approximation of the plan's 5h block
```

`-window` and `-since` are mutually exclusive — giving both is a flag error.
`today` and `month` use calendar arithmetic, so they land correctly across
a DST change or a 28/30/31-day month. `week` anchors to the plan's own
weekly reset when the same usage probe
[`-max-week-usage`](#capping-what-a-shift-spends) reads can answer, or the
most recent Monday 00:00 local when it can't. `session` approximates the
plan's five-hour block, anchored to the earliest run seen in the last 5h,
always labelled an approximation. A stats repo's runs count, so your other
machines anchor it too. In a team's repo so do your teammates' runs, on
their own plans: pass `-stats-repo off` for your own block.

The header names the resolved bounds and how far through the window falls:

```
  window  2026-08-24T00:00:00Z → 2026-08-25T00:00:00Z (today; 9h12m elapsed, 14h48m left, 38% through)
```

`-json` carries the same facts as a typed `window` object (`kind`, `from`,
`period_end`, `anchor`, `elapsed_seconds`, `remaining_seconds`), present only
when `-window` was given.

## What an issue costs the plan

When [the usage gate](#capping-what-a-shift-spends) is on, each issue's
terminal record carries two samples of the plan's week-usage percentage, at
pickup and at the terminal state. The delta is what that issue cost the
plan, as a percentage of a week:

```
  plan cost per issue  1.4% mean, 1.7% median of a week — about 59 issues to a full week (upper bound: counts everything the account did meanwhile, not just this issue; polako's own share was 29% of the last 24h)
```

**Stated as the upper bound it is** — the delta counts everything the
account did during that span, not only this issue. The parenthetical is a
cross-check: the usage probe's own attribution figure ("polako was N% of
the last 24h"), shown beside the mean/median but never folded into it.
Absent when no terminal issue in scope has a usable sample; a mid-issue
reset drops that reading rather than average it into a meaningless
negative.

`-json` and `-html` carry the same figures, as a typed `plan` object or a
card respectively, present only when at least one issue has a usable
sample.

## Telling one shift from another: `-shift`

Records from last night's batch and a shift still running interleave in one
file, and `-since` can't separate them. So every shift stamps its records
with a random id, once at startup:

```
  Shift     7f3a91c4 — polako stats -shift 7f3a91c4
```

Nothing else reads that id back. Two questions it makes exact:

```bash
polako stats -shift last     # what has the shift running right now spent?
polako stats -by shift       # what did each shift do?
```

`last` is whichever shift wrote the newest record *in scope*, so it composes
with other filters — `stats -shift last -repo owner/name` is the last shift
to touch that repository. With a stats repo it can be another machine's
shift: use the id from the startup line, or `-stats-repo off`, for this
machine's. The report names the id it resolved to:

```
  filtered  for scharissis/polako from shift 7f3a91c4
```

Records written before ids existed group and filter as `(none)`.

An issue picked up by one shift and finished by another is counted under
each, and `-by shift` says when that happened: **merged** is the issue's
own final outcome there, so both shifts count the merge, but under `-shift
<id>` the report shows only what that shift concluded (`needs human` for
the one that handed the issue on).

## Reopening a past run: `-runs`

Everything above is a rollup. `-runs` adds the ledger those numbers were
derived from — one row per run, in order, under whatever `-repo`, `-since`
and `-shift` are already in force:

```bash
polako stats -runs -since 48h
```

```
Run log
  Started               Issue                 Reason     Status    Outcome           Provider   Model          Effort     Session                               Attempt   Cost  Tokens  Wall
  2026-08-24T09:00:00Z  scharissis/polako#48  implement  ok        posted questions  anthropic  claude-opus-5  inherited  0f8c1e22-6b4d-4a01-9c3e-2d5f77a1b0e9        0  $1.10    4.2M   20m
  2026-08-24T12:30:00Z  scharissis/polako#48  answers    ok        opened pr         anthropic  claude-opus-5  inherited  6a1d90f3-77b2-4e58-8a0c-1b93ce4d2f71        0  $2.50    6.4M   30m
  2026-08-25T09:00:00Z  scharissis/polako#49  implement  crash     nothing           anthropic  claude-opus-5  high       b2e7c045-19af-4d6a-b7f1-8c02ea3169d4        0  $0.00  746.5k    5m
  2026-08-25T09:06:00Z  scharissis/polako#49  resume     ok        opened pr         anthropic  claude-opus-5  high       b2e7c045-19af-4d6a-b7f1-8c02ea3169d4        1  $3.00    5.5M   34m
```

`session` is the point of it — a session id is what the Claude CLI keeps the
transcript under, so any row reopens the whole run exactly as it ended:

```bash
claude --resume 0f8c1e22-6b4d-4a01-9c3e-2d5f77a1b0e9
```

The two rows sharing an id above are a crash and the `--resume` that
finished its work. A run that reported no session renders `—`: it died
before the CLI announced itself. The id is also in the shift log, on every
run's first line, and on the terminal under a park:

```
[claude] Session started (model claude-opus-5, inherited, session 0f8c1e22-6b4d-4a01-9c3e-2d5f77a1b0e9)
Parked #48 for a human: claude crashed and 3 resume attempts failed
`claude --resume 0f8c1e22-6b4d-4a01-9c3e-2d5f77a1b0e9` reopens #48's last run
```

The id goes to the terminal, the shift log and the record, so to
[a stats repo](#the-stats-repo--stats-repo) if you have one, never onto the
issue thread.

## Keeping a copy: `-html`

`-html` writes the same report as one self-contained HTML file you can
keep, send to a teammate, or open next month without the records that
produced it:

```bash
polako stats -html ~/polako-report.html
```

The text report still prints — `-html` adds an output, it doesn't swap one
out. The page holds what the text report does, laid out: headline cards, a
spend chart, how issues and runs ended as bars, the summary sections and
the `By shift`/`By issue` tables, plus `By repo` unasked when the records
span repos. Issue numbers link to GitHub; `-repo`, `-since`, `-shift`,
`-by` and `-runs` narrow it as they narrow the text.

**Self-contained means self-contained** — no script, no external stylesheet,
no webfont, no image; the chart is inline SVG. Links to github.com are the
one thing naming a remote host, fetched only when clicked.

Written `0600`, the same as the records themselves, holding no issue,
comment or PR text either. An empty window still gets a file, saying so.

## As JSON: `-json`

`-json` prints the same report as one JSON document on stdout, for jq or a
script: `polako stats -json | jq .`. [stats-json.md](stats-json.md) has the
document field by field, `-by` and `-runs` included.
