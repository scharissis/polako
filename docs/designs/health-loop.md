# Health loop: health runs when a shift's queue empties, under a cap, and remembers a no

Scope: `review-health`, `polako health`, `work`'s queue-empty step, `status`, `setup`, the invariant docs · Behavior change: with a repo's `polako-health` switch on, a shift whose queue is empty runs one health pass. Health files nothing while 5 of its proposals wait on a person, never refiles a finding a person closed, and `status` shows each lens's record.

polako works a backlog to zero and stops. `health` refills it, but only
when someone runs it. It forgets within days that a finding was closed,
and its only cap is ten issues a run.

More lenses on a timer would file more issues each time it fires, whether
or not anyone had dealt with the last batch. This design makes health a
loop that is pulled. It files only into room a person made by approving or
closing what was waiting. A new lens changes what fills that room, not how
much there is.

## What exists today

Measured on this worktree at `f386af4`, 2026-12-20. The lenses, the word
ceiling and ticket 12's tracing were checked again at `2fb5a39`, 2026-12-23.

- **Health has five lenses.** `shape`, `prompts` and `docs` read the tree.
  Since #1012 and #1045, `history` and `deadcode` read a file the binary
  writes before the run (`healthhistory.go`, `healthdeadcode.go`). Both are
  skipped when the binary has nothing to hand over: a shallow clone, or a
  repo that isn't Go.
- **The skill is near its word ceiling.** `skills/review-health/SKILL.md`
  has 5,006 words against 5,100 (`skillbudget_test.go`). Tickets 1, 3, 7
  and 11 add to it, so each cuts as well, or raises the ceiling and says
  why.
- **Health has filed 34 issues here, in five runs.** By the `Proposed by
  review-health` footer over the `gh api` issue list: 26 on code shape, 4
  on docs, 2 on prompts, 2 bugs. All 34 had `proposed` lifted. That is not
  counted as proof here: a label can be lifted unread.
- **Its 31 merged PRs needed no fix later, and left the repo no shorter.**
  `scripts/quality.sh -since 2026-08-24 -json`, joined to each PR's issue:
  0 of 31 fixed later, against 22 of 134 for issues `plan` filed. 15 of the
  31 merged in the last two days. Together they add 9,231 lines and remove
  8,746.
- **A close is not always a no.** `docs/planning.md` says to reject a
  proposal by closing it. Three of 186 machine proposals closed with
  `proposed` still on, none of them health's. A commit closed #385, so it
  was built. #106 and #127 were closed by hand, each with a comment that
  points at another issue. A run also closes its own issue when it finds
  nothing to change (`issue.go`, `closedNoChange`).
- **Health remembers 50 closed titles and no reasons**
  (`skills/review-health/SKILL.md`, Phase 0). This repo closes a median of
  13 issues on a day it closes any.
- **The cap is per run.** `-max-issues` defaults to 10
  (`intake.go:defaultMaxIssues`), and the run is stopped on the create that
  reaches it (`claude.go:errIssueCap`). Nothing counts proposals already
  waiting, and a grep for the health footer over non-test Go in
  `cmd/polako` finds nothing.

## The answer in one paragraph

Every proposal carries a marker that names its lens, kind and subject, so
the binary can read back from GitHub what each lens filed and what became
of it. Before a run the binary hands the skill that list, and afterwards
it closes a refile of anything a person closed. Health files nothing
while 5 of its proposals wait. `polako health` still runs by hand. With
the repo's switch on, a shift whose queue is empty also runs one pass, of
the lens furthest behind. Either way the commit it read is recorded in a
ref on origin. A lens stops running when its findings keep getting closed
or its PRs keep needing fixes, and each finding names the check that
stops it coming back.

## What this may read and write

- **Issues (read).** One search for the health footer, with the PRs that
  closed each issue, and the events of an issue closed without one. Only
  issues an `OWNER`, `MEMBER` or `COLLABORATOR` opened count, so a stranger
  can't plant a decline.
