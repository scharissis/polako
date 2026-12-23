# Writing the docs

How polako's docs read, and what checks them. This covers README.md and
the pages under `docs/`. Merged design docs under `docs/designs/` record
the past as written and are left alone.

It also holds the block of limits and rules for what a run writes: PR
bodies, proposed issues and new design docs.

## Limits and rules for what a run writes

This is the one source. `CLAUDE.md` and four of the skills carry a copy,
because a skill also runs in repos where this page isn't there to read. To
change a rule, change it here and in every copy. `repo_test.go` fails until
they match.

<!-- polako:style:begin -->
**Word limits.** Fenced blocks, tables and blocks between `<!-- polako:… -->`
markers don't count.

- PR body: 200 words. Its Summary comes first, at most 60.
- Proposed issue: 250 words, or 500 for an epic. It opens with a `Decide:`
  block of at most 40: what changes, the evidence, what could break.
- Design doc: 1,300 words outside its tickets, and 200 a ticket.
- A PR that has to argue for bending one of the repo's own rules keeps the
  argument, even over 200 words.

**Writing rules.**

- Write whole sentences. Not "Not split." but "This PR doesn't split the
  file."
- Say what changes for the person first. Name code only where the reader
  must find it. Not "`pickNext` skips held issues" but "A shift leaves a
  teammate's issues alone."
- Use words, not symbols. Not "566→586" but "grew from 566 to 586".
- Explain any word the project coined, the first time you use it. A reader
  who hasn't met "accretion check" can't guess it.
- Don't use dashes as glue. Not "It fails — no token." but "It fails because
  there is no token."
<!-- polako:style:end -->

## Three rules for the docs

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
| `docsbudget_test.go` | No docs page grows past 500 lines. `CLAUDE.md` has a word ceiling, and so do the README and docs pages together. |
| `skillbudget_test.go` | Each `SKILL.md` stays under its word ceiling. |
| `prose_test.go` | The word list below, and how many long sentences each file holds. |
| `repo_test.go` | Every copy of the limits and rules above says the same thing. |

A word ceiling also fails when the text drops more than 5% under it. The
message gives the new number, so a cut lowers the ceiling in the same PR.

`prose_test.go` checks README.md and `docs/*.md`:

- No filler or hype: `simply`, `just`, `easily`, `seamless`, `powerful`,
  `robust`, `blazing`, `effortless`, `revolutionary`.
- No exclamation marks.
- GitHub, Claude Code and macOS spelt that way.
- README only: sentences of 35 words or fewer, and none of `drain`,
  `remediation`, `orchestration`, `invariant`, `halves` or `write surface`.

It also counts the sentences over 35 words in `CLAUDE.md`, each `SKILL.md`
and each docs page. A file's count can't rise, and a new page starts at none.

The word list lives in `internal/prose`, along with the rules a program can
check in what a run writes. Before `implement-issue` opens a PR, it runs a
helper on the PR body. The helper counts the words and lists:

- a sentence over 35 words
- a sentence where a third or more of the words are code names
- an arrow, or a dash used as glue
- filler, or GitHub, Claude Code or macOS misspelt

A code span or a link's address counts as one word.

The binary runs the same count on what a run wrote: a PR's body after each
run that pushes to it, a design run's doc, and each issue `plan` or `health`
files. Over a limit, the end of the run says so on one line, such as
`PR #9's body is 260 words, over the limit of 200`. Nothing is edited or
parked for it. [`stats`](run-data.md#what-runs-wrote) shows the counts over
time.

In the docs, code spans and fenced blocks are skipped. A line that needs one of these
words on purpose ends with `<!-- prose:ok -->`. Tone a word list can't
see is still the reviewer's job.
