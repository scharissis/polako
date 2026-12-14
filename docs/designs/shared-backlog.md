# Shared backlog: a claim keeps each developer's shift off everyone else's issues

Scope: `work`'s queue and pickup, `design`'s preflight, `status`, `unpark`,
`plan`'s marker trust, a new `docs/teams.md` · Behavior change: a shift
assigns its own account to each issue it picks up and skips issues assigned
to anyone else; `-claim=false` restores today exactly

polako is built for one operator: one shift, one queue, one issue in
flight. A team on one repo can share one shift, or each run their own with
a disjoint `-label`. The second is written down only in CLAUDE.md, and
nothing notices when labels overlap. Two shifts then pick the same lowest
issue, pay for it twice, and race each other's pushes.

This doc compares six ways to share a backlog, picks one, and drafts it.
The pick: a shift claims an issue by assigning its own GitHub account at
pickup, and leaves alone any issue assigned to someone else. It's GitHub's
own "who's on this", needs no setup, hands work over when a human
reassigns, and on a solo repo changes nothing but the operator's login in
the Assignees box.

## What exists today

Measured on `main` at `23af1ff`, 2026-12-14.

- **Nothing stops two shifts taking the same issue.** `drain.go:shift.pick`
  takes the lowest ready issue (`pickLowest`); `issue.go:processIssue` goes
  straight to `prForBranch` and `dispatchRun`. Nothing records that a
  shift has the issue.
- **The two-shift rule is in CLAUDE.md only.** "Keep the labels disjoint;
  that is the one rule." `grep -rn disjoint docs/ README.md` finds nothing.
  `-label` is one string (`backlog.go:listOpenIssues`) and is already the
  security gate on a public repo, so a split there means one gate label
  per person.
- **A collision is messy.** The second run builds on the first's `issue-N`
  if it's on origin (`implement-issue/SKILL.md`, Phase 1), or its push is
  rejected and it asks on the thread (Phase 3's push step). Once a PR
  exists, both shifts wait on it (`issue.go:waitsOnPR`) and both remediate
  it (`pr.go:supervisePR`).
- **An idle shift runs a teammate's question.** `replywait.go:awaitAnswer`
  re-runs at once any `awaiting-answer` issue "this drain did not flag
  itself": one paid run per teammate's open question.
- **A teammate's park reads as "by hand".** `unpark.go:readParkListItem`
  reads only park comments by `ghViewerLogin`. `status` uses the same read.
- **A teammate's proposals are guesses on a public repo.** `reconcile.go`
  trusts a marker on the viewer's own issue or a gate-labelled one; a fresh
  proposal is neither. Under `-yes` a guessed item "is neither marked nor
  filed" (`docs/reconcile.md`).
- **Assignees are free and unused.** `backlog.go:issueFields` is
  `number,labels,updatedAt`; `gh issue list --json` (gh 2.89.0) offers
  `assignees` on the same call. No non-test code mentions an assignee
  (`grep -rni assignee cmd/polako`). This repo: 318 issues, none ever
  assigned, all authored by the owner (REST listing, every state).
- **Only Triage and above can assign.** GitHub's role table: Read can be
  assigned but can't assign. Same bar as applying a label, which the
  `-label` gate relies on.
- **The rest is already per person.** Run data, the shift log, cost caps
  and the usage gate are per machine and account (`metrics.go`, `ui.go`,
  `usage.go`). `tidy` reclaims "touching nothing on GitHub"
  (`docs/behaviour.md`).
- **Cross-shift conflicts are half handled.** `supervisePR` rebases a
  `CONFLICTING` PR, and the check and review remediation prompts bring the
  branch to its remote tip first (`pr.go`), so a human's "Update branch"
  click is safe. A semantic clash still lands green, as
  `docs/behaviour.md` says of put-down issues.

## Six ways to share a backlog

What a good answer needs: no two shifts on one issue; nothing new for a
solo operator; no setup per person; a way to hand work over; state in
GitHub, re-derived on restart; nothing an outsider can use to steer the
queue.

| | Two shifts on one issue | A solo operator sees | Setup | Hand-over | State |
| --- | --- | --- | --- | --- | --- |
| A. One shared shift | never | nothing | one box, one account | not needed | GitHub |
| B. A label per person (today) | when labels overlap | nothing | split the backlog | relabel | GitHub |
| C. Claim by assignee | never; a same-second race backs off | their login in Assignees | none | reassign | GitHub |
| D. Claim by pushing `issue-N` | never (atomic) | nothing | none | none | GitHub, anonymous |
| E. Lease + heartbeat | never, while clocks agree | heartbeat writes all shift | none | automatic, on a timer | GitHub + clocks |
| F. A coordinator | never | a service | run a service | its UI | a database |

**A. One shared shift.** One `polako work` on a shared box, one account:
one issue in flight per repo, as built. No code. But the team gets one PR
at a time, each waiting on whoever reviews next, and one account's usage
limits cap everyone. Keep it as the documented strict option.

**B. A label per person.** No code. But someone splits the backlog by
hand, an absent person's label strands their issues, and one slip (an
issue with two labels, a shift with no `-label`) collides silently. Keep
it working; stop making it the rule.

