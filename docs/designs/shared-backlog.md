# Shared backlog: each developer's polako claims the issue it works on

Scope: `work`, `design`, `status`, `unpark`, `plan`, a new `docs/teams.md`
· Behavior change: polako assigns you to each issue it picks up, and skips
issues assigned to someone else; `-claim=false` turns this off

polako was built for one person. On a shared repo, each developer runs
their own polako, on their own machine, with their own GitHub account.
Today nothing stops two of them picking the same issue. Both pay for a run,
and both push to the same branch.

The fix is simple. When polako picks up an issue, it assigns the issue to
you. Every polako skips issues assigned to someone else. To hand an issue
over, reassign it on GitHub.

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
- **On a public repo, `plan` doesn't trust a teammate's issues.**
  `reconcile.go` only trusts item markers on your own issues, or on ones
  with the gate label. Under `-yes` it skips the rest
  (`docs/reconcile.md`).
- **polako never reads assignees.** `backlog.go:issueFields` doesn't ask
  for them, though the same `gh issue list` call can return them. None of
  this repo's 318 issues was ever assigned.
- **Only Triage access or above can assign issues.** That's GitHub's role
  table, and it's the same rule as for adding labels.
- **`status` already reads each PR's state.** It knows when a PR has
  conflicts, failing checks or requested changes
  (`status.go:readStatusPRs`). It leaves those out of "needs you",
  assuming a running shift will fix them (`statusrender.go:needsYouParts`).

## Six options

| Option | Can two shifts work one issue? | Cost to a solo user | Handing over |
| --- | --- | --- | --- |
| A. One shared polako for the team | No | None | Not needed |
| B. A label per person (today) | Yes, if labels overlap | None | Change labels |
| C. Assign the issue (chosen) | No | Your name in Assignees | Reassign |
| D. Push the branch first | No | None | No way to |
| E. Heartbeat and timeout | No | Constant writes to GitHub | Automatic, on a timer |
| F. A central service | No | A server to run | Through the service |

**A. One shared polako.** The team runs one polako on one machine. This
works today. But the whole team gets one PR at a time. Keep it as an
option in the docs.

**B. A label per person.** This works today too. But someone has to split
the backlog by hand. If someone is away, their issues wait. If two labels
overlap, nothing warns you.

**C. Assign the issue.** polako assigns the issue to you when it picks it
up. Then it checks it's the only assignee. Every polako skips issues
assigned to someone else. This also keeps polako off issues a person or
GitHub's coding agent is working on. Only Triage or above can assign, so
strangers can't misuse it. To hand over, reassign. Two shifts could assign
in the same second. A shift that sees another name steps back. If both
do, each waits a random few seconds and tries again.

**D. Push the branch first.** Git can create a branch only if it doesn't
exist yet. That's a real lock. But it doesn't say who holds it. And today,
a branch with no PR means "a run crashed, carry on from here". polako
couldn't tell the two apart.

**E. Heartbeat and timeout.** Each shift tells GitHub "still running"
every few minutes. If it stops, another shift takes over its issues. An
earlier design rejected a local lock file, not this, so it deserves a
look. But it still needs everything C has, plus a timer. And:

- There's no good place to store it. Edited comments keep a history anyone
  can read. New comments email people. Branch pushes start CI. Commit
  statuses stop at 1,000.
- Laptops sleep every night, so takeovers would happen every night.
- It can't tell a stopped shift from a person working by hand.
- It records when each developer's computer is on.
- polako never merges. A stopped shift's PR still waits for a person to
  review it, and that person can reassign it.

**F. A central service.** A server hands out issues. That means a database
and a server to run. polako keeps all its state in GitHub, so this doesn't
fit.

**Why C.** It's the only option that needs no setup, can't clash, lets you
hand work over, and keeps everything in GitHub. Its one weak spot, two
shifts in the same second, costs a few seconds.

## The answer in one paragraph

When polako picks up an issue, it assigns it to you. Then it checks it's
the only assignee. If not, it removes itself and picks again. Every polako
skips issues assigned to someone else. You stay assigned through
questions, parks and merges, and only a person changes it. To hand an
issue over, reassign it. The old shift notices, stops, and pushes what it
has. Your polako works your own issues first. `status` warns about a PR
that's been broken for an hour with nothing pushed, and shows the command
to take it over. `unpark`, `status` and `plan` trust teammates' polako
comments. `-claim=false` turns all of this off.

