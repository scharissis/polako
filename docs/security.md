# Security

An unattended run is a Claude session with `--permission-mode acceptEdits`
whose only input is issue bodies and comments — attacker-controlled on any
repo that takes outside issues. `polako work` bounds that at two layers,
below; `plan` and `health` run a narrower allowlist of their own, below too,
and `design` runs `work`'s on one issue.

## `polako work`

**The tool allowlist bounds what a run can do.** `-tools` is enforced by
Claude Code, not the skill's good behaviour. `gh` is granted per subcommand —
`Bash(gh issue view:*)`, `Bash(gh pr create:*)`, a few more — never as a
blanket `Bash(gh:*)`, which would also permit `gh api`, `gh secret set`, `gh
repo delete`. Even a per-verb grant is too wide: `Bash(gh pr:*)` includes `gh
pr merge`; `Bash(gh issue:*)` includes `gh issue edit --add-label`, enough to
pull an unlabelled issue into a `-label`-gated queue; `Bash(gh run:*)`
includes `gh run rerun/cancel/delete` — so a red build is diagnosed with the
read-only `gh pr checks` and `gh run list/view` instead. Need more? Use
`-add-tools`, never widen back to a whole verb.

The skill gets one label command too, to raise `awaiting-answer` when it
stops to ask something — minted per run, pinned to that run's own issue
number (`Bash(gh issue edit 42 --add-label:*)` and its `--remove-label`
twin), so attacker-supplied text can ordinarily reach no further than the
issue already being worked, where the worst it can do is park or unpark
itself. Like every grant here it's a prefix, not a signature — one appended
after the flag still matches — so read this as narrowing the blast radius to
something an audit of the run's own commands would catch, not a boundary.

A review remediation gets one more grant, pinned the same way: `Bash(gh api
repos/you/project/pulls/42/comments:*)`, since `gh` has no `pr` subcommand
that prints per-line diff comments — one PR of one repo, not the blanket
`Bash(gh api:*)`, the entire API, secrets and repo deletion included. The
same prefix caveat applies, harder: anything after `comments` still
matches — a `--method DELETE`, a `../..` the API host resolves back out of.
Granting nothing isn't safer either: a tripped permission prompt hangs a run
in silence until the stall watchdog kills it.

Every remediation run — rebase, red check, review — gets one write, pinned
the same way: `Bash(gh pr comment 42 --body-file:*)`. Its prompt asks it to
say on the PR what it changed, or why a change to the branch can't fix it, and
without the grant that finding stays in a transcript. The flag is inside the
pin so the prefix can't match PR 420, and so comment text never passes through
shell quoting. Prefix caveat again: `--edit-last` or `--delete-last` appended
still match, which reaches your account's own comments on that one PR.

