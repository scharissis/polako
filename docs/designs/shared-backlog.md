# Shared backlog: each developer's polako claims the issue it works on

Scope: `setup`, `work`, `design`, `status`, `unpark`, a new `docs/teams.md`
· Behavior change: none until a repo turns claims on with `polako setup`;
then polako assigns you to each issue it picks up and skips issues claimed
by someone else. Separately, `status` flags PRs nothing is fixing, and
polako updates a PR that's behind main when the repo requires it.

polako was built for one person. On a shared repo, each developer runs
their own polako, on their own machine, with their own GitHub account.
Today nothing stops two of them picking the same issue. Both pay for a run,
and both push to the same branch.

The fix: a repo turns on claims, once, with `polako setup`. From then on,
polako assigns you to each issue it picks up, and every polako skips issues
claimed by someone else. To hand an issue over, reassign it on GitHub. A
repo that doesn't turn claims on works exactly as today.

This bends one of polako's core rules. polako works one issue at a time, so
each PR starts from the last merge and can't conflict with another. With
claims, it's one issue per person. Three people means three PRs open at
once, and they can conflict. Each conflict costs a fix run. That's what a
team pays for speed. The README and `docs/VISION.md` would say "one issue
at a time per person".

Claims are off until a repo turns them on. That protects solo users; it
doesn't hold teams back. One answer to `setup` turns claims on for the
whole team, and polako points out a team that forgot.

## What exists today

Measured on `main` at `23af1ff`, 2026-12-14.

- **Two shifts can pick the same issue.** `drain.go:shift.pick` takes the
  lowest ready issue. Nothing marks it as taken.
- **The only rule is in CLAUDE.md.** It says to give each shift its own
  `-label`. The user docs never mention it: `grep -rn disjoint docs/
  README.md` finds nothing.
- **A clash wastes runs.** The second run either builds on the first one's
  branch or has its push rejected (`skills/implement-issue/SKILL.md`,
  Phase 1 and Phase 3). Once there's a PR, both shifts try to fix it
  (`pr.go:supervisePR`).
- **An idle shift reruns a teammate's question.**
  `replywait.go:awaitAnswer` reruns any `awaiting-answer` issue it didn't
  flag itself.
- **A teammate's park looks like a manual one.**
  `unpark.go:readParkListItem` only reads park comments from your own
  account. `status` uses the same code.
- **polako never reads assignees.** `backlog.go:issueFields` doesn't ask
  for them, though the same `gh issue list` call can return them. None of
  this repo's 318 issues was ever assigned. On GitHub, only Triage access
  or above can assign, the same as for labels.
- **`setup` already stores a setting in GitHub.** It stamps a marker on the
  gate label's description, and `status` reads it back
  (`labels.go:gateLabelDescription`). A per-repo switch can work the same
  way.
- **`status` reads each PR's state.** It knows when a PR has conflicts,
  failing checks or requested changes (`status.go:readStatusPRs`). It
  leaves those out of "needs you", assuming a running shift will fix them
  (`statusrender.go:needsYouParts`). It reads only the first 8 PRs
  (`status.go:statusPRs`), sized for one PR in flight.
- **polako ignores a PR that's behind main.** A repo can require PRs to be
  up to date before merging. GitHub then reports the PR as `BEHIND`.
  `pr.go` handles conflicts but has no case for this, so the PR waits for
  someone to click "Update branch".

## Six options

| Option | Can two shifts work one issue? | Cost to a solo user | Handing over |
| --- | --- | --- | --- |
| A. One shared polako for the team | No | None | Not needed |
| B. A label per person (today) | Yes, if labels overlap | None | Change labels |
| C. Claim by assigning (chosen) | No | None: off until turned on | Reassign |
| D. Push the branch first | No | None | No way to |
| E. Heartbeat and timeout | No | Constant writes to GitHub | Automatic, on a timer |
| F. A central service | No | A server to run | Through the service |

**A. One shared polako.** The team runs one polako on one machine. This
works today. But the whole team gets one PR at a time. Keep it as an
option in the docs.

**B. A label per person.** This works today too. But someone has to split
the backlog by hand. If someone is away, their issues wait. If two labels
overlap, nothing warns you.

