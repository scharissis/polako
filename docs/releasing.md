# Publishing and versioning

The repo ships two artefacts — a Claude plugin and a Go binary — and they share
one version number, the `version` field in
[`.claude-plugin/plugin.json`](../.claude-plugin/plugin.json). That field is the
source of truth; everything else is derived from it.

The plugin is the versioned unit and the skill versions with it — skill
frontmatter carries no version of its own, and shouldn't grow one. The binary
takes the same number. **One number, one commit, two artefacts.**

That version is also the *update signal*: Claude Code caches an installed plugin
under its version and skips anything that resolves to the same string. Commits
that land on `main` without a bump reach nobody. Bumping the field is the only
thing that moves an installed user.

So a release is **overdue** once a change touching `skills/` or `cmd/` has
sat on `main` above the newest release tag for more than a day. Test-only
changes and a release already in flight (`plugin.json` bumped, tag not yet
cut) don't count; the day of grace lets a morning's fixes batch up.
[`scripts/releasedue`](../scripts/releasedue/main.go) checks it, and its exit
code is the answer: 0 not overdue, 1 overdue, 2 it can't tell (a shallow
clone, say). By hand:

```bash
go run ./scripts/releasedue
```

`go run` turns a 2 into a 1, so `go build` it first if that matters.

### The morning job

*Release due* ([`release-due.yml`](../.github/workflows/release-due.yml))
runs that check each morning, and from the Actions tab. It looks at every
open `release-X.Y.Z` PR, not only the next version's, since `auto` can move
from a patch to a minor as features land.

- **Overdue, no release PR open:** it runs *Start a release* with the `auto`
  bump. Nothing ships until a person merges that PR.
- **A release PR is open, holds only the workflow's own commit, and
  something merged since:** it rebuilds the PR, since those merges ship in
  the release but its notes never name them. The branch's one commit is
  redone in place, at the PR's own version. Only if `auto` now asks for a
  higher one (a `feat:` merged since) does a new PR open, and the old one is
  closed, naming it. A rebuild never lowers a version a person picked.
- **A person pushed to the release PR:** it's left alone. The run's summary
  lists the merges its notes miss.
- **The last release PR was closed unmerged:** that means "not yet". It
  waits until another change on `skills/` or `cmd/` merges.

A rebuild pushes with `RELEASE_TOKEN` when the secret is set, since a push
made with the workflow's own token starts no checks; without it, it
dispatches `ci.yml` onto the branch, the same fallback a new PR gets. If the
job can't tell or can't open the PR, its own run goes red. CI doesn't: an
overdue release no longer fails the test suite or turns the README badge
red.

## Cutting a release

A release is two merged PRs — one that cuts it, one that publishes it — with
workflows doing everything in between. Nothing releases on its own: the
pipeline only moves when the version in `plugin.json` changes on `main`, so
ordinary merges never cut anything, and bumping that field stays the
deliberate act it always was.

**One-time setup, per repository:** the workflows open PRs, and GitHub forbids
a workflow's own token that by default, whatever permissions the workflow asks
for. Enable it once — *Settings → Actions → General → Workflow permissions →
Allow GitHub Actions to create and approve pull requests* — or:

```bash
gh api -X PUT repos/{owner}/{repo}/actions/permissions/workflow -F can_approve_pull_request_reviews=true
```

Until then, *Start a release* and the publish step fail at `gh pr create`;
each says so, names the checkbox, and deletes the branch it pushed so a re-run
starts clean.

**Optional, but worth it:** a `RELEASE_TOKEN` repository secret holding a
fine-grained personal access token — this repository only, *Contents* and
*Pull requests* read/write, nothing else. With it, the workflows open the
release and publish PRs as **you** rather than as `github-actions[bot]`, which
matters because GitHub holds every bot-authored PR's `pull_request` CI behind
an *Approve workflows to run* button on a private repository, with no setting
to turn that off. Your-token PRs run CI on their own; without the secret the
pipeline still works and each PR carries that one approval click. Mind
the token's expiry date: an expired one fails the PR-opening step loudly, and
refreshing the secret is the fix.

**Then require the smoke check,** so a red smoke run blocks the publish instead
of waiting to be noticed: *Settings → Rules → Rulesets* (or *Branches*, for a
classic rule on `main`) → *Require status checks to pass* → add `smoke`, from
*GitHub Actions*. Only a publish PR runs it. Every other PR reports it as
skipped, which GitHub counts as passing, so nothing else waits on it. Keep
`RELEASE_TOKEN` set if you do: a bot-opened release PR runs no `pull_request`
workflows on its own, so a required check can sit unreported there.