## For one developer

Nothing gets worse:

- You see your own name in Assignees on the issues polako picks up. That's
  the only visible change.
- Each pickup costs one extra write, one read and a 2-second wait. Runs
  take minutes.
- On this repo, where no issue was ever assigned, polako would make the
  same choices as today.
- Two things get better. polako leaves alone issues someone else is
  assigned. And `status` tells you when a PR is broken and no polako is
  fixing it.
- It's on by default, because a safety check that's off by default doesn't
  help. The teammate who forgets the flag is the one who clashes.
  `-claim=false` gives you today's behaviour exactly. If your token can't
  assign issues, polako warns once and carries on as today.

## What this may read and write

- **Assignees.** polako adds you when it picks up an issue. It removes you
  only if it lost a same-second race. It never touches anyone else's
  assignment. CLAUDE.md gets a new rule saying so. Its rule "keep the
  labels disjoint" becomes "one GitHub account per shift".
- **One issue at a time.** Still true for each shift. With three shifts,
  three issues are in progress. CLAUDE.md already allows this.
- **Pushing on hand-over.** When a shift steps back, it pushes its commits
  to the issue's branch. polako already does this when it parks an issue
  for going over budget.
- **Trust.** Only Triage or above can assign, the same as for labels. A
  teammate's comments count if they have Triage or above. A stranger's
  still don't.
- **What leaves your machine.** Nothing new. Your username is already on
  every PR your shift opens.
- **Run data.** One new outcome, `handed_off`. No usernames.
- **Skills.** No change. The binary does the claiming.

## How it plays out

- **Two shifts start at once.** Alice and Bob both pick #12. Alice sees
  only her name and works it. Bob sees both names, removes his, and takes
  #14.
- **A question.** Alice's run asks a question on #12. Bob's shift leaves
  it alone. Anyone can answer. Alice's shift picks it up again.
- **Handing over.** Alice is away and her PR goes red. An hour later,
  Bob's `status` says nobody is fixing it and shows the command. Bob runs
  it, and his shift fixes the PR.
- **Routing.** A lead assigns #30 to Carol. Carol's shift does it next.
- **Working by hand.** If someone else is assigned, every polako leaves the
  issue alone. Your own name means "my polako's". To keep your own polako
  off an issue, use `-skip` or `needs-human`, as today.

## Drafted tickets

Ordered by dependency. Sizes are the shape of the work, not money.

### 1. Skip issues someone else is assigned

**Problem.** polako will work an issue that a teammate, their polako or
GitHub's coding agent already has.

**Shape.**
- `backlog.go`: ask for `assignees` in the issue list. Add a `taken`
  group: issues assigned to anyone but you, or to you and others. Check it
  after `design` and before `awaiting-answer`.
- `flags.go`: add `-claim`, on by default, for `work` and `design`. When
  it's off, polako asks for nothing new and behaves as today.
- `preflight.go`: read your username once per shift with
  `unpark.go:ghViewerLogin`. If that fails, warn and turn `-claim` off.
- `status`: add a `taken` row listing each issue's assignees, and a
  `taken` field in `-json`. Keep "reply on #N" in "needs you" for taken
  issues, since anyone can reply.
- `dryrun.go`: list the taken issues it skipped.
- Docs: start `docs/teams.md` and add it to the README's docs table. Add
  `-claim` to `docs/reference.md`, cutting a line elsewhere to stay under
  its limit.

**Done when.** In a drain test, with #12 assigned to `alice` and you as
`bob`, polako works #14. With only `bob` assigned, it works #12. With
both, neither. With `-claim=false`, polako makes the same `gh` calls as
today. `status` prints `taken  1 issue — #12 (alice)`.

Estimate: M

### 2. Claim an issue when picking it up

**Problem.** Skipping only works if each shift marks what it's working on.