**C. Claim by assigning.** When polako picks up an issue, it assigns you
and adds a `polako` label. Every polako skips issues claimed by someone
else. An issue assigned without the label is being worked by hand, so
polako skips that too. That also keeps polako off issues GitHub's coding
agent has. Only Triage or above can assign or label, so strangers can't
misuse it. To hand over, reassign. If two shifts claim at once, the first
assignment wins. GitHub records which came first.

**D. Push the branch first.** Git can create a branch only if it doesn't
exist yet. That's a real lock. But it doesn't say who holds it. And today,
a branch with no PR means "a run crashed, carry on from here". polako
couldn't tell the two apart.

**E. Heartbeat and timeout.** Each shift tells GitHub "still running"
every few minutes. If it stops, another shift takes over its issues. It
still needs everything C has, plus a timer. And there's no good place to
store it: edited comments keep a public history, new comments email
people, pushes start CI, and commit statuses stop at 1,000. Laptops sleep
every night, so takeovers would too. It can't tell a stopped shift from a
person working by hand. It records when each developer's computer is on.
And since polako never merges, a stopped shift's PR still waits for a
person, who can reassign it.

**F. A central service.** A server hands out issues. That means a database
and a server to run. polako keeps all its state in GitHub, so this doesn't
fit.

**Why C.** It's the only option that needs no server, can't clash, lets
you hand work over, and keeps everything in GitHub. Turning it on is one
answer to `polako setup`.

## The answer in one paragraph

A repo turns claims on once, with `polako setup`, which creates a `polako`
label. From then on, polako assigns you and adds the label when it picks
up an issue. An issue with the label belongs to its assignee's polako. An
issue assigned without it is being worked by hand. Every other polako
skips both. If two claim at once, the first assignment wins. You keep the
claim through questions, parks and PRs, and your own issues come first.
To hand one over, reassign it: the old shift pushes what it has and
stops. If a repo without claims has open polako PRs from another
account, `status` and `setup` suggest turning claims on. Two more changes
help everyone. `status` flags a PR that's been broken for an hour with
nothing pushed. And polako updates a PR that's fallen behind main, when
the repo requires it.

## For one developer

Nothing gets worse:

- Claims are off unless you turn them on. With no `polako` label, polako
  makes the same calls and the same choices as today.
- Two things get better, with or without claims. `status` tells you when a
  PR is broken and nothing is fixing it, say after your shift stopped
  overnight. And polako updates a PR that's behind main, if your repo
  requires that. Today it just waits.
- Why not turn claims on for everyone? A solo user would pay three ways.
  polako would skip any issue you'd assigned to yourself without the
  label. It would put your name and a label on every issue it works. And
  it would refuse a token that can't assign issues, which may include
  GitHub Actions' own. A per-person flag is no better: it fails on the
  one teammate who forgets it. A switch stored in GitHub avoids both.
  It's off on solo repos, and on for every teammate at once.

## What this may read and write

- **Assignees and the `polako` label.** With claims on, polako adds you and
  the label when it picks up an issue. It removes only you, and only when
  it lost a claim race. It never touches anyone else's assignment, and
  never removes the label. Both are orchestration state, like
  `needs-human`. CLAUDE.md gets a rule saying so.
- **One issue at a time.** Still true for each shift. Claims make it true
  for each person too, across machines. CLAUDE.md's "keep the labels
  disjoint" stays, for one person running two shifts: claims can't tell
  your two shifts apart. Claims skip issues. Nothing waits on or blocks
  another run's PR, as today. CLAUDE.md's invariant changes to say this.
- **`setup`.** Its write surface stays labels plus one PR. `-apply` can
  create one more label, `polako`, but only after a yes to "Will several
  people run polako here?". `-yes` alone answers no.
- **A new refusal.** With claims on, a shift whose account can't assign
  issues refuses to start, the way a public repo refuses an unfiltered
  drain. Otherwise it would work issues nobody can see it holds.
- **Updating a branch.** polako may ask GitHub to merge main into its own
  PR's branch, the same as the "Update branch" button. CLAUDE.md already
  lets it update PRs. It still never merges a PR or commits to main.