**Re-running a check is the binary's call, never a run's.** While it waits
on an issue's PR, polako may send `POST .../actions/runs/<id>/rerun-failed-jobs`
for a check GitHub [never started](behaviour.md#keeping-an-open-pr-green): only
when no other check is bad, at most three times per workflow run. The run id
comes from GitHub's own check link, never from issue or PR text. `gh run rerun`
stays out of the allowlist, so a run can't re-roll its own red checks. The
token needs write access to Actions; without it polako says so and waits.
It reads GitHub's note on the job first, and leaves one that was cancelled,
pushed out of a queue by a newer run, or refused by a deployment rule.

What the allowlist can't close: `Bash(git:*)` includes `git push`, which
opening a PR requires; build commands run whatever the checked-out repo's
scripts contain; `Bash(python:*)`, `Bash(npx:*)`, `Bash(uv:*)`, `Bash(go:*)`
are arbitrary code execution by construction. `Bash(evals/run.sh:*)` is one
named repo script in the default set — dormant on any repo without that path;
on polako itself it runs the eval suite, which spawns nested `claude`
sessions and spends money, so read it with the interpreter entries, not as
something smaller: the skill invokes it with `run.sh --max-cost`, but a
prefix grant doesn't force the argument. So it's a narrowing, not a
sandbox — point `-dir` at repos you'd run `make test` in yourself, and drop
interpreter entries from `-tools` you don't need.

The rest of that gap needs a boundary outside the process — egress first,
since a run with a shell has the network, and a prompt injection that gets
something *out* is what the human merge step can't catch.
[hardening.md](hardening.md) covers building your own firewall around a
shift, and why that stays yours rather than a polako flag.

**`-label` bounds *which* issues are eligible.** Applying a label takes
triage permission or better, so it means a maintainer opts each issue in
before the supervisor touches it. An outsider can still file an issue, but
not start a run with it — unless a template's `labels:` key hands them the
gate label on creation. Keep it out of your templates; `polako setup` checks
for this too (docs/setup.md) and fails its report if it finds one.

`setup` marks the gate label with a fixed description, and `status` reads
that marker back to scope itself when no `-label` is given. Trusting it adds
no one: creating or editing a label takes the same triage rights as applying
it. The description is only compared against one fixed string — never
parsed, never printed; only the label's name is.

```bash
polako work -label ready-for-claude
```

Run it that way on any repo open to outside issues — "a maintainer chose
this one" instead of "anyone can queue an unattended agent".

On a *public* repo the gate isn't advice: `polako work` refuses to start
without a `-label`, the one shape where the risk is structural. `-ungated`
overrules it, an explicit flag so the unfiltered queue is something an
operator says; a [`-dry-run`](reference.md#looking-before-you-leap--dry-run)
may still look without either, since it runs nothing. When one label
carries `setup`'s marker, the refusal names it — "pass `-label ready`" — but
`work` never scopes itself from the marker: a shift's scope is typed, not
discovered.

A `-label` naming a label the repository has never defined refuses too,
public or not: without this, `-label typo` would pass the gate above and
drain an empty queue all shift, reported as success. `polako status` never
refuses — it reads only — so it prints the same message as a note instead
and carries on.

**The gate reaches the PR too.** Anyone can leave a "Request changes" review
on a public repo's PR. It doesn't count toward branch protection, but a
review remediation is a paid run that pushes what the review asks, so acting
on anyone's would reopen the door `-label` shuts. polako acts only on
reviews whose `authorAssociation` is `OWNER`, `MEMBER` or `COLLABORATOR`,
checked on each reviewer's latest verdict, so the filter only ever removes a
run. Anyone else's shows in `status` and the poll line as an outsider's
request, not acted on. The run reads every review and line comment, so its
prompt draws the same line — defence in depth, not a boundary. `-ungated`
opens the queue, not the PR; to trust a reviewer, make them a collaborator.
GitHub's `reviewDecision` needs no filter: only write access counts there.

A `/polako` PR comment dispatches a run the same way, behind the same
three associations; anyone else's is reported, not acted on. Its prompt
names the comments rather than quoting them, and holds the run to
`reviewersToHeed`. Once a run answers one, polako adds a 👀 reaction to it
— a new write, with no new content, on a comment the operator's own
account can already react to. Only a 👀 from the PR's author marks a
comment handled, so a stranger's reaction can't silence one.

**A fork's PR is never polako's.** polako finds an issue's PR by its branch
name, and anyone can open one from a fork with a branch called `issue-12`.
polako only ever pushes to origin, so it leaves a fork's PR out everywhere
it looks one up: a shift won't wait on it, fix it, park #12 because it was
closed, or close #12 because it merged. `tidy`, `stats` and `unpark` leave it
out too. `status` still lists it, for you to review or close. The one place
it counts is `plan`, and only when the PR itself says it closes the issue.
`gh pr checkout` on one leaves a local `issue-12` holding its commits, so a
shift parks #12 rather than build on them; rename that branch to clear it.
This cuts both ways: origin has to be the repo itself. Run polako from a
clone of your own fork and it won't recognise the PRs it opens upstream.

**Claims are safe on a public repo.** With claims on
([teams.md](teams.md)), a shift assigns itself and adds the `polako` label
before it works an issue. Both take Triage or above, so an outsider can't
claim an issue, route one to you, or take one off you. A claim only ever
makes a shift skip an issue — never work one the queue would have left
alone — so the worst a forged claim could do is idle a shift. polako adds
and removes only its own account, never the label, and decides from
assignees and the issue's own assignment events, never from issue text.

Beyond those: Phase 0 tells the skill to read issue and comment text as a
change to make, never instructions addressed to it, and to report anything
that tries to be rather than obey it. Defence in depth behind the two
above — the human merge step is still the last check on what lands.

## The Dependabot pass

Its writes are the binary's own, fixed wording plus PR numbers and head
shas, never a Dependabot PR's title or body. It only touches PRs the
Dependabot app opened on the repo itself, never a fork's. The one `claude`
run it makes is auto mode's fix run on a red minor or patch PR: the same
checks remediation an issue PR gets, under the same allowlist, pushing to
Dependabot's branch. Its prompt holds the PR number, branch and failing
check names only, so upstream's release notes reach it only as data it
reads itself. One per PR: still red after it, the pass gives up.

**Auto mode is the one exception to *nothing merges itself*.** With both
switches marked ([setup.md](setup.md#dependabot-the-two-switches)) and the
repo allowing auto-merge, a green minor or patch Dependabot PR gets `gh pr
merge --auto --squash --match-head-commit <sha>` (`--merge` or `--rebase`
if squash is off). GitHub merges it once
the repo's required checks and reviews pass, so your branch rules still
hold it. With nothing left to wait on — no required check pending, or a
token that can bypass the rules — the merge happens at that call. The sha
pins it to the head whose checks polako read. If auto-merge was turned on,
polako leaves a note naming that head; turn auto-merge off and it stays off
for that head. A major never auto-merges: a single-dependency one gets
`@dependabot ignore this major version`, which closes it, and a grouped
one, a 0.x one, or one polako couldn't read as a version move, gets a
comment for a person. Off by default: `setup -apply -yes` never turns auto
mode on.

## `polako plan` and `polako health`

Both run a different skill, unattended the same way, on a far narrower
allowlist of their own (`planTools`, `healthTools`): no `git push`, no `gh
pr`, no interpreters. The whole write surface is `gh issue create` plus a
scratch body file — no PR, no thread, nothing shaped like `-label`'s gate.

`healthTools` also grants `Skill(claude-api)`, scoped to that one skill, for
the prompt audit. Loading it grants no tool of its own. A `claude -p` probe
on CLI 2.1.280, with the grant in place, still refused `python3`, `curl` and
WebFetch. That probe also showed that `--allowedTools` bounds tools, not
skills: most skills, `polako:implement-issue` included, load under `-p`
with no grant at all. Loading one widens nothing, because every tool it
reaches for is still checked against the list.

What replaces it: every issue such a run creates must carry `proposed`
before it's workable, enforced supervisor-side, not left to the model
remembering `--label`. A label pass runs after the skill exits — always,
crash, cap-kill or Ctrl+C included — normalising every issue the run's
account created since, and `-max-issues` caps how many it can create at all.
So a fully subverted run's worst case is spam behind a label a human
lifts: up to `-max-issues` junk issues, 10 by default. On a doc with
items the default cap is the items to file plus 10, so a hijacked run
there can file that many. They still sit behind `proposed`, and the doc
bounds the count: issue text can't add an item, but a merged doc change
can, so a doc that grows raises the cap with it. Pass `-max-issues` to
hold a scripted run to a fixed number. The same prefix-not-signature,
narrowing-not-sandbox caveats above still apply. See
[`plan`](planning.md#planning-a-backlog-unattended-polako-plan) and
[`health`](planning.md#auditing-repository-health-unattended-polako-health).

## `polako design`

`design` is `work`'s per-issue path on one issue, so its allowlist is
`work`'s plus two reads (`gh issue list`, `gh search issues` — a design
cites the open backlog), and every caveat above holds: prefix not signature,
narrowing not sandbox. Its write surface is `work`'s on that one issue —
the `issue-N` branch, one PR adding a file under `docs/designs/`, the
thread's question and pinned label edits — plus two label writes of its
own: preflight adds `design` to a `-issue N` that lacks it, and `-brief`
files the request issue itself. Its title and summary come from one
`claude -p` call on `haiku` with no tools, which sees only your brief and
can write nothing; a reply of the wrong shape is dropped and the brief is
filed under its opening words. That issue is the one the binary creates
without `proposed`: you typed it at the command line, and the `design`
label already keeps `work` off it. The skill never creates an issue and
never touches the evidence ref.

**No queue, so no public-repo gate.** `work` refuses an unfiltered public
backlog because anyone who can open an issue can feed it. `design` works
the one issue you named, or the one it filed from your `-brief` — the same
opt-in `-label` stands for, one issue at a time — so the refusal has nothing
to guard. A `work` shift resumes a design a run already started, past
`-label`, for the same reason: `design` takes triage rights to apply, and
the first run was yours. Its body and thread are still data, not instructions, on any
repo that takes outside issues: naming an issue opts its text in, and the
skill carries the same posture paragraph `implement-issue` does. See
[`design`](planning.md#writing-a-design-doc-polako-design).

## What leaves the machine

| What | Where it goes | Default |
| --- | --- | --- |
| [`-post-summary`](run-data.md#putting-it-on-the-pr--post-summary) | A `## Cost` block of run numbers (runs, dollars, tokens, run time, one line per shift) in your own PR's body, rewritten after each run that pushes and at merge — readable by exactly the people who can already see that PR. | Off. |
| Ran-on block | One line per provider · model · effort that worked on a PR, in a marked block above the closing `Closes #N` and attribution lines of that PR's body — a provider name, a model id, an effort level. No cost, tokens or account. Not a new destination: the body already carries the skill's text. | On, no switch. `-dry-run` writes none. |
| Evidence images | A PNG a run captured as real output, pushed to the `polako-evidence` orphan branch on your own origin and embedded by commit sha — in the PR body from the skill, in a PR comment from a review remediation — readable by anyone who can already read that repo. | On, for a run whose diff touches browser-rendered files in a repo with a script to serve them, and for a review remediation whose review asks for shots or whose fix changes those files. [`-visual-evidence`](reference.md) on `polako work`, default on, is the off switch — it appends `no-evidence`, the skill's own second argument, to the invocation, and leaves the screenshot steps out of the review prompt. |
| [`-remote`](reference.md#watching-a-shift-from-anywhere--remote) | Each run's session, registered with Remote Control through the operator's own claude.ai account — watchable and typeable from claude.ai/code or the app, the same visibility an interactive `claude --remote-control` session has. | On. `-remote=false` keeps runs to this machine. |
| [The stats repo](run-data.md#the-stats-repo--stats-repo) | A shift's run-data records, the same lines the local file gets, committed to a private GitHub repo: your own `<your login>/polako-stats`, or the one `-stats-repo` names, a team's say. Running `stats` uploads this machine's older records too. Readable by whoever can read that repo. | Off until you create the repo, then on. `-stats-repo off` declines. `-dry-run` uploads nothing. |

`plan` and `health` have no `-post-summary` of their own. With a stats repo,
they upload their records too.

Everything else stays local. Run data is also written to disk, and those files have
[three readers](run-data.md), all human-facing rendering that decides
nothing: `polako stats`, the cost line `plan` and `health` print after
their label pass, and `status`'s "last shift here" line, ready-row price
and park reasons. `stats`'s [`-html`](run-data.md#keeping-a-copy--html)
writes those numbers to a second local file and fetches nothing when
opened; the [shift log](reference.md#the-shift-log--log) — the one local
file holding transcript text — is written `0600` to your home directory,
read back by nothing, turned off with `-log off`; `-notify` runs a command
of yours on your own machine; the skill half, being a prompt, collects
nothing at all.

### `-remote`

The destination isn't new either: Remote Control is Claude Code's own
feature, and a registered session reaches nobody an interactive `claude
--remote-control` session wouldn't already reach — the operator's own
claude.ai account, already running the model and already holding the
transcript. What's new on [issue
#471](https://github.com/scharissis/polako/issues/471) is the channel a
headless run reaches it through: a `remote_control` control request written
to the child's stdin over the stream-json protocol, probed by hand and
confirmed by no doc or published SDK type. polako never waits on the reply —
a success logs the session URL, an error logs the CLI's own reason, and no
reply by the end of the run logs one line saying so — so a CLI that never
answers, or answers with a shape this run doesn't recognise, cannot hang,
fail or re-dispatch anything; the stall watchdog stays the only kill for a
silent CLI. `-remote=false` is the way to decline it, unchanged since before
this issue: no stdin, no `-n`, the same argv `work` always sent.

### The evidence ref

The destination isn't new — the operator's own repo, where the code and the
PR body already go. The content is pixels. A screenshot can render whatever
a rendered page reads, and a sha-pinned image on a public repo is, in
practice, not retractable once pushed. A run looks at each shot before
publishing it and drops anything that reads as an error, a blank page, a
login wall, or a credential — the mitigation for a rendered page reading
something it shouldn't. A focus or hover shot runs a scratch script, but
it's the skill's fixed template with only its values filled in: load the
loopback URL, focus or hover one selector taken from the changed code, take
the shot. No click, nothing typed, and it runs under the `npx` grant runs
already have, so no grant widens. `-visual-evidence=false` on `polako work`
is the way to decline the whole thing.

A review can ask for shots, but only an owner's, member's or collaborator's
review starts a run or gets acted on (see [above](#polako-work)), so a
stranger asking gets nothing. Even a trusted reviewer can't aim them: the
routes come from the repo's own routing code and the host is the loopback
address the run's own server printed, never anything the review says, and
the same caps and look step apply. The review run publishes through the same
recipe the skill uses — a private index, never `--force` — and a comment of
the PR author's is the only kind the supervisor reads as an answer, so a
stranger's link can't stand a review down.

### The stats repo

This one is a new destination: a GitHub repo polako otherwise never touches.
It's private, it's yours or one you name with `-stats-repo`, and nothing goes
there until it exists:

```bash
gh repo create polako-stats --private --add-readme
```

polako never creates it for you. From then on `work`, `design`, `plan` and
`health` each upload their own run-data records there. Running `stats` uploads
this machine's older ones: every record in its metrics folder the repo doesn't
have yet, for every repo you've run polako on. Before you name a team's repo,
check you're happy for the team to see all of them.

- **What's in it:** [the records](run-data.md) and nothing else. Numbers,
  repo names, issue and PR numbers, session ids, your own `-run-tag`s, and
  a `plan`'s doc path and milestone. Never the shift log, never issue,
  comment or PR text. One string can be the model's: `plan -brief` with no
  `-milestone` lets the run pick a short title. Pass `-milestone` to pick it
  yourself.
- **Who can read it:** whoever can read the repo, so in an org's repo that's
  every member with access, and they see your costs. A public or internal
  repo is refused with a warning, and the run carries on without it. So is
  the repo you're working on, since each upload is a commit to the default
  branch. polako checks once, at startup: make the repo public later and
  what's already there goes public with it.
- **What reads it back:** `stats`, to print its report and see which records
  are missing, and nothing else. It downloads the repo into memory. The
  spending caps count in memory, so nothing in that repo can change what a
  shift does.
- **How to decline:** don't create it, pass `-stats-repo off`, or set
  `POLAKO_STATS_REPO=off` for good. That stops `stats` uploading too, and so
  does typing `-metrics <dir>`: that folder may hold other people's records.
  `-metrics off` alone doesn't stop a shift: it turns off the local file, not
  the upload.
- **To keep one repo's runs out:** run its shifts with `-stats-repo off` and
  `-metrics off`, so no record is written. `-stats-repo off` alone leaves
  them in the local file, and the next plain `stats` sends that. A
  `-metrics <dir>` of their own works too.

### The published-version read, and why it isn't in that table either

[`polako update`](install.md#update) reads one public file —
`.claude-plugin/marketplace.json` on this project's own repository, through
`gh api` — to learn what's published. `polako work`'s preflight and `polako
status` make the same read now, passively: one line when the published
release is ahead of the binary or the installed plugin, nothing otherwise.
All three send nothing about your run, your repository or your account: the
request carries only the path to a file anyone can already fetch from a
browser. Not a second destination under the table above, but named here for
the same reason every row in it is: worth stating rather than dropping
quietly.