**Shape.**
- New `claim.go`: `claimIssue`, called at the start of
  `issue.go:processIssue`. If you're already the only assignee, do
  nothing. If nobody is assigned, run `gh issue edit N --add-assignee
  @me`, wait 2 seconds, and read the assignees back. If you're alone,
  carry on. If not, remove yourself and return `errClaimLost`.
- `drain.go`: on `errClaimLost`, log it, wait 1 to 10 seconds at random,
  and pick again. It isn't a park.
- If GitHub refuses the assignment (an app token, say), warn once and turn
  claiming off for the shift.
- `design.go`: refuse an issue assigned to someone else, and say how to
  take it. Create `-brief` issues with `--assignee @me`.
- Update the CLAUDE.md rules as above. Explain in `docs/security.md` why
  assigning is safe on a public repo. Explain the race in
  `docs/teams.md`.

**Done when.** If the fake `gh` shows another name after assigning,
polako removes only itself and works the next issue. If it shows only
you, polako works it. An app-token refusal gives one warning, and the
shift carries on. polako never adds or removes anyone else.

Depends on 1.

Estimate: M

### 3. Step back when reassigned between runs

**Problem.** If an issue is reassigned, the old shift should stop.
Otherwise both shifts work on the same PR.

**Shape.**
- `issue.go:dispatchRun`: it already reads the issue's labels before each
  run. Read the assignees in the same call. If you're not the only one,
  return `errHandedOff`.
- `pr.go:supervisePR`: while waiting on a PR, also watch the issue. If
  it's reassigned, return `errHandedOff` before starting any fix.
- On `errHandedOff`, push any unpushed commits, the way
  `issue.go:budgetPark` does. Say so in the log and the summary. Record
  the outcome `handed_off` in `metrics.go`, and show it in `stats`.
- `docs/teams.md`: how to hand over.

**Done when.** Reassigning #12 before its second run stops that run,
pushes the branch and records `handed_off`. Reassigning while polako
waits on a PR stops any fix from starting.

Depends on 2.

Estimate: M

### 4. Notice a reassignment during a run

**Problem.** A run can take 45 minutes. In that time, the new owner's
shift could start its own run.

**Shape.** `claude.go:armWatchdogs` already watches each run for stalls
and time limits. Add one more check. Look at the issue every few seconds,
with the free check polako already uses (`peek.go:issueWatch`). If the
issue is reassigned, stop the run the way a stall does, and return
`errHandedOff`. It's off when `-claim=false`.

**Done when.** A fake run stops soon after its issue is reassigned, and
is recorded as `handed_off`, not a crash. Without a reassignment, nothing
changes and polako makes no extra full requests.

Depends on 3.

Estimate: M

### 5. Work your own issues first

**Problem.** After a restart, polako may start a new, lower-numbered
issue while its own PR waits unwatched. Also, assigning someone an issue
doesn't move it up their queue.

**Shape.** `drain.go:shift.pick`: pick your own ready issues first, lowest
number first, then unassigned ones. `-strict-order` keeps plain number
order. Update the README's "lowest open issue" line, and the paragraph in
`docs/behaviour.md` that says one issue is in flight, keeping both the
same length. Explain routing in `docs/teams.md`.

**Done when.** With #20 assigned to you and #15 unassigned, polako picks
#20 first, or #15 under `-strict-order`. The docs line-count test passes.

Depends on 2.

Estimate: S

### 6. Trust a teammate's park comments and plan markers

**Problem.** `unpark` and `status` show a teammate's park as if it was
done by hand. On a public repo, `plan` doesn't trust a teammate's issues,
and under `-yes` it skips them.

**Shape.**
- `backlog.go:issueComment`: read `author_association`, which GitHub
  already sends. `unpark.go:readParkListItem` accepts park comments from
  you, or from anyone `pr.go:trustedReviewer` accepts.
- `reconcile_gather.go`: on a public repo, list collaborators with Triage
  or above once, with `gh api repos/{owner}/{repo}/collaborators`.
  `reconcile.go` trusts their markers like your own.
- `unpark`: for a parked issue assigned to someone else, say "assigned to
  alice; her shift picks it up once needs-human is off, or reassign it".
- `docs/reconcile.md`: say that teammates count too, at the same length.

