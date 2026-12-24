# Planning and design verbs

The verbs that fill the backlog rather than work it: `plan`, `health` and
`design`. `polako work`'s own flags, and the ones these share with it,
are in [reference.md](reference.md#flags).

## Planning a backlog unattended: `polako plan`

`polako plan` runs the [`plan-backlog`](../skills/plan-backlog/SKILL.md) skill
the way `polako work` runs `implement-issue`: point it at a design doc (a
vision doc counts) and it proposes a backlog — epics and one-PR issues —
behind the `proposed` label a human lifts to queue. The layout travels:
[`docs/VISION.md`](VISION.md) the long-range doc, one design doc per file in `docs/designs/`,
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
one `proposed` [notification](reference.md#being-told-when-it-needs-you--notify).

A run names each issue as `gh` confirms it (`[claude] filed #399`), and one
that proposed something ends on three lines — what, what it costs, where:

```
plan: filed 7 issues — #399–#405, all labelled proposed, 1 epic, milestone "visual-evidence"
plan: working the 6 that aren't epics would cost about $16 and 4h — a merged issue here runs $2.70 and 38m (median of your last 14)
plan: review them at https://github.com/you/repo/issues?q=is%3Aopen+label%3Aproposed+milestone%3A%22visual-evidence%22 — remove the proposed label and add ready to queue them
```

The last line names your gate label: `POLAKO_LABEL` if set, else the one
label `setup` marked. With neither, or more than one marked, it says
`remove the proposed label to queue them, and add your gate label if your
shifts use one`. The `proposed` notification says the same. polako never
adds the gate label itself.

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
A draft under `docs/designs/` (nothing filed from it yet) whose code moved
since it was measured — the same drift `status` calls stale — gets one
warning line before the run, dry run included, and the run goes ahead anyway.

```bash
polako plan -design docs/VISION.md -dry-run
polako plan -design docs/VISION.md            # the real thing
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `-design` | *(none)* | Path, resolved under `-dir`, to the design doc to plan from — `docs/VISION.md` for the long-range one, `docs/designs/<topic>.md` for a single batch. Exactly one of `-design` / `-brief` is required — never a does-the-file-exist guess, so a typo fails loudly. |
| `-brief` | *(none)* | Inline design text in place of `-design`; the run files proposed issues straight from it, no design doc in between. E.g. `-brief "a CLI that renames photos by EXIF date"` — the greenfield story, same trust tier as a doc. Past ~2000 characters, put it in a file. |
| `-retire` | *(none)* | A design doc directly under `docs/designs/` that's done: file the issue that moves it to `done/`, with no run — see [Retiring a design by hand](#retiring-a-design-by-hand--retire). Takes the place of `-design` and `-brief`. `POLAKO_RETIRE` is ignored. |
| `-focus` | *(none)* | Free-text steer for the run, e.g. `-focus "only the observability section"`. |
| `-milestone` | *(derived)* | Batch milestone title, created idempotently and attached to every issue the run files by the label pass. With `-design`, defaults to the design file's name, created at preflight. With `-brief`, the run names it: the skill's report ends `Milestone: <2–5 words>` summing up the batch, and the milestone is created after the run, capped at 50 characters. No such line falls back to the brief itself, capped the same way and cut at a word boundary. `-milestone off` skips the milestone entirely. A doc with milestones gets one GitHub milestone per milestone instead, unless this names a batch: [reconcile.md](reconcile.md). |
| `-yes` | `false` | For a doc with items: make the reconciliation's changes without asking. Guessed matches stay unconfirmed, so their items are neither marked nor filed. Without it, and with no terminal, plan refuses to change anything. |
| `-max-issues` | `10` | Ceiling on the issues a run may create, epics included. A ceiling, not a target — fewer, sharper issues beat coverage. On a doc with items the default is the number of items to file plus 10: you approved the list, so the cap only leaves room for epics. Set it, or `POLAKO_MAX_ISSUES`, and that number is used as is: [reconcile.md](reconcile.md). |
| `-model` / `-effort` | `opus` / *(CLI default)* | Passed to `claude --model` / `--effort`. `-model` is an alias, not a pinned id: a plan run happens once per batch and steers every run downstream, so it defaults to a strong tier (`best` is the strongest). |
| `-skill` | `polako:plan-backlog` | Slash command the run invokes. |
| `-tools` / `-add-tools` | *(the plan allowlist)* | `--allowedTools` for the run. The default is a fraction of `work`'s: repo reads, `gh issue list` / `view` / `search`, `Write`, and `gh issue create` — nothing that commits, pushes, opens a PR, edits a thread, or reaches `gh api`. |
| `-stall` | `15m` | Kill a run with no output events for this long — the same silence watchdog `polako work` uses. `0` disables it. |
| `-max-cost` | `0` | Warn once the run has cost this many dollars. Advisory only: a plan run is one `claude` invocation with no next run to decline, so unlike `polako work` there is nothing for the cap to stop — it is reported, not enforced. |
| `-dir`, `-claude`, `-permission-mode`, `-stats-repo`, `-dry-run` | | Same meaning as `polako work`'s [flags](reference.md#flags). |
| `-metrics` | `~/.polako/metrics` | Directory for the one `kind:"plan"` record the run writes, or `off`. Same meaning and default as `polako work`'s. |
| `-run-tag` | *(none)* | Label recorded with the `plan` record, so one batch's plan run can be compared against another. `stats` reads only the word counts of plan records; compare them with the `jq` line in [experiments.md](experiments.md#plan-and-health-runs). |
| `-notify` | *(none)* | Command run when the plan run finishes with proposals to curate — the [`proposed` event](reference.md#being-told-when-it-needs-you--notify). Checked at preflight like `polako work`'s. |

### Retiring a design by hand: `-retire`

A `work` shift files a retire issue for a finished design on its own
([plan-conventions.md](designs/done/plan-conventions.md#retire-on-close-garbage-collection)),
but it skips some on purpose: every ticket closed as not planned, none
carrying the gate label, only untrusted footers, or a doc planned by hand
with no footers. You can make that call, and a hand `git mv` is the wrong
way to: typed in `-dir` it authors in the mirror, and committed to main it
skips the PR. Instead:

```bash
polako plan -retire docs/designs/foo.md -dry-run   # prints the issue
polako plan -retire docs/designs/foo.md            # files it
```

It files the same issue the sweep would, labelled with the repo's marked
gate label, and the next `polako work` shift does the move behind a PR you
merge. No claude run, no `proposed`: naming the doc is the opt-in. It
refuses, saying why, when the doc isn't directly under `docs/designs/`, is
the README, is already in `done/`, isn't on origin's default branch (it
fetches first, and reads origin, not whatever `-dir` has checked out),
shares its name with a doc in `done/`, already has a retire issue (open or
closed: a closed one is someone saying no), still has an open issue naming
it by footer or by link, has an open `design -refresh` request, is changed
by an open PR (the move would conflict with it), or has uncommitted edits
in `-dir` (the mirror couldn't fast-forward past the move).
Two marked gate labels refuse too; none files it unlabelled and says to add
one.

## Auditing repository health unattended: `polako health`

`polako health` runs the [`review-health`](../skills/review-health/SKILL.md)
skill the way `polako plan` runs `plan-backlog`: point it at a repository via
`-dir` and it measures that repo's own shape (file and function sizes,
duplicated helpers, abstractions nothing uses). If it has prompts and the
CLI ships `/claude-api prompt-audit`, it audits those too. Findings become
**proposals** under `plan`'s curation gate and sizing contract; the audit's
diff is never applied, and polako's own `CLAUDE.md` block is left out.

If nothing in the repo stops its code growing, one proposal adds a size check
to its own tests. If nothing caps its docs or agent files, another proposes
that. When `-max-issues` cuts a batch, findings that only move text or code are
dropped first, and findings that delete some are filed first.

Each proposal ends with a hidden `polako:finding` line above its footer. It
names the kind of check that found the problem and the file it's about, so
leave it in when you edit the issue.

It reads git history too, since fixes cluster where the tree can't show it.
Before the run, health counts the repo's merged PRs and prints one line: the
share that were fixes, of features fixed within 30 days, and of fixes that
repaired a fix, each with its counts. It hands the run the five files still
in the tree whose PRs were most often fixes, with the fixes behind each, and
the run files one issue per file: the cases those fixes hit and the tests
that would have caught them. The counting is `scripts/quality`'s. Where git
can't tell, the line says why and the run goes on without it: a shallow
clone (`git fetch --unshallow` fixes it), no PR merges (rebase merges leave
none), or no PR titled `fix:` or `feat:`.

On a Go module it traces calls too, since reading code can't show what
nothing calls. Before the run, health installs x/tools `deadcode` at the
version `scripts/check.sh` pins, outside the repo's `go.mod`, and runs it for
linux, darwin and windows, with tests as roots and without. It prints one
line of counts and hands the run two lists: functions nothing reaches, and
functions only tests reach. A function counts only if no platform reaches
it, and only main and `internal/` packages count, since other modules may
call any other package. The run checks each one, then files one
issue per file: delete the code and the tests that only pin it, or move a
real test helper into a `_test.go` file. With no `go.mod` in `-dir`, a tool
that won't install (offline, or Go older than 1.26 with
`GOTOOLCHAIN=local`) or no platform that builds, the line says why and the
run goes on without it. A platform that doesn't build is left out and
named. A repo with no main package gets the first list only.

It remembers what it filed before. Before the run, health reads its earlier
issues from GitHub, up to the newest 500, and hands the run a list of them:
declined, open and built. The run drops a finding that's declined or still
open, and files a built one again only if the problem is back. It matches
findings by that hidden line, followed through file renames, or by title when
an issue has none. One printed line counts them. If GitHub can't be read, the
line says so and the run goes on without the list.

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
| `-dir`, `-claude`, `-permission-mode`, `-stats-repo`, `-dry-run` | | Same meaning as `polako work`'s [flags](reference.md#flags). |
| `-metrics` | `~/.polako/metrics` | Directory for the one `kind:"health"` record the run writes, or `off`. |
| `-run-tag` | *(none)* | Label recorded with the `health` record, so one run can be compared against another. `stats` reads only the word counts of health records; compare them with the `jq` line in [experiments.md](experiments.md#plan-and-health-runs), `"plan"` swapped for `"health"`. |
| `-notify` | *(none)* | Command run when the health run finishes with proposals to curate — the `proposed` event. Checked at preflight like `polako work`'s. |

## Writing a design doc: `polako design`

`polako design -issue N` runs the `design-plan` skill on one design request
and waits for its PR — one new file under `docs/designs/`, or an edit to one
on a refresh — to merge. It is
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
for you: the merge is a human gate. Records `design-run`/`design-issue`; `stats` reads only their word counts.

```bash
polako design -issue 12 -dry-run
polako design "a dating app for horses"   # files the issue, then works it; same as -brief
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `-issue` | *(none)* | The design request: an open issue number. Exactly one of `-issue`, `-brief`, `-refresh` or a bare idea is required. `POLAKO_ISSUE`, `POLAKO_BRIEF` and `POLAKO_REFRESH` are ignored — a request left in a profile would start runs nobody typed. |
| `-brief` | *(none)* | Inline request text in place of `-issue`: files it as a new `design` issue, then writes a design doc from it, e.g. `-brief "a dating app for horses"`. A bare quoted argument means the same. Past ~2000 characters, put it in an issue. A brief that is only a file path is refused, unread, whether or not the file is there: pass its text, `-brief "$(cat <path>)"`. A dry run says what it would file and files nothing. |
| `-refresh` | *(none)* | A draft to redo, `docs/designs/<name>.md`, e.g. one `status` calls stale. Files `design: refresh <name>` — labelled `design`, never `proposed`, with what drifted and a `<!-- polako:refresh=… -->` marker — or reuses the open one, then runs the skill with the path as its second argument, editing the doc in place. A proposed or active doc is refused (edit it by hand, then `polako plan -design <doc>`), and so is a done one (start a new design). A `work` shift that resumes the request passes the path too; only a marker on an issue an `OWNER`, `MEMBER` or `COLLABORATOR` opened counts. |
| `-wait` | `false` | When the run asks a question, wait on the thread for a reply instead of exiting 0. |
| `-model` / `-effort` | `opus` / *(CLI default)* | One design steers every ticket filed from it, so `-model` defaults to a strong tier, as `plan` does. |
| `-skill` | `polako:design-plan` | Slash command the run invokes. |
| `-tools` / `-add-tools` | *(work's allowlist + two reads)* | `work`'s default plus `gh issue list` and `gh search issues`: a design cites the open backlog. |
| `-max-issue-time` | `45m` | As `work`'s. Raise it for a design that measures a lot. |
| `-dry-run` | `false` | Print the invocation `-issue` would get (or the PR it would wait on) and touch nothing. |
| `-dir`, `-claude`, `-branch-prefix`, `-permission-mode`, `-poll`, `-retries`, `-retry-wait`, `-stall`, `-heartbeat`, `-max-cost`, `-notify`, `-remote`, `-run-tag`, `-post-summary`, `-metrics`, `-stats-repo`, `-log`, `-verbose`, `-live`, `-ignore-skew`, `-git-auth` | | Same meaning and default as `polako work`'s [flags](reference.md#flags). |

## Curating what they propose

Every issue `plan` and `health` file carries a `proposed` label, and that
label is the point: `polako work` skips every issue that has one, so nothing a
machine proposed reaches an unattended run until you've looked at it. Each
proposal carries acceptance criteria, pointers into the code, what's out of
scope, and a size (`Estimate: M`). The size is the model's judgement of the
work's shape, not a price; what a run actually costs comes from your own
history, via `polako stats`.

Curation is ordinary GitHub triage, and there are three moves:

- **Approve**: remove the `proposed` label. On a `-label`-gated repository,
  add the gate label in the same command:
  `gh issue edit 27 28 --remove-label proposed --add-label ready`
- **Reject**: close the issue. For one `health` filed, that means never
  again: later runs are told not to propose it. A `work` run that closes one
  because nothing needed changing counts as a no too. Two closes mean
  something else. Closed as a duplicate, it says only that another issue has
  the finding. Closed by a merged PR or a commit, it was built. To take back a
  no, reopen the issue.
- **Rework**: edit the text. A run reads the issue when it picks it up, so
  your edits *are* the spec; there is no further step.

`polako status` lists what's waiting on you, proposals included, so a
forgotten batch surfaces rather than rots.
