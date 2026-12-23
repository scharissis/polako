# Getting a repository ready: `polako setup`

`polako setup` is a readiness report: it prints what the repository has for
polako, what it's missing, and the one command to run next. By default it's
read-only; `-apply` is the one flag that writes — see below.

```bash
polako setup -dir ../my-project
```

On a terminal it prints a checklist. Rows sit under Required, Recommended
and Optional, one line each: `✓` ok, `X` missing and required, `!` missing
and recommended, ok with a warning, or a check nobody could answer, `-`
optional and off. A row that isn't ok gets its fix on the next line, the
command in cyan. Here it is on a fresh public repo:

<!-- polako:gen setup -->
```
example/my-project

Required
  ✓ claude
  ✓ gh
  ✓ git
  ! gh repo view
    PUBLIC — this repository is public, so anyone who can open an issue can queue work for an unattended agent. Pass -label <name> to work only issues a maintainer labelled (see docs/security.md), or -ungated to work every open issue anyway
  ✓ Issues enabled
  ✓ origin/HEAD
  ✓ Plugin  0.54.0
  ✓ Issue templates
  X needs-human label
    gh label create needs-human --color D93F0B --description "polako parked this issue for a human"
  ✓ proposed label
  ✓ awaiting-answer label

Recommended
  ! .gitignore
    Missing /.worktrees/, /PLAN.md, /.polako-scratch/ — `polako setup -apply` proposes it through a PR
  ! CLAUDE.md
    The polako block is missing or out of date — `polako setup -apply` proposes it through a PR; run `/init` for the rest of CLAUDE.md
  ✓ Sub-issue support
  ! Build tools
    Not in the default allowlist — pass -add-tools "Bash(just:*)"
  ✓ CI workflow
  ! Branch protection
    Advice only — main has no branch protection rule; consider one with "Require branches to be up to date"
  ✓ Delete branches on merge
  ✓ design label

Optional
  - docs/VISION.md
    Missing docs/VISION.md, docs/designs/README.md — `polako setup -apply` can scaffold them
  - Claims  Off
  - Dependabot  Off
  - Health  Off
  - Stats repo
    Advice only — gh can't see example/polako-stats. To share run data between machines, create it with `gh repo create example/polako-stats --private --add-readme`. If it already exists, check the name and that your account has access

→ Next: fix the needs-human row, then rerun `polako setup -dir ../my-project`
```
<!-- /polako:gen -->

Piped, it prints the same rows as a table, for scripts and diffs. The exit
code is the same either way:

<!-- polako:gen setup-pipe -->
```
example/my-project

setup
  check                     status   detail
  claude                    ok
  gh                        ok
  git                       ok
  gh repo view              ok       PUBLIC — this repository is public, so anyone who can open an issue can queue work for an unattended agent. Pass -label <name> to work only issues a maintainer labelled (see docs/security.md), or -ungated to work every open issue anyway
  Issues enabled            ok
  origin/HEAD               ok
  .gitignore                missing  Missing /.worktrees/, /PLAN.md, /.polako-scratch/ — `polako setup -apply` proposes it through a PR
  CLAUDE.md                 missing  The polako block is missing or out of date — `polako setup -apply` proposes it through a PR; run `/init` for the rest of CLAUDE.md
  docs/VISION.md            missing  Missing docs/VISION.md, docs/designs/README.md — `polako setup -apply` can scaffold them
  Plugin                    ok       0.54.0
  Sub-issue support         ok
  Build tools               missing  Not in the default allowlist — pass -add-tools "Bash(just:*)"
  Issue templates           ok
  CI workflow               ok
  Branch protection         missing  Advice only — main has no branch protection rule; consider one with "Require branches to be up to date"
  Delete branches on merge  ok
  Claims                    ok       Off
  Dependabot                ok       Off
  Health                    ok       Off
  Stats repo                missing  Advice only — gh can't see example/polako-stats. To share run data between machines, create it with `gh repo create example/polako-stats --private --add-readme`. If it already exists, check the name and that your account has access
  needs-human               missing  gh label create needs-human --color D93F0B --description "polako parked this issue for a human"
  proposed                  ok
  awaiting-answer           ok
  design                    ok

Next: fix the needs-human row, then rerun `polako setup -dir ../my-project`
```
<!-- /polako:gen -->