- **Pushing on hand-over.** When a shift steps back, it pushes its commits
  to the issue's branch. polako already does this when it parks an issue
  for going over budget.
- **Trust.** Only Triage or above can assign or label, so a stranger can't
  claim, route or hand over an issue. A teammate's park comment counts if
  they hold the issue's claim. A stranger's still doesn't.
- **Nothing new leaves your machine.** Your username is already on every
  PR your shift opens. Run data gets one new outcome, `handed_off`, with
  no usernames. The skills don't change.

## How it plays out

- **Turning it on.** Alice runs `polako setup -apply` and answers yes.
  Bob and Carol update polako. Their `polako setup` shows `claims on`, and
  whether their account can assign issues.
- **Two shifts start at once.** Alice's and Bob's shifts both claim #12.
  Alice's assignment came first, so Alice's shift works it. Bob's shift
  removes Bob and takes #14.
- **Handing over.** Alice is away and Alice's PR goes red. An hour later,
  Bob's `status` flags it and shows the command. Bob runs it. If Alice's
  shift is still on, it notices before its next run, pushes and stops.
  Bob's shift waits a minute, then fixes the PR.
- **Routing.** A lead assigns #30 to Carol and adds the `polako` label.
  Carol's shift does it next, before any unassigned issue.
- **Working by hand.** Assign yourself without the label. Every polako,
  yours too, leaves the issue alone. To give it to your polako later, add
  the label.
- **A PR behind main.** The repo requires up-to-date branches. Bob's PR
  merges, and Alice's falls behind. Alice's shift asks GitHub to update
  the branch. CI runs again. No Claude run.

## Drafted tickets

Ordered for shipping. Tickets 1 and 2 help everyone and need no claims.
Tickets 3 to 6 are the claims. Tickets 7 and 8 finish the job. Sizes are
the shape of the work, not money.

### 1. `status` flags a PR nothing is fixing

**Problem.** `status` leaves broken PRs out of "needs you" on purpose,
assuming a running shift will fix them (`statusrender.go:needsYouParts`).
If no shift is running, nobody fixes the PR and nothing says so. A solo
user hits this when a shift stops overnight. A team hits it more.

**Shape.**
- `status` already reads each PR's conflicts, checks, reviews and last
  commit (`status.go:readStatusPRs`). `prView.remediable()` already says
  whether it's broken.
- What's new is when it broke. For a failing check, when it finished: add
  `completedAt` to `checkNode`. For requested changes, when the review was
  posted: `reviewedAt`, already read. For a conflict, GitHub doesn't say
  when it began, so use the PR's last commit. A fresh conflict on a quiet
  PR gets flagged early. It's only a hint.
- Flag a PR that's been broken for over an hour, with nothing pushed since
  it broke, and that isn't parked. An hour is enough because
  `-max-issue-time` (45 minutes by default) covers fix runs too
  (`budget.go`). In that time, a running shift either fixes the PR or
  parks the issue. A shift waiting out a usage limit gets flagged too.
  That's fair: nothing is fixing the PR.
- In "needs you", add a line per flagged PR: "PR #61 has failed checks for
  3h, nothing pushed — `polako work` would fix it". Add `unattended` to
  `-json`. No writes.
- Raise `statusPRs` from 8 to 20. Its comment assumes one PR in flight. A
  team has one per person. The cap still guards a repo full of abandoned
  branches.
- With `-max-issue-time 0`, a running shift could get flagged. That's only
  a wrong hint.

**Done when.** A PR red for 2 hours, with no newer commit, gets the line.
Red for 20 minutes, or with a newer commit, or parked: no line. With 12
open PRs, `status` reads all 12.

Estimate: M

### 2. Update a PR that's behind main

**Problem.** A repo that requires up-to-date branches reports a PR as
`BEHIND` once main moves. `pr.go` has no case for it, so the PR sits there
until someone clicks "Update branch". With several shifts, every merge
leaves the other PRs behind.

**Shape.**
- `pr.go:prStatus`: read `mergeStateStatus`. GitHub reports `BEHIND` only
  when a branch rule requires up-to-date branches, so other repos see no
  change.
