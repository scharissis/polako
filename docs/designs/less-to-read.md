# Less to read, and plainer: word limits that are counted, and writing rules with examples

Scope: the four skills that write for a person, `docs/writing.md`, the accretion helper, run records, `stats`, `scripts/quality`, the prose and budget tests, four eval cases · Behavior change: PR bodies, proposals and design docs get word limits. Each of those skills carries the same writing rules, with examples. A run checks its PR body against both before it opens the PR. The exit summary names anything over, `stats` shows the numbers, and `CLAUDE.md`, the skills and the docs can't grow without a one-line change a person sees.

Writing is cheap now and reading isn't. Everything polako writes lands on
one person: an issue to approve, a PR to merge, a design to accept, docs to
keep in mind. `docs/VISION.md` already asks that a feature make "the gates
cheaper to stand at".

Two things make the reading dear. There is a lot of it, and the length
rules are phrases that nothing can count. It is also hard to follow. The
sentences are short, but they are full of code names and of words polako
coined, and the rule that asks for plain writing gives no example.

This design gives each output a word limit that a tool counts, and one set
of writing rules with real examples.

## What exists today

Measured on this worktree at `f386af4`, 2026-12-20.

- **Limits are phrases**, under "House style" in four of the five
  `SKILL.md` files. implement-issue has "a PR body a reviewer reads in a
  minute". design-plan has "a document a reviewer reads in ten minutes".
  plan-backlog and review-health have "A child issue fits one screen".
  Nothing counts: `grep -rl 'len(strings.Fields('` over `cmd/polako`
  finds two test files, and no `evals/*/case.yaml` grades a length.
- **What the phrases produce.** Median prose words, with fenced blocks left
  out, from the `gh api` issue and PR lists. December's 88 run PR bodies:
  308. 152 `plan` issues: 323. 34 `health` issues: 230. 21 design docs:
  2,474, of which 1,306 are outside the tickets.
- **A PR body is mostly not its summary.** By heading, over those 88
  bodies: Summary 21% of the words, Design decisions 29%, Verification 29%,
  Scope 15%.
- **Sentences are already short. The names are what is hard.** A PR body
  averages 12 words a sentence, the README 9. But one word in 13 of a PR
  body is a code name, one in 10 of a `plan` issue and one in 7 of a
  `health` issue. In the README it is one in 40. An arrow stands in for
  words in 26 of the 88 PR bodies, and "accretion" appears in 29.
- **The writing rule has no example.** Each of the four says "terse, plain,
  informal English. Short sentences, plain words, active voice".
  `docs/writing.md` has a table of do and don't, for the docs only.
- **The text that teaches the style is the least plain.** Sentences over
  35 words, by `prose_test.go:proseProblems`: 43 in `CLAUDE.md`, 90 in
  implement-issue's `SKILL.md`, 167 in the docs pages, none in the README.
  That test holds only the README to 35 words.
- **Standing text grew.** September 1 to December 20: `CLAUDE.md` 2,177 to
  5,945 words, README and docs pages 19,082 to 45,559, the `SKILL.md`
  files 10,309 to 24,694. `skillbudget_test.go` caps each skill in words,
  and `docsbudget_test.go` caps each docs page in lines. Nothing caps
  `CLAUDE.md` or the docs as a whole.
- **One kind of run can count.** implement-issue has no `wc` in its grant
  (`flags.go:defaultTools`) but runs a helper it ships
  (`skills/implement-issue/accretion`). `plan` and `health` runs have no
  `go` (`plan.go:planTools`, `health.go:healthTools`).

## The answer in one paragraph

Each output gets a word limit. A PR body gets 200. A proposal gets 250, and
opens with 40 that a person can decide from. A design doc gets 1,300
outside its tickets and 200 a ticket. One block of writing rules, with
examples taken from real PR bodies, lives in `docs/writing.md`, and a test
keeps every skill's copy the same. implement-issue runs a helper on its PR
body before it opens the PR. The helper counts the words and lists the
sentences that break a rule it can see. The binary counts everything again
and records the numbers. Tests keep `CLAUDE.md`, the skills and the docs
from growing, in words and in long sentences. What a count can't see gets a
reader: a grader in the eval cases, and a row the maintainer adds to the
examples when something reads wrong.

## What this may read and write

- **PR bodies and issues (read).** The binary counts them. It edits nothing
  it doesn't edit today.