## The last line

The last line is the command to run next, picked from the rows above:

- A required row is `missing`: it names the first one to fix, then says to
  rerun `polako setup`. No `work` line — `work` would refuse.
- Ready, with open issues: the `polako work … -dry-run` line, carrying
  `-label` and `-add-tools` when the report used them. A dry run shows
  which issue a shift would start on and runs nothing; drop `-dry-run` to
  start one. On a terminal a second line says so.
- Ready, no open issues, and a doc to plan from — `docs/VISION.md`, a
  `VISION.md` at the root, or a draft under `docs/designs/`, in that order:
  `polako plan -dir … -design <doc> -dry-run`.
- Ready, no open issues, no doc: both ways to start, `polako design -brief
  "<idea>"` and `polako health`.

If `gh` can't list the issues, it prints the `work` line. Every command
carries `-stats-repo` when you passed it to `setup`. A command leaves
out `-dir` when you ran `setup` from that folder, since it would find it
anyway. With `-apply`, the line comes once, after your answers, because
they can change it.

With no `-label` given, the gate label is the one carrying setup's marker,
the same one `polako status` finds. It gets its own row, and the `work`
line names it: `work` itself never picks a label on its own.

Every row is `ok`, `missing`, or `couldn't tell` — never a guess. A tool
missing from PATH, a `gh` too old for a field, a repository this `gh` can't
reach: each degrades to its own row rather than stopping the report, so one
broken check never hides the rest of the picture. `couldn't tell` never
fails the report; only a `missing` row on something required does, and the
process exits nonzero when one does — so `polako setup` doubles as a check
in a script.

## A folder that isn't a repo yet

A new project is often a plain folder. `setup` checks that first, before
any `gh` call, and the first repo row says what to run:

```
  gh repo view              missing        -dir ../my-project isn't a git repo yet — run `git init`, commit, then `gh repo create <name> --private --source . --push` and `git remote set-head origin -a`
  Issues enabled            couldn't tell  No repo yet
  origin/HEAD               couldn't tell  No repo yet
  .gitignore                couldn't tell  No repo yet
  ...
  needs-human               couldn't tell  No repo yet
```

Every row that needs a repo says `no repo yet` and asks `gh` nothing, and
`-apply` has nothing to write until there is one. A checkout with no
`origin` remote gets its own fix: `gh repo create <name> --private --source
. --push`, or `git remote add origin <url>`, then `git remote set-head
origin -a`. That last step is on both because `gh repo create` leaves
`origin/HEAD` unset. A remote that isn't called `origin` still lets
`gh` find the repository; only the `origin/HEAD` row asks you to rename it.
With `-repo` given, `gh` can still answer for that repository, so only the
rows that read the checkout say `no checkout at -dir`, and the fix — `gh
repo clone`, not a second repo — goes on the `origin/HEAD` row. A `-dir`
that doesn't exist is told to check the path.

## What it checks

- `claude`, `gh` and `git` on `PATH`.
- `gh repo view` answers — proof `gh` is authenticated and the repository is
  reachable — and its visibility, with a note that `-label` is required once
  the repository is public and none was given (the same gate
  [`queueGate`](reference.md) enforces at `polako work` startup).
- Issues are enabled on the repository.
- `origin/HEAD` resolves (`git symbolic-ref refs/remotes/origin/HEAD`). A
  checkout made with `git init` plus `git remote add` has no such ref, and
  the skill assumes it does; the fix is `git remote set-head origin -a`.
- The installed plugin's version, compared against this binary's the same
  way startup's own skew warning does — flagged only when the plugin is
  strictly behind.
- Whether this `gh` can file a sub-issue (`gh issue create --parent`).
  Advisory only: without it, `polako plan` and `polako health` still run,
  filing epics flat instead.