- **Issues (write, the binary).** New: it closes an issue from this pass
  as a duplicate when its finding was already declined or is already
  open. This amends *A plan or health run creates issues and nothing
  else*: "no edits to threads that already exist — a command that can add
  `proposed` can strip it too". The close is the binary's, on an issue the
  pass opened moments before. It takes work out of a person's way and
  can't approve anything.
- **`refs/polako/health/<lens>` on origin (write, the binary).** New. It
  points at a commit already on the default branch and only moves forward.
  This amends the same invariant's "No commits, no pushes". The argument
  is the one *The main checkout mirrors origin* makes: moving a pointer to
  a state a person already merged decides nothing. It holds no content.
- **A scratch file.** `.polako-scratch/health-memory.md`, removed when the
  run ends. The run reads it as data.
- **The `polako-health` label (`setup -apply`).** A third switch, behind a
  default-no question, so `-yes` never turns it on. It gates only the pass
  a shift starts.
- **`work`.** New: it starts a health run nobody typed. The opt-in is the
  repo's label. Issue text can't start a pass or make one dearer.
- **Run data.** It is written as today and never read. The cap, the due
  lens and the pause come from GitHub and git.

## Inputs to try

- **A close that isn't a no.** The three above, and a run's own close
  with nothing changed. #385's closed event names the commit (`gh api
  repos/scharissis/polako/issues/385/events`), so it reads built. The
  rest read declined.
- **An issue with no marker.** None of the 34 proposals health has filed
  has one, and the footer invites a person to "edit freely". Such an issue
  goes under `unmarked`, and the memory file lists it by title.
- **An epic.** Health has filed two, #342 and #346, with three children
  each. Each of those issues takes a slot while it waits. A closed epic is
  left out: the drain closes it when its children close
  (`containerclose.go`).
- **A pass that ends early.** The label pass runs after a cap stop, a
  crash or Ctrl+C (`intake.go:intakeRun`), so the refile close does too. A
  cap stop is a normal end and records its commit. A crash or Ctrl+C
  records nothing.
- **An issue filed by hand during a pass.** The label pass can't tell it
  from the run's when both come from one account
  (`labelpass.go:normaliseProposals`). It loses its labels and gets
  `proposed`, and the exit summary names it.
- **A first pass.** With no health issue and no ref, the ledger is empty
  and every lens is due.
- **A stale or shallow clone.** A lens whose ref names a commit the clone
  lacks is not due, and `status` says why.
- **A lens with nothing to read.** On a repo that isn't Go, `deadcode` is
  skipped every time. If that recorded nothing, it would stay the lens
  furthest behind, and every shift would pay for an empty pass.

## Drafted tickets

Ordered by dependency. Sizes are the shape of the work, not money. Tickets
1 to 9 are the loop (M1). 10 to 12 are its brakes (M2).

### 1. M1: Mark each health proposal with its lens, kind and subject

**Problem.** The binary can't tell which lens filed an issue, or whether
two issues are the same finding.

**Shape.** `skills/review-health/SKILL.md`, Phase 5: one line above the
footer, `<!-- polako:finding=<lens>/<kind>/<path>[:<name>] -->`. Lenses:
`shape`, `prompts`, `docs`, `history`, `deadcode`. Kinds, a fixed list in
the skill: for shape `split`, `share`, `drop`, `gate`, `bug`; for prompts
`pattern`; for docs `contradicted`, `sample`, `repeated`, `misplaced`; for
history `untested`; for deadcode `unreached`, `test-only`; for an epic
`epic`. `<path>` is the file the finding is about, with no line number.
`<name>` is the function, rule or heading. `split`, `epic` and the history
and deadcode kinds may leave it out, since those lenses file one issue per
file. Every other kind needs it, so two findings in one file get two keys.
`footer.go` gains `parseFindingMarker` and `parseHealthFooter`.
`health_skill_test.go` holds the skill to the parser. `CLAUDE.md` gains
"The finding marker is a contract too." A later lens adds itself and its
kinds to the list.

**Done when.** Parser tests cover a good marker, one with a name, none, an
unknown lens and a path with a space. `review-health` passes under
`evals/run.sh`, quoted with spend.

Estimate: S

### 2. M1: Build health's ledger from GitHub and show it in status

**Problem.** Nothing records what health filed or what became of it. The
cap, the memory and the brakes all need that.

**Shape.** New `cmd/polako/healthledger.go`: `readHealthLedger`, one `gh
issue list --state all --search` on the footer, with each issue's closing
PRs as `reconcile.go` reads them. Each finding is one of four:

- waiting: open, with `proposed`.
- approved: open, without it.
- built: closed by a merged PR, or by a commit its closed event names.
- declined: closed any other way.

An issue closed as a duplicate is left out, and so is a closed issue with
sub-issues. Findings are counted by key, and an issue with no marker goes
under `unmarked`. Only issues an owner, member or collaborator opened
count, read the way `retire.go:retireFacts` does. `status` prints one
health row: how many wait against the cap, and each lens's counts.

**Done when.** Fake-`gh` tests cover each state, #106's shape, #385's
shape, a close with nothing changed, a duplicate, a closed epic, an
outsider's issue and a cut-off listing that says so. On this repo, `status
-metrics off` shows today's issues under `unmarked`.

Depends on 1.

Estimate: M

### 3. M1: Hand a run its memory

**Problem.** A declined finding can come back within days, and only a
model's notice stops it.

**Shape.** `health.go`: before the run, write
`.polako-scratch/health-memory.md` from the ledger and pass its path as
`$memory`, as `planItemsPrompt` passes its items file. It lists declined,
open and built findings by key, number and title, and unmarked ones by
title. A declined key's path follows renames since its footer's commit
(`designdrift_git.go:readRenames`). `SKILL.md`: Phase 0 reads the file as
data. Phase 3 drops a finding the list shows as declined or open, by its
key or by its own reading of the title. `docs/planning.md` says what a
close means: never again, or, closed as a duplicate, that another issue
has it.

**Done when.** Fake-CLI tests: the file's content, a declined file that
was since renamed, the file gone after a crash. The skill test asserts the
two phases. `review-health` passes under `evals/run.sh`, quoted with
spend.

Depends on 2.

Estimate: M

### 4. M1: Close a refile

**Problem.** The skill can miss the list. Nothing then stops a declined
finding from waiting on a person again.

**Shape.** In `afterPass` (`intake.go:intakeRunSpec`), a new issue whose
key exactly matches a declined or open one is closed as a duplicate of
it, with one fixed comment (`gh issue close N --duplicate-of M
--comment`). The summary names three things: a close that failed, as on a
`gh` without that flag; an issue from the pass with no marker; and one
with no health footer, which may be a person's. Amend `CLAUDE.md`'s *A
plan or health run creates issues and nothing else* in the same PR.

**Done when.** Fake-CLI tests: a refile closed as a duplicate, a fresh
key untouched, an unmarked issue reported, an issue filed by hand during
the pass reported, the close after a cap stop.

Depends on 3.

Estimate: S

### 5. M1: Stop filing while proposals wait

**Problem.** Nothing bounds how many proposals sit waiting, so more passes
or more lenses mean more waiting on one person.

**Shape.** `health.go`: a new flag, `-max-waiting` (default 5; 0 turns it
off). Room is `-max-waiting` less the health proposals that wait, marked
or not. An epic and each of its children count as one each, as
`-max-issues` counts them. With no room, print one line naming the waiting
issues, exit 0, start no run. Otherwise the run's cap
(`claude.go:errIssueCap`) is the smaller of `-max-issues` and the room.
This is `health`'s own rule, so a run by hand obeys it too, and
`-max-waiting 0` lifts it. `plan` is untouched. Document the flag in
`docs/planning.md`.

**Done when.** Tests:

- 5 waiting starts no claude process, and 3 waiting caps the run at 2.
- An unmarked waiting issue takes one slot, and an epic with three
  children takes four.
- Two waiting issues with one key, as two machines can file, take two.
- `-max-waiting 0` behaves as today.

Depends on 2.

Estimate: S

### 6. M1: Record the commit a pass read

**Problem.** A pass that files nothing leaves no trace, so a lens that
looked yesterday looks like one that never has.

**Shape.** `health.go`: after a run that ended its own turn or was stopped
at the cap, by hand or from a shift, record `HEAD` of `-dir` in
`refs/polako/health/<lens>` for each lens it ran. A lens skipped because
there was nothing to hand it counts as run. Write it through `gh api`
(`git/refs`), the credential every verb already proves. Nothing is written
in four cases:

- The run crashed, stalled or was interrupted.
- `HEAD` is not on the default branch (`git merge-base --is-ancestor`).
- The ref's commit is not an ancestor of `HEAD`. GitHub does not refuse
  a move back, so the binary has to.
- `-focus` is set, or `-skill` is not the default.

A refused write logs once and fails nothing. Amend `CLAUDE.md`'s "no
pushes" in the same PR.

**Done when.** Fake-`gh` tests: the ref is written after a clean run and
after a cap stop, and for a skipped lens. It is not written after a crash,
on a feature branch, under `-focus`, or when it would move back. A refused
write logs, and the run exits 0.

Depends on 1.

Estimate: M

### 7. M1: Say when a lens is due, and run one lens

**Problem.** Nothing says which lens should look next, and a run always
does all five.

**Shape.** `healthDue` reads the refs with one `gh api` call
(`git/matching-refs/polako/health`). In the local clone it counts each
lens's first-parent commits from its ref to the default branch. A lens is
due at 20 or more, or with no ref. It is not due when the clone lacks the
ref's commit, and the reason is printed. A new flag, `-lens` (default all
five), reaches the skill as `$lens`, and Phase 1 runs only that pass. The
binary prepares the history or dead-code file only when that lens runs.
`status` shows how far behind each lens is. Document the flag in
`docs/planning.md`.

**Done when.** Temp-repo tests: due is right on a first pass with no ref,
at 19 commits, at 20, and in a shallow clone. The skill test asserts that
`$lens` limits Phase 1. `review-health` passes under `evals/run.sh`,
quoted with spend.

Depends on 6.

Estimate: M

### 8. M1: A `polako-health` switch that setup offers

**Problem.** A pass nobody typed needs the repo's own yes, and no switch
for one exists.

**Shape.** `dependabot_switch.go` is the model. `setup -apply` creates or
marks a `polako-health` label behind a default-no question, so `-yes`
never turns it on. `setup` reports it under Optional, and `status` says
where the switch lives. Update `docs/setup.md` and `CLAUDE.md`'s `setup`
line.

**Done when.** Fake-`gh` tests: a yes creates the marked label, `-yes`
leaves it absent, and an unmarked label of that name is not read as on.
`TestDocsGenerated` passes.

Estimate: S

### 9. M1: A shift runs one health pass when its queue is empty

**Problem.** Health runs only when someone remembers to run it.

**Shape.** `work.go:(*shift).pick`: after the Dependabot pass, a health
pass, once per shift. It runs when all of these hold:

- `-health` is on (a new `work` flag, default true).
- The repo's `polako-health` label is marked (`readSwitchMark`).
- The ledger has room, and a lens is due.
- The shift's caps have room.
- The pass's lock is free (`takeNamedLock`, `health.lock`).

It runs the due lens furthest behind through `intakeRun`, under health's
skill, tools and model. When that lens is `history` or `deadcode` and the
binary has nothing to hand it, the shift records the commit and takes the
next due lens, with no claude run. A run's spend joins the shift's tally
the way the Dependabot fix run's does (`dependabot_fix.go`). The exit
summary names what it filed. Update `docs/reference.md`.

**Done when.** Fake-CLI tests:

- With the switch off, no pass runs.
- With it on, room and a due lens, one run starts with that lens and cap.
- With no room, one line prints and nothing runs.
- With `deadcode` due on a repo that isn't Go, no run starts for it, its
  commit is recorded, and the next due lens runs.
- With the lock held, a second shift skips.
- The pass's cost shows in the shift's total.
- A failed pass leaves the shift and its exit code alone.

Depends on 4, 5, 7, 8.

Estimate: L

### 10. M2: Print each lens's record, and pause one that keeps getting closed

**Problem.** A lens that keeps being turned down still takes slots and
runs. Approvals can't show which lens earns its place, since a label can
be lifted unread.

**Shape.** `polako health -ledger` prints, per lens and kind: filed,
waiting, built, declined, and the lines its PRs added and removed (the PR
lookup `statsresolve.go` makes). No run. In `healthDue`, a shift skips a
lens when 3 of its last 10 filed findings were declined. `status` and
`-ledger` say "paused" and name `polako health -lens <lens>`, which still
runs by hand. The rule is worked out fresh each time.

**Done when.** Tests: the table from a fixture ledger; paused at 3 of 10,
not at 2; a refile closed as a duplicate doesn't count toward the 3; a
hand run still starts; `-ledger` starts no claude process.

Depends on 9.

Estimate: M

### 11. M2: Each finding names the check that keeps it fixed

**Problem.** Health proposes a check only when the repo has none. #567,
#779 and #1010 were one one-off three times.

**Shape.** `SKILL.md`, Phases 2 and 5: a finding's acceptance criteria end
with the check that would fail if it came back (a test, a budget entry, a
lint rule), or one line saying why none can. Sometimes the repo has that
check and it makes an exception, as `sizebudget_test.go` does for test
files. When the memory file shows two built findings of the new one's
kind in that same exception, the run files one finding against the
exception, not a third one-off. Its Summary cites the line that makes the
exception. It is kind `gate`, named for the rule. If a person declines
it, one-offs go on as before.

**Done when.** The skill test asserts the wording. `review-health` passes
under `evals/run.sh`, quoted with spend. The PR body quotes what a hand run
here filed for long test files.

Depends on 3.

Estimate: S

### 12. M2: Count a lens's later fixes, and pause on them

**Problem.** A lens nobody declines never pauses under ticket 10, even when
its PRs keep needing fixes. Later fixes are the one count that needs
nobody to have read anything.

**Shape.** The tracing is already shared: `scripts/quality` and
`cmd/polako` both import `internal/quality`. Its report has no count for a
chosen set of PRs, so add one. `health -ledger` adds "fixed later" per
lens: its merged PRs that a later fix PR traces back to within 30 days,
joined by `issue-N` branch. `healthDue` skips a lens with 10 or more built
whose share fixed later is above the share for all the repo's run PRs. It
is worked out only when a pass would otherwise run, over the last 90 days.
The trace can't see every repo: it wants merge commits from `issue-N`
branches (`history.go:runBranch`) and counts Go, skills and scripts
(`trace.go:counted`). Where it can't see, `-ledger` prints "not measured"
and nothing pauses.

**Done when.** Temp-repo tests: a lens over the repo's share pauses, one
under doesn't, 9 built never pauses. A shallow clone, a repo that
squash-merges and one with no counted file each print "not measured".
`scripts/quality` prints what it printed before.

Depends on 10.

Estimate: M

## Considered and not proposed

**Counting approvals as proof, or reading anything into how fast one
came.** Neither shows a finding was read or was right.

**A log issue with one comment per pass, in place of the refs.** Anyone can
comment on a public repo, and two shifts can each create one. A ref takes
push rights and holds no text.

**Approving safe kinds without a person.** It removes a gate.

**Teaching the label pass which issues a run created.** It would spare an
issue filed by hand during a pass. It changes the gate `plan` and `health`
both rest on, so it wants its own design.

## Open questions

- 5 waiting, 20 commits, 3 of 10 and 10 built are picks, not measurements.
  This repo has no plain no to test the pause on.
- The binary closes only an exact key. A finding named another way the
  second time gets past it, and only the skill's reading of the list can
  stop it then.
- What a pass costs. The run records were not read.
- Both new writes were tried on this repo on 2026-12-21. Closing as a
  duplicate works. A ref under `refs/polako/` can be created, moved and
  deleted through `gh api`. GitHub moved it back with `force` false, so
  ticket 6 checks that itself.
