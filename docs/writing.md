# Writing the docs

How polako's docs read, and what checks them. This covers README.md and
the pages under `docs/`. Design docs under `docs/designs/` record the past
as written and are left alone.

## Three rules

**Show, don't transcribe.** Output the docs show is printed by polako, not
typed. Samples sit between `<!-- polako:gen NAME -->` markers and pictures
under `docs/assets/` come from the real renderers. Typed output goes stale
the first time a renderer changes.

**One home per fact.** Each detail lives on the page that owns it, and
other pages link there. The README is a landing page: what polako is, a
picture, install, a first run, and links. New detail goes on a docs page,
linked from the README's "Learn more" table.

**Write like a colleague, not a brochure.** Short sentences, plain words,
active voice. Say what polako does and what it costs. Don't sell it.

## Do and don't

| Don't | Do |
| --- | --- |
| We have engineered for correctness over speed. | A run waits for CI before the next issue starts. |
| It just works! <!-- prose:ok --> | It opens one PR per issue. |
| Github, MacOS, claude code <!-- prose:ok --> | GitHub, macOS, Claude Code |
| A drain's remediation run repairs the PR. <!-- prose:ok --> | When CI goes red, polako pushes a fix to the PR. |
| `-label` simply gates the queue. <!-- prose:ok --> | `-label` limits the queue to issues a maintainer labelled. |

The last two rows break the README rules only. Elsewhere in the docs,
polako's own words are fine once a page has said what they mean.

## What checks what

| Test | What it holds |
| --- | --- |
| `docsgen_test.go` | Generated samples and pictures match what the renderers print. Run it with `-update` after a renderer change. |
| `readme_test.go` | The README's sections, line and word budget, and the two loop diagrams saying the same thing. |
| `docsrefs_test.go` | Every command, flag, link and anchor the docs name exists, and every page is linked. |
| `docsbudget_test.go` | No docs page grows past 500 lines. |
| `prose_test.go` | The word list below. |

`prose_test.go` checks README.md and `docs/*.md`:

- No filler or hype: `simply`, `just`, `easily`, `seamless`, `powerful`,
  `robust`, `blazing`, `effortless`, `revolutionary`.
- No exclamation marks.
- GitHub, Claude Code and macOS spelt that way.
- README only: sentences of 35 words or fewer, and none of `drain`,
  `remediation`, `orchestration`, `invariant`, `halves` or `write surface`.

Code spans and fenced blocks are skipped. A line that needs one of these
words on purpose ends with `<!-- prose:ok -->`. Tone a word list can't
see is still the reviewer's job.
