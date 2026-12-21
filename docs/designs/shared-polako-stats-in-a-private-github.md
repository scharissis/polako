# Shared stats: one run-data history across machines, in a private repo

Scope: `cmd/polako` recorder, `stats` and `setup`, a new `-stats-repo` flag, CLAUDE.md, `docs/run-data.md`, `docs/security.md`, `docs/teams.md`, `docs/reference.md` · Behavior change: with a private `<login>/polako-stats` repo in place, every shift uploads its records there and `stats` reports every machine's runs, not just this one's. With no such repo, nothing changes.

Each machine keeps its own `~/.polako/metrics`, so `stats` sees one
machine's slice. Someone who drains from a laptop and a desktop has two
half-histories, and a team has one per person. The only fix today is
copying files into one folder by hand (`docs/teams.md`).

Most of the reader already exists. `stats` counts a line once when another
file already held it, so a history read from two places doesn't double. It
just never looks anywhere but one local directory.

This design adds one place to look: a private GitHub repo the operator
owns. A shift uploads its records there as it goes, `stats` downloads the
repo once and reads it beside the local files, and a first `stats` on each
machine uploads that machine's older history. Creating the repo is the
opt-in. Local recording doesn't change, and nothing in `work` ever reads
the repo back.

## What exists today

Measured on this worktree at `892f12c`, 2026-12-19; re-measured at `bf95b70`, 2026-12-21. Read, not run.

- **Records are appended locally, one file per repo.** `recorder.go:append`
  writes one line per record to `<dir>/<owner>--<repo>.jsonl`, 0700/0600,
  and warns once on failure. `recordRun` builds the record whether or not
  it's written, which is what lets `-post-summary` work under `-metrics off`.
- **`stats` already dedupes across files, not within one.**
  `statsrecords.go:loadRecords` hashes every line and skips one an earlier
  file held (`ds.duplicates`). Within one file it keeps both copies on
  purpose: two real runs can write the same bytes. So the issue's "run
  records aren't deduped at all" is out of date — `docs/teams.md` already
  says a file copied twice counts once. What's missing is a second source,
  not a dedupe rule.
- **`stats` reads one directory.** `loadRecords` globs `*.jsonl` under one
  dir and nothing else.
- **The caps never read records.** `-max-cost`, `-max-issue-time` and
  `-max-session-cost` read the in-memory tally: `overBudget(cfg, *tally)` in
  `attempt.go`, `issue.go` and `pr.go`.
- **Every record carries a shift id.** `metrics.go:newShiftID`, 4 random
  bytes in hex — short enough to type, rare enough to name a file by.
- **The login is already looked up.** `claims.go:claimsAccount` and
  `unpark.go` call `plumbing.go:ghViewerLogin`.
- **No contents writes, no tar.** The only `repos/.../contents` call is
  `update.go`'s GET of one public file. A grep for `archive/tar` or
  `compress/gzip` under `cmd/polako` finds nothing. Both are stdlib.
- **Three destinations today.** `docs/security.md`'s table lists
  `-post-summary`, the ran-on block, evidence images and `-remote`; the
  ran-on block is new content, not a new destination. CLAUDE.md's
  invariant says one "beyond these three" is "a change to argue for out
  loud".
- **Three local readers.** `stats`, `labelpass.go:proposalPricingLine` and
  `statuslastshift.go:readLastShift`. The last two stay local here.
- **Nothing on this yet.** A grep under `docs/` for `polako-stats`, "stats
  repo" or "across machines" finds no design or issue on it.

## The answer in one paragraph