**C. Claim by assignee.** At pickup a shift assigns itself, reads the
issue back, and goes on only as sole assignee. Every shift skips issues
assigned to someone else, so it stops stepping on people and GitHub's
coding agent too. Skipping is free; claiming is a write and a read per
pickup. Only Triage+ can assign, so outsiders can't block or route
anything. Reassigning hands work over; a restart re-derives "mine" from
GitHub. It isn't atomic: two shifts listing in the same second can both
assign. Both then see two assignees, and "sole assignee or nobody" makes
that a back-off, never a double run.

**D. Claim by pushing `issue-N`.** `git push --force-with-lease=issue-N:`
creates the branch only if absent: a real compare-and-set. But it names no
owner, and a remote `issue-N` with no PR already means "a run died, build
on it". Telling a live claim from a dead one needs an owner and liveness,
which is E. No human can see or hand it over from the issue.

**E. A lease and a heartbeat.** Each shift writes "still alive" to GitHub
every few minutes, and a claim whose heartbeat stops can be taken over.
`docs/designs/done/status.md` turned down a local lock file, not this, so
it's a fair option. But a lease still needs an owner, a race rule and a
step-back, so it's C plus a clock, and the clock adds little: a hand-over
under C is safe whether or not the old shift is alive, and polako never
merges, so a dead shift's PR waits on a human either way. It costs a lot.
No home in GitHub is clean: an edited comment keeps an edit history any
reader can see (who, when, the last 100 edits), a fresh comment emails
everyone following the issue, a branch push starts CI, and commit statuses
cap at 1,000 per commit and context. Laptops sleep every night, so a
takeover would fire nightly and strand work. "Assigned, no heartbeat"
can't tell a dead shift from a person working by hand. And with one
account per person, it's a log of when each developer's machine is on.

**F. A coordinator.** A service, an Action or a Projects board handing out
issues. A database by another name, a thing to run, and Projects v2 needs
GraphQL and a `project` token scope. It breaks the single stdlib binary.

**Why C.** It's the only one with all six. A and B are free to build but
push coordination onto people. D is only safe with an owner and liveness,
which is E, and E is C plus a heartbeat with no clean home. F breaks the
architecture. C's one weakness, the same-second race, costs seconds, not a
run. What E's takeover was for, a PR rotting while its shift is down,
ticket 8 covers from state GitHub already has.

## The answer in one paragraph