- **Run data (write).** Numbers on a record: words and rule hits. Never the
  text. `stats`, already a reader, shows them.
- **Eval cases (write, by PR).** A suite change, so a person runs it.
- **Invariants.** None changes.

## Inputs to try

- **A body that quotes a run.** `CLAUDE.md` asks a skill PR for its eval
  verdicts and a fix PR for its red run. 16 of the 88 bodies hold a fenced
  block, and all 88 hold polako's own marked blocks (`prranon.go`). Fenced
  blocks, tables and marked blocks don't count.
- **A body with `\r\n` line endings.** 8 PR bodies in the `gh api` list
  have them, PRs 655 and 656 among them. Sentences and blocks are found
  the same either way.
- **An epic.** plan-backlog and review-health let an epic body "run
  longer, because it is the design record for its children". The 17 that
  `plan` and `health` filed have a median of 699 words. An epic gets its
  own limit of 500, the shortest quarter of those.
- **A Dependabot PR.** Dependabot wrote its body (#795), and a fix run
  pushes to its branch (`dependabot_fix.go`). It is never counted.
- **A PR that argues an invariant.** `CLAUDE.md` says to "say so
  explicitly in the PR body". The run keeps the argument even when it
  takes the body over, and the exit summary names the PR.
- **A record from before the fields exist.** That is every record written
  so far (`metrics.go`). `stats` prints its new line only from records
  that have the fields.

## Drafted tickets

Ordered by dependency. Sizes are the shape of the work, not money.

### 1. One house-style block in every skill

**Problem.** Each skill's length rule is a phrase nothing can check. Its
writing rule has no example.

**Shape.** `docs/writing.md` gains one block. First the limits, blocks
and tables left out:

- PR body: 200 words. Its Summary comes first, at most 60.
- Proposal: 250 words, or 500 for an epic. It opens with a `Decide:` block
  of at most 40: what changes, the evidence, what could break.
- Design doc: 1,300 words outside its tickets, and 200 a ticket.

Then the rules, with real examples:

- Write whole sentences. Not "Not split." but "This PR doesn't split the
  file."
- Say what changes for the person first, and name code only where the
  reader must find it.
- Use words, not symbols. Not "566→586" but "grew from 566 to 586".
- Explain any word this repo coined, such as "accretion check".
- Don't use dashes as glue.

Each "House style" and the matching line in `CLAUDE.md` carry the block
in place of the phrases and of "terse". `repo_test.go` asserts the copies
match. Tests pinning the old wording change too.

**Done when.** The four skills' eval cases pass under `evals/run.sh`.

Estimate: M

### 2. The run checks its PR body before it opens the PR

**Problem.** A run is told the limit and the rules, and has nothing to
check either with.

**Shape.** `skills/implement-issue/accretion`: a `-prose <file> -max N`
mode. It prints the word count, then one line per hit. A hit is a sentence
over 35 words, or one where a third or more of the words are backticked
code names. An arrow, a dash used as glue and a word on `prose_test.go`'s
list are hits too. It exits non-zero when over the limit. `SKILL.md` Phase
3: run it on `.polako-scratch/PR_BODY.md` before `gh pr create`, cut to the
limit and rewrite each hit, once. A body that argues an invariant keeps
the argument and may stay over. With no `go` on the machine it skips, as
the accretion step does. The rules are one package that the binary and
`prose_test.go` also use.

**Done when.** Helper tests cover each kind of hit, a fenced block, a
table, a marked block and `\r\n` line endings. The skill test asserts the
step. `clear-issue` passes under `evals/run.sh`, quoted with spend.

Depends on 1.

Estimate: M

### 3. The binary counts what was written, and says so

**Problem.** `plan` and `health` runs have no tool to count with, and a
limit nobody measures drifts.

**Shape.** `cmd/polako`: after a PR opens or a run pushes to it, count its
body with ticket 2's package. Never a Dependabot PR. A design run's PR
also gets its doc counted, outside the tickets and per ticket
(`planitems.go:parseDocItems`). In the label pass
(`labelpass.go:normaliseProposals`), count each new issue, an epic against
its own limit. Over the limit: one line in the exit summary naming it. Add
the word count and the hit count to the issue record and the `plan` and
`health` records (`metrics.go`), numbers only. `stats` prints the median
words and the hits per 100 words, and `-by version` splits them. Document
the fields in `docs/run-data.md`.

**Done when.** Fake-`gh` tests:

- An over-limit PR body and issue are named, and an under-limit one isn't.
- polako's marked blocks and a Dependabot PR aren't counted.
- An epic is held to 500 words.
- A design doc over either limit is named.

`stats` prints the line from fixture records, and nothing from records
without the fields.

Depends on 2.

Estimate: M

### 4. Ceilings on the standing text that follow it down

**Problem.** `CLAUDE.md` and the docs as a whole have no ceiling, nothing
limits long sentences outside the README, and the ceilings that exist
never record a cut.

**Shape.** `docsbudget_test.go`: a word ceiling for `CLAUDE.md` and one for
README plus `docs/*.md`. Each is set the way `skillbudget_test.go` sets
one: today's count plus about 3%, rounded up to the next hundred. A count
more than 5% under its ceiling fails too and prints the new ceiling, the
count plus 3%, so a cut lowers it in the same PR. `skillbudget_test.go`
gets the same lower bound. review-health is 5.5% under its ceiling today,
so that one drops from 4,400 to 4,300. `prose_test.go`: for `CLAUDE.md`,
each `SKILL.md` and the docs pages, the number of sentences over 35 words
can't rise, counted by its own sentence rule. Raising any of these stays
a one-line change.

**Done when.** The tests pass at today's sizes. They fail on a scratch
copy cut to 6% under its ceiling, one word over it, or one long sentence
up.

Estimate: S

### 5. Print the reading load by month

**Problem.** Nothing shows whether the repo is getting shorter or plainer,
so no change can be said to have helped.

**Shape.** `scripts/quality`: a second table, by month and for the last
commit. It counts words and sentences over 35 words in three places: the
agent file (`CLAUDE.md`, or AGENTS.md where a repo uses that), README plus
docs pages, and the `SKILL.md` files. It also counts lines of non-test
code. `-json` carries the same. One paragraph in
`docs/continuous-improvement.md`, Pillar 5.

**Done when.** The script's tests cover a temp repo with two months of
commits. Run here, it prints the September and December figures above.

Estimate: S

### 6. Health proposes the same ceilings in other repos

**Problem.** These ceilings protect polako. A repo polako works in gets
none, and health proposes a check only for code size.

**Shape.** `skills/review-health/SKILL.md`, "Propose the gate": when a repo
has no ceiling on its docs or its agent files, one finding proposes it, in
that repo's own test framework, with the count taken that day. When the
cap cuts a batch, findings that delete go first and pure moves go last.

**Done when.** `health_skill_test.go` asserts the wording. `review-health`
passes under `evals/run.sh`, quoted with spend.

Estimate: S

### 7. A grader reads each case's output cold

**Problem.** No count can tell whether a sentence reads naturally.
`docs/writing.md` calls that "the reviewer's job", and the reviewer is the
one short of time.

**Shape.** One grader line in each of `evals/clear-issue`, `plan-vision`,
`review-health` and `design-plan`: someone who has not seen the code can
say, from the opening block alone, what changes for a person using the
tool. It fails when the block needs a function or file name to make
sense, or when a sentence has no subject or no verb. This is a suite
change, so the PR defers to a person, who runs each case three times.

**Done when.** The PR body quotes the twelve verdicts and the spend. A
case that fails names the rule in ticket 1 to tighten.

Depends on 1.

Estimate: S

## Considered and not proposed

**A readability score as the gate.** By the usual index (words a sentence
plus the share of long words) PR bodies already score easier than the docs
pages, 25 against 34. It would pass what is hard to read.

**A model pass that rewrites each body.** It costs a run per PR. The
helper costs nothing.

**Rewriting `CLAUDE.md` and the skills in one go.** They hold the
invariants, and a full rewrite needs the whole eval suite. Ticket 4 takes
them down as they are touched.

## Open questions

- The limits are picks. Each sits at the shortest quarter of today's. The
  design doc's also leaves room for the section the template has since
  gained, so 1,144 becomes 1,300. This doc and the health loop doc both
  fit.
- Whether a 250-word proposal still gives a run enough to build from. The
  eval cases will say.
- Whether "terse" is what clips the sentences. Nothing here shows it.
  Ticket 1's eval runs will.
- "A third or more code names" is a pick. 35 words is the README's own
  number.