- `pr.go:supervisePR`: on `BEHIND`, call `gh api -X PUT
  repos/{owner}/{repo}/pulls/N/update-branch` with the head sha it saw.
  That's GitHub's own "Update branch" button. No Claude run. CI runs
  again, as it would after a click. If main conflicts, GitHub reports a
  conflict instead, and polako's existing conflict fix takes over.
- A refused update, say because the head moved, is logged, and the wait
  goes on. Fix runs already start from the branch's remote tip, so the
  merge commit doesn't trip them.
- `docs/behaviour.md`: one line, cutting one elsewhere to stay under its
  limit.

**Done when.** A fake `gh` reporting `BEHIND` gets one update call, with
the head sha. `CLEAN`, `BLOCKED` and `UNKNOWN` get none. A refusal is
logged and the wait goes on.

Estimate: S

### 3. Turn claims on per repo

**Problem.** Claims change what polako works. A solo repo shouldn't change
at all. A team shouldn't rely on each person remembering a flag.

**Shape.**
- `labels.go`: add a `polako` label, optional like `design`, with a marker
  description, the way `gateLabelDescription` marks the gate label. The
  label existing with that marker is the switch. It lives in GitHub, so
  every teammate's polako reads the same answer.
- `setup.go`: under `-apply`, ask "Will several people run polako here?
  [y/N]". Default no, so `-apply -yes` never turns it on, like the
  scaffold question. Yes creates the label. A `polako` label made some
  other way reads "exists, not marked" and is offered the marker, like
  the gate label.
- `setup`'s report: a `claims` row, off or on. When on, a row saying
  whether this account can assign issues: `viewerPermission` from the `gh
  repo view` call `setup` already makes, Triage or above. And the
  branch-protection advice row suggests "Require branches to be up to
  date", now that ticket 2 keeps PRs current.
- `preflight.go`: `work` and `design` read the switch with one label
  lookup, the call preflight already makes for the gate label. With claims
  on, they read your username once (`unpark.go:ghViewerLogin`). If that
  fails, or your account can't assign issues, they refuse to start and say
  why: run polako under your own account, or delete the label if you work
  alone. `-dry-run` may still look.
- A team that never turned claims on gets told. With claims off,
  `status` asks for `author` and `isCrossRepository` in the PR list it
  already reads. If an open polako PR, from a branch in this repo, has
  another author, it adds a hint: "someone else runs polako here — turn
  on claims with `polako setup -apply`". Telling authors apart needs your
  username, so `status` reads it once, and only when a polako PR is open.
  `setup`'s `claims` row shows the same hint, from the same two reads. A
  solo user never sees it. `work` makes no extra call.
- To turn claims off, `gh label delete polako`. That also takes the label
  off every issue. `docs/setup.md` says so.
- CLAUDE.md: name the new label in `setup`'s invariant.

**Done when.** `setup -apply`, answered `y`, creates the marked label.
`-apply -yes` doesn't. Without the label, a drain makes exactly today's
`gh` calls. With it, an account below Triage is refused at preflight with
that message. With claims off, `status` shows the hint for an open
`issue-N` PR by `alice` when you're `bob`. It shows nothing when the PR is
yours or comes from a fork.

Estimate: M

### 4. Skip issues claimed by someone else

**Problem.** With claims on, polako must leave alone an issue that another
polako or a person is working on.

**Shape.**
- `backlog.go`: with claims on, ask for `assignees` in the issue list. Add
  a `taken` group: issues assigned without the `polako` label, or with the
  label and a claim holder who isn't you. Check it after `design` and
  before `awaiting-answer`, so your idle shift never reruns a teammate's
  question.
