# Parks

What a shift does with an issue it can't finish. The rest of how polako
behaves is in [behaviour.md](behaviour.md).

## When an issue can't be finished

**One issue that cannot finish does not end the run.** A run that produced
nothing, ran out of retries, had its PR closed unmerged, couldn't rebase
away a conflict, stayed red on CI, or ran past a cap you set — see
[Capping what a shift spends](run-data.md#capping-what-a-shift-spends) —
gets *parked*: `needs-human` goes on, a comment explains why and ends with a
`Park: <category>` line, and the drain moves on. The label takes it out of
the queue; remove it to put the issue back. Behind a closed PR it only parks
again, since GitHub can't delete one: reopen the PR first, or file a fresh
issue and close this one to start over. The process exits 0 and lists each
issue by number and title, with what happened to it, then what's left for
you:

```
Shift over: 3 issues resolved, 1 parked, $18.40 spent, 6h12m of wall clock
  First try  3 of 3 merged with no fix run
  Time       1h52m working, 4h15m with a PR open (longest: #15, 2h5m)
✓ #14 Retry webhook sends on 5xx — merged ($4.90)
✓ #15 Add a dark theme toggle — merged ($6.12)
! #16 Cache the rate-limit lookup — parked: the run completed without opening a PR ($2.27)
✓ #17 Fix the login redirect loop — merged ($5.11)
Your turn
→ Read the park on #16, then run polako unpark -apply 16
```

The marks are for a terminal: `✓` merged, `!` parked or interrupted, `→`
waiting on you, `-` closed with no change or handed off. Piped, the lines carry
the same words without them. Titles are cleaned of escape and control characters
and cut to 50 characters; they never go into run data. Dollars appear only when
this shift spent some — a shift that only waited on an earlier PR prints
the lines without them. With nothing left for you, there's no `Your turn`.

The rows under `Shift over` say how the shift went. A row with nothing to say
is left out:

- **First try** counts the merged PRs that needed no fix run, for a conflict,
  a red check, a review or a `/polako` comment. It only counts PRs this shift
  opened.
- **Time** splits into Claude running, fix runs included, and waiting on an
  issue's open PR, CI included.
- **Other runs** is spend with no issue line below: fix runs on Dependabot PRs,
  or an issue somebody closed after a run on it.

If you stop a shift, or an error ends it, the issue it was on gets a line too,
and its cost is in the total:

```
Shift over: 1 issue resolved, $11.02 spent, 2h40m of wall clock
  First try  1 of 1 merged with no fix run
  Time       41m working, 1h55m with a PR open (longest: #15, 1h12m)
✓ #14 Retry webhook sends on 5xx — merged ($4.90)
→ #15 Add a dark theme toggle — PR #52 is open ($6.12)
```

With no PR yet, the line says `interrupted before a PR`. If the run was opening
one when it stopped, the line says to check GitHub for it.

**An issue that needs no code change is closed, not parked.** Some issues
describe a change that already happened — shipped elsewhere, a duplicate, a
false premise — and a run that verifies that closes the issue instead of
opening a PR. The bar is narrow: only a merged PR or commit this run itself
read, or a human's own reply saying to close it — never the issue's own
text claiming the work is done, exactly the self-serving evidence a run
ducking its own work would produce. Doubt still goes to a park or a
question. The evidence is on the issue thread, in the comment the run
leaves before closing, and it counts as finished in the summary:

```
Shift over: 3 issues resolved, $12.12 spent, 4h2m of wall clock
  First try  2 of 2 merged with no fix run
  Time       1h6m working, 2h48m with a PR open (longest: #14, 1h35m)
✓ #14 Retry webhook sends on 5xx — merged ($4.90)
✓ #15 Add a dark theme toggle — merged ($6.12)
- #18 Drop the old retry flag — closed with no change needed ($1.10)
```

**A run that ends without a PR isn't automatically a failure.** Four kinds
end that way: one that got stuck and decided nothing, one that finished the
change but expected a later turn `claude -p` never gives, one that ran out
of road mid-task, and one that asked for a tool the allowlist didn't grant
and got no answer. The middle two leave work on disk, so before parking,
polako checks for commits on `issue-N` ahead of the default branch and
uncommitted changes in the worktree. The fourth is read off each call the
CLI says it refused — except one reaching outside the session, which no
grant lets through — and off the run's own words, final or earlier. An ask
that was the final word parks immediately rather than retrying — resuming
replays the same session against the same allowlist and hits the same
wall, so only `-add-tools` or a skill fix gets past it. The reason says
what to grant, derived from the refusal itself, narrated once and posted
to the thread as e.g. "the run was refused `Bash(echo:*)`. Rerun with
`-add-tools "Bash(echo:*)"`, then remove needs-human, or fix the skill."

Nothing to grant says why: a `$VAR`, a `$(…)` or a `cd` joined to git,
which the CLI refuses whatever the grant, or a never-grant-table command.
Nothing derivable, unknown refusal words included, falls back to the old
terminal pointer. The comment ends with a `Refused: <entry>, <entry>` line,
thread-safe entries only. A worked-around refusal (kept going, ended
calmly) gets a hedge — issue #390's refusal was a red herring, the real
blocker in its last words — leading with "refused N calls along the way".

The exit summary's own parked line shortens to the entries, and — when any
park this shift made derives one — ends with the union to paste, deduped,
plus the command per issue:

```
! #16 Cache the rate-limit lookup — parked: refused `Bash(echo:*)` ($2.27)
  Grants  -add-tools "Bash(echo:*),Bash(curl:*)"
  Grants  POLAKO_ADD_TOOLS=Bash(echo:*),Bash(curl:*)
  Grants  polako unpark -apply
```

No entries, no block. Each park's own `-notify` call carries only its own
entries in `POLAKO_NOTIFY_GRANTS` — fired at park time, before this union
exists. [`polako unpark`](reference.md#clearing-a-permission-park-polako-unpark)
is the attended step that line runs.

When the ask was only an earlier turn, polako resumes first if there's work
to resume into, telling it outright that its turn ends the process. If it
finds nothing, it parks — a machine can't tell what "decided nothing" meant.

Resumes are capped at **two per issue**, off the same allowance a crash
resume uses, not `-retries` (which counts consecutive *fruitless crashes*
only) — so alternating crashes and turn-endings can't outlive both caps.
The park says which cap stopped it:

```
! #16 Cache the rate-limit lookup — parked: the run completed without opening a PR;
  it has been resumed 2 times after ending a turn without opening a PR and has
  still not opened one, which needs a human; branch issue-16 has no commits and
  its worktree has uncommitted changes in 6 files — the run left work behind,
  so start there rather than from scratch ($2.27)
```

The worktree's path is printed beside the park in the terminal, not here —
this text is posted to the issue thread, and a local path is nobody's
business but yours.

**A run whose result is an error is a crash, whatever its exit code.** The
CLI can refuse a resume at the door and still exit 0. Read as a finished
turn, that spent both resumes in a second and parked #912 as "the run
completed without opening a PR", when a usage limit was the cause. So it's
retried after `-retry-wait` like any crash, and `-retries` counts the tries
that did no work. When they run out, the park says so: "claude crashed and
3 resume attempts failed; none of them did any work, which usually means a
usage limit, an outage or a session that won't resume rather than the
issue itself". The CLI's own words stay in the shift log, since they can
name your time zone or plan.

**A park with no PR pushes the work and links it.** When `issue-N` has
commits origin lacks, the park pushes them first, so the work isn't only on
one machine and the next shift can build on it from anywhere. That opens no
PR. A push that fails goes in the reason, with the command to run by hand.
The comment then gets one more paragraph, after the reason: "Furthest it
got: running the review gate. The work is on issue-N; the next run builds
on it." The branch name links to its compare page. The stage is the last
one the terminal narrated, read off the run's tool calls, so take it as a
guide. A design run gets the link but no stage.

Parking preserves the no-conflict guarantee: only one issue is ever in
flight, and a parked issue isn't in flight.

**To re-run a parked issue on a stronger tier, relabel it.** Add
`model:opus` (or any `model:` value) or an `effort:` level, then remove
`needs-human`. Both are ordinary ticket labels — see [Which model and effort
a run gets](behaviour.md#which-model-and-effort-a-run-gets) — read fresh at pickup, so
the next drain picks the new one up on its own; nothing in the binary
triggers this for you. There's no escalate-on-park trigger in polako itself,
on purpose: a clean park with no work done isn't evidence the model was too
weak, a crash is infrastructure, and a run stopped by a spend cap has
nothing left to retry with anyway.