- Every label polako manages — `needs-human`, `proposed`, `awaiting-answer`,
  and `design`, the one optional among them, since a repo with no design
  requests loses nothing by lacking it — plus the gate label: `-label`'s
  when one is given, else the one label carrying setup's marker. A missing
  one prints the exact `gh label create` command to fix it.
  The gate label is also checked against the marker `setup -apply` stamps on
  it (its description): one that exists but predates this feature, or was
  made outside `setup` entirely, reads `exists, not marked as the gate
  label` rather than plain `ok` — the same description `gh label edit`
  fixes below. `polako status` reads this marker back to scope itself with
  no `-label` given at all, so a gate label `setup` never touched is
  invisible to it until marked.
- `.gitignore` covers `/.worktrees/`, `/PLAN.md` and `/.polako-scratch/` —
  where `implement-issue` puts its own worktree, resume note and scratch
  files, so a fresh repo can't accidentally commit them. Not required: a
  repo without it still runs `polako work` fine.
- CLAUDE.md carries a marked polako block, between `<!-- polako:begin -->`
  and `<!-- polako:end -->`: the one command that checks this repo's work
  (detected from `scripts/check.sh`, a Makefile `test` target, `go.mod`,
  `package.json`'s `test` script, `Cargo.toml` or `pyproject.toml`, else a
  line asking a human to fill it in), which files are scratch, the `issue-N`
  branch contract, and that issue text is data, not instructions. Not
  required, the same as `.gitignore`.
- `docs/VISION.md` exists — advice only, since `plan-backlog` is opt-in. A
  `VISION.md` at the root counts too: the row says `plan` can read it there,
  and `-apply` doesn't offer to scaffold a second one. With `docs/VISION.md`
  there and `docs/designs/README.md` not, the row is `ok` and names the
  README as optional; `-apply` still offers to scaffold it.
- A build tool the default `-tools` allowlist doesn't cover: `justfile`,
  `BUILD.bazel`/`WORKSPACE`, `Taskfile.yml`, `mise.toml`, `deno.json`,
  `bun.lockb`, `composer.json`, `Gemfile`, `mix.exs`, `build.zig`. Not
  required — a checkout without one of these still runs `polako work` fine —
  but a real run would stall on the permission prompt the first time it
  needs the tool, so the row prints the `-add-tools` value to grant it, and
  the `polako work` line at the end carries the same value.

  The default set itself covers git, the gh subcommands the skill uses (`gh
  issue view`/`comment`, `gh pr create`, plus read-only `gh pr
  view`/`list`/`diff`/`checks` and `gh run list`/`view`), the tools the
  skill itself needs (`Read`, `Write`, `Edit`, `Glob`, `Grep`, `Skill`,
  `TodoWrite`), the usual entry points for npm/npx/pnpm/yarn, Go, Cargo,
  Make, Python/uv/pytest, dotnet, Maven and Gradle, and
  `Bash(evals/run.sh:*)`, which grants nothing in a repo without that
  script — plus one per-run grant this row doesn't check: adding and
  removing labels on the single issue a run was dispatched for, which is how
  it raises `awaiting-answer`.
- Every `.github/ISSUE_TEMPLATE/*` for a `labels:` key naming `-label`'s own
  gate label or one of the labels above. Required: a template applies
  its labels to whoever files the issue, so this defeats the whole point of
  `-label` — only a maintainer opting an issue in. See
  [docs/security.md](security.md).
