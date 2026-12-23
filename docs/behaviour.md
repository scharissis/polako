# How polako works

The [README](../README.md) has the one-page picture. This page is the long
version: what the supervisor does when a run crashes, an issue can't finish,
a PR goes red, or it needs you. [Questions](#questions) come last.

## State lives in GitHub, not on disk

**All state lives in GitHub** — issues, comments, PRs, branches. Kill the
process anywhere, rerun it later, and it re-derives where things stand. If a
PR already exists for `issue-N`, [a fork's aside](security.md#polako-work),
it never re-runs Claude on that issue — it goes straight to waiting. An open
PR goes before a new issue, even a lower-numbered one; `-skip N` passes over
it, and a design request's PR keeps its place by number. Two things are written locally and never read
back by the drain: a line of numbers per run ([Run data](run-data.md) names
its three readers) and a per-shift log of all it narrated ([The shift log](reference.md#the-shift-log--log)).

**Being interrupted is not failing.** Ctrl+C, a service manager stopping the
unit, a shutdown — all take the running `claude` down with the supervisor,
so no orphaned run keeps editing, pushing or opening PRs unsupervised. Every
verb but `stats` then prints one line, like `plan: interrupted — rerun to
resume`, and exits 130, not 1. A laptop that sleeps mid-issue costs the run,
not the issue: `-retries` bounds crashes that got *nothing* done, so real
work already saved resets the count instead of spending it. A `gh` call that
fails before the network's back is retried a few times before it's believed.

**Your checkout stays level with origin and is never written to.** polako
fast-forwards `-dir`'s default branch before each issue and after every
merge — it never pulls, so that branch falls a commit behind on every merge
it only watches, and it's what the skill branches from and a review diffs
against. Left stale, a review folds an already-merged PR into what it's
diffing. It's `--ff-only` and nothing else: a commit of its own, work in the
way, or a checkout on another branch, and polako logs it and leaves the
checkout alone. An origin it can't fetch at all stops the shift, with a
`stopped` notification, rather than pay for a run on a base of unknown age
that couldn't push anyway — nothing is parked. Refused credentials are often
a blip: no run starts, polako waits a `-poll` and retries the pickup, and
only three in a row stop the shift. An open PR is still waited on.

**A locked SSH key can't stop a shift.** Nobody is there to unlock an agent
or touch a key, so when `origin` is SSH a shift's git signs in with gh's
token over HTTPS instead: polako's own fetches and pushes, and every run's
git. It's set in the shift's environment (`GIT_CONFIG_*`, git 2.31 or
later), never in your git config. The token needs the `repo` and `workflow`
scopes. gh adds `workflow` only if you picked HTTPS at `gh auth login`, so
run `gh auth refresh -h github.com -s workflow` once; until then the shift
keeps the key and says why. See [`-git-auth`](reference.md#flags). A
signing key behind the same agent still stops a commit.

**A finished issue's worktree and branch get reclaimed, not left to pile
up.** At shift start — catching PRs merged by hand between shifts — and
after each merge it observes, polako runs the same sweep
[`polako tidy`](reference.md#reclaiming-finished-issues-polako-tidy) does:
for every `issue-N` branch it can prove finished — closed, or merged with a
clean worktree and nothing unpushed — it removes the worktree and deletes
the local branch, touching nothing on GitHub, and the shift log says which:
`reclaimed 1 finished issue: issue-7 (worktree removed, local branch
deleted)`. A tip that is exactly its merged PR's head skips the ancestor
check, so a squash merge or a stale mirror still reclaims.
A sweep that can't run at all, and the newly merged worktree failing to
reclaim (usually uncommitted work), are both named in the shift log;
neither ends a shift, since a tidy-up must not take a backlog down. A
put-down issue's worktree stays put (see `-strict-order` below).

`implement-issue` puts that worktree at `.worktrees/issue-N`, inside the
main checkout — gitignored rather than merely untracked, so **`git clean
-xfd` there deletes it and every in-flight issue's uncommitted work along
with it**, worktree admin records included.

## When an issue can't be finished

It gets parked, and the shift moves on. What parks, what the summary says,
and how to put one back: [parks.md](parks.md).

## The `proposed` and container gates

**A `proposed` issue is one nobody has approved yet, and it's never
worked.** The label gates issues a machine proposed rather than a person:
polako counts them on startup and leaves them alone until you remove it.
Approving is ordinary GitHub triage — `gh issue edit 12 14 19 --remove-label
proposed` approves three at once; rejecting is closing the issue; reworking
is editing its text, read fresh at dispatch time. Exclusion beats
inclusion, so an issue carrying both the `-label` gate label *and*
`proposed` stays out:

```
Ignoring 3 proposed issue(s) awaiting curation — remove the proposed label to queue them
```

**An issue with sub-issues is a container, and containers are never
worked** — whatever their labels, which also protects hand-made epics. This
is structural, read off GitHub's sub-issue rollup, not a label. A `gh` too
old to report it (before 2.94.0) treats containers as ordinary work after one
warning; the `proposed` exclusion is label-only and never depends on it. So is `design`'s:
a design request wants a design doc, not code, so `work` skips it and `status` lists it.

**A container whose sub-issues have all closed gets closed by the drain
that notices**, with a comment first saying why:

```
  epic    #113: all 6 sub-issues closed — closed it
```

The machine isn't judging whether the work is done — the children did, by
closing — reading "every child closed" as "the epic is finished," a
misread a reopen undoes in one click. The comment posts first and carries
a retry marker, and names how many children closed, not which, to save a
`gh` call. A failed comment is a warning and the close doesn't happen; a
failed close is a warning the next shift retries. Neither parks anything or
is fatal. Detection costs nothing extra: it's sourced from the queue
listing the drain already re-reads every pass, so merging an epic's last
child mid-shift is enough — no separate `gh` call. Scoped like the rest of
the queue: a container outside `-label` is never listed, so it's neither
commented on nor closed.

**A container a human has held is left alone.** `needs-human` or
`proposed` on it means hands off, and the exit summary keeps naming it as
yours to close:

```
  epic    #113: all 6 sub-issues closed — close it when the design is satisfied
```

No new flag needed: `needs-human` already means "hold this" everywhere
else. `polako status` names a held finished container in its `needs you`
line for the same reason.

**A finished design doc gets an issue to move it to `done/`.** A shift
checks at its start, after each issue it finishes, and after it closes an
epic. A doc still in `docs/designs/` is finished when every issue whose
plan footer names it is closed, the rule `status` uses. Then it files
`docs: move docs/designs/foo.md to done/ — every issue it proposed is
closed`, ready, not `proposed`, with the shift's `-label` if it has one:
this shift or the next works it, and you merge the PR. Any retire issue
for a doc, open or closed, stops another, so closing one unmerged is how
you say no. Only footers on issues an `OWNER`, `MEMBER` or `COLLABORATOR`
opened count. It waits while an open PR or an uncommitted edit in `-dir`
touches the doc. Best-effort: a failed search, PR list or create is a warning. The
exit summary names it, under the epic that triggered it if one did:

    epic    #113: all 6 sub-issues closed — closed it
      retire  #114: docs/designs/foo.md — every issue it proposed is closed

**A ready issue with an open `blockedBy` dependency is put down for this
pass**, flagged by the same listing call that flags a container. Nothing is
written anywhere — the next listing that finds the blocker closed hands the
issue back to ready. The shift log names it once per pass; the terminal
only does when nothing else is left to work:

```
Nothing left to work — held back: #171 (behind #170)
```

That ends the shift as stuck, not cleared, and notifies the same way a
park does: every blocker it names is parked, proposed, a design request,
someone else's or outside `-label`, so a human has to move it.

A blocker outside `-label`'s scope still blocks while open, and two issues
blocking each other are both put down without a hang. This holds when
GitHub's own `blockedBy` state comes back; a `gh` too old for it falls back
to checking the same listing, which misses an out-of-`-label` blocker — the
one gap that leaves open, sharing the sub-issue rollup's one warning rather
than a second. A container, `needs-human`, `proposed` or `awaiting-answer`
classification always wins over a blocker; `awaiting-answer` keeps its own
poll running regardless of an unrelated dependency merging, and
`-strict-order` doesn't fold a held-back issue into the queue the way it
does an awaiting-answer one.

## `plan` and `health`: proposing work, never doing it

`polako plan` and `polako health` fill the same backlog `work` drains —
`plan` from a design doc (a vision doc counts), `health` from the
repository's own shape and prompts. Both create issues behind the `proposed`
label above and do nothing else: no commits, no pushes, no PRs, no edits to threads that already exist.
The whole write surface is `gh issue create` plus a scratch body file the run
deletes — a fully subverted run's blast radius is spam behind a label.

The gate doesn't depend on the model remembering it. A shared label pass
(`labelpass.go`) runs after every `plan` or `health` run — however it
ended: normal, capped at `-max-issues`, crashed, or Ctrl+C'd — and forces
every issue that run created to carry *exactly* the `proposed` label,
stripping anything else and adding it if the run forgot. The cap counts a
`gh issue create` once it actually finishes, not once the run dispatches it,
so a cap of N always leaves N issues for this pass to find, never N-1. A
failure to label is reported loudly, never swallowed.

See [`polako
plan`](planning.md#planning-a-backlog-unattended-polako-plan) and
[`polako
health`](planning.md#auditing-repository-health-unattended-polako-health)
for the flags each takes.

## `design`: one request to a design doc

`polako design -issue N` is `work`'s per-issue path on one issue you name,
running the `design-plan` skill instead of `implement-issue`: same restart
safety, same parks, same PR supervision, same worktree sweep. What it
delivers is one design doc under `docs/designs/` behind a PR. `-brief "text"`
files the request issue first. No queue, so no `-label` gate: naming the issue is the opt-in.

**A question ends the run, exit 0, flag up.** The skill asks on the issue
thread and labels it `awaiting-answer`, the way a `work` run does; the
process then stops and says what to do:

```
issue #12 is waiting on your answer — reply on the thread; the next polako work shift picks it up, or rerun polako design -issue 12
```

There is nothing else to advance to, so it exits rather than puts the
issue down. Reply and the next `work` shift resumes it as a design run: a
shift resumes any design a run started (asked on, or with a PR), never a
fresh one, gated or not. `-wait` polls the thread for a reply instead.

**The PR review is the design conversation.** The document lands as a PR,
so a "requested changes" review is a remediation run, the same repair loop
`work` gives a red PR: the run answers on the PR thread and pushes a revised
document. The issue thread is for the run's questions; the PR is where the
design gets argued and, when it's merged, decided.

**After the merge, `status` lists the document as `draft`**, since no issue
names it yet. The run prints the hand-off — `polako plan -design <doc>`
files its tickets — and never runs it: the merge is a human gate, and a
merge that triggered a proposal run would be state the binary watches for.
A `design` issue nobody has run yet stays out of `work`'s queue for
good; `status` names the command that starts it.

## Questions on the thread

**A run that has to ask something labels the issue `awaiting-answer`**,
and the supervisor keys off the label rather than the thread getting
busier — plenty of comments on an issue aren't answers: CI, a linked-PR
notice, a bot, a passer-by. The label is also the only sign on GitHub that
an issue is waiting on *you*; reply and the next check picks it up. polako
declares the label on startup if the repo lacks it. The run that folds
your answer in removes it — or the park does, if the issue is handed back
first, since a parked issue waits on a decision rather than a reply.

**Ending that wait is the same judgement, made again.** A wait ends on a
comment from a *person* after the question was flagged. GitHub Apps —
Actions, a CI reporter, a stale-bot nudge — are read and skipped, and the
log says so:

```
Issue #16 still awaiting a reply (2 new comment(s), none of them from a person)
```

Comments from the account polako authenticates as are *not* skipped, since
on most setups that account is yours. Nothing polako writes can end a wait
anyway: it only posts the question, a park notice, or a closing comment.

**A question doesn't hold up the queue.** A flagged issue is put down and
the next one worked, the way a park advances past an unimplementable
issue. It's picked back up when the reply lands and nothing else is left
to work, or straight away once you remove the label. Only one issue is
ever *in flight* — not that they run in strict numeric order.

One thing does weaken, which is why `-strict-order` exists. A put-down
issue keeps the worktree and branch its first run created, so work resumes
from that original base, not from merges landed while it waited. A textual
clash shows up as a `CONFLICTING` PR and rebases automatically; a semantic
one — a helper renamed by a merge in between — doesn't, and lands as a PR
that passes its own tests and breaks the default branch.

Pass `-strict-order` for the old behaviour: the queue stays strictly
ascending, an awaiting-answer issue blocks everything behind it, and nothing
merges under a waiting branch. A shift that ends with one waiting says so:

```
Shift over: 3 issues resolved, $12.86 spent, 4h2m of wall clock
  First try  2 of 3 merged with no fix run
  Time       1h24m working, 2h31m with a PR open (longest: #15, 1h40m)
✓ #14 Retry webhook sends on 5xx — merged ($4.90)
✓ #15 Add a dark theme toggle — merged ($6.12)
→ #16 Cache the rate-limit lookup — waiting on your answer ($0.64)
✓ #17 Fix the login redirect loop — merged ($1.20)
Your turn
→ Reply on #16: https://github.com/you/your-repo/issues/16
```

One caveat: a restarted shift can't tell whether a reply arrived while it was
down. It spends one run per flagged issue finding out: the skill re-reads the
thread and stops again without re-asking if the answer isn't there yet.

## Keeping an open PR green

**An open PR that goes red is repaired, not only watched.** Each poll
reads the PR's check rollup, reviews, and mergeability. A conflict gets a
rebase; a failing check gets a run that reads the failing job logs, fixes
the cause, runs the suite locally, and pushes. All three are bounded by
`-retries`; none may merge, open a second PR, or rerun its workflow. A PR
merely `BEHIND` a repo that requires up-to-date branches gets GitHub's own
"Update branch", no run — once approved, if the repo requires a review.

Two rules stop a treadmill: nothing is dispatched while a check is running,
since half a suite wastes the run; and a run that doesn't move the branch has
said all it's going to, so the issue parks. Only conclusions a branch change
could fix count as failures — `NEUTRAL` and `SKIPPED` are green, and a check
stopped on a person (`CANCELLED`, or a deployment gate at `ACTION_REQUIRED`
or `WAITING`) reports as `needs a human` instead, so a real failure beside it
is still seen. A required check that hasn't reported isn't green either: the
wait names it, and 10 still minutes later suggests a new commit.

**A check that never started isn't a broken branch.** A job GitHub finds no
machine for ends `CANCELLED`, or `FAILURE` under a billing limit, and gets no
fix run; a real failure beside it does. On its own PR, if no other check is
bad, polako asks GitHub to start that workflow run again, up to three times by
GitHub's own count, so a restart carries on. Out of tries, not allowed to, on
a job someone cancelled, or on a Dependabot PR, it gives you
`gh run rerun <run> --failed`; `gh run view <run> --web` shows why.

**Requesting changes on the PR is an instruction, not a dead end** — from
the repo's owner, an org member or a collaborator. The next poll sends a run
that reads what they wrote, line comments too, makes the changes, gets the
suite green and pushes: a re-review is yours, and the run may not dismiss,
resolve or merge it. Anyone else's request shows in `status`, not acted on.

Whether a review's answered is read off GitHub, not remembered: it counts as
outstanding until the branch carries a newer commit, or the PR's author has
since posted shots of the current head. A rebase gives every commit a fresh
date, so it reads as an answer — deliberate, since the review then points at a
diff that's gone — and the PR comes back to you for a fresh look. A run that
finishes without moving the branch or posting shots parks. No branch-protection
review rule is needed: it reads the reviews, not GitHub's `reviewDecision`.

**So is a `/polako` comment** — GitHub won't let you request changes on a
PR your own token opened. A top-level comment whose first word is `/polako`,
from the same three, gets one run for every such comment waiting, oldest
first: it pushes a change or answers in a comment, and `status` says
`comment waiting` until then. One that lands mid-run is skipped for the shift.
A finished run puts a 👀 on each comment, and a 👀 from the PR's author or the
shift's account marks it handled for every later shift — answering one by
hand, add it yourself. A run that does neither failed: `-retries` of those park
as `comment_remediation`. Line comments and "Comment" reviews don't count.

**`-poll` is the full-check interval, with a free check in between.** Every
15s a wait on a PR or a reply asks GitHub whether it changed; unchanged is a
304, which costs no rate limit. A change runs the full check at once, so a
merge or a reply shows in seconds. Red checks don't reliably change the PR, so
they still wait for `-poll`. Every full check goes in the shift log; the
terminal hears it when the PR's state changed, or every 30 minutes if not, and
not at all under the [live footer](getting-started.md#the-live-footer).

## Which model and effort a run gets

Every run is one `claude -p` process; its model and effort decide most of
what it costs. Both resolve once per pickup, fixed for every run on that issue
in that leg; a resume keeps them. Preflight names any exported override:
`CLAUDE_CODE_EFFORT_LEVEL` beats every effort, so a flag it contradicts is
refused; `ANTHROPIC_MODEL` moves only inherited runs; and
`ANTHROPIC_DEFAULT_OPUS_MODEL` remaps `opus` itself, `-model opus` included.

Six levels can set them, most specific first:

| Level | Where it lives | Who sets it | May it make a run dearer? |
| --- | --- | --- | --- |
| 1. Ticket | `model:<value>` / `effort:<level>` labels on the issue | A maintainer, at curation | Yes |
| 2. Epic | The same labels on the parent issue, taken by a child without its own | A maintainer | Yes |
| 3. Size | `-model-by-size` / `-effort-by-size` cells, keyed off the issue body's `Estimate:` line — implementation runs only | The operator | Yes |
| 4. Run reason | `-remediation-model` / `-remediation-effort`, for the rebase, red-check, review and `/polako` runs against an open PR | The operator | Yes |
| 5. Command | `-model` / `-effort` on `work`, `plan`, `health` | The operator | Yes |
| 6. Inherit | Nothing passed — the CLI resolves it from Claude Code settings, the repo's `.claude/settings.json`, the account tier | — | — |

Size and run reason never compete — an implementation run can hit a size
cell, a remediation run can hit the run-reason cell, never both — so despite
size's row sitting above run reason here, both outrank level 5, the
command flags they're a size- or reason-keyed override of. The body only
picks *which* cell applies; the cell's value is still the operator's own,
same trust level as every other flag. The intended use is `-model` naming
the dear default and the cells naming cheaper tiers, so issue text can only
route a run cheaper — but the binary can't enforce that itself, since model
strings have no order, so keeping the cells cheap is on the operator.

The last column is the rule: **labels and flags may make a run dearer; issue
text never may.** A label needs triage rights and a flag needs the operator's
shell, but a body or comment is anyone's to write on a public repo — so "run
this on the most expensive model at `max`" is not a thing issue text gets to
ask for.

When nobody chooses, the defaults are:

| Run | Model | Effort |
| --- | --- | --- |
| `work`, implementation runs | inherit | inherit |
| `work`, remediation runs | inherit — until a ledger row says otherwise | inherit — until a ledger row says otherwise |
| `plan`, `health` | `opus` | inherit |

`opus` on `plan` and `health` is the strong default; `best` is the strongest tier, and
[experiments.md](experiments.md)'s `plan-best` row says if it pays. The rest inherits, so
it moves with the account tier and with Claude Code's releases — no pinned id to go stale.

A dispatch logs one line, and only when something other than inherit resolved:

```
issue #42: model sonnet (label), effort medium (epic)
```

The word in parentheses is the level that won — `label`, `epic`, `size`, `remediation`, `flag`.
The session line then says `inherited` or `asked for <value>`, and warns once if an asked-for
`opus`, `sonnet`, `haiku` or `fable` ran as another tier. Each PR's body gets a `## Ran on` section,
a `- <provider> · <model> · effort <level> (<runs>)` bullet per mix, above `Closes #N` and the attribution. A PR worth more than a skim also gets a [Look closely](getting-started.md#look-closely) box at the top.

**Two label families let a maintainer steer one issue's run.** `model:<value>`
— `model:opus`, `model:sonnet`, `model:haiku`, `model:best`, `model:default`,
or `model:<full id>` — and `effort:<level>`, one of `low`, `medium`, `high`,
`xhigh`, `max`. They are read once when the issue is picked up and beat the
`-model` / `-effort` flags: a maintainer who knows one issue is subtle, or
trivial, outranks the shift default. `model:default` is the explicit "use the
account's own default here" — it passes no `--model` even when the flag is set.

**An epic's labels reach its children.** A child issue that carries no label
of a family takes its parent epic's — so `model:sonnet` on the epic runs all
ten children on sonnet, and its record names the source `epic`. The two
families resolve on their own: a child with `effort:high` and no model label
still takes the epic's model. A child overrides with its own label, or with
`model:default` to escape the epic and use the account default. One hop only,
no grandparents.

polako never creates these labels, except `setup -apply -policy-labels`:
applying one for the first time otherwise creates it in the same GitHub gesture,
and only someone with triage rights can. The prefix matches case-insensitively.
Two of one family, or a typo like `effort:medim`, warns rather than guesses. A
label that fails to read falls through too — it is a preference, not a gate.

## Account-level stops

**Refused credentials stop the shift immediately.** A resume can't mint a
new token, so retrying would only spend `-retries` × several minutes
reaching the same 401 as a crash. Instead the run ends the shift with the
fix in the last line: check `claude auth status`, then `claude auth login`
— or `claude setup-token` on an unattended host. State lives in GitHub, so
starting `polako work` again once the token works picks up exactly where
it stopped.

**A session limit is waited out, not retried against.** Once the plan's
limit cuts a run off, the CLI refuses every run after it the same way, in
seconds. Retrying against that wall used to burn a healthy issue's whole
resume allowance and park it. Instead the supervisor tells the refusal from
a crash, sleeps until the limit resets, and resumes the same session. It
knows a refusal by any of three signs: the CLI's `rate_limit_event`, the
`rate_limit` error on the run's last message, or the refusal's own words
("You've hit your 5-hour limit"). It reads the reset from the event's
timestamp, else from the words ("resets 8:10pm", "resets Dec 23, 6pm"),
else from whichever `/usage` pool is full. With none of those it tries once
per `-poll`. A PR fix run the limit refuses gets its attempt back and runs
again after the reset. None of this spends `-retries`, the resume ceiling
or a fix run's attempts: those bound evidence about the issue, and a limit
is a fact about the account. Ctrl+C during the wait is safe — rerunning
after the reset picks the issue back up.

**`-max-session-usage` and `-max-week-usage` are the fence in front of
that wall.** The refusal above stops a run mid-issue once the account is
already over; these act between issues, once the plan's own `/usage`
reports either pool at or over the percentage you set. Off by default,
checked where `-max-session-cost` is, and never a park — nothing's wrong
with the issue. Like the wall, the drain waits the tripped pool's reset
out and carries on rather than ending the shift; a weekly pool's reset can
be days away, and Ctrl+C stays safe throughout. A probe that can't
answer — an old CLI with no `/usage`, no subscription, an unparseable
reply — trips nothing: it logs once and carries on as if neither flag were
set, for that pass.

## A visual change shows itself

**A PR for a visual change carries a screenshot, not only a claim.** Once a
run's diff touches browser-rendered files and a script serves them, it
shoots up to four routes from the repo's routing code, before the first
edit and at the end, pushes them to `polako-evidence` on your origin, and
embeds a before/after pair per route in the PR body. Focus and hover
states get shot too; a click-only state is shot as the page loads, and the
PR names it. A route with no shot gets a `## Verification` line, never a
park. A review can ask for shots too; the review run posts them in a PR
comment. `-visual-evidence=false` on `work` turns it all off.

## Human touchpoints

Two, on purpose, both on GitHub:

1. Answering clarification questions the skill posts on an issue thread.
2. Merging the PR. polako never merges its own, only green minor and patch
   Dependabot PRs, if you [turn that on](setup.md#dependabot-the-two-switches).

Neither is on a clock. A question is set aside like a parked issue and the
queue moves on; an open PR is waited on before the next issue is picked up.

## Questions

**Can I use the skill without the binary?** Yes. Run
`/polako:implement-issue 48` in Claude Code and it takes that one issue to a
PR. The binary exists to run it over a whole backlog while you are asleep.

**Does it work with my language?** Yes — `-dir` points anywhere. The one
thing worth tuning per project is the tool allowlist, so a build command it
needs never stops on a permission prompt.

**How is this different from a hosted coding agent?** Those run on someone
else's machine and keep their own state. polako runs on yours, under the
Claude Code login you already have, and keeps every piece of orchestration
state in GitHub itself. There is no database and no dashboard: kill it
whenever, restart whenever, and read the whole picture off the issue
tracker.