At startup, `work`, `design`, `plan`, `health` and `stats` look up
`<login>/polako-stats` in one GraphQL call. No repo means off, silently.
polako never creates it: the operator does, once, and `setup` says whether
it's there and prints the command.
A repo that isn't private is refused with one warning that names the fix,
and the run carries on with uploads off. `-stats-repo owner/name` points
elsewhere (a team's org repo); `-stats-repo off` declines. With a repo, the
recorder also keeps the shift's records in memory, and the shift PUTs its
whole file to `<owner>--<repo>/<YYYY-MM>/<shift>.jsonl` through the
contents API after each issue ends and at exit — serial, one retry on 409,
10s each, warn once. `stats` downloads the repo's tarball once and feeds
each entry to `loadRecords` as one more file, so the existing cross-file
dedupe does the rest. Then it uploads any local line the repo lacks as
`<owner>--<repo>/backfill/<hash>.jsonl`, and says how many it sent. A
rerun sends nothing.

## What this may read and write

- **The stats repo, written by a shift.** One file per shift per repo per
  month, written only by that shift, whole-file PUTs. Records only — the
  same numbers, ids and labels already written locally. Never the shift
  log, never issue or PR text. This is a fourth destination under "What
  leaves the machine". The argument: it's the operator's own private repo,
  it holds exactly what the local file holds, and nothing happens until
  the operator creates it. A public or internal repo is refused, so the
  numbers never reach anyone the operator didn't add.
- **The stats repo, read by `stats`.** One tarball download. Read for
  rendering only, the same as the local files; it's a second source for
  `stats`, not a fourth reader. `work` never reads it: a shift's only read
  is its own file's sha, after a 409, to retry the write. So "all state
  lives in GitHub" isn't touched — this is telemetry stored on GitHub, and
  nothing decides anything from it. Deleting the repo mid-shift changes
  nothing but a warning.
- **The stats repo, written by `stats`.** Backfill files only. This is the
  first time `stats` writes to GitHub. It writes the same records, to the
  same destination, so it's the same row in the table, not a fifth.
- **The local files.** Unchanged. A shift still never reads them back.
  `-metrics off` and `-stats-repo off` are separate switches, like
  `-post-summary`, so "write nothing at all" needs both.
- **The caps.** Unchanged. They keep reading the shift's in-memory tally;
  the upload buffer is a copy of records, never fed back.
- **`-dry-run`** uploads nothing and backfills nothing.

What each doc says after this lands:

- **CLAUDE.md**, "What leaves the machine": the stats repo joins the list,
  with the argument above; "beyond these three" becomes "beyond these
  four". "Write-only local artifacts": records may also be written to the
  stats repo, and `stats` reads it; no other reader.
- **`docs/security.md`**: a row in the table and a short `### The stats
  repo` section — what's in it, private-only, how to decline.
- **`docs/run-data.md`**: "never leaves your machine unless you ask"
  names the stats repo; the "write nothing" line names both flags;
  `stats`'s `read` line documents the repo source and the backfill count.
- **`docs/teams.md`**: the copy-by-hand recipe goes; one private org repo
  and `-stats-repo org/polako-stats` replace it.

## Inputs to try

- **No stats repo.** This is everyone's case until they create one. For a
  repo GitHub can't find, the fake `gh` in `work_fakes_queries_test.go`
  answers `NOT_FOUND` and exits 1. Expect the same here (not tried). Read
  as a failed lookup, it would warn on every shift.
- **A stats repo with no commit.** `gh repo create` without `--add-readme`
  makes one. It probably has no tarball to download (not tried). Ticket 5
  skips the backfill after a failed download, so the old history would
  never be sent.
- **A long history.** A run record is about 1 KB. 200 of them in base64 are
  262 KB, and a command given that as one argument failed on Linux with
  "argument list too long" (run on 2026-12-21).
- **A folder of someone else's records.** `docs/teams.md` has people run
  `stats -metrics <folder>` on a team's files. A backfill from there would
  upload them all to the operator's own repo.
- **`stats -window session`.** `statsrecords.go:sessionAnchor` calls
  `loadRecords` once before the report does, so every source is read twice.
- **`stats` while a shift runs.** Lines the shift hasn't uploaded yet go up
  as a backfill, and later again in the shift's own file. The cross-file
  dedupe counts them once.

## Drafted tickets

Ordered by dependency. Sizes are the shape of the work, not money.
1–3 are M1 (upload), 4–7 are M2 (read, backfill and report).

### 1. M1: Find the stats repo at startup

**Problem.** Every later ticket needs one answer: is there a private stats
repo, and which. It has to cost one call and never stop a shift.

**Shape.** New `statsrepo.go`: `resolveStatsRepo(ctx, cfg, spec)` returns
`owner/name`, or empty and why (off, missing, not private, lookup failed),
which ticket 7 prints. Default spec does one `gh api graphql` asking
`viewer { login repository(name: "polako-stats") { nameWithOwner
visibility } }`; `owner/name` asks for that repo's visibility; `off`
returns empty with no call. Missing repo → empty, no output; `gh` exits 1
for it, so tell its `NOT_FOUND` from a lookup that failed. Visibility
other than `PRIVATE` → empty plus one warning naming the fix ("make it
private, or pass -stats-repo off"). Lookup failure → empty plus one
warning, 10s timeout. Register `-stats-repo` on `work`, `design`, `plan`,
`health` and `stats` in `flags.go`, with a `POLAKO_STATS_REPO` env
default. Document the flag in `docs/reference.md` and `docs/run-data.md`
(the flag-docs test enforces it). Tests with the fake `gh`: missing (exit 1
and `NOT_FOUND`), private, public, internal, `off`, named repo, timeout.

**Done when.** `go test ./cmd/polako -run StatsRepo` passes; the flag-docs
test passes; `./scripts/check.sh` is green.

Estimate: S

### 2. M1: Upload a shift's records to the stats repo

**Problem.** Records only land locally, so another machine never sees
them.

**Shape.** `recorder.go`: when a stats repo is set, `append` also keeps the
marshalled line in an in-memory buffer (the buffer is the source; nothing
reads the local file back). New `statsupload.go`: `flush(ctx)` PUTs
`repos/<stats>/contents/<owner>--<repo>/<YYYY-MM>/<shift>.jsonl` with the
whole buffer, base64, and keeps the returned sha in memory for the next
PUT. The body goes in on stdin (`plumbing.go:ghStdin`, `--input -`), never
as an argument. Serial, one call at a time. A 409 re-reads that file's sha
and retries once. A 422 on first create means the path is taken (a shift-id
collision): warn once and stop uploading for the shift. Every failure is
10s at most and warns once; the shift carries on. Call `flush` after each
issue's terminal record (`issue.go`) and at exit for every verb that
records. The month is the shift's start month, so one shift is one file.
`-dry-run` never flushes. Hermetic tests with the fake `gh`: create, update
with sha, 409 retry, 422 stop, timeout, the body on stdin, caps unaffected
by the buffer.

**Done when.** A fake-`gh` test sees one PUT per issue end plus one at exit,
each with the full file; a failing `gh` produces one warning and a shift
that still finishes; `./scripts/check.sh` is green.

Depends on 1.

Estimate: M

### 3. M1: Name the stats repo as a destination

**Problem.** A new destination has to be argued in the invariant and the
security page, not slipped in. This lands in the same release as 2.

**Shape.** CLAUDE.md: add the stats repo to "What leaves the machine" with
its argument (own private repo, records only, never the shift log, opt-in
by creating it, caps still read the in-memory tally); "beyond these three"
becomes "four"; note in "Write-only local artifacts" that records may also
go to the stats repo. `docs/security.md`: a table row and a `### The stats
repo` section, with the command that creates it: `gh repo create
polako-stats --private --add-readme`. `docs/run-data.md`: the "never leaves
your machine" and "write nothing at all" paragraphs. No code.

**Done when.** The three docs say what's sent, where, the private-only
rule and both off switches; `./scripts/check.sh` (README and docs tests)
is green.

Depends on 2.

Estimate: S

### 4. M2: Read the stats repo in `stats`

**Problem.** Uploads are useless until `stats` reads them back.

**Shape.** `statsrecords.go`: split `loadRecords` so it takes a list of
named sources, not one glob; the local glob becomes one producer. A source
can be read more than once, since `-window session` does. New
`statsremote.go`: download `repos/<stats>/tarball` once through `gh api`,
30s timeout, read it with `compress/gzip` and `archive/tar`, and hand each
`.jsonl` entry over as one more source. The existing cross-file dedupe then
counts a line held both locally and in the repo once, and still keeps a
within-file repeat. `stats`'s `read` line and `-json` `source` name the repo
and how many files came from it. A failed download prints one line and
reports local data only. A stats repo with no commit isn't a failed
download: it's a repo with no files. Regenerate the docs blocks (`go test
./cmd/polako -run TestDocsGenerated -update`). Tests: a built-in-memory
tarball overlapping a local file; a run recorded on both
counts once; two identical runs in one shift's file count twice; `-window
session`; a stats repo with no commit.

**Done when.** The overlap test reports the local-only totals plus only the
remote-only lines; a download failure still renders the local report;
`./scripts/check.sh` is green.

Depends on 1.

Estimate: M

### 5. M2: Backfill local history into the stats repo

**Problem.** Records written before the repo existed, or by a shift killed
before its last upload, stay on one machine. This is the one-time
migration too.

**Shape.** `statsremote.go`: after reading, collect, per local repo file,
the lines whose hash the repo's entries don't hold. If any, PUT them as
`<owner>--<repo>/backfill/<first 12 hex of sha256 of the content>.jsonl`.
Same content gives the same name, so a rerun that finds nothing missing
writes nothing, and one that races itself hits a 422 it can ignore. Print
`sent N records to <stats repo>` once. `-stats-repo off` skips it; so does
a download that failed, since "missing" can't be known. So does a typed
`-metrics` (`flags.go:flagWasSet`), since that folder may hold other
people's records; `POLAKO_METRICS` still backfills. Bodies go in on stdin,
as in ticket 2. Tests with the fake `gh`: first run sends all, second sends
none, a partly uploaded history sends only the rest, a stats repo with no
commit gets everything, a typed `-metrics` sends none.

**Done when.** The rerun test shows zero PUTs; the count line matches the
lines sent; `./scripts/check.sh` is green.

Depends on 4.

Estimate: M

### 6. M2: Replace the team recipe with a shared stats repo

**Problem.** `docs/teams.md` tells a team to copy files by hand. With 2–5
in, one org repo does it.

**Shape.** `docs/teams.md` "What stays on each machine": `stats` becomes
"one private repo in the org, every member with write access, everyone
runs with `-stats-repo org/polako-stats` (or `POLAKO_STATS_REPO`)". Say
plainly that everyone with read access sees everyone's costs. Drop the
copy recipe; keep `-metrics <folder>` working for anyone who still wants
it. No code.

**Done when.** `teams.md` has no copy-by-hand recipe and names the flag,
the env var and who can see what; docs tests pass.

Depends on 5.

Estimate: S

### 7. M2: Report the stats repo in `setup`

**Problem.** With no stats repo, every verb stays silent. So nothing tells
an operator that the feature exists, or that a repo they made isn't seen.

**Shape.** `setup_advice.go`: one row under Optional, from ticket 1's
`resolveStatsRepo`. Found and private: ok, with the repo's name. Missing:
advice only, with `gh repo create <owner>/<name> --private --add-readme` for
the repo it looked up. Not private: the same fix ticket 1's warning names.
Lookup failed: unknown. `setup` takes `-stats-repo` too, so the row names
the repo the other verbs use, and `off` reads as off. `-apply` never creates
the repo. Document it in `docs/setup.md` and regenerate the docs blocks.

**Done when.** Fake-`gh` tests cover the five rows; with `-stats-repo
org/polako-stats` missing, the command names `org/polako-stats`; no test
sees a `repo create` call; `./scripts/check.sh` is green.

Depends on 1.

Estimate: S

## Considered and not proposed

**Creating the stats repo from `setup -apply`.** Creating it is the opt-in,
and one command the operator types says so better than a `[Y/n]`.

**An orphan branch on the work repo, like `polako-evidence`.** Anyone who
can read the work repo would see every cost, and on a public repo that's
everyone.

**A local clone of the stats repo, pushed with git.** A clone on disk is
the sync tool the request rules out, and a checkout a shift would read
back.

**One contents call per record.** One commit per run line; a whole-file
PUT per issue end is far fewer writes for the same safety.

**A global "identical line counts once" rule.** It undercounts: two real
runs can write the same bytes into one file. The existing cross-file rule
already gives the right answer once the repo is one more set of files.

**Refusing the shift on a public stats repo.** Fatal is for things nothing
can succeed at. Runs are fine; only uploads are unsafe, so only uploads
stop.

**Accepting `INTERNAL` visibility.** Internal is the whole enterprise, not
the people the operator added.

**`status` and the pricing line reading the repo now.** They'd add a
network read to every `status` and `plan`. Local is enough to start; they
can move later through ticket 4's source list.

**Tying uploads to `-metrics off`.** `-post-summary` already set the
precedent of independent switches, and an operator who wants no local
files may still want the shared history.