A shift claims an issue by assigning its own GitHub account at pickup,
reads it back, and goes on only as sole assignee; otherwise it removes
itself and backs off. Every shift's queue, and `status`, skip issues
someone else holds, `awaiting-answer` ones included. A claim stays through
a question, a park and a merge; only a human moves it. Reassign an issue
and its old shift steps back at its next check, between runs and then
mid-run, pushing committed work for the new holder to build on. A shift
works its own claims before unclaimed issues, which also lets a lead route
work by assigning it. `status` flags a PR that's been broken for an hour
with nothing pushed, and prints the command to take it over. `unpark`,
`status` and `plan` trust a teammate's park comments and item markers.
`-claim=false` restores today exactly.

## The solo operator

The constraint: nothing gets worse for one person on one repo.

- **What they see.** Their login in the Assignees box of each issue the
  shift picks up, and nothing else.
- **What it costs.** One `gh api user` per shift; per pickup, one write,
  one read and a 2s settle, beside runs measured in minutes. Skipping
  reads nothing new.
- **What doesn't change.** On this repo, where nothing was ever assigned,
  every queue decision comes out the same.
- **What gets better.** An issue a colleague or GitHub's coding agent is
  assigned is left alone. A restarted shift finishes its own open PR
  before starting a new issue (ticket 5). `status` says when a PR has
  sat broken with no shift fixing it (ticket 8).
- **Why on by default.** A safety rule that's off by default protects
  nobody: the teammate who forgot the flag is the collision. `-claim=false`
  (or `POLAKO_CLAIM=false`) gives back today's gh calls byte for byte. A
  token that can't assign gets one warning and today's behaviour, never a
  stop.

## What this may read and write

- **Assignees: one new write.** `gh issue edit N --add-assignee @me` at
  pickup; `--remove-assignee @me` only to undo a claim it just lost. Never
  anyone else. An assignee becomes orchestration state beside
  `needs-human`; CLAUDE.md gains that invariant, and "Keep the labels
  disjoint; that is the one rule" becomes "one GitHub account per shift".
  Two shifts on one account still need disjoint labels.
- **One issue in flight.** Unchanged per shift. N shifts on a repo means N
  in flight, the trade the invariant already names; claims make it safe
  without a label split. A shift still never waits on another's PR.
- **The queue.** `assignees` joins the existing listing. Nothing local is
  read back, so restart safety holds.
- **A hand-over push.** A shift that steps back pushes `issue-N` commits
  not yet on origin: `issue.go:budgetPark`'s push, on a new trigger.
- **Trust.** Assigning needs Triage, like labelling, so an outsider can't
  pull an issue out of the queue or route one into a shift. A teammate's
  park comment or marker counts when its author has Triage or above; an
  outsider's forged footer still counts for nothing.
- **What leaves the machine.** Nothing new. The assignee is the operator's
  login, already on every PR their shift opens. CLAUDE.md's list stands.
- **Records.** One new terminal outcome, `handed_off`. No logins.
- **The skills.** Unchanged. The claim is the binary's.

## How it plays out

- **Two shifts start together.** Alice and Bob both pick #12 and assign.
  Alice reads `[alice]` and works it. Bob reads `[alice, bob]`, removes
  himself and takes #14. If both read both, both remove themselves, wait a
  random few seconds and re-list; first back wins.
- **A question.** Alice's run asks on #12. Bob's idle shift leaves it
  alone. Anyone answers; Alice's shift folds it in, with the PLAN.md her
  worktree holds.
- **A hand-over.** Alice is away and #12's PR goes red. An hour on, Bob's
  `status` says nobody's fixing it and prints the reassign command. He
  runs it; his shift finds the PR, waits on it and fixes it. Had Alice's
  shift been up after all, it would have stepped back and pushed what it
  had.
- **Routing.** A lead assigns #30 to Carol; her shift takes it next.
- **Work by hand.** Assigned to a person or GitHub's coding agent: every
  shift leaves it alone. Your own assignment means "my shift's", so keep
  your own shift off an issue with `-skip` or `needs-human`, as today.

## Drafted tickets

Ordered by dependency. Sizes are the shape of the work, not money.

### 1. Skip issues someone else holds

**Problem.** A shift will work an issue a teammate, their shift or
GitHub's coding agent already has. The assignee says so, rides on the
listing polako already makes, and nothing reads it.