**Done when.** A park comment from a collaborator shows its reason. One
from a stranger still reads as manual. A teammate's marker on a public
repo is trusted, and a stranger's isn't.

Estimate: M

### 7. Write the team guide

**Problem.** Running polako as a team means a few choices nobody has
written down.

**Shape.** Fill in `docs/teams.md`:
- Use one GitHub account per person.
- A shared bot account means one shared polako (option A). Say when
  that's the better choice.
- Turn on "Require branches to be up to date", or a merge queue. With
  several shifts, two PRs can each pass but break together.
- `stats`, logs and spending limits stay on each machine.
- Everyone needs a polako version with claims. An older one won't claim
  or skip.

Link the page from `docs/install.md`'s "Using it on another project".

**Done when.** The page is under 200 lines, and the README and
`install.md` link to it. The docs line-count test passes.

Depends on 2.

Estimate: S

### 8. `status` warns about a PR nobody is fixing

**Problem.** With several shifts merging, PRs break more often. If the
owner's shift is off, nobody fixes the PR, and nothing says so. `status`
leaves broken PRs out of "needs you" on purpose
(`statusrender.go:needsYouParts`), assuming a running shift will fix them.

**Shape.**
- `status` already reads each PR's conflicts, checks, reviews and last
  commit time (`status.go:readStatusPRs`). `prView.remediable()` already
  says whether it's broken.
- What's new is when it broke. For checks, when the failing check
  finished: add `completedAt` to `checkNode`. For reviews, when the review
  was posted: `reviewedAt`, already read. For conflicts, when the main
  branch last changed: one `gh api repos/{owner}/{repo}/commits?per_page=1`
  call, made only if some PR has a conflict.
- Flag a PR when it's been broken for over an hour, nothing has been
  pushed since, and it isn't parked. An hour is enough because
  `-max-issue-time` (45 minutes by default) covers fix runs too
  (`budget.go`). In that time, a running shift either fixes the PR or
  parks the issue.
- In "needs you", add a line for each one: "PR #61 (alice's #12) has
  failed checks for 3h with nothing pushed — `gh issue edit 12
  --remove-assignee alice --add-assignee @me` to let your shift fix it".
  For your own PR, say that `polako work` would fix it. Add `unattended`
  to `-json`. No writes.
- With `-max-issue-time 0`, a running shift could get flagged. That's only
  a wrong hint, and reassigning is safe anyway.
- `docs/teams.md`: explain the warning.

**Done when.** A PR that's been red for 2 hours, with no new commit and
assigned to `alice`, shows the reassign line. Red for 20 minutes, or with
a newer commit, or parked: no line. With no assignee, it shows the
`polako work` line. With no conflicts, `status` makes no extra call.

Depends on 1.

Estimate: M

## Considered and not proposed

- **Releasing the claim on a question or park.** Your machine has the plan
  file and any unpushed work. Someone else would start from scratch.
  Reassign when you mean it.
- **A heartbeat, for takeover or to show who's running.** See option E.
  Revisit if teams often reassign because someone's shift is off. The
  `handed_off` records will show how often. Show who's running first, and
  only then think about automatic takeover.
- **Two assignees meaning "work on it together".** The race only resolves
  cleanly if the rule is "one assignee or nobody". Assign one person.
- **A draft PR as the claim.** polako never reruns the skill once a PR
  exists, so the code would never get written.
- **Splitting issues by number between shifts.** It needs fixed settings,
  and an absent person's share would sit there.
- **polako clicking "Update branch".** GitHub's button and merge queue
  already do it.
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

1. Ticket 2: is 2 seconds long enough to see both shifts' assignments? If
   GitHub can lag longer, wait longer.
2. Ticket 2: what happens when an app token, like Actions'
   `GITHUB_TOKEN`, runs `gh api user` or `--add-assignee @me`?
3. Ticket 4: does polako's free check (`peek.go`) notice when only the
   assignees change? If not, read the assignees directly, less often.
4. Ticket 6: does the collaborators list include org members who only
   have the org's default access?
5. Ticket 8: does GitHub report when each check finished? If not, count
   from the last commit. Some PRs would just be flagged a bit early.