**And turn on auto-merge** (*Settings → General → Allow auto-merge*) to let
the publish PR merge itself. *Release* switches it on for the publish PR only
when `smoke` is a required check on `main` and no skill files changed since
the release installs resolve to now. Required checks are what auto-merge
waits on, so without the first a publish PR would merge untested, and with
skill files changed a person reads the [evals](#evals-on-the-publish-pr)
before merging. Either way the PR stays
open for you, the old default. If auto-merge is off for the repo, the
workflow says so in a comment on the PR and leaves it to you.

| Tag | Who needs it |
| --- | --- |
| `polako--v0.4.0` | The Claude plugin tooling. `claude plugin tag` creates it, and refuses if `plugin.json` and the marketplace entry disagree. It is also what the marketplace entry's `ref` pins to, and what a `dependencies` range would resolve against. |
| `v0.4.0` | Go modules — `go install ...@v0.4.0` only resolves semver tags — and the trigger for the binary release workflow. |

1. **Start a release** — Actions → *Start a release*, or let
   [the morning job](#the-morning-job) open it. The bump defaults to
   `auto`: minor if any `feat:` (or breaking `!:`) commit landed since the
   last release, patch otherwise, never major. Pick one by hand when that
   reading is wrong ([What to bump](#what-to-bump)). It opens the release PR: one
   `chore(release): X.Y.Z` commit that bumps
   [`plugin.json`](../.claude-plugin/plugin.json) and writes the
   [`CHANGELOG.md`](../CHANGELOG.md) section, and does nothing else — folded
   into a feature commit, no commit would mean "this is X.Y.Z". The section is
   GitHub's release notes for the range: every merged PR as a linked bullet
   with its author and the issues it closed, capped by a compare link, with
   the previous cycle's release and publish PRs filtered out as plumbing. The
   PR body repeats those bullets, grouped by the PR title's type — Breaking
   changes, Features, Fixes, Docs, Refactors, then Other, empty ones left
   out — so the notes read without opening the diff. The same PR written by hand works identically; the workflow is a
   convenience, the PR is the contract.

2. **Read the notes, add what only a person can, then merge.** The linked
   list is complete on its own; what it can't say is what a change means for
   an unattended machine, so add an **Operator impact** line when the release
   changes what a run does (the changelog's own preamble says why) — say what
   an operator should do about it, which is almost always `polako update`.
   Merging
   the release PR is the act that cuts the release: *Cut a release* sees the
   new version, refuses while the changelog section is missing or
   `claude plugin validate` objects — before either tag exists — then pushes
   both tags on the merge commit and hands `vX.Y.Z` to *Release*, which
   cross-compiles the five targets with the tag stamped in, writes a
   `checksums.txt` over them, publishes the GitHub release with the
   changelog section as its body and all six assets attached, and opens the
   publish PR.

3. **The publish PR merges once its `smoke` check is green** — by itself
   when auto-merge is on and no skill files changed (see above), by your
   hand otherwise. It moves the
   `ref` in [`marketplace.json`](../.claude-plugin/marketplace.json) to the
   new tag, and merging that one line is what moves plugin installs onto the
   release — `polako update` too, which reads that `ref` and names the
   previous release as the newest until this merges. It doesn't gate
   everything: the `vX.Y.Z` tag and GitHub release went public in step 2, so
   `go install ...@latest` and the Releases page already serve X.Y.Z. The
   check is the
   *Smoke* workflow, run on the PR itself: every check CI can't make before
   the tags exist, from the five attached binaries' sizes, the downloaded
   one's `checksums.txt` sum and `-ldflags` version stamp, through
   `go install ...@vX.Y.Z` resolving, to the plugin installing with the ref
   moved and a session listing the skill, all against a throwaway
   `CLAUDE_CONFIG_DIR` so no machine moves onto the release early (it runs
   [`smoke.sh`](../scripts/smoke.sh); `./scripts/smoke.sh` asks the same
   questions from a checkout). The PR's body says what merging does, the
   release's changelog folded under a *What's in X.Y.Z* line, and, when skill
   files (`skills/`, tests aside) changed since the release installs resolve
   to now, a line per file naming the PR that changed it and the verb that
   runs it, and the verdicts of the [evals](#evals-on-the-publish-pr) for
   those skills. An unchanged `skills/` is no proof on its own, since a
   binary change can break a run too.

**To undo a release, ship a fix release.** Tags never move, so `go install
...@latest` and the GitHub release keep serving X.Y.Z whatever happens to the
`ref`. Reverting the publish commit only stops new pickups: fresh plugin
installs and `polako update` (which moves on any mismatch, not only when
behind) go back to the old version, but a machine already on X.Y.Z stays there
until someone runs `update`, and its update notice stays quiet, since it fires
only when behind.

Tagging and publishing are separate on purpose: a `ref` moved in the release
commit would have `main` advertising a tag that doesn't exist from the moment
it merges until the tag is pushed, and every install in that window fails. The
gap is also what gives the smoke run something to prove before any plugin
install moves onto the release.

**Every workflow in the chain is re-runnable.** Each re-derives where things
stand from GitHub — which tags, release and PR already exist — finishes what's
missing, and leaves what's done alone. A pipeline that died half-way is
recovered by re-running *Cut a release* from the Actions tab; *Release* can be
dispatched on the `vX.Y.Z` tag ref and *Smoke* on any version, the same way.
A publish PR's own `smoke` check re-runs from the PR, but a re-run reuses the
commit it first ran on. To pick up a `smoke.sh` fix merged since, bring the
branch up to date with `main` (the PR's *Update branch* button), which starts
a fresh run.

The by-hand path still works, and refuses in the same places.
[`release.sh`](../scripts/release.sh) / [`release.ps1`](../scripts/release.ps1) push
the same two tags once the release PR has merged — each refuses on a dirty
tree, a missing changelog section, and a Claude Code too old for `claude
plugin tag`, and runs `claude plugin validate .` before either tag exists,
because both tags go public before any CI sees them. Pushing `vX.Y.Z` by hand
triggers *Release*, so the two paths converge from there: binaries, GitHub
release, publish PR and its smoke check.

**Installs resolve to a tag, not to `main`.** The marketplace entry is an
explicit `github` source with a `ref`, so a version number identifies exactly
one commit and two people reporting `0.4.0` are running the same thing. This is
also what keeps the two halves together: `go install ...@latest` resolves to the
newest `vX.Y.Z` tag, so a plugin tracking `main` would drift from its binary by
construction. A test holds the `ref` to never being *ahead* of `plugin.json` —
lagging is the normal state between steps 2 and 4.

That pin is also why adding your clone as a local marketplace doesn't develop
against `main`: `claude plugin marketplace add ./` registers the marketplace
from the working tree, but the entry it reads is a `github` source with a `ref`,
so the install that follows fetches the *tagged release* from GitHub and the
tree is never read. To run the tip of a working tree, see
[Running both halves from a working tree](../CONTRIBUTING.md#running-both-halves-from-a-working-tree).

## Evals on the publish PR

`smoke.sh` proves the release installs. It says nothing about whether a
changed skill still does its job. So when a release changes a skill since the
one installs resolve to now, the **evals** check
([`evals.yml`](../.github/workflows/evals.yml)) runs that skill's eval cases
on the publish PR, from the tag: its harness, its cases, its skills. It
writes each case's verdict, the graders that passed and the spend into the
PR body, between `<!-- polako:evals -->` markers. A release with no skill
change runs nothing.

It needs one repository secret, *Settings → Secrets and variables → Actions*:

- `CLAUDE_CODE_OAUTH_TOKEN`, from `claude setup-token`, billed to that
  subscription, or
- `ANTHROPIC_API_KEY`, billed to that API account.

Without either, the body says no evals ran and the check passes.

Spend is capped at $10 a run, checked between cases, so the last case
can run past it. Set an `EVALS_MAX_COST` repository variable to change it.
A case the cap stopped shows as *not run*. Rough costs are in
[`evals/README.md`](../evals/README.md#when-to-run-it).

It's report-only. The llm graders are haiku majority votes, and a split vote
can flip one on an unchanged skill, so a red case means read the run (the
check's log has every grader line, with the judge's reason or the refused
command under a red one), not "the release is broken". The transcript of every
case that isn't green is on the run's page for 30 days, as an artifact named
`evals-vX.Y.Z-N`, where N is the attempt. On a public repo anyone signed in to
GitHub can download it, so tokens are blanked first. Leave
`evals` off the required checks unless you're happy to bypass it on a
wobble. A push to the publish branch doesn't spend again: the verdicts are
pinned to the tag's commit. To run it again, re-run the job, or dispatch
*Evals* with the version and `rerun` ticked.

## Smoke-testing the skill

The evals run the skill against a scratch repo and seeded fake issues. They
can't cover the whole loop: **nothing merges itself**, so the last link is a
human. The by-hand check below is the honest one, and it's optional: make the
first issue you were going to work anyway the smoke test.

Before merging the publish PR, install the release for real. **Not from the new
tag:** at this point the tag exists but the `ref` in `marketplace.json` hasn't
moved yet — that's what the publish PR is for — so a marketplace pinned at
`polako--vX.Y.Z` installs the *previous* plugin, and the run opens with the
`version skew` line the checklist below says must be absent. Pin at the publish
branch, which carries the moved `ref`:

```bash
claude plugin uninstall polako && claude plugin marketplace remove scharissis
claude plugin marketplace add scharissis/polako#publish-X.Y.Z && claude plugin install polako@scharissis
```

That also tests the very line the publish PR is about to merge. The binary half
needs nothing special — `vX.Y.Z` was pushed in step 2, so `go install
...@latest` already resolves to it — but it does need running, or the plugin is
X.Y.Z beside whatever binary the machine already had, and the first line of the
checklist below fails for the opposite reason:

```bash
go install github.com/scharissis/polako/cmd/polako@latest
```

Then run the skill that changed, watched rather than unattended. The publish
PR's body names the verb for each changed file: `polako work -once` for
`implement-issue`, `polako design` for `design-plan`, `polako plan` for
`plan-backlog` and `polako health` for `review-health`. Each verb's own page
says what a good run leaves behind. For `implement-issue`, run one issue:

```bash
polako work -once
```

What to watch for, in order:

- Startup names the repository, `/polako:implement-issue`, and the same
  version on both halves — no `version skew` line.
- The skill opens a PR whose head branch is `issue-N`. That name is the
  contract between the two halves; a change there breaks PR discovery.
- The supervisor finds that PR and *waits* on it, rather than re-running the
  skill over the top of it.
- You merge. The supervisor notices and exits.
- `polako stats` counts that issue as `merged`.

**Unpin afterwards**, whichever way the test went — a marketplace left pinned
at `publish-X.Y.Z` silently holds the machine there when the next release
ships, and the branch may be deleted out from under it. Wait until the publish
PR has merged, though: bare `scharissis/polako` reads `main`'s
`marketplace.json`, and until that PR lands its `ref` still names the previous
release, so unpinning early swaps the plugin back a version and leaves it
skewed against the X.Y.Z binary.

```bash
claude plugin uninstall polako && claude plugin marketplace remove scharissis
claude plugin marketplace add scharissis/polako && claude plugin install polako@scharissis
```

A comment on the publish PR saying what you ran, or that you didn't, is worth
leaving: "the skill went untried" is better recorded than inferred from
silence.

## What to bump

Pre-1.0, **minor is the breaking axis**. That's the npm-semver reading —
`^0.3.0` means `0.3.x` — and plugin `dependencies` ranges resolve with npm
semver against `polako--v*` tags, so it's the reading that makes a constraint
on this plugin behave.

- **Patch** — bug fixes, doc changes, anything invisible to a caller.
- **Minor** — new flags, changed defaults, changes to the skill's phases. The
  `-tools` default counts: widening it changes what unattended runs may do.
- **Major** — `1.0.0` when the skill's contract with the supervisor settles.
  The coupling to watch is the branch name: the supervisor finds a PR by its
  head branch, so if the skill ever stops naming branches `issue-N`, that's a
  breaking change on both sides at once. After 1.0, that's what major means.

## GitHub About text

The repo's About sidebar (description and topics) isn't a file, so nothing
applies it automatically. It's applied by hand, with this:

```bash
gh repo edit scharissis/polako \
  --description "polako works through your GitHub issues one at a time." \
  --add-topic claude-code --add-topic claude-code-plugin --add-topic github-issues \
  --add-topic backlog --add-topic automation --add-topic ai-agents --add-topic golang --add-topic cli
```

The description is the README's first sentence and nothing more. No verb
list: every new verb would make it stale. A test holds the command above to
the README, and *Start a release* compares the live description with it,
warning in its job summary, with this command, when they differ. It never
edits the description and never fails the release over it.

Before each release, read the README cold, top to bottom, as someone who has
never heard of polako. Fix what no longer holds before you merge.
