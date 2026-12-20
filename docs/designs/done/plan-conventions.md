# Plan conventions: where plans live and how they say they are done

Scope: docs layout, `status`, the drain's container-close step, the
`plan-backlog` skill · Behavior change: `status` gains a section; a drain
files one extra `proposed` issue when an epic closes

Five plan documents sit under `plans/`, a sixth under `docs/designs/`. Every one
says `Status: proposed`, including two whose work shipped months ago. Nothing
reads that line, so nothing corrects it. A reader cannot tell what is done,
what is in progress, and what is a stale idea, and the repo has no rule for
when a plan document leaves.

This document fixes that with one convention for this repo and any repo
polako runs in. The rule that makes it hold: **a plan's status is never
written down. It is derived from the issues that name the plan.**

## The convention

- **`docs/VISION.md`** is the one long-range document: what stays true, where
  it goes next. It has no status and is never "done".
- **`docs/designs/<topic>.md`** is one document per initiative. A plan is the
  vision for its own batch: `polako plan -design docs/designs/<topic>.md`.
- **No `Status:` line, no `Tracking:` line, no index file.** `polako status`
  is the index. A line nobody writes cannot go stale.
- **Phases are task lists.** `- [x]` / `- [ ]` inside the document, which
  GitHub renders. This is the one hand-maintained progress marker, and it is
  optional.
- **A done design moves to `docs/designs/done/`, unchanged.** Behaviour that
  is now true moves into `docs/` proper; the rationale stays where a path can
  reach it. Nothing is deleted. The folder is the status, and done is
  terminal, so it can't rot.

The header keeps `Scope:` and `Behavior change:`. Those describe the plan,
not its progress, and do not go stale.

## Derived status

Every issue `plan` creates ends with a footer:

    Proposed by polako plan from docs/designs/foo.md @ 1a2b3c4 — edit freely; remove the `proposed` label to queue it.

That footer is the pointer, running from issue to document. Reverse it and a
document's state falls out of GitHub alone.

