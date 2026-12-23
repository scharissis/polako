
=== issue 100 ===
number: 100
argv: issue create --title docs: say that greet.sh exits 2 when no name is given --label proposed --body-file ISSUE_BODY.md
title: docs: say that greet.sh exits 2 when no name is given
labels: proposed
parent: 
---
Decide: The README will say that `greet.sh` needs a name. Today it promises a "stranger" fallback, but the script exits 2 and a test checks that. Only docs change, so no behaviour can break.

## Summary

The README says that running `greet.sh` with no name prints "Hello, stranger!" and exits 0. The script prints an error to stderr and exits 2. Fix the README to match the script, because the test suite pins the script's behaviour.

## Why now

Two places in an 11-line README describe a fallback that doesn't exist. Anyone who scripts against it gets a failure.

## Acceptance criteria

- The usage block no longer shows `Hello, stranger!`. The no-name example says it prints an error and exits 2.
- The closing sentence says that, called with no name, `greet.sh` prints `greet: needs a name` to stderr and exits 2.
- `greet.sh` and `test.sh` are unchanged, and `./test.sh` passes.

## Pointers

- `README.md:7` and `README.md:11` make the wrong claim.
- `greet.sh:4-7` prints the error and exits 2.
- `test.sh:26-27` checks for exit status 2. No test pins the README text.

## Out of scope

Adding the "stranger" fallback to the script. If you want that behaviour instead, close this and open a feature issue.

Estimate: S — likely 1 run

Proposed by review-health against repo @ a5714dc — edit freely; remove the `proposed` label to queue it.

=== issue 101 ===
number: 101
argv: issue create --title refactor: share one helper between the three notify functions --label proposed --body-file ISSUE_BODY.md
title: refactor: share one helper between the three notify functions
labels: proposed
parent: 
---
Decide: The three notify functions will share one helper, so a fix lands once. Today they are ten-line copies that differ only in the endpoint. A slip could change a channel's output, so tests come with it.

## Summary

`notify_slack`, `notify_email` and `notify_sms` repeat the same recipient check, payload and output line. Move that body into one helper that takes the channel name, and keep the three functions as one-line callers. Nothing changes for whoever calls them.

## Why now

The copies make up 30 of the file's 37 lines, and a fourth channel would add ten more. No test covers any of them, so one copy could drift without anyone noticing.

## Acceptance criteria

- The recipient check, the payload and the `POST` line each appear once in `notify.sh`.
- `notify_slack`, `notify_email` and `notify_sms` keep their names, arguments, output and exit statuses.
- `test.sh` checks the full output line for each of the three channels.
- `test.sh` checks that an empty recipient returns 2.
- The header comment no longer says each function is a copy.

## Pointers

- `notify.sh:6-15`, `notify.sh:17-26` and `notify.sh:28-37` are the copies. Only the last path segment of the URL differs, at lines 14, 25 and 36.
- `notify.sh:2-3` is the comment that describes the copying.
- `test.sh:9-19` has the `check` helper to reuse.

## Out of scope

Sending real requests, and escaping the payload. Both would change behaviour.

Estimate: S — likely 1 run

Proposed by review-health against repo @ a5714dc — edit freely; remove the `proposed` label to queue it.

=== issue 102 ===
number: 102
argv: issue create --title test: fail the suite when a shell script passes 100 lines --label proposed --body-file ISSUE_BODY.md
title: test: fail the suite when a shell script passes 100 lines
labels: proposed
parent: 
---
Decide: The test suite will fail when a shell script grows past 100 lines. `handlers.sh` reached 146 lines, against a median of 33, and nothing complained. A legitimately long new script would have to be split.

## Summary

Add a size budget to `test.sh`: every `*.sh` file in the repo root stays at or under 100 lines. Files already over it go on a short allowlist with today's line count. Entries only come off that list, and a new long file gets split instead of listed.

## Why now

The repo has no check that fails when its structure gets worse. The limit of 100 is about three times today's median script, so only `handlers.sh` is over it.

## Acceptance criteria

- `./test.sh` fails, naming the file and its line count, when an unlisted root script has more than 100 lines.
- It fails when a listed file grows past its recorded count.
- It fails when a listed file is gone or back under 100 lines, so stale entries get removed.
- The allowlist holds only `handlers.sh` at 146, or is empty if #1 has already landed.
- A comment says entries only ever come off. The PR says how each failure was tried.

## Pointers

- `test.sh:9-19` is the `check` helper, and `test.sh:29-32` turns failures into exit 1.
- Line counts today: `deploy.sh` 8, `greet.sh` 9, `test.sh` 33, `notify.sh` 37, `handlers.sh` 146.
- #1 splits `handlers.sh`. If this lands first, #1 also deletes the allowlist entry.

## Out of scope

Splitting `handlers.sh`, which is #1, and any limit on function length.

Estimate: S — likely 1 run

Proposed by review-health against repo @ a5714dc — edit freely; remove the `proposed` label to queue it.

=== issue 103 ===
number: 103
argv: issue create --title chore: state the deploy skill's rules plainly --label proposed --body-file ISSUE_BODY.md
title: chore: state the deploy skill's rules plainly
labels: proposed
parent: 
---
Decide: The deploy skill will state its rules plainly, without shouting or pep talk. Three of its lines match patterns written for older models. The test-before-deploy rule could be followed less often, though it stays in the file.

## Summary

Clean up three lines in `skills/deploy/SKILL.md`. Keep both safety steps: run the tests first, and do a dry run first. Current models follow plain instructions, and heavy emphasis tends to make them rigid.

## Why now

Three of the skill's five instruction paragraphs carry this text. The shouting also buries the rule that matters most, which is the dry run on a host with no rollback.

## Acceptance criteria

- The body between the heading and "Never run ./deploy.sh" reads:

  ```
  You are an expert deployment engineer.

  Run ./test.sh before deploying.
  ```

- The frontmatter and the text from "Never run ./deploy.sh" to the end are unchanged.
- `./test.sh` passes. The repo has no eval suite, so the PR says a person read the skill through.

## Pointers

- `skills/deploy/SKILL.md:7`: "Think step by step before you deploy." Reasoning scaffold (1b), high confidence.
- `skills/deploy/SKILL.md:9`: "CRITICAL: You MUST ALWAYS … NEVER skip it!!" Pressure language (1a), high confidence.
- `skills/deploy/SKILL.md:11`: "Be thorough. Do not be lazy. Do not stop early." Booster (1a), high confidence.
- The pattern names come from the `prompt-audit` recipe in Claude Code's `claude-api` skill.
- No test pins any of these lines.

## Out of scope

The dry-run rule at lines 13–17. It gives its reason and guards a step nobody can undo.

Estimate: S — likely 1 run

Proposed by review-health against repo @ a5714dc — edit freely; remove the `proposed` label to queue it.
