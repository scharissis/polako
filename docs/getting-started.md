# Getting started

From a repository with a few open issues to your first merged PR, then from
an empty folder to a backlog polako can work.

## Your first issue

Check the repository is ready. This reads only, and says what's missing:

```bash
polako setup -dir ../my-project
```

[setup.md](setup.md) has what it checks, and `-apply` to fix what it can.

Look before it runs anything. `-dry-run` picks the next issue and prints the
command it would run, nothing else:

```bash
polako work -dir ../my-project -dry-run
```

Work one issue and stop:

```bash
polako work -dir ../my-project -once
```

It opens a PR, waits for you to merge it, then exits. If it has a question
instead, it asks on the issue and exits; run it again once you've answered.

Once you trust it, let it work the whole backlog, and have it tell you when
it needs you:

```bash
polako work -dir ../my-project -notify ~/bin/tell-me
```

[reference.md](reference.md#being-told-when-it-needs-you--notify) has what
`-notify` passes to your command.

## Reading the terminal

A shift marks the lines that matter with the same marks `gh` uses, plus
one of its own:

| Mark | Means | For example |
| --- | --- | --- |
| `✓` | done | `✓ PR #61 merged — cleaning up and advancing` |
| `X` | failed, or lost something | `X Stopping: …` |
| `!` | needs a look, but the shift goes on | `! Parked #23 for a human: …` |
| `→` | your turn: nothing moves until you act | `→ Your turn: review and merge PR #61 — https://…` |

A line with no mark is progress. A dim line under a mark belongs to it, like
the command that reopens a parked run. The words always say what happened,
so a pipe, a redirect, `NO_COLOR` and Windows get the words alone, with no
marks and no colour.

When polako refuses to start — a public repo with no `-label`, a plugin
older than the binary, gh not signed in — a terminal gets the refusal as a
short block: a headline under `X`, one line of why, then each fix as a few
words and a command to paste, in cyan. A gh or git error behind it shows
only its first line there. Piped, and in the shift log, it stays the one
full sentence it always was.

### The live footer

On a terminal, the last rows under a shift say what it's doing now. They
redraw in place, so the history above holds only what happened:

<!-- polako:gen footer-run -->
```
⠼ #14 implementing · 18m · 41 tool calls · active 3s ago
  issue ✓  branch -  code ✓  plan ✓  build ●  review ·  PR ·    #14 $1.20 · 2.1M tokens    shift $4.90 · 6.2M tokens
```
<!-- /polako:gen -->

The spinner moves only when Claude streams something, so a still spinner
means a quiet run. After `-heartbeat` of quiet, "active 3s ago" turns into a
yellow "quiet 7m" that names the stall limit. The stepper marks each phase
the run showed, and `-` for one it skipped. The tail is what this issue has
used so far, then the whole shift's, which it leaves off while the two match. The tokens count up while a run works; the dollars land when
it ends, since only Claude Code can price a run. Tokens count every kind,
the way `stats` does, so cache reads are most of them. While a PR waits on you, the footer says so and gives you the link:

<!-- polako:gen footer-merge -->
```
→ Your turn: review and merge PR #61 · checks passing, no conflicts · waiting 41m
  https://github.com/you/your-repo/pull/61    next check in 3m    #14 $1.20 · 2.1M tokens    shift $4.90 · 6.2M tokens
```
<!-- /polako:gen -->

When the shift is done with an issue it prints, and logs, what the issue
cost. Run time is the machine's; time since pickup includes your review:

```
  Issue #1015 cost: 1 run · $1.92 · 3.1M tokens · 2m50s of run time · 6m48s since pickup
```

This shift only: `stats -by issue` adds shifts up, and
[`-post-summary`](run-data.md#putting-it-on-the-pr--post-summary) keeps the
same numbers in the PR's body.

### Look closely

A merge is usually a skim, and some PRs are much likelier to need a fix
later. So a PR that is one of those says so at the top of its body, in a
warning box between `<!-- polako:look-closely -->` markers. This one's finding
is made up:

```markdown
> [!WARNING]
> **Look closely before you merge**
> - The spec check raised this, and the run chose not to fix it:
>   - The issue asks for the plain form when stderr isn't a terminal, and no test shows it. Not fixed: the fake terminal in the tests can't be turned off.
> - `cmd/polako/reconcile.go` is a fix hotspot: 4 of 7 PRs in 90 days were fixes, against 27% repo-wide
> - Changes `skills/implement-issue/SKILL.md`
> - Repairs #1040, itself a fix
```

It has a bullet for each of these that holds:

- the review gate's spec check, which holds the diff against the issue, raised
  something and the run marked it `not fixed` in PLAN.md's `## Review`. The box
  quotes up to five of those as plain text, long ones cut in the middle. One
  the run marked `shown`, because a test or command already covers it, isn't
  in the box, but the PR's Verification section lists both.
- a file the diff touches had fix PRs at twice the repo's rate or more over
  the last 90 days, and at least two of them. Code, `SKILL.md`, scripts and
  workflows count, read from git at `-dir`'s `HEAD`.
- it changes a `SKILL.md`.
- it repairs a PR that was itself a fix: the body says `Introduced in #N`,
  and #N's title in git starts `fix`.

The binary writes it after the run that opens the PR and after each fix run
that pushes, in the same edit as the `## Ran on` block. No box when none
holds, and one whose reasons have gone is taken out. Facts only, no score;
never on a Dependabot PR. A shallow clone has no history to read, so it gets
no hotspots and no repaired fix. `polako status` shows the hotspots and the
changed `SKILL.md` beside the PR in `needs you`.

It also shows a fix run on your PR, a question waiting on your reply, and a
pause for a usage limit, and the tab title follows along, so a background
tab still says when it's your turn. On Windows Terminal (a WSL shell, since
the footer is off on native Windows) the tab's progress ring says it too:
spinning while a run works, yellow while it's your turn, red from the first
park until the shift ends (yellow still wins while it's your turn), and
cleared when the shift ends. On a terminal
that renders links, `#14` and `PR #61` in the history open on a click.
The footer never reaches the shift log or a pipe, and nor do the progress
and links. It's off by itself when stderr isn't a terminal, with `TERM=dumb`
and on Windows, and `-live=false` turns it off with both. `NO_COLOR` keeps
it, uncoloured.

## Keeping an eye on it

Ask where things stand, from any machine, even about a shift running
somewhere else:

```bash
polako status -repo you/your-repo
```

It ends with `needs you`: the questions to answer, the PRs to merge, the
parks to decide. [reference.md](reference.md#where-the-backlog-stands-polako-status)
has a full sample and every row. A shift ends the same way, with what merged,
what parked and why, and what it spent: [parks.md](parks.md) has a worked
example.

See what the runs cost, from the records every run leaves on your machine:

```bash
polako stats
```

A shift cleans up after itself. After a killed shift or a run by hand, see
which finished worktrees and branches are safe to remove, then remove them:

```bash
polako tidy
polako tidy -apply
```

`tidy` names whatever it refuses to touch, and why:
[reference.md](reference.md#reclaiming-finished-issues-polako-tidy).

## Starting from an empty folder

Got a folder with a vision doc and no repo yet? Put the doc at
`docs/VISION.md`. That's the convention, though `-design` takes any path in
the repo. Then, from that folder:

```bash
git init
git add . && git commit -m "docs: vision"
gh repo create my-project --private --source . --push
git remote set-head origin -a
polako setup -apply                       # then merge the PR it opens
polako plan -design docs/VISION.md -dry-run
polako plan -design docs/VISION.md
gh issue edit 3 4 --remove-label proposed # the proposals you want
polako work -once
```

`gh repo create --source . --push` leaves `origin/HEAD` unset, and `setup`
then reports it missing; `git remote set-head origin -a` sets it.

A private repo needs no gate label. A public one needs `-label` on `work`,
and the same label on each issue you approve, because anyone can open an
issue there: [security.md](security.md).

Only an idea, no doc yet? `polako design "your idea"` writes the doc first,
in a PR you merge. [planning.md](planning.md) covers `design`, `plan` and
`health`, and how to curate what they propose.