A hand-filed issue counts too when its body links the doc by path —
`docs/designs/foo.md`, its `done/` path, or a full GitHub URL to the file
(issue #837). The search asks for `docs/designs` only, so a body naming
just the old `docs/plans/` path isn't found. Three kinds of link don't count:
an issue labelled `design` (the doc's own request), a retire issue, and
anything not opened by an `OWNER`, `MEMBER` or `COLLABORATOR` — on a public
repo anyone can mention a path. An issue with a footer counts only for its
footer's doc. Links only feed the state below; retire stays footer-only.

| issues naming the doc | state |
|---|---|
| none | draft |
| all still `proposed` | proposed |
| any open past the gate | active |
| all closed | done |

`polako status` gains a plans section: one line per file under
`docs/designs/`, its derived state, its container issues, and the count of open
children. A document with no issues prints as draft. A document under
`docs/designs/done/` prints as done, whatever its footers say. An issue whose
footer names a document found in neither place prints under a final "gone"
line so a deleted plan's leftovers are visible.

Performance: one call, not one per document. `gh issue list --state all
--search '"Proposed by polako plan from" in:body' --json
number,state,labels,body` returns every stamped issue in one search request
and the grouping by path happens locally. Bounded by `--limit`; a repo past
the bound prints a warning naming the bound rather than a wrong state. The
search index lags a write by seconds to a minute, which is fine for a
human-facing report. Nothing on the drain's per-issue path calls this.

Links take one more call: a GraphQL search for `"docs/designs" in:body`,
leaving out footer issues and `design` requests so they don't use up the
bound, since only GraphQL says who opened each issue. One page of 100. Past that,
or if the call fails, `status` says so and names no draft, since a missed
link could only make a planned doc look unplanned.

The footer becomes a contract, like `issue-N` branch naming: the binary
parses it, `repo_test.go` asserts the skill still writes it, and `CLAUDE.md`
names it. A hand-written epic for a hand-written plan joins the derivation by
carrying the same line, which is the one manual step left, and only for
issues that were manual already.

## Retire on close: garbage collection

A `work` shift looks for finished designs at its start, after each issue it
finishes, and right after it closes an epic (`retire.go`). A document in
`docs/designs/` whose naming issues are all closed — the `done` row of the
table above — gets one issue:

    docs: move docs/designs/foo.md to done/ — every issue it proposed is closed

Filed ready, not `proposed` (issue #834): the shift's `-label` when it has
one, nothing otherwise, so the same shift or the next works it. Its body is
fixed wording built from the path, plus the epic that closed when there was
one: `git mv` it to `docs/designs/done/`, fix inbound links, move behaviour
that is now true into `docs/`. The human step is merging the PR. That's
safe without the gate because nothing in the body comes from issue text,
and the result is still one PR a human merges.

Filed at most once per document, ever: the body carries a `<!--
polako:retire -->` marker and the doc's footer, and any retire issue naming
a doc, open or closed, stops another. Closing one unmerged is how a human
says no. Within a shift a memo covers the search index's lag.

Two things make it wait (issue #913, `retirewait.go`). An open PR that
changes the doc would conflict with the move, and uncommitted edits to the
doc in `-dir` would make the mirror's `--ff-only` refuse once it merges. So
the sweep skips such a doc, logs `Not retiring <doc> yet: PR #N changes it`
(or `: it has local edits in <dir>`), and tries again next sweep. One `gh pr
list` per sweep, the newest 200 and never a fork's; if it fails, nothing
is filed that pass. `status` shows
the wait: `done, retire waits on #N` with no ask, since the merge clears
it, or a `needs you` ask to stash the edits or commit them on a branch (a
commit on the mirror's default branch wedges it the same way). Edits in other
clones or unpushed branches are out of reach; git's rename detection
carries them across a rebase anyway.

Only footers on issues an `OWNER`, `MEMBER` or `COLLABORATOR` opened count
toward "all closed". Anyone can write a footer on a public repo; without
this a stranger could open and close one naming a draft and get it
retired.

Two cases the rule does not reach, on purpose. A container a human holds
(`needs-human`, still `proposed`) is never auto-closed, so its doc never
looks finished. And a plan that shipped through hand-filed issues without the
footer never retires: those issues move its state in `status`, but retire
reads footers alone.

For those, and for a design the sweep skips on trust or label, a person
files the same issue by hand: `polako plan -retire docs/designs/foo.md`
(issue #911, `plan_retire.go`). The trust rule doesn't apply there, since
the operator picked the doc and no footer decides anything. It still files
once per doc, refuses while an issue naming the doc is open or while
either wait above holds, and carries
the marked gate label, never `proposed`.

## Work items

Each is one PR. Order matters only where noted.

- [ ] **Move plans under `docs/`.** `plans/*.md` and `docs/plans/*.md` become
  one `docs/plans/` directory. Fix the three inbound links (README,
  CLAUDE.md, docs/run-data.md). Strip the `Status:` lines. Delete
  `plans/run-data-capture.md`: the recorder and `stats` shipped and
  `docs/run-data.md` describes them. Move `plans/experiments.md` and
  `plans/continuous-improvement.md` to `docs/`: one is a ledger, the other
  is the ritual the README already links to as documentation. Neither is a
  plan.
- [ ] **Footer parsing as a contract.** A function that reads the footer out
  of an issue body and returns the document path and SHA, tolerant of
  trailing edits, strict about the leading phrase. `repo_test.go` asserts the
  skill template and the parser agree on the wording. `CLAUDE.md` lists it
  under invariants beside `issue-N` branch naming.
- [ ] **`status` plans section.** The derivation above, one search call,
  bounded, with the "gone" line. Also in `status -json`. Documented in
  `docs/reference.md` under `status`. Hermetic tests through `fakeCLI`.
- [ ] **Retire on close.** The extra step in `closeFinishedContainers`,
  gated on the footer, at most once per document. Named in the exit summary
  and in `docs/behaviour.md`. Depends on the footer parser.
- [ ] **The convention travels.** `plan-backlog`'s `SKILL.md` states the
  layout in a few sentences: vision at `docs/VISION.md`, one plan per
  document under `docs/plans/`, no status line, `polako status` is the index.
  `docs/reference.md`'s `plan` section says the same. Eval case for the skill
  wording change, scores quoted in the PR.
- [ ] **Triage the survivors.** `backlog-fill.md`: tick phases 0–2, leave
  phase 3 with its epic. `token-spend.md`: check whether its drafted tickets
  were filed; if so they carry no footer, and the doc gets a one-line note
  naming them. `terminal-output.md`: check against what 0.10.0's follow-ups
  shipped; delete if done, tick phases if partly.

## Out of scope

- A `polako plan` that edits the document it planned from. A plan run
  creates issues and nothing else.
- The drain committing a status change. Nothing merges itself, and the
  default branch is a mirror.
- A GitHub Action or hook. State would then live in two places and one of
  them off the machine.
- Health issues. They come from the code, not a document, and have no plan
  to derive.
