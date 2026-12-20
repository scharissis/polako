# Stats by repository: a `-by repo` breakdown

Scope: `polako stats` text, JSON and HTML · Behavior change: `stats -by repo` adds a per-repo table; the HTML page shows one when the data spans more than one repo

Run data already lands in one file per repository, and every record names
its repo. `stats` reads them all together and can filter to one repo with
`-repo`, but it can't show repos side by side. To compare repo A against
repo B today you run `stats -repo A`, then `stats -repo B`, and diff by eye.

The `-by` breakdown already does this for model, tag, shift, reason and
version, through one grouping function all three renderers share. This
design adds `repo` as one more group kind, and has the HTML page show it
unasked when there's more than one repo to show.

## What exists today

Measured on this worktree at `60690ac`, 2026-12-19.

- **`-by` has no repo kind.** `stats.go` lists `issue`, `model`, `tag`,
  `shift`, `reason`, `version` in `byGroups`; anything else is a flag error.
- **`-repo` filters, it doesn't break down.** `stats.go:runStatsWith`
  registers `-repo owner/name`, one repo at a time.
- **Grouping is one function.** `statsgroups.go:groupTotals` keys each run by
  a string per kind. The issue key already includes the repo
  (`issueKey{r.Repo, r.Issue}`), so a repo group can never "span" and the
  spanning footnote stays silent by construction.
- **JSON follows for free; text and HTML don't.**
  `statsjson.go:statsDocByFrom` sends every non-issue kind through
  `groupTotals`. `statsrender.go:render` and `statshtml.go` (around line 193)
  name each kind by hand, so both need the new one added.
- **The header names repos but gives no numbers.**
  `statsrender.go:sourcePairs` prints a `repos` line when there's more than
  one.
- **The by-issue table already shows the repo.** `statsrender.go` labels its
  rows `owner/name#N`.
- **Every record carries its repo.** `metrics.go` has a `repo` field on each
  record kind, and `recorder.go` writes one file per repo. This machine has
  six such files.
- **The stats tests pass.** `go test ./cmd/polako -run 'Stats|Group'` is
  green. `polako stats` itself wasn't run (not granted in this run), so the
  output shape above is read, not run.
- **Nothing filed already.** `gh issue list --state all --search "stats repo
  in:title"` returns nothing.

## The answer in one paragraph

Add `repo` to `byGroups` and to `groupTotals`, keyed on `r.Repo`, sorted by
cost like model and tag, with the same columns (issues, merged, runs, cost,
$/merged, tokens). `stats -by repo` prints it in text, `-json` carries it as
`by.kind: "repo"`, and `-html` gets the table too. The HTML page also shows
it on its own whenever the data covers more than one repo, the way it always
shows by-shift. Default text output doesn't change.

## What this may read and write

- **Run-data files.** Read only, by `stats`, as today. No new field, no new
  reader: `stats` is already one of the three named readers. Records keep
  holding identifiers only.
- **GitHub.** Nothing new. `stats` already names each record's repo to
  GitHub for its PR lookup; grouping happens after, locally.
- **stdout, `-json`, `-html` file.** One more table or `by` object. Repo
  names were already in all three.
- **`docs/run-data.md`.** The `-by` row gains `repo`; the flag-doc test
  holds it there.

## Drafted tickets

Ordered by dependency. Sizes are the shape of the work, not money.

### 1. Add `-by repo` to `polako stats`

**Problem.** `stats` can filter to one repo but can't compare repos. An
operator running shifts over several repos has to run `stats -repo` once per
repo and compare by hand.

**Shape.** `cmd/polako/stats.go`: a `byRepo = "repo"` const, added to
`byGroups`. `cmd/polako/statsgroups.go:groupTotals`: a `case byRepo` that
names the group `r.Repo`; update the kind lists in its comments.
`cmd/polako/statsrender.go:render`: add `byRepo` to the group-table case.
`cmd/polako/statshtml.go`: add `byRepo` to the `opt.by` condition that adds a
group table. `docs/run-data.md`: add `repo` to the `-by` row. New
`cmd/polako/statsrepo_test.go` with a two-repo fixture (`writeRecords`),
covering text, `-json` and `-html` (`htmlReportOf`), the way
`statsversion_test.go` does for `-by version`.

**Done when.** `stats -by repo` on a two-repo fixture prints a `by repo`
table with one row per repo and the right issue, merged and cost figures;
`-json -by repo` gives `by.kind == "repo"` with two rows; `-html -by repo`
contains the table; no spanning footnote prints; `./scripts/check.sh`
passes.

Estimate: S

### 2. Show the by-repo table on the HTML page when there's more than one repo

**Problem.** The HTML page is the view an operator opens to see everything,
and it already shows by-shift and by-issue unasked. With several repos in
scope, the per-repo split is the first question, and the page only answers
it if `-by repo` was typed.

**Shape.** `cmd/polako/statshtml.go`: after the by-shift table, add
`groupTable(ds, issues, byRepo)` when `len(summary.source.repos) > 1`, and
skip the `opt.by` table when `opt.by == byRepo` so it never shows twice.
Update the "By shift and by issue always" comment. `docs/run-data.md`: one
sentence in the `-html` section. Tests in `cmd/polako/statsrepo_test.go`:
two repos shows the table once, with or without `-by repo`; one repo, or
`-repo` narrowing to one, shows none.

**Done when.** Those three tests pass and `./scripts/check.sh` passes.

Depends on 1.

Estimate: S

## Considered and not proposed

**A per-repo table in the default text report.** Changes what every
`polako stats` prints, for single-repo operators too. Every other breakdown
is opt-in through `-by`; this follows suit.

**`-repo a,b` with several repos.** Narrowing to a set is a different ask
from comparing them, and nobody asked for it. `-by repo` with no filter
already compares all of them.

**Sorting repo rows by name.** Every cost-like group sorts most expensive
first, since that's the row worth explaining. Only `-by version` breaks this,
for its own reason (oldest first).

**A `-by repo` cross with another kind (repo × model).** Two-level grouping
is new machinery for a question JSONL plus jq already answers; the `-by`
comment in `stats.go` leaves the long tail to those tools on purpose.

## Found while measuring

**`design -brief` files a file path as the brief.**
`design_title.go:designIssueBody` quotes the brief verbatim, and
`summarizeBrief` runs with `--tools ""`, so a brief that's a path is never
read. This request was filed that way: its body is a local path, not the
brief, so this design works from the title alone. It also puts the
operator's local path on a public thread. Out of scope here; worth its own
issue.
