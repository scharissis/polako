# Auto-merge: polako merges its own move-only PRs once it has proved them

Scope: `cmd/polako` PR supervision, run records, `stats`, the invariant docs · Behavior change: on an issue a human labels `merge-when-proven`, polako writes a move proof into the PR body (M1) and then merges the PR itself once its own green check passes (M2). Every other PR still waits for a human.

`health` files size-budget issues (#842, #843). Their fixes move whole Go
declarations from one file to another and change nothing else. PRs #849 and
#850 were merged minutes after going green, on trust in a body that said "no
body changes". Meanwhile a drain waits on each open PR, so an unattended
shift stalls behind a PR nobody needs to read.

Today nothing merges itself, and that is written into CLAUDE.md, VISION.md
and the README. This design amends it for one class only: a PR whose diff
the binary itself proves is whole top-level Go decls moved between files in
one package dir. The proof is from the diff at the head SHA, never from a
title, the issue or the model. A human label on the issue is the opt-in, one
change at a time.

Two milestones. M1 (tickets 1–4) computes the proof and writes it into the
PR body, and merges nothing: a human can watch it agree with them for a
while. M2 (tickets 5–8) merges, says so, records it, and amends the docs.

## What exists today

Measured at `1f0eee5` and re-checked at `19eb533`, 2026-12-19.

- **No code merges a PR.** `supervisePR` (`pr.go:supervisePR`) polls
  `prStatus` and its `default:` arm is "green, waiting on a human". `gh pr
  merge` shows up only in tests and refusal lists; `flags.go` explains `gh
  pr:*` is never granted to a run because it carries merge.
- **A merged PR already has a path.** `superviseToClose`
  (`issue.go:superviseToClose`) handles `MERGED`: tidy sweep, terminal
  record, `-post-summary`, closing the issue. A merge by polako flows through
  the same arm on the next poll.
- **`prStatus` reads most of what a green check needs.** State, mergeable,
  mergeStateStatus, headRefOid, statusCheckRollup, reviewDecision, reviews,
  commits, author, comments (`prstatus.go:prStatus`). It does not read which
  checks are required.
- **Required checks aren't read anywhere.** `readBranchProtection`
  (`setup_advice.go:readBranchProtection`) reads classic protection only. A
  grep for `rulesets` in `cmd/polako` finds nothing. The rules endpoint
  wasn't called here (not granted: read, not run). The issue says this repo's
  ruleset lets admins bypass, and polako runs on the operator's token, so
  `mergeStateStatus` alone can't be trusted to mean "a human would be let
  merge".
- **polako's PR comments carry no marker.** `readCommands`
  (`prcommand.go:readCommands`) counts every trusted non-`/polako` comment as
  a reply; `summaryComment` (`metrics.go:summaryComment`) has no marker;
  remediation comments are free model text (`pr.go:prCommentHow`). Since
  polako comments as the operator, a login can't tell polako from the human.
- **A marked PR-body block already exists.** The ran-on block
  (`prranon.go:writeRanOn`, `spliceRanOn`) is written after the PR opens and
  after each remediation push. The proof block can use the same splice.
- **Run records don't say who merged.** `issueRecord` (`metrics.go`) has
  Outcome and PR facts, nothing on merge actor.
- **The sample PRs, checked by a throwaway go/ast comparer** (scratch only)
  on each merge commit against its first parent. All are Go-only, in
  `cmd/polako`, with no `.github/`, `go.mod`, build tags, `go:embed`, `init`
  or `iota`.
  - #849, #850, #574: pass. #849 moves into two existing files, so the rule
    must allow several destinations. #574's first commit left stray doc
    lines a later commit removed, so judge the head, not each commit.
  - #782: fails under the strict rule. Its code is identical, but comments
    changed outside file headers, one (`sizebudget_test.go`'s fileBudget
    note) rewritten in substance.
  - #354, #419, #573: fail. Each edits a function body and adds new decls.
- **Merge commits for the samples are in local history.** `git log --merges
  --grep` finds dcf3a13 (#850) and 88c23a7 (#849), so the checker can be
  replayed with git alone.
- **The Dependabot design uses `polako-automerge`** as a repo switch and
  GitHub's `--auto` (`docs/designs/done/should-we-add-dependabot-support-to.md`).
  Different trade; this design keeps clear of that name.
- **Lines that say nothing merges**, at `19eb533`: `CLAUDE.md:288–290` and
  `:297`; `docs/VISION.md:3–4`, `:9–11`; `README.md:14`, `:314–315`;
  `docs/behaviour.md:452`; `docs/hardening.md:23–25`, `:215–216`;
  `docs/security.md:62`, `:133`; `docs/releasing.md:180`, `:264`. Two more
  sit under `.github/` (`dependabot.yml:15`, the feature-request template)
  and are left alone, since this design never touches `.github/`.

## The answer in one paragraph

A human adds `merge-when-proven` to an issue. When polako's PR for it is
open, the binary fetches the head SHA and runs a go/ast proof over the diff
from the merge-base: every changed file is `.go` in one dir, no `.github/` or
`go.mod`/`go.sum`, and every top-level decl removed from one file reappears
byte-identical (doc comment included) in another, with nothing else changed
but imports, package clauses and file-header comments. M1 writes the verdict
into a marked PR-body block. M2 then checks green itself — every required
check from rulesets and classic protection passed at that SHA, required
approvals met, no standing changes-requested, no unmarked comment since the
last push — and runs `gh pr merge N --match-head-commit <sha>`, never
`--admin` or `--auto`. It comments the rule and proof, records the merge,
and `stats` counts it.

## What this may read and write

- **The issue's labels (read).** `merge-when-proven` is the only opt-in.
  polako never adds or removes it; a test holds every label write to that.
  It joins `proposed`, `needs-human` and `design` as human-applied state.
- **Local git (read).** `git fetch origin <branch>`, `git merge-base`, `git
  diff --name-status`, `git show <sha>:<path>`. Read-only; the main checkout
  stays a mirror.
- **Branch rules (read).** `gh api repos/{owner}/{repo}/rules/branches/{b}`
  plus `readBranchProtection`. An answer polako can't parse, or no required
  checks at all, means no merge, with a reason.
- **The PR body (write).** One block between `<!-- polako:move-proof -->`
  markers, rewritten per head SHA. Built from the proof, never from PR or
  issue text. Same destination as the ran-on block, so not a new one.
- **PR comments (write).** Every comment the binary writes gets
  `<!-- polako -->`; the remediation prompt tells the model to end its
  comment with it. An unmarked comment holds the merge, so a forgotten
  marker fails safe.
- **The merge (write).** `gh pr merge N --merge` (or `--squash` where merge
  commits are off) `--match-head-commit <sha>`. This is the amendment to
  *nothing merges itself*. The binary does it, never a run: no run's
  allowlist changes.
- **Run records (write).** Two fields on the issue record: who merged
  (`polako`), and the rule (`move-only`). Numbers and identifiers only.

## Drafted tickets

Ordered by dependency. Sizes are the shape of the work, not money. Tickets
1–4 are M1, 5–8 are M2.

### 1. M1: Add a go/ast move-only checker

**Problem.** Everything here rests on one pure question: is this diff only
whole top-level decls moved between files of one package dir? It has to be
answered from the code, not from anyone's claim.

**Shape.** New `cmd/polako/moveproof.go`: `checkMove(base, head
map[string][]byte) moveVerdict` over one dir's `.go` files. Parse with
`go/parser` (comments on). Key each top-level decl by kind and name (methods
by receiver type too; grouped `const`/`var`/`type` blocks as one unit, keyed
by their names). A decl passes when it vanished from one file and appears
byte-identical, doc comment included, in another. Fail on: any decl added,
removed or changed; any comment outside file headers that differs; an
`init` func that moved; a moved `var` whose initializer has a call (file
order sets init order); source and destination differing in `_test`-ness,
package clause or `//go:build` line; any file with `//go:embed` changes or
`import "C"`. File-header comments, imports and package clauses may differ.
The verdict carries decl count, files, and the first failure in plain words.
Table tests in `moveproof_test.go` cover each pass and fail case above, plus
cases shaped like #849 (two destinations), #850 (grouped consts, new file),
#782 (comment edit outside header) and #573 (split).

**Done when.** `./scripts/check.sh` passes; each listed case gives the
expected verdict; `sizebudget_test.go` budgets hold.

Estimate: M

### 2. M1: Prove a PR from git at its head SHA

**Problem.** The checker needs the two trees, taken from the exact commit
GitHub will merge, and the diff's non-Go shape has to be judged too.

**Shape.** `cmd/polako/moveproof.go` gains `proveMovePR(ctx, cfg, headSHA,
baseRef) (moveVerdict, error)`: `git fetch origin <branch>`, confirm the
fetched tip equals `headSHA` (from `prView.headRefOid`), take the merge-base
with the origin default branch, list changes with `git diff --name-status`,
and fail on anything outside one dir, any non-`.go` file, any path under
`.github/`, `go.mod` or `go.sum`, or a rename git reports as one file. Load
both trees with `git show` and call `checkMove`. A `-move-proof-live` test
flag (off by default, git only, no network) replays the local merge commits
for #849, #850, #574 (pass) and #354, #419, #573, #782 (fail).

**Done when.** Hermetic tests on a temp git repo cover pass, a stale head,
a `.github/` file and a two-dir change; the live test passes by hand on this
repo and its result is quoted in the PR body.

Depends on 1.

Estimate: M

### 3. M1: Write the move proof into the PR body

**Problem.** M1 has to show the proof where the reviewer reads, so a human
can see it agree with their own call before anything merges on it.

**Shape.** `cmd/polako/moveproof.go`: `writeMoveProof(ctx, cfg, prNumber,
v moveVerdict, sha)`, splicing a `<!-- polako:move-proof -->` block into the
body with the `spliceRanOn` helpers in `prranon.go` (generalise the marker,
don't copy the code). Lines: rule `move-only`, head SHA, pass or the first
failure, decl count, files. Call it from `supervisePR` (`pr.go`) once per
new head SHA, only when the issue carries `merge-when-proven`; add the label
name to `labels.go`. Best-effort like `writeRanOn`. Document the label and
block in `docs/behaviour.md`.

**Done when.** A fake-`gh` test shows the block written once per SHA, only
with the label, and rewritten after a push; a test asserts polako never
adds or removes `merge-when-proven`.

Depends on 2.

Estimate: M

### 4. M1: Mark every comment polako writes on a PR

**Problem.** polako comments as the operator, so the merge's "a human said
something since the last push" check can only tell them apart by marker.

**Shape.** Add a `<!-- polako -->` marker constant and `polakoMarked(body)`
in `prcommand.go`. Append it in `summaryComment` (`metrics.go`) and every
other binary-written PR comment; add it to the instruction in
`prCommentHow` (`pr.go`) so remediation comments end with it. Add
`humanSince(comments, t time.Time) bool`: an unmarked, non-bot comment newer
than `t`. Nothing calls it yet besides tests.

**Done when.** Tests cover each binary comment carrying the marker, the
prompt text naming it, and `humanSince` on marked, unmarked and bot
comments.

Estimate: S

### 5. M2: Check green the way a human merge would be checked

**Problem.** The operator's token may bypass rules, so GitHub's mergeable
state can say yes where a human would be refused. polako needs its own
check.

**Shape.** New `cmd/polako/mergegate.go`: `mergeGreen(ctx, cfg, view
prView) (ok bool, why string)`. Read required checks and required approving
reviews from `gh api .../rules/branches/<default>` and
`readBranchProtection`. Refuse when none are required or the answer can't
be parsed. Then: every required check `SUCCESS` on `headRefOid`; `mergeable`
is `MERGEABLE`; approvals meet the count; no standing `CHANGES_REQUESTED`
from anyone; `humanSince` false against the head commit's date. Extend
`prStatus` only if a field is missing. `why` is a short plain reason.

**Done when.** Fake-`gh` tests cover: no required checks, a required check
pending or missing at head, approvals short, changes requested, a human
comment after the push, a marked comment after it, and all green.

Depends on 4.

Estimate: M

### 6. M2: Merge a proven, green PR and say so

**Problem.** This is the amendment itself: polako merges one class of its
own PRs. It has to pin the SHA it proved and leave a trace a human can read.

**Shape.** In `supervisePR`'s `default:` arm (`pr.go`), keep the function
under its budget by calling a new `tryAutoMerge(ctx, cfg, prNumber, view)`
in `mergegate.go`: label present, `proveMovePR` passes at `headRefOid`,
`mergeGreen` passes, then `gh pr merge N --merge --match-head-commit <sha>`
(`--squash` when the repo disallows merge commits; never `--admin`,
`--auto` or rebase). Before merging, post a marked comment: rule, SHA,
decl count, required checks seen. A refused merge logs the reason once per
SHA and waits as today. The next poll sees `MERGED` and runs
`superviseToClose` unchanged. Amend the docs in the same PR, each line from
"What exists today": `CLAUDE.md` *Nothing merges itself* (and the mirror
line at `:297`), `docs/VISION.md` lines 3–4 and the two-gates bullet,
`README.md:14` and `:314–315`, `docs/behaviour.md:452`,
`docs/hardening.md:23–25` and `:215–216`, `docs/security.md:62` and `:133`,
`docs/releasing.md:180` and `:264`. The PR body lists each line it changed.

**Done when.** Fake-`gh` tests: merge called with the pinned SHA only when
all three pass; a push between proof and merge makes `gh` refuse and the
PR waits; no label, no merge. A grep for "never merges" over those docs
finds only the amended wording.

Depends on 3, 5.

Estimate: L

### 7. M2: Record auto-merges in the run data

**Problem.** `stats` has to count these so the operator can see how often
the machine merged and whether any got reverted.

**Shape.** Add `MergedBy` and `MergeRule` to the issue record in
`metrics.go`, set by `tryAutoMerge`'s success path and carried to the
terminal record. Numbers and identifiers only. Document both fields in
`docs/run-data.md`.

**Done when.** A recorder test shows both fields on an auto-merged issue
and absent on a human merge.

Depends on 6.

Estimate: S

### 8. M2: Count auto-merges in stats

**Problem.** The record is only useful if the report shows it.

**Shape.** `stats` gains one line: auto-merged PRs, by rule, out of all
merged, in the chosen window. Update the report section in
`docs/run-data.md`.

**Done when.** A stats test over fixture records prints the line with the
right counts, and prints nothing extra when there are none.

Depends on 7.

Estimate: S

## Considered and not proposed

**Comment edits allowed (#782 passes).** The owner chose strict on #854.
Comments are load-bearing here, and an auto-merge is exactly where nobody
reads them. Cross-ref fixes go in a separate PR a human merges.

**Docs-only PRs.** `SKILL.md` is the product; a wording change moves model
behaviour and needs evals, not a diff check.

**Test-only PRs.** Tests run on dev machines and in CI with the operator's
environment; a test change is code that runs.

**Function splits.** A split changes a body. Proving behaviour-equal is a
different, much harder proof; #354, #419 and #573 are this shape.

**Release PRs.** A version bump moves every installed user. That stays the
human's call.

**A `work` flag or a marked repo label as the opt-in.** Either turns it on
for every change. A per-issue label ties each merge to a human call on that
change.

**`gh pr merge --auto`.** On a token that can bypass rules, GitHub may merge
at once, and `--auto` can't wait on polako's own check.

**`--admin`.** That is the bypass this design exists to refuse.

**Trusting `mergeStateStatus`.** Computed for the operator's token, which may
bypass the rules a human would face.

**Telling polako's comments apart by login.** polako comments as the
operator, so the login is the same.

**Any PR touching `.github/`, `go.mod` or `go.sum`.** These change what CI
checks or what builds, so a green check on them proves less.