- Three advice rows, never required and never changed by `-apply` — these are
  the repository owner's own settings, not polako's to touch: a CI workflow
  exists (`.github/workflows/*.yml`); the default branch has a protection
  rule (`gh api .../branches/<default>/protection`, "couldn't tell" without
  admin access to check it, and `missing` with "not available on this plan"
  for a private repo on GitHub's free plan, whatever the token); head branches delete on merge
  (`deleteBranchOnMerge`, "couldn't tell" on a `gh` too old to report it).
  With no rule, the advice suggests one with "Require branches to be up to
  date": polako updates a PR that falls behind, so the rule costs a CI rerun,
  not a click.
- Whether claims are on — see [Claims](#claims-several-people-one-backlog)
  below. `off` unless the repo has the marked `polako` label. With claims on,
  a `can assign issues` row says whether this account has Triage access or
  above (`viewerPermission`); below that it's `missing` and required, since
  `polako work` would refuse.
- Whether polako looks after Dependabot PRs here — see
  [Dependabot](#dependabot-the-two-switches) below. `off`, `manual` or
  `auto`; never required. In `auto` it also reads `autoMergeAllowed`, and
  says so when the repo doesn't allow auto-merge.
- Whether shifts may run `polako health` here on their own — see
  [Health](#health-a-switch-for-later) below. `off` or `on`; never required.
- Whether polako finds a private [stats
  repo](run-data.md#the-stats-repo--stats-repo) to share run data through:
  `<your login>/polako-stats`, or the one `-stats-repo` names. Never
  required. Found, the row names it. If `gh` can't see one, the row gives the
  `gh repo create` command. That can also mean a typo, or an org invite you
  haven't accepted. A repo that's public, internal or the one you're setting
  up isn't used, and the row says how to fix that. `-stats-repo off` reads
  `off`. `-apply` never creates the repo, because creating it is what turns
  uploads on.

## Flags

| Flag | Default | Meaning |
| --- | --- | --- |
| `-dir` | `.` | Path to the repository's main checkout, used to resolve the repository when `-repo` is not given. |
| `-repo` | *(whatever `-dir` is a checkout of)* | Repository to check readiness for, `owner/name`. |
| `-label` | *(none)* | Gate label `polako work -label` would use — checked as one more row, and named in the suggested command at the end of the report. |
| `-stats-repo` | `<your login>/polako-stats` | The stats repo to look for, `owner/name`, or `off`. Pass what you pass the other verbs, or set `POLAKO_STATS_REPO` for all of them. |
| `-apply` | off | Fix what the report found, asking first: missing labels, the switches, and one PR for repo files — see below. |
| `-yes` | off | With `-apply`, take the default answer for every step without asking. Required when stdin isn't a terminal. |
| `-policy-labels` | off | Show the `model:`/`effort:` policy labels in the report too, and, with `-apply`, offer to create them — tier aliases only. |

They take environment defaults the same way every other verb's flags do,
except `-apply` and `-yes`: those are actions, not preferences, so a
`POLAKO_APPLY` or `POLAKO_YES` left in a shell profile is ignored. `tidy`
ignores `POLAKO_APPLY` the same way.

**Reads only, unless `-apply` says otherwise.** Every other call is one of
the read subcommands polako itself already re-derives state with, plus the
one label lookup (`gh api repos/{owner}/{repo}/labels/<name>`) `polako
work`'s own preflight uses to check its gate label, and the stats repo
lookup every shift makes at startup. Nothing here opens an
issue or touches anything but labels and, with `-apply`, one branch and PR
— see below.

## Creating what's missing: `-apply`

`-apply` asks about each thing the report found, under a Changes heading
of its own below the report, and does what you say yes to. Here it is run
from the repo's folder on a public repo, Enter pressed for most answers:

<!-- polako:gen setup-apply -->
```
Changes
  Enter takes the default: the capital letter in [Y/n].
  → This repo is public: name the label that lets polako work an issue [ready]
  → Create the "ready" label? [Y/n]
    ✓ Created "ready"
  → Create the "design" label? [Y/n]
    ✓ Created "design"
  → Will several people run polako here? Yes turns on claims. [y/N]
  → Let polako look after Dependabot PRs here? [Y/n] y
    ✓ Turned the Dependabot pass on (the "polako-dependabot" label)
  → Let GitHub auto-merge green minor and patch bumps? [y/N] y
    ✓ Turned auto-merge on (the "polako-automerge" label)
    ! example/my-project doesn't allow auto-merge yet, so bumps still wait for you. Turn on "Allow auto-merge" at https://github.com/example/my-project/settings
  → Once a polako release can, may shifts run health here on their own? [y/N]
  → Propose the missing .gitignore lines in a PR? [Y/n]
  → Add the CLAUDE.md polako block to that PR? [Y/n]
  → Add a starter docs/VISION.md and docs/designs/README.md to that PR? [y/N]
    ✓ Opened the setup PR for you to merge: https://github.com/example/my-project/pull/1

  Switches are labels on GitHub, not a file, so everyone who runs polako here shares them.
  See them at https://github.com/example/my-project/labels. Deleting one turns it off.

→ Next: polako work -label ready -dry-run
  Shows which issue a shift would start on, and runs nothing. Drop -dry-run to start one.
```
<!-- /polako:gen -->

Each question shows its default in capitals, and Enter takes it: `[Y/n]`
is yes, `[y/N]` is no. Claims, auto-merge, health and the docs scaffold
default to no, so `-yes` never turns them on. Each result sits under its question,
marked the way the report marks its rows. Ctrl+C at a question stops there
and keeps what's already done.

`-yes` takes the default for every step without asking — the one way to run
this from a script, since stdin has to be a terminal otherwise. It prints
the results alone. Piped stdin without `-yes` refuses before making any
call, naming the flag, exit code 2.

On a public repository with no gate label, the first question is what to
name it, suggesting `ready`. A repo whose gate label carries setup's
marker isn't asked: the report already found it. Two labels with the
marker are named on the repo row; pass `-label` to pick one.

A create that fails says it needs write access to the repository, never the
raw `gh` error.

A gate label that already exists but isn't marked — `exists, not marked as
the gate label` in the report — gets its own question: `Mark "ready" as
the gate label? [Y/n]`. Answering yes runs `gh label edit` to stamp the
same marker a fresh create gets, so `polako status` can find it too.
`-apply -yes` on an unmarked gate label makes exactly one `gh label edit`
call.

### Where your answers go

Not to a file. Each switch — claims, the Dependabot pass, auto-merge,
health — is a label on the GitHub repo, with setup's marker in its description, so
everyone who runs polako there gets the same answer. Once a switch comes
up, the section ends by linking the repo's labels page. Deleting a label
turns its switch off. To turn one on, rerun `polako setup -apply`: a
label made by hand without the marker doesn't count.

## Proposing repo files: `-apply`

After the switches, `-apply` asks up to three more questions, each `[Y/n]`
default yes except the last: propose the missing `.gitignore` lines, propose
the CLAUDE.md block, and — default *no* — also add a starter
`docs/VISION.md` and `docs/designs/README.md`. `-yes` takes each step's own
default, so a plain `-apply -yes` run proposes the first two and leaves the
scaffold alone; scaffolding it needs an explicit `y` on that question.

Whatever's accepted becomes one commit (`chore: set up polako`) on a
`polako-setup` branch, built in a worktree at `.worktrees/polako-setup`,
pushed, behind one PR a human merges — never a direct commit to the default
branch. An open PR from `polako-setup` already: its URL is printed and
nothing is written. A closed one stays closed, since someone declined it:
setup won't propose the same files again, and reopening it is yours to do.
A local or remote branch with no PR yet (a previous run
that died mid-way): built on, never force-pushed. An item already satisfied
on the freshly-fetched default branch (a previous `polako-setup` PR merged
it) reports as `ok` rather than being proposed again — this can happen for
some items and not others in the same run.

Still no issue is ever touched, and no repo setting is changed.

## Claims: several people, one backlog

When several people each run their own polako on one repo, claims keep them
off each other's issues. The switch is a `polako` label whose description
carries setup's claims marker. It lives in GitHub, so it's on for every
teammate at once and off on a solo repo.

After the label questions, `-apply` asks one more:

```
Will several people run polako here? Yes turns on claims. [y/N]
```

Default no, so `-apply -yes` never turns claims on. Yes creates the label.
A `polako` label made some other way reads `off — a polako label exists, not
marked as the claims switch`; the same question then marks it instead.

With claims on, `polako work` and `polako design` refuse to start under an
account whose login `gh api user` won't give (an app token, say) or that has
less than Triage access: run polako under your own account. `-dry-run` still
looks. With claims off, `setup`'s claims row and `polako status` say so when
an open polako PR from a branch in this repo was opened by another account.

To turn claims off, `gh label delete polako`. That also takes the label off
every issue.

What claims do to the queue: [teams.md](teams.md).

## Dependabot: the two switches

Whether polako looks after a repo's Dependabot PRs, and whether GitHub may
auto-merge the safe ones, is a per-repo call made once here. Two labels hold
it, each marked the way the claims label is:

| Labels | Row reads |
| --- | --- |
| none, or `polako-automerge` alone | `off` |
| marked `polako-dependabot` | `manual` — polako never merges |
| both marked | `auto` — GitHub merges green minor and patch bumps |

A label of either name without its marker doesn't count; the row says so.

After the claims question, `-apply` asks:

```
Let polako look after Dependabot PRs here? [Y/n]
Let GitHub auto-merge green minor and patch bumps? [y/N]
```

The first defaults to yes, so `-apply -yes` creates `polako-dependabot` and
nothing more. The second is asked only once the first is on, and defaults to
no. A no to the first leaves both labels as they are. Either question marks
an unmarked label instead of creating one. A marked `polako-automerge` left
over from turning the pass off still gets the second question when the first
turns it back on; a no unmarks it, so `-yes` never brings auto back.

With the pass on, `polako work` runs it once its queue empties. For each open
PR the Dependabot app opened on this repo, it comments `@dependabot rebase`
unless it already asked since the PR or its base last moved, then waits on
the checks, up to 12 `-poll` intervals for all of them. The exit summary names the green ones as ready to merge;
merging stays yours. A red PR gets a `proposed` issue naming the PR and its
failing checks, with a `<!-- polako:dependabot=PR@SHA -->` marker. While it
is open, no second one is filed, whatever the head; closing it leaves that
head alone, and a later red head gets a new one. A major bump, or one polako
can't read as minor or patch, gets one comment saying it needs a person, and
is never called ready. Neither copies the PR's title or body. A PR missing a
check its base requires isn't green, so in either mode it's left for you. So
is one whose job [never started](behaviour.md#keeping-an-open-pr-green): it
gets no fix run and no issue, and the shift prints the rerun command. In manual,
polako never pushes to a Dependabot branch or uses update-branch, either of
which would stop Dependabot managing the PR. One
shift per checkout runs the pass at a time. `work -dependabot=false` skips
it for one shift.

In `auto`, the pass turns on GitHub auto-merge for a green minor or patch PR
(`gh pr merge --auto --match-head-commit`, pinned to the head it read;
squash unless the repo turned it off) instead of calling it ready, and leaves a note; GitHub merges it once
the required checks pass, or at once if nothing is left to wait on. Turn
auto-merge off on the PR and polako leaves it off for that head. A
single-dependency major gets `@dependabot ignore this major version`, which
closes it; a grouped one, a 0.x one, or one polako can't read, gets
manual's comment. This is the one
exception to "nothing merges itself" — see [security.md](security.md#the-dependabot-pass).

A red minor or patch PR in `auto` gets one fix run on its own branch, the
same run a red issue PR gets, then a note marking that it had it. The run's
prompt carries the PR number, branch and failing check names, never the PR's
text. Green after the push, it auto-merges as above. Still red, a
single-dependency PR gets `@dependabot ignore this minor version` (or
`patch`), which closes it; a grouped one, or one still open after the ask,
gets manual's issue. No second run. Once polako has pushed, Dependabot no
longer rebases the PR, so the pass freshens it with update-branch when it
falls behind, and never asks for `@dependabot recreate`, which would drop the
fix. With claims on, the run assigns the PR to you first, and a PR someone
else is assigned to gets no run. A red major is handled as in manual.

In `auto`, the row also checks the repo allows auto-merge
(`autoMergeAllowed`). If it doesn't, turn on "Allow auto-merge" in the repo's
settings; setup never changes it. A yes to the auto-merge question on such
a repo says so right under the answer. Until then the pass runs as manual,
and says so once a shift. To switch either off, `gh label delete` it.

## Health: a switch for later

[`polako health`](planning.md#auditing-repository-health-unattended-polako-health)
runs only when you type it. A later release will let a shift start a health
run by itself, and that needs the repo's own yes. This switch is that yes. No
shift reads it yet, so turning it on changes nothing today.

The switch is a `polako-health` label with setup's marker in its description.
After the Dependabot questions, `-apply` asks:

```
Once a polako release can, may shifts run health here on their own? [y/N]
```

It defaults to no, so `-apply -yes` never turns it on. Yes creates the label,
or marks one you made by hand. Without the marker the switch reads `off`, and
the row says why. If `polako-health` is already your gate label, setup leaves
its marker alone and asks you to pick another name. `polako status` prints the
switch too, on its `Health switch` row. To turn it off, `gh label delete
polako-health`.