- The claim holder is the only assignee. If there are several, it's the
  one GitHub assigned first, read from the issue's events (`gh api
  repos/{owner}/{repo}/issues/N/events`). That read happens only for
  issues with several assignees. Adding a second person never strands an
  issue.
- `drain.go:shift.pick`: with claims on, pick the issues you hold first,
  lowest number first, then unassigned ones. After a restart, you finish
  your own issue before starting a new one, so you still have one in
  flight. It's also how routing works.
- `status`: a `taken` row listing each issue's assignees, and `taken` in
  `-json`. Keep "reply on #N" for taken issues, since anyone can reply.
  Ticket 1's line for a teammate's PR names its holder and the command to
  take it: "PR #61 (alice's #12) has failed checks for 3h, nothing pushed
  — `gh issue edit 12 --remove-assignee alice --add-assignee @me` hands it
  to your shift".
- `dryrun.go`: list the taken issues it skipped.
- CLAUDE.md: amend the one-issue invariant as above. Start
  `docs/teams.md` and add it to the README's docs table.

**Done when.** In a drain test, you're `bob`. With #12 claimed by `alice`,
polako works #14. With #12 claimed by `bob`, it works #12 before an
unassigned #10. With #12 assigned to `bob` and no label, it's skipped.
With `alice` and `bob` both assigned, `alice` first, `bob` skips it.

Depends on 3.

Estimate: M

### 5. Claim an issue when picking it up

**Problem.** Skipping only works if each shift marks what it's working on.

**Shape.**
- New `claim.go`: `claimIssue`, called at the start of
  `issue.go:processIssue` when claims are on. If you hold the claim
  already, do nothing. If nobody is assigned, run `gh issue edit N
  --add-assignee @me --add-label polako`, wait 2 seconds, and read the
  claim back. If someone else was assigned first, remove only yourself and
  return `errClaimLost`. Leave the label: it's theirs now.
- `drain.go`: on `errClaimLost`, log it and pick again at once. The rule
  picks one winner, so there's no need to wait. It isn't a park.
- If the write fails, don't work the issue unclaimed. Wait a `-poll` and
  try again. Three failures in a row stop the shift, like a refused fetch
  does (`drain.go`).
- `design.go`: claim the named issue the same way. Refuse one claimed by
  someone else, and print the command to take it. `-brief` files its
  issue already claimed.
- `docs/security.md`: why claims are safe on a public repo.

**Done when.** If the fake `gh` shows someone assigned first, polako
removes only itself and works the next issue. If it shows only you,
polako works it. A failed write starts no run on that issue. polako never
adds or removes anyone else, and never removes the label.

Depends on 4.

Estimate: M

### 6. Step back when reassigned

**Problem.** After a hand-over, the old shift must stop. Otherwise both
shifts work the same PR.

**Shape.**
- `issue.go:dispatchRun`: it already reads the issue's labels before each
  run. Read the assignees in the same call. If you no longer hold the
  claim, because you were unassigned or the label was removed, return
  `errHandedOff`.
- `pr.go:supervisePR`: while waiting on a PR, also watch the issue. If the
  claim moved, return `errHandedOff` before any fix run starts.
- On `errHandedOff`, push any unpushed commits, the way
  `issue.go:budgetPark` does. Then remove the local worktree and `issue-N`
  branch if they're clean. Otherwise, if the issue comes back, the skill
  builds on the stale local branch (Phase 1 prefers it) and its push
  fails. Say so in the log and the summary. Record the outcome
  `handed_off` in `metrics.go`, and show it in `stats`.
- The new owner waits too. If the issue's branch exists on origin and
  your claim is under a minute old, wait out the minute before the first
  run. The claim's age comes from the issue's events. The wait gives the
  old shift time to push.
- The old shift's `PLAN.md` isn't pushed, so the new run starts from the
  branch and the thread. A run already going when the issue is reassigned
  finishes first. Its push may clash with the new owner's: one wasted run
  at most.
- `docs/teams.md`: how to hand over.

**Done when.** Reassigning #12 before its second run stops that run,
pushes the branch, removes the clean worktree and records `handed_off`.
Reassigning while polako waits on a PR stops any fix from starting. When
the branch exists, the new owner's first run waits for the minute.

Depends on 5.

Estimate: M

### 7. Trust a teammate's park comments

**Problem.** `unpark` and `status` read park comments from your own
account only (`unpark.go:readParkListItem`). A teammate's park looks like
one done by hand, with no reason shown.

**Shape.**
- `unpark.go:readParkListItem`: with claims on, also accept a park comment
  from the issue's claim holder. Only Triage or above can make someone the
  holder, so a stranger's comment still doesn't count.
- `unpark`: for a parked issue claimed by someone else, say so: "claimed
  by alice — alice's shift picks it up once needs-human is off, or
  reassign it".

**Done when.** A park comment from the claim holder shows its reason. One
from anyone else still reads as manual.

Depends on 4.

Estimate: S

### 8. Write the team guide

**Problem.** Running polako as a team means a few choices nobody has
written down. And the rule "one issue at a time" becomes "one per person".

**Shape.** Fill in `docs/teams.md`:
- Turn claims on with `polako setup -apply`. Turn them off with `gh label
  delete polako`.
- Use one GitHub account per person. A shared bot account means one shared
  polako (option A). Say when that's the better choice.
- The rules: assignee plus `polako` label is that person's polako's. An
  assignee alone means by hand. Route an issue by assigning it and adding
  the label. Hand it over by reassigning it.
- Turn on "Require branches to be up to date", or a merge queue. With
  several shifts, two PRs can each pass but break together. Ticket 2 keeps
  PRs current.
- `stats`, logs and spending limits stay on each machine.
- Everyone needs a polako version with claims. An older one won't claim
  or skip.
- One person running two shifts still gives each its own `-label`.

Change the README's "One issue at a time" rule and `docs/VISION.md`'s
"One issue in flight" to say "per person", and link the guide. Link it
from `docs/install.md`'s "Using it on another project" too.

**Done when.** The page is under 200 lines. The README and `VISION.md`
say "per person", and the README and `install.md` link to the page. The
docs line-count test passes.

Depends on 6.

Estimate: S

## Considered and not proposed

- **Watching for a reassignment during a run.** polako would check the
  issue every 15 seconds (`peek.go:issueWatch`) and stop the run. But that
  kills a working run, maybe while it opens its PR. Hand-overs mostly
  happen when the old shift is off, and a live run costs one wasted run at
  most. Revisit if `handed_off` records show hand-overs mid-run.
- **Releasing the claim on a question or park.** Your machine has the plan
  file and any unpushed work. Someone else would start from scratch.
  Reassign when you mean it.
- **A heartbeat, for takeover or to show who's running.** See option E.
  Revisit if teams often reassign because someone's shift is off. The
  `handed_off` records will show how often.
- **Flagging an answered question nobody picked up.** polako can't tell a
  question from its answer when both come from the same account
  (`replywait.go:awaitAnswer`). `status` already shows how long each
  question has been quiet.
- **Trusting a teammate's plan markers on a public repo.** Today `plan`
  asks about them at a terminal and `-yes` skips them. Revisit if teams
  run `plan` on public repos. It would need the collaborators list, which
  may need write access to read.
- **A draft PR as the claim.** polako never reruns the skill once a PR
  exists, so the code would never get written.
- **Team-wide `stats`.** Run data stays on each machine. Copy the files
  into one folder and point `stats -metrics` at it.
- **Locking `plan` and `health`.** Two runs at once can file duplicates.
  But they sit behind `proposed`, where people review them anyway.
- **The skill claiming when run by hand.** It needs a new permission and
  an eval run. Assigning yourself is one click.
- **One account on several machines.** Telling the machines apart would
  put machine names on GitHub. Use one account per person.

## Open questions

Check these before the ticket that needs them:

1. Ticket 1: does GitHub report when each check finished? If not, count
   from the last commit. Some PRs would just be flagged a bit early.
2. Ticket 2: does GitHub report `BEHIND` only under the up-to-date rule?
   And does it report it before a required review is in? If so, update
   only once the PR is approved, so CI doesn't rerun after every merge.
3. Ticket 3: what does an app token, like Actions' `GITHUB_TOKEN`, get
   from `gh api user` and `viewerPermission`? It should be refused
   cleanly.
4. Ticket 4: does the events list keep two same-second assignments in the
   order GitHub applied them?
5. Ticket 5: is 2 seconds long enough to see both shifts' assignments? If
   GitHub can lag longer, wait longer.
6. Ticket 6: does polako's free check (`peek.go`) notice when only the
   assignees change? If not, a waiting shift notices at its next full
   check, within `-poll`.
