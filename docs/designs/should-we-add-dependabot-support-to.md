# Dependabot support: an opt-in pass over Dependabot PRs once the queue is empty

Scope: `work`, `status`, `setup` · Behavior change: with `-dependabot` on, `work` freshens and triages Dependabot PRs after its queue empties; `status` lists them always

Dependabot opens PRs that sit until a human gets to them. This repo has had
two, one grouped bump a month, and #795 has been open and green for over two
weeks. polako ignores them: the drain only follows `issue-N` branches.

Most of the machinery is there. polako already waits on PR checks, runs fix
runs on red ones, and knows when its queue is empty. What's missing is a way
to aim that at a PR no issue owns, without breaking Dependabot's own
management of it.

This design adds a pass that runs after `work` empties its queue. It asks
Dependabot to rebase each open PR, waits for checks, and then acts by mode.
Manual mode (the default) never merges: a green PR is reported ready, a red
one gets a `proposed` issue, a major bump gets a comment. Auto mode, turned
on per repo by `polako setup`, sets GitHub auto-merge on green minor/patch
bumps, runs a fix on Dependabot's branch when checks go red, and tells
Dependabot to ignore a major it won't take.

## What exists today

Measured on this worktree at `0aee07e`, 2026-12-17.

- **One ecosystem, grouped, monthly.** `.github/dependabot.yml` updates github-actions only and groups minors/patches into one PR, because "nothing merges itself here". `go.mod` has no requires.
- **Two Dependabot PRs ever.** `gh pr list --author app/dependabot --state all` shows #720 (merged by hand after 17 days) and #795 (open since 2026-12-01, all checks green).
- **Dependabot manages its own PRs until someone touches them.** #795's body says it rebases and fixes conflicts "as long as you don't alter it yourself", and lists `@dependabot rebase` / `recreate` / `ignore` comment commands.
- **Nothing in the binary handles them.** A Grep for `dependabot` under `cmd/polako` hits only a comment in `backlog.go:issueComment` and a `repo_test.go` check on `dependabot.yml`.
- **Supervision is keyed on issues.** PRs are found by `issue-N` head (`pr.go:prForBranch`); `supervisePR` and `pr.go:remediateChecks` take an issue number and build the branch as `branchPrefix+issue`. A `dependabot/…` branch fits none of it.
- **`status` can't see them.** `status.go:branchPRs` keeps only PRs on backlog branches.
- **The drain knows when it's done.** `drain.go:(*shift).pick` finding nothing calls `drain.go:reportNothingLeftToWork` — the hook for "after the queue empties".
- **polako's own freshen would orphan the PR.** `prupdate.go:updateBranch` uses GitHub's update-branch. On a Dependabot PR that counts as altering it, and Dependabot stops rebasing it.
- **A marked label is already a per-repo switch.** Claims turn on by a `polako` label whose description is `claimsLabelDescription` (`claims.go:readClaims`), created only on a yes to a default-no `setup -apply` question (`setup_claims.go`).

## The answer in one paragraph

`status` lists open Dependabot PRs with their check state. `work -dependabot`
adds a pass after the queue empties: for each open PR by the Dependabot app on
this repo, it comments `@dependabot rebase` once per head, waits for checks,
and acts by the repo's mode. The mode is the `polako-automerge` label: absent
means manual, present and marked means auto. `setup` offers it behind a
default-no question and reports whether the repo allows auto-merge. Manual:
green → "ready to merge" in the exit summary and `status`; red → one
`proposed` issue per PR head naming the PR and the failing checks; major →
one comment. Auto: green minor/patch → `gh pr merge --auto`; red → one fix
run pushing to Dependabot's branch, then ignore if still red; major →
`@dependabot ignore this major version`. Nothing is ever closed, and polako
never merges by its own hand.

## What this may read and write

- **Dependabot PRs.** Reads author, head, title, body and checks. Writes `@dependabot …` comments (fixed wording), and in auto mode `gh pr merge --auto` and a fix run's push. Only PRs by the Dependabot app with `isCrossRepository` false — its config is a file on the default branch a maintainer controls, so the public-repo gate isn't widened.
- **Nothing merges itself — bent, in auto mode only.** Auto mode lets GitHub merge a Dependabot minor/patch PR once required checks pass. A maintainer turns it on per repo through setup's default-no question; manual mode keeps the invariant whole. The PR that ships ticket 5 amends CLAUDE.md's invariant out loud.
- **`issue-N` contract — untouched.** The fix run pushes to `dependabot/…`, a branch the supervisor finds by PR number, not by name. No `issue-N` lookup changes.
- **PR text is data, and here it's upstream's.** A Dependabot body carries release notes anyone upstream wrote. No PR text goes into a prompt, a comment or a filed issue. The fix-run prompt carries the PR number, branch and failing check names; the run reads the diff and logs itself, as data.
- **Issues.** Manual mode files at most one `proposed` issue per PR head, built from fixed wording and identifiers. A `<!-- polako:dependabot=PR@SHA -->` marker in its body is the dedup, found by `gh issue list --search`.
- **`setup`.** Creates or marks one more label, on a yes only. Reads `autoMergeAllowed`; never changes a repo setting.
- **One issue in flight.** The pass runs only with the queue empty and does one PR at a time; the drain picks again after it.
- **State.** All in GitHub: the label, the rebase comment on a head, auto-merge being set, the marker. Kill it anywhere and it re-derives.

## Drafted tickets

Ordered by dependency. Sizes are the shape of the work, not money.

### 1. List open Dependabot PRs in `status`