**Shape.**
- `backlog.go`: `assignees` joins `issueFields`; `ghIssue` gains
  `Assignees`. `sortIssueQueues` takes the viewer and fills a new `taken`
  bucket (`takenInfo{number, holders, awaiting}`), below `design`, above
  `awaiting-answer`. Taken: assigned, viewer not the sole assignee.
  `issueQueues.open()` includes it.
- `flags.go`: `-claim`, default `true`, on `work` and `design`. `false`
  reads no viewer, asks for no `assignees`, buckets nothing as taken.
- `preflight.go`: the viewer once per shift via `unpark.go:ghViewerLogin`,
  onto `config`. A failure warns and turns `-claim` off for the shift.
- `status.go`, `statusrender.go`, `statusjson.go`: a `taken` row naming
  holders, "awaiting a reply" where it applies; `-json` gains `taken`.
  `needs you` keeps "reply on #N" for taken issues. `status` reads the
  viewer only when some issue is assigned.
- `dryrun.go`: names the taken issues it passed over.
- Docs: new `docs/teams.md` (the rule, `-claim`); a README docs-table row;
  a `-claim` row in `docs/reference.md`, trimming a line elsewhere to hold
  its 623-line ceiling.

**Done when.** A drain test with #12 assigned to `alice` and fake viewer
`bob` works #14; `bob` sole assignee works #12; both assigned, neither.
`dryrun_test.go` shows `-claim=false` makes today's gh calls. `status`
prints `taken  1 issue — #12 (alice)`. `./scripts/check.sh` passes.

Estimate: M

### 2. Claim an issue at pickup

**Problem.** Skipping only helps if a shift says what it has. Nothing
does, so two shifts pick the same lowest issue.

**Shape.**
- New `claim.go`: `claimIssue`, first thing in `issue.go:processIssue`, so
  it covers a fresh run, a resume and a wait on an existing PR. Sole
  assignee already: no write. Unassigned: `gh issue edit N --add-assignee
  @me`, wait 2s, `gh issue view N --json assignees`. Sole: go on. Anyone
  else: `--remove-assignee @me` and `errClaimLost`.
- `drain.go`: `errClaimLost` is no outcome, neither park nor result. Log
  "#12: alice took it at the same moment", wait a random 1–10s, re-list.
- A write GitHub refuses (an app token, a 422) turns claims off for the
  shift with one warning; a transient failure retries like any read.
- `design.go`: `designPreflight` refuses an issue someone else holds,
  naming `gh issue edit N --remove-assignee <login>`; `fileDesignIssue`
  creates with `--assignee @me`.
- CLAUDE.md: the invariants from "What this may read and write".
  `docs/security.md`: why assignment is safe on a public repo.
  `docs/teams.md`: the race and the back-off.

**Done when.** A drain test whose fake `gh` shows another login after the
write backs off, removes only `@me` and works the next issue; one showing
only the viewer works it. An app-token refusal leaves the shift running
unclaimed with one warning. No recorded argv names another login in
`--add-assignee` or `--remove-assignee`.

Depends on 1.

Estimate: M

### 3. Step back when reassigned between runs

**Problem.** Reassigning should hand work over. Without a check, the old
shift keeps remediating a PR its new holder also supervises.

**Shape.**
- `issue.go:dispatchRun`: its `awaiting-answer` read widens to `--json
  labels,assignees`, same call. Not sole assignee: `errHandedOff`.
- `pr.go:supervisePR`: watches `issueWatch(issue)` beside the PR in
  `waitForChange`; an issue change or the full check re-reads assignees,
  and a hand-over returns `errHandedOff` before any remediation.
- On `errHandedOff`: push `issue-N` commits not on origin, as `budgetPark`
  does (`inspectLeftWork`); log and summarize "handed #12 on, pushed 2
  commits"; record outcome `handed_off` (`metrics.go`), rendered by
  `stats`. No comment, no label.
