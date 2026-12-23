# Continuous improvement: closing the loop from run data to better shifts

Scope: mostly ritual, plus small additions to the recorder
and `stats` · Behavior change: none to the work loop — that is the point

polako now measures itself. Every run writes a record, every terminal issue
writes another, `stats` rolls them up by issue, model, tag, shift and reason,
`-runs` lists every run with the session id that reopens it, and `status` says
where the backlog stands from GitHub alone. The question that started this document
was "should we store and review logs of previous runs?" — and the honest
answer is that the storing is done, half by us and half by the Claude CLI,
which already keeps every session transcript on disk keyed by the session id
our records carry. What does not exist yet is the **loop**: nothing routinely
turns those records and transcripts into changes, verifies the changes did
what they promised, and ships them.

This document designs that loop — measure → review → hypothesize → change →
verify → ship — and is explicit about which parts are code and which are
ritual. Most of it is ritual. That is deliberate: the invariants that make
polako trustworthy (write-only telemetry, no text in records, state in GitHub)
survive precisely because the improvement loop runs through the operator and
the backlog, never through the supervisor reading its own telemetry.

## Goals

1. **Every shift teaches something.** A parked issue, an outlier-expensive
   run, or a crash is reviewed while its transcript is fresh, and the finding
   becomes an issue on this repository — which polako then works. The loop is
   self-hosting by construction.
2. **Skill and configuration changes are measured, not hoped.** The eval suite
   gates skill text; `-run-tag` discipline makes before/after batches
   comparable; the numbers that settle a comparison are trustworthy.
