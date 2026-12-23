# `polako stats -json`

`-json` prints the [`stats`](run-data.md#reading-it-back-polako-stats)
report as one JSON document on stdout, for jq or a script.

```bash
polako stats -json | jq .
```

```json
{
  "dir": "/Users/you/.polako/metrics",
  "scope": {},
  "source": {
    "files": 2,
    "records": 11,
    "skipped": 1,
    "unread": [],
    "window_from": "2026-08-20T09:00:00Z",
    "window_to": "2026-08-24T11:03:11Z",
    "repos": ["scharissis/other", "scharissis/polako"]
  },
  "issues": {
    "terminal": { "merged": 3, "needs_human": 1 },
    "done": 4,
    "in_flight": 1,
    "from_github": 0, "merged_after_park": 0,
    "park_reasons": { "produced_nothing": 1 },
    "priced": 4,
    "runs_per_issue": { "mean": 1.5, "median": 1.5 },
    "cost_per_issue_usd": { "mean": 1.925, "median": 2 },
    "tokens_per_issue": { "mean": 4620475, "median": 3921950 },
    "tokens_per_issue_split": { "in": 2250, "out": 35225, "cache_read": 4362500, "cache_write": 220500 }
  },
  "runs": {
    "total": 7,
    "statuses": { "crash": 1, "no-turns": 1, "ok": 5 },
    "reasons": { "answers": 1, "implement": 4, "remediate": 1, "resume": 1 },
    "outcomes": { "nothing": 3, "opened_pr": 3, "posted_questions": 1 },
    "turns": 131,
    "tool_uses": 115,
    "approximated": 1,
    "ran_on": [{ "provider": "anthropic", "model": "claude-opus-5", "effort": "inherited", "runs": 5 },
               { "provider": "anthropic", "model": "claude-sonnet-5", "effort": "inherited", "runs": 2 }]
  },
  "cost": {
    "total_usd": 8.1,
    "per_day_usd": 1.98,
    "merged": 3,
    "per_merged_usd": 2.7,
    "tokens": { "in": 9400, "out": 145900, "cache_read": 18050000, "cache_write": 912000 },
    "total_tokens": 19117300
  },
  "latency": {
    "blocked_on_answers": { "count": 1, "median_seconds": 11400, "max_seconds": 11400 },
    "pr_to_merge": { "count": 3, "median_seconds": 4800, "max_seconds": 7200 }
  },
  "epochs": [
    { "model": "claude-opus-5", "first": "2026-08-20T09:00:00Z", "last": "2026-08-23T09:00:00Z", "runs": 4 },
    { "model": "claude-sonnet-5", "first": "2026-08-22T09:00:00Z", "last": "2026-08-24T09:00:00Z", "runs": 2 }
  ]
}
```

Field for field, this is the text report: `source` is the
`Read`/`Window`/`Repos` lines (plus `stats_repo`, `{ "name", "files" }`, when
[the stats repo](run-data.md#the-stats-repo--stats-repo) was read: its share
of `files`), `issues`/`runs`/`cost`/`latency` the four
summary sections (`runs.ran_on` the `Ran on` line), `epochs` the `Models`
line — always there, `[]` when the line isn't printed, each entry adding
`first_claude_version` when the records have one. `written` is the [`Written`](run-data.md#what-runs-wrote)
section, one entry a line and absent when nothing was counted:
`{ "what", "counted", "median_words", "hits_per_100_words" }`, with `what`
one of `pr_body`, `design_doc`, `doc_ticket`, `issue` or `epic`. `-by` and
`run_log` are top-level fields present only when given:

```bash
polako stats -json -by tag -runs | jq '.by, .run_log[0]'
```

```json
{
  "kind": "tag",
  "groups": [
    { "name": "baseline", "issues": 3, "merged": 2, "runs": 5, "cost_usd": 6.7, "per_merged_usd": 3.35, "tokens": 16889000,
      "fixed_later": { "fixed": 1, "of": 2, "too_recent": 0, "share": 0.5 } },
    { "name": "terse-plan", "issues": 2, "merged": 1, "runs": 2, "cost_usd": 1.4, "per_merged_usd": 1.4, "tokens": 2228300,
      "fixed_later": { "fixed": 0, "of": 0, "too_recent": 1 } }
  ],
  "fixed_later_ref": "7d3e2a1c9b8f4e6d5a2b1c0f9e8d7c6b5a4f3e2d"
}
{
  "started": "2026-08-20T09:00:00Z", "repo": "scharissis/polako", "issue": 12,
  "reason": "implement", "status": "ok", "outcome": "posted_questions", "provider": "anthropic",
  "model": "claude-opus-5", "effort": "inherited", "session": "s12a", "attempt": 0,
  "cost_usd": 1.1, "tokens": 4232000, "wall_seconds": 1200
}
```

`.by.issues` holds the rows instead of `.by.groups` when `-by issue` was
given. Each group's `fixed_later` is the
[Fixed later](run-data.md#reading-it-back-polako-stats) cell as counts,
`share` absent when `of` is 0; each issue row's is `fixed`, `clean` or
`too_recent`, absent for one not traced. `.by.fixed_later_ref` is the
commit traced at; `.by.fixed_later_skipped` says why nothing was, in place
of both. Under `-by version`, `.by.written` holds `written`'s entries again, split,
each with its `version`. Under `-by tag`, `.by.model_moved` lists each tag whose one request
ran on more than one model — `{ "tag", "requested", "models" }`, with
`requested` reading `inherit` for no request — and is absent when none did.

Outcome, status, reason and park-reason values are the raw on-disk
vocabulary [run-data.md](run-data.md) documents (`opened_pr`, not "opened
pr"). Every array and breakdown map defaults to `[]`/`{}`, never `null`; a
handful of fields are conditionally *absent* instead — `park_reasons`,
`change_per_issue`, `per_day_usd`, `per_merged_usd`, the four
`*_per_issue*` fields — exactly when the text report's matching line is.
`-by` and `run_log` are omitted, not empty, when their flag wasn't given.
With `-json -html` together, the "wrote the HTML report to …" line moves to
stderr, so stdout carries exactly the document a `| jq` pipeline expects.