- `docs/teams.md`: handing over.

**Done when.** A drain test reassigns #12 before its second run: no second
run, the branch pushed, the summary and record say handed off. A PR-wait
test reassigns mid-wait: no remediation dispatches.

Depends on 2.

Estimate: M

### 4. Notice a hand-over mid-run

**Problem.** Ticket 3 checks between runs. A run can last up to
`-max-issue-time`, and the new holder's shift may start its own meanwhile.

**Shape.** `claude.go:armWatchdogs` gains a fourth kill beside stall,
budget and heartbeat: a peek on `issueWatch(issue)` each peek interval,
free on a 304. On a change it reads assignees; handed off, it kills the
run the way a stall does and returns `errHandedOff` to ticket 3's step
back. Off under `-claim=false`, and for `plan` and `health`.

**Done when.** A fake run kept alive while the fake `gh` reassigns its
issue dies within one peek interval, recorded `handed_off`, not a crash.
Unreassigned, the run is untouched and makes no non-304 call per tick.

Depends on 3.

Estimate: M

### 5. Work your own claims first

**Problem.** Lowest-first lets a restarted shift start an unclaimed lower
issue while its own PR waits unsupervised: two in flight for one shift.
And assigning someone an issue can't move it up their queue.

**Shape.** `drain.go:shift.pick`: the viewer's own ready issues ascending,
then unassigned ones ascending. `-strict-order` keeps pure ascending. The
README's "lowest open issue" line and `docs/behaviour.md`'s "only one
issue is ever in flight" paragraph say "your claims first, then lowest",
same length. `docs/teams.md`: routing.

**Done when.** A drain test with #20 assigned to the viewer and #15
unassigned picks #20 first, and #15 under `-strict-order`.
`TestDocsStayWithinLineBudget` passes.

Depends on 2.

Estimate: S

### 6. Trust a teammate's park and plan

**Problem.** `unpark` and `status` show a teammate's park as "by hand". On
a public repo, `plan` treats a teammate's proposals as guesses, which
`-yes` neither marks nor files.

**Shape.**
- `backlog.go:issueComment` gains `author_association`, already in the
  REST payload. `unpark.go:readParkListItem` accepts a park comment from
  the viewer or an author `pr.go:trustedReviewer` accepts.
- `reconcile_gather.go`: on a public repo, one `gh api
  repos/{owner}/{repo}/collaborators` read for logins with Triage or
  above; `reconcile.go` trusts their markers like the viewer's.
- `unpark`: a parked issue someone else holds says so: "assigned to alice;
  her shift resumes it once needs-human is off, or reassign it".
- `docs/reconcile.md`: "your own issue" names teammates, same length.

**Done when.** `unpark_test.go`: a `COLLABORATOR`'s park comment gives its
reason and category; a `NONE` author's still reads "by hand".
`reconcile_test.go`: a teammate's marker on a public repo is trusted, an
outsider's is still a guess.

Estimate: M

### 7. The team guide

**Problem.** Running polako as a team takes a few choices nobody has
written down.

**Shape.** `docs/teams.md` gains: one GitHub account per shift, and why; a
shared bot account means one shared shift (option A), and when to prefer
it; "Require branches to be up to date" or a merge queue against semantic
clashes between shifts' PRs; what stays per machine (`stats`, the shift
log, caps, usage); and that every teammate needs a release with claims,
since an older binary neither claims nor skips. `docs/install.md`'s "Using
it on another project" links it.

**Done when.** The page is under 200 lines and linked from the README and
`install.md`; `TestDocsStayWithinLineBudget` passes.

Depends on 2.

Estimate: S

### 8. `status` flags a PR nobody is fixing