3. **The invariants come out untouched.** No new telemetry readers beyond the
   three CLAUDE.md names (`stats`, the plan report's pricing line and
   `status`'s last-shift line), no work-loop reads, no self-tuning, no third destination off the
   machine, no issue or PR text in a record — reviewing text means following
   a session id to the CLI's own files, never copying text into ours.

## Pillar 1 — the eval suite's first green run

The highest-leverage item in this plan is not new; it is finishing one that
exists. `evals/` grades what a real skill run leaves behind — thirteen cases now,
across all four shipped skills. It has run in full once, by hand through
`evals/run.sh` on 2026-08-28 (32/34, both reds genuine skill findings).
Issue #77 ported it to `claude plugin eval`, the CLI's own runner: the cases
are written to the CLI's schema, `evals/plugin-eval.sh` runs them, and
`run.sh` grades by the CLI's rules, so the two agree. By 2026-09-24 every
case had passed, the nine the CLI runs under it and `visual-change` by hand,
though not all in one run.

The work, in order:

- One budgeted session over every case, under both runners (issue #77):
  `--case clear-issue` first, then the rest. Fix what the runs find. Done:
  the baseline, scores and cost per case, is in #77's PR body.
- One pass of the whole suite, green end to end, under the graders as they
  now stand. The #77 session's green runs came case by case, and some
  graders were reworded after theirs.
- The standing rule, now in CLAUDE.md's checking section: **a PR that changes
  a skill's `SKILL.md` runs the cases its change touches, and its body quotes
  the scores.** `--runs 3` when a case wobbles, because a flaky grader is
  worse than none: it teaches the habit of ignoring red.

Issue #311 landed the enforcement half of that standing rule: `evals/run.sh`
takes `--plugin-dir` and `--max-cost`, `Bash(evals/run.sh:*)` is granted in
`defaultTools`, and Phase 3 has an `implement-issue` run execute the touched
cases against its own worktree, passing `--max-cost 5` (which stops before
the next case once the spend so far reaches the cap — not a hard ceiling
inside one case), when its commits change a shipped `SKILL.md`. What is still
owed is that one clean pass.

The suite stays opt-in and out of the CI matrix, per the agreement on issue
#9 — it needs network, a real `claude` and money. The gate is the skill PR,
and again the publish PR of a release that changed a skill, never a push;
`evals/README.md`, "When to run it", has the full list.

## Pillar 2 — sums you can trust: the resume probe *(settled)*

**Closed 2026-08-27 on issue #78.** A `--resume`d run's result event reports
that invocation, not the session, so summing rows as `stats` already does is
correct and the footnote it used to print is gone. The evidence was a recorded resume pair, not the
disposable probe this pillar asked for, which never ran.

Nothing here blocks pillar 4 any longer: a tag comparison across batches with
different resume rates is comparing the resumes, not a bug.

## Pillar 3 — the shift retro: reviewing runs without storing text

The machinery for review shipped with 0.8.0; what is missing is the habit and
one field. The ritual, after each shift worth learning from:

1. `polako stats -by shift` — find the batch; `-by issue` inside it.
2. For every **parked** issue and every **outlier** (cost or runs well above
   the batch median): `stats -runs`, take the session id, and reopen the
   transcript with `claude --resume <session>` — or read it — and answer one
   question: *what would have let this run finish?*
3. Classify the answer. Skill wording, missing tool, supervisor logic, issue
   under-specified, model too weak for the step — each lands differently.
4. File the finding as an issue on this repository. polako works it. Issues
   #55, #56 and #57 are exactly this loop run informally — findings from
   reading what parked runs left behind — so the ritual is already proven;
   this plan only names it and makes it cheap.

Two design points keep this inside the invariants:

- **The session id is the pointer; the transcript is the CLI's.** polako
  never copies session text anywhere — not into records, not into issues.
  A retro that quotes a transcript into a GitHub issue is quoting the
  operator's own session by the operator's own hand, which is their call,
  not the tool's.
- **The one code change is a `park_reason` field** on the terminal issue
  record: an enum drawn from the park callsites (questions unanswered,
  conflict remediation failed, checks remediation failed, budget cap, retries
  exhausted, run left nothing — the exact taxonomy comes from reading the
  callsites, open question 2). Today `needs_human` is one bucket, so the
  single most actionable ranking — *what parks issues most* — cannot be
  computed. An enum is an identifier, not text, so the record rules hold; the
  schema grows additively, so old readers skip it. `stats` gains one line
  under `issues` showing the breakdown. This is the durable twin of issue
  #56, which puts the same information in the shift's log line; the two
  should land together or reference each other.

## Pillar 4 — experiments: tags with discipline

The comparison machinery exists — `-run-tag`, `-model`, `stats -by tag` — and
the method was settled early: batches over time with
honest labels, no A/B machinery. What is missing is the discipline that makes
the labels honest, and the ledger that stops the results evaporating:

- **The rule:** any change to a `SKILL.md`, the model, or a strategy knob
  (`-stall`, `-retries`, `-poll`, the caps) runs its next batch under a fresh
  tag. An untagged batch after a skill change can still be read by
  `stats -by version`, but only for skill text; any other change is lost.
- **The ledger:** `docs/experiments.md`, one row per experiment — tag,
  hypothesis, what changed, the `stats -by tag` verdict, decision. It is a
  document, versioned and reviewed like the rest of the docs; it is not
  orchestration state and nothing reads it. Ten rows of this beat any
  dashboard, at this scale.
- **The first two experiments**, chosen because the records can already
  answer them: *do remediation runs need the big model?* (the `reason` field
  splits `remediate`/`checks`/`review` runs from `implement` ones, and
  `model_usage` prices each) and *is the default `-stall` losing more to
  kills than it saves in hangs?* (the `stalled` status count against wall
  time, across two tagged batches).
- **Model drift is a report line; CLI-version drift is a recipe.** Every
  record carries the three versions in play, and the `no-skill` status
  exists because a CLI upgrade (2.1.85) silently changed behavior. CLI
  drift stays a documented one-liner (group status counts by
  `claude_version` — see [Recipes](#recipes) below), run in the retro after
  any upgrade; `stats` keeps its `-by` list short on purpose. Model drift
  used to be the same recipe, and it missed both times the inherited model
  moved — the one drift that moves cost 2×. So the default `stats` report
  now prints a `models` line whenever inherited runs resolved to more than
  one model ([run-data.md](run-data.md#reading-it-back-polako-stats)).

## Pillar 5 — quality past the merge

Merge rate is the headline number, and it is blind to the failure that
matters most: a merged PR that gets reverted, or immediately patched by hand,
counts as a win. The signal exists in GitHub — was a drained PR's merge
commit later reverted; did a follow-up commit touch the same files within a
week — and reading GitHub is what polako does everywhere else.

`scripts/quality.sh` (or `quality.ps1`) does the counting from git alone. It
reads each PR off the merge that landed it, so a `fix:` commit inside a
feature's own PR — most of them are review-gate findings — doesn't count as a
fix. A fix PR is traced to what it repaired by blaming the lines it changed.
It prints, per month and overall, PRs and fix PRs, how many fixes were traced
and how many repaired a fix, how many features needed a fix within 7 and 30
days, `fix:` commits per run feature PR, and the files whose PRs were most
often fixes:

```bash
./scripts/quality.sh -since 2026-08-24        # tables
./scripts/quality.sh -since 2026-08-24 -json  # the same, plus each fix's origin
```

| Flag | Default | Does |
| --- | --- | --- |
| `-since` | all history | count PRs merged on or after this date (`YYYY-MM-DD`) |
| `-ref` | `HEAD` | the commit whose first-parent history counts |
| `-repo` | `.` | the checkout to read (the wrappers run from the repo root) |
| `-json` | off | print one JSON document instead of tables |
| `-top` | 10 | how many hotspot files to list |

Release, publish and Dependabot PRs are left out. Only non-test Go,
`SKILL.md`, `scripts/` and `.github/` files are blamed or ranked. A fix whose
change is a pure addition is traced by the line above it, a weaker signal the
footer counts. A feature counts for a window only once it is that old. Reverts
it doesn't see: the [Recipes](#recipes) below still cover those.

A second table says how much there is to read, with a row for each month and
one for the last commit. A month is counted as its last commit left it. The
table gives words and sentences over 35 words for the agent file, the docs and
the skills, then lines of non-test code. The agent file is `CLAUDE.md`,
`AGENTS.md` or both, and the docs are the README plus `docs/*.md`. Words are
counted as the budget tests count them, and long sentences by the same code as
`prose_test.go`. Read it to see whether a rule about shorter or plainer text
did anything. It gates nothing.

Run it occasionally as part of the retro. Promote it to a verb or a `stats`
enrichment only when it proves it earns one — the same
wait-until-pulled-for that has kept `stats` small. It reads git and the
operator's screen and feeds no decision, so it sits with `status` on the
read-only side of the house.

## The cadence

| When | Do | Artifact |
| --- | --- | --- |
| After each shift | The retro: `stats -by shift`, reopen parked/outlier sessions, classify | Issues on this repo |
| Before a PR that changes skill text | The eval cases it touches (`evals/README.md`, "When to run it"), fresh `-run-tag` on the next batch | Scores in the PR body, a ledger row |
| After changing a knob or model | Fresh `-run-tag` | A ledger row with the verdict |
| After a `claude` CLI upgrade | The per-version recipe | A finding, or nothing |
| When the model changes | The table below | A `stats -by model` read, or a tagged batch |
| Occasionally | `scripts/quality.sh`; the post-merge audit recipe; `stats -since 168h` | Findings become issues |

### When the model changes

Inherit follows Claude Code's releases, so the model can move between two
shifts with nobody choosing it. It moved twice in four weeks
([model-selection.md](designs/done/model-selection.md)). The session line,
`status` and `stats` now say when it does; this is what to do then.

| When | Do |
| --- | --- |
| A new version ships in a tier | Nothing; the alias moves |
| `stats` or `status` shows a new model | Read `stats -by model` once it has ~70 merged issues |
| You set `-effort` and the model changes | Re-check it: levels don't carry across models (the API default is `medium` on Opus 5.5, `high` on Opus 5) |
| A new tier ships, or a price moves 25% or more | One tagged batch |
| You run a tagged batch | Keep it inside one model; `stats -by tag` notes it if the model moved under it |

Issue #53's self-contained HTML report is the thing that makes the periodic
glance cheap, and is already filed; this plan leans on it rather than
duplicating it.

## Recipes

Two of the cadence table's rows are one-liners over data polako already
writes. Neither is a verb or a flag, deliberately: a recipe earns promotion
by being typed often enough to resent, the same rule that has kept `stats`
small.

**After a `claude` CLI upgrade**, count run statuses by version. The
`no-skill` status exists because an upgrade once changed behaviour silently,
and this is what catches the next one. `stats` keeps its `-by` list short on
purpose, so this is a one-liner over the JSONL rather than a flag:

```bash
jq -rs 'map(select(.kind=="run")) | group_by(.claude_version)[]
        | "\(.[0].claude_version)  \(length) runs  " +
          ([.[].status] | group_by(.) | map("\(.[0]) \(length)") | join(", "))' \
  ~/.polako/metrics/*.jsonl
```

```
2.1.84  1 runs  ok 1
2.1.85  3 runs  crash 1, no-skill 1, ok 1
```

**Occasionally, audit past the merge.** Merge rate is the headline number and
it is blind to the failure that matters most: a pull request that merged and
was then reverted, or hand-patched two days later, counts as a win. GitHub
knows, so ask it. `scripts/quality.sh` (Pillar 5) counts the fixes from
git; these cover reverts and a single PR. Run them in the repository polako
is working:

```bash
# what polako merged (issue- is -branch-prefix's default)
gh pr list --state merged --search 'head:issue-' --limit 20 \
  --json number,headRefName,title,mergedAt

# did anything revert one of those merges?
git log origin/main --oneline --grep='^Revert' --since=4.weeks

# did somebody patch the same files soon afterwards? (one PR at a time)
# The window is the fortnight after *that* merge, not the last fortnight:
# anchored to now, an older PR reports a clean bill it has not earned. git
# cannot do the arithmetic — it reads '<date> + 2 weeks' as nothing and says
# nothing — so jq adds the fortnight in seconds.
pr=111
from=$(gh pr view "$pr" --json mergedAt --jq '.mergedAt')
to=$(gh pr view "$pr" --json mergedAt --jq '.mergedAt | fromdate + 1209600 | todate')
paths=$(gh pr view "$pr" --json files --jq '.files[].path')
# An empty $paths would drop the pathspec and list every commit in the window.
[ -n "$paths" ] && git log origin/main --oneline --no-merges \
  --since="$from" --until="$to" -- $paths
```

A hit is a finding, and a finding becomes an issue.

## What this plan deliberately does not do

- **No work-loop reads of telemetry, ever** — no self-tuning `-stall`, no
  "skip issues that look expensive". The moment a decision depends on a
  record, deleting the directory mid-shift changes behavior, and the
  write-only invariant is gone. Improvement flows through the operator and
  the backlog.
- **No text in records, and no new record fields that tempt it.**
  `park_reason` is an enum precisely so it never becomes a message.
- **No new telemetry readers.** `docs/designs/done/backlog-fill.md` argues the second reader
  (the plan report's pricing line) out loud; this plan adds none, and the
  audit recipe reads GitHub, not the record files.
- **No metrics service, no dashboards, no CSV export yet** — all parked in
  phase 4 below, and nothing here pulls for them.

## Implementation phases

Each lands independently green — gofmt, vet, full suite, README rows for any
flag, `claude plugin validate .` — per the standing convention.

**Phase 1 — verification, no production code.** The eval suite's first green
run (issue #77: a budgeted debugging session; fixes to `evals/` as they
surface; the CLI-unknowns section of `evals/README.md` deleted). The resume question is already closed
(issue #78), so what remains of this phase is the eval suite alone.

**Phase 2 — the one schema addition.** `park_reason` on terminal issue
records, the enum derived from the park callsites; the `stats` breakdown
line; tests over fixture JSONL including records without the field; landed
with or beside issue #56 so the log line and the record tell the same story.

**Phase 3 — the ritual, written down.** A short "Improving polako" section in
the README: the retro checklist, the tag rule, the per-version and post-merge
recipes. `docs/experiments.md` seeded with the two named experiments. The
skill-change/eval rule added to CLAUDE.md's checking section. Documentation
only — the phase exists so the ritual survives contact with a future operator
who was not in this conversation. (Issue #283 later cut the README down to a
landing page and moved the checklist, tag rule and both recipes here, into
this document's own "The cadence" and "Recipes" sections above. CONTRIBUTING.md
now points at them.)

**Phase 4 — pulled-for, not promised.** An audit verb; eval-score history beyond PR bodies; any retro automation (a skill that
drafts the finding issue from a transcript the operator hands it) — each
waits for the manual form to demonstrate the need.

## Open questions and verification tasks

1. **Resume semantics** — a pre-existing question, restated here
   because pillar 4 depends on it. One disposable resume settles it.
2. **The `park_reason` taxonomy.** Derive from the actual park callsites at
   implementation time rather than guessing here; seed with the obvious
   values and let the schema's additive growth absorb the rest. Verify one
   thing early: that every park path can name its reason at the point the
   label is applied, or the field will be `unknown` exactly where it matters.
3. **Transcript lifetime.** The retro leans on `claude --resume` reaching
   sessions from past shifts. Verify how long the CLI keeps transcripts and
   whether resume works across CLI upgrades; if retention is short, the retro
   moves from "occasionally" to "promptly", and the checklist should say so.
4. **Eval report diffing.** Check what `claude plugin eval` emits as a
   machine-readable report and whether two runs are comparable without hand
   work; if they are, the PR-body scores can be generated rather than typed.

This document alone is a docs change and bumps nothing.
