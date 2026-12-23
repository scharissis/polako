# Running polako as a team

Several people, one repo, each running their own polako under their own
GitHub account. Claims keep the shifts off each other's issues. They're off
until the repo turns them on.

## Turning claims on and off

One person runs:

```bash
polako setup -apply
```

and answers yes to "Will several people run polako here?". That creates the
`polako` label, marked as the claims switch. The label lives in GitHub, so
claims are on for everyone at once. Nobody else sets a flag. `-apply -yes`
alone never turns claims on. Details: [setup.md](setup.md#claims-several-people-one-backlog).

To turn them off, stop every shift but one, then:

```bash
gh label delete polako
```

That also takes the label off every issue. Each polako then works the
backlog the way a solo one does, and skips nothing: a shift still running
would pick up a teammate's issue or PR as its own.

With claims off, `polako status` and `setup` point it out when someone else's
polako has a PR open here.

## Before you start

- **Everyone needs a version with claims.** An older polako doesn't claim
  or skip. It works whatever is lowest in the queue, teammates' issues
  included. Run `polako update` on every machine.
- **One GitHub account per person.** Claims go by assignee, so each shift
  needs its own account, with Triage access or above. With claims on,
  `work` and `design` refuse to start under an account that can't assign
  issues. One account on several machines looks like one person: those
  shifts can't tell each other apart.
- **Branch rules.** Turn on "Require branches to be up to date before
  merging", or a merge queue. With several PRs open, two can each pass CI
  and still break together. polako updates its own PR when it falls behind
  main, the same as the "Update branch" button, so the rule costs a CI
  rerun, not a Claude run.

## One shared polako instead

You don't need claims if the team runs one polako, on one machine, under
one account, a bot account say. That works today, with no setup. It's the
better choice when:

- the backlog is small, or one PR at a time is fast enough,
- PRs touch the same files a lot, so parallel PRs mostly conflict,
- only one person should pay for runs, or hold the keys.

The cost: the whole team gets one PR at a time, and a shared bot account
can't route an issue to one person.

## One issue at a time, per person

Solo, polako works one issue at a time, so every PR starts from the last
merge and can't conflict. With claims it's one issue at a time per person.
Three people means up to three PRs open at once, and they can conflict.
polako fixes a conflict with a run, like any other. That's the price of
working in parallel.

One person running two shifts still gives each its own `-label`, with no
overlap. Claims can't tell your two shifts apart. In one checkout polako
enforces it: a second shift whose queue overlaps a running one refuses to
start, naming that shift — see
[One shift per queue](reference.md#one-shift-per-queue). Across two clones
or two machines nothing checks, so keeping the labels disjoint is on you.

## Who holds an issue

With claims on, every shift sorts the open issues the same way:

- **Unassigned** — anyone's polako can work it.
- **Assigned, with the `polako` label** — it belongs to its holder's polako.
  The holder is the only assignee, or, with several, whoever GitHub
  assigned first. Every other polako skips it.
- **Assigned, without the label** — someone is working it by hand. Every
  polako skips it, yours too.

Your own claims come first: your shift works the issues you hold, lowest
first, before any unassigned one. An issue whose PR is open goes ahead of
the others. After a restart it finishes your issue before starting another.

## Claiming

Before it works an unassigned issue, a shift assigns you and adds the
`polako` label, waits two seconds, and reads the claim back. If two shifts
claim at once, the first assignment wins. The other shift removes only
itself, leaves the label, and picks another issue straight away. That's not
a park.

If the claim can't be written, no run starts. The shift waits a `-poll` and
tries again, and stops after three failures in a row. `polako design`
claims its issue the same way, refuses one someone else holds, and prints
the command to take it over. `-brief` files its issue already claimed.

`polako status` lists what others hold on a `taken` row, and
`polako work -dry-run` names what it skipped.

## Routing and working by hand

- **Route an issue to someone:** assign them and add the `polako` label.
  Their shift does it next.
- **Work one by hand:** assign yourself, no label. To give it to your polako
  later, add the label.
- **Take one over:** reassign it to yourself. `status` prints the command
  for a teammate's broken PR:
  `gh issue edit 12 --remove-assignee alice --add-assignee @me`.

Only Triage access or above can assign or label, so someone outside the team
can't claim, route or hand over an issue.

## Handing over

To hand an issue over, reassign it. Removing the `polako` label hands it
back to people: polako steps back the same way.

The old shift notices before its next run, or before its next fix run on an
open PR. A shift that's only waiting on a PR checks at every `-poll`. Then it:

- pushes any commits it hasn't,
- removes the issue's worktree and local branch, if nothing in them would
  be lost — uncommitted changes stay put, and the log says where,
- logs it, lists it as handed off in the exit summary, and records
  `handed_off` for `stats`.

It doesn't push `PLAN.md`, so the new owner's run starts from the branch
and the thread. A run already going when you reassign finishes first. Its
push may clash with the new owner's: one wasted run at most.

The new owner's shift waits too. If the branch is already on origin and the
claim is under a minute old, it waits out the minute before its first run,
so the old shift has time to push.

## Parks

`polako unpark` and `status` show the reason for a park your teammate's
shift made, as long as they hold the issue's claim. A park comment from
anyone else still reads as a manual park. For an issue someone else holds,
`unpark` says so: "claimed by alice — alice's shift picks it up once
needs-human is off, or reassign it".

## What stays on each machine

Claims share the queue, nothing else:

- **`stats`** reads this machine's run data. To see the whole team's, share
  [one private repo](#one-stats-repo-for-the-team).
- **Shift logs** stay under each person's `~/.polako/logs`.
- **Spending limits** — `-max-cost`, `-max-issue-time`,
  `-max-session-cost` — cap your own shift. Nothing caps the team's total.
  See [run-data.md](run-data.md#capping-what-a-shift-spends).
- **`PLAN.md`** stays in your worktree, and a hand-over deletes it with
  the worktree. Copy it out first, or into the thread, if the new owner
  should see it.

## One stats repo for the team

One private repo in your org can hold everyone's run data, so `polako stats`
reports on the whole team. Someone creates it once:

```bash
gh repo create org/polako-stats --private --add-readme
```

Give every member write access. Then each person sets this for good, or
passes `-stats-repo org/polako-stats` to every command that takes it:

```bash
export POLAKO_STATS_REPO=org/polako-stats
```

Shifts upload there from then on. The first `polako stats` each person runs
sends their older records too.

Run `polako setup` to check: its `Stats repo` row should name
`org/polako-stats`. No other command warns about a repo it can't find. If the
row says `gh` can't see it, look for a typo or an org invite you haven't
accepted.

**Everyone who can read the repo sees everyone's costs.** It also gets each
person's records for every repo they've run polako on, the team's or not.
[security.md](security.md#the-stats-repo) says what's in a record and how to
keep a repo out.

If you'd rather pass files around, `polako stats -metrics <folder>` reads
every `.jsonl` file in a folder. Rename each person's files first: two people
on the same repo have the same file name, and one would overwrite the other.
A file copied in twice counts once. Nothing in that folder is uploaded.

More on the flag: [run-data.md](run-data.md#the-stats-repo--stats-repo).