**Problem.** With several shifts merging, a PR breaks more often: a
conflict after someone else's merge, red checks, a review asking for
changes. If its owner's shift is down, nobody fixes it, and nothing says
so. `statusrender.go:needsYouParts` leaves every broken PR out of `needs
you` on purpose ("a drain would dispatch a run at this, so it is not yours
yet"), which is only true while a shift is up.

**Shape.**
- What `status` reads already: each open `issue-N` PR's merge state,
  checks, reviews and newest commit time (`status.go:readStatusPRs` via
  `pr.go:prStatus`), and `prView.remediable()` says whether a shift would
  act.
- What's new is when it broke. Checks: when the failing check finished
  (`checkNode` gains `completedAt`, same payload). A review: when it was
  submitted (`reviewedAt`, already parsed). A conflict: when the default
  branch last moved, one `gh api repos/{owner}/{repo}/commits?per_page=1`
  read, made only when some PR conflicts.
- Unattended: remediable, broken over an hour ago, no commit since, no
  `needs-human`. A live shift fixes or parks within that: `-max-issue-time`
  bounds its runs on one issue, remediations included (`budget.go`).
- `needs you` gains a clause per unattended PR, naming how long. Held by
  someone else: "PR #61 (alice's #12) has failed checks for 3h with
  nothing pushed — `gh issue edit 12 --remove-assignee alice
  --add-assignee @me` to let your shift fix it". Otherwise: "`polako work`
  would fix it". `-json` gains `unattended`. No writes.
- A live shift mid-retry can trip it under `-max-issue-time 0`. That costs
  a needless hint, and reassigning a live shift's issue is safe anyway.
- `docs/teams.md`: what the clause means.

**Done when.** `statusrender` tests: a PR red for 2h with no commit since
and a holder `alice` prints the reassign clause; red for 20m, or with a
commit after it broke, or parked, prints nothing new; no holder prints the
`polako work` clause. With no conflicting PR, `status` makes no extra call.

Depends on 1.

Estimate: M

## Considered and not proposed

**Releasing the claim on a question or park.** Any shift could take it,
but the asker's worktree holds PLAN.md and any unpushed work, so a new
holder starts cold. Reassigning is one click when that's wanted.

**A heartbeat, for automatic takeover or to show whose shift is up.**
See E. Revisit if teams often reassign by hand because an owner's shift is
down; the `handed_off` records will show how often. Then show presence
first, and take over automatically only after that.

**Two assignees meaning "pair on it".** "Sole assignee or nobody" is what
makes both sides of a race resolve it the same way.

**A draft PR as the claim.** A PR on `issue-N` means "never run the skill
again" (restart safety), so the run meant to write the code never would.

**Splitting by issue number** (shift k of N takes `n mod N == k`). N lives
in flags, an absent shift strands its share, and blockers cross shares.

**polako clicking "Update branch".** GitHub's button and merge queue do it,
and remediation already copes with a moved branch.

**A team-wide `stats`.** Records stay per machine by design. Copy the
JSONL into one directory and point `stats -metrics` at it.

**Locking `plan` and `health`.** Concurrent plans can file duplicates, but
behind `proposed`, and ticket 6 lets reconcile see a teammate's batch.

**The skill claiming when run by hand.** A new grant and an eval run for
what one self-assign click covers. Revisit if hand runs collide.

**A shared account told apart by machine.** That puts a hostname on
GitHub, a new thing leaving the machine. One account per shift instead.

## Open questions

Facts to check against GitHub before the ticket that needs them:

1. Ticket 2: is a read 2s after the write always consistent with both
   shifts' writes? If reads can lag longer, lengthen the settle; if never,
   drop it.
2. Ticket 2: what do `gh api user` and `--add-assignee @me` return for an
   installation token (Actions' `GITHUB_TOKEN`, a GitHub App)? The degrade
   path keys off it.
3. Ticket 4: does the issue's ETag change when only assignees change? If
   not, the watch reads assignees itself, less often.
4. Ticket 6: does the default `collaborators` listing include org members
   whose access comes only from the org's base permission?
5. Ticket 8: does `gh pr view --json statusCheckRollup` carry a finish
   time for each check, and something like it for a commit status? If not,
   count "broken" from the newest commit, which only flags some PRs early.