**Problem.** Dependabot PRs are invisible to polako. Seeing them is useful in either mode, and the later tickets need the same query.

**Shape.** New `dependabot.go` with `listDependabotPRs(ctx, cfg)`: one `gh pr list --author app/dependabot --state open --json number,title,headRefName,headRefOid,isCrossRepository,statusCheckRollup`, cross-repo ones dropped. `status.go`/`statusrender.go` render a "dependabot" block: number, title, checks green/red/pending. Tests in `dependabot_test.go` and `status_test.go` with a fake `gh`.

**Done when.** `polako status` on a repo with an open Dependabot PR lists it with its check state; a repo with none prints no block; tests pass in `./scripts/check.sh`.

Estimate: S

### 2. Add the `polako-automerge` switch to `setup`

**Problem.** The merge mode is a per-repo choice a maintainer makes once, in `setup`, defaulting to manual.

**Shape.** `automerge.go`: `automergeLabel`, `automergeLabelDescription`, `readAutomerge(ctx, cfg)` returning manual/auto, the same marked-label read as `claims.go:readClaims`. `setup_automerge.go`: a setup row (manual / auto / auto but repo disallows auto-merge, from `gh repo view --json autoMergeAllowed`) and a default-no `-apply` question that creates or marks the label; `-yes` never turns it on. Docs in `docs/setup.md`. Tests in `setup_test.go`.

**Done when.** `setup` shows the row; `setup -apply -yes` leaves the label absent; answering yes creates it with the marker; an unmarked label of that name reads as manual.

Estimate: M

### 3. Add `work -dependabot`: rebase and wait after the queue empties

**Problem.** Dependabot PRs go stale and nothing asks Dependabot to refresh them.

**Shape.** `flags.go`: `-dependabot`, default off, documented in `docs/reference.md`. `drain.go`: when `pick` finds nothing and the flag is on, run `dependabotPass` before `reportNothingLeftToWork`. `dependabot.go`: per PR, comment `@dependabot rebase` unless a polako comment for this head already exists (`prcommand.go`'s comment read), then poll checks until settled under `-poll`. Green PRs go into the exit summary as "ready to merge". Never calls `updateBranch`. Tests in `dependabot_test.go` and `drain_test.go`.

**Done when.** With the flag off, a drain makes no Dependabot call. With it on, a fake `gh` sees one rebase comment per head across a restart, and the exit summary names green PRs as ready.

Depends on 1.

Estimate: M

### 4. Handle red and major PRs in manual mode

**Problem.** In manual mode a red bump needs a human-approved fix, and a major bump needs a human's eye, without polako touching Dependabot's branch.

**Shape.** `dependabot.go`: `bumpKind(title, body)` parsing Dependabot's "from A to B" / "Updates `x` from A to B" lines; anything unparseable is major. Red → `gh issue create` with `proposed`, a body of fixed wording plus PR number and failing check names, and the `<!-- polako:dependabot=PR@SHA -->` marker; skipped if the marker is already on an issue. Major → one fixed-wording comment saying it needs a human. Tests cover the parser on #720/#795-shaped titles, the dedup, and that no PR text reaches the issue body.

**Done when.** A red PR yields exactly one `proposed` issue across two drains; a major PR gets one comment; `./scripts/check.sh` passes.

Depends on 3.

Estimate: M

### 5. Auto mode: auto-merge green minor/patch PRs

**Problem.** With the switch on, a green minor/patch bump should merge without waiting for a human.

**Shape.** `dependabot.go`: when `readAutomerge` is auto and `autoMergeAllowed`, a green minor/patch PR gets `gh pr merge N --auto --squash` once per head. Auto-merge not allowed → manual behavior plus one log line saying why. Major → `@dependabot ignore this major version`, or `@dependabot ignore this dependency` on a grouped PR. Amend CLAUDE.md's "Nothing merges itself" and `docs/security.md` to name the exception. Tests in `dependabot_test.go`.

**Done when.** Auto mode on a green minor PR issues one `merge --auto` call; manual mode issues none; a repo with auto-merge off falls back with the log line; CLAUDE.md names the exception.

Depends on 2, 4.

Estimate: M

### 6. Auto mode: a fix run on Dependabot's branch

**Problem.** In auto mode a red bump should be fixed in place, and given up on if the fix doesn't take.

**Shape.** `pr.go`: split the branch name out of `remediateChecks` so it can take a branch instead of `branchPrefix+issue`; a `dependabotFixPrompt` carries the PR number, branch and failing check names only. One fix run per head. Still red on the head it pushed → `@dependabot ignore this major version` / `this dependency`, the Q3 auto answer. Tests in `pr_test.go` and `dependabot_test.go` with `fakeClaude`.

**Done when.** A red PR in auto mode gets one fix run on its own branch; a second red after it gets the ignore comment and no second run; the prompt holds no PR body text.

Depends on 5.

Estimate: L

## Considered and not proposed

**A new verb (`polako deps`).** More interface for about one PR a month here; the drain already has the waiting and fix-run machinery.

**update-branch to freshen.** Dependabot stops managing a PR anyone else touches; `@dependabot rebase` keeps it Dependabot's.

**polako merging directly (option 1c).** Polako would pick the moment. Auto-merge leaves that to GitHub's required checks, which is the smaller bend.

**Mode in a repo file or a `work` flag.** A file needs a setup PR and a tree read on every drain; a flag isn't per repo and isn't decided in setup. A marked label is the claims precedent.

**Closing PRs polako won't take.** `ignore` stops the next one too; closing just gets the same bump reopened.

**On by default.** It writes on PRs polako didn't open; `-dependabot` keeps that the operator's call.
