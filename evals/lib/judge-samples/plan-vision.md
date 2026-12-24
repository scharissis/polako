
=== issue 100 ===
number: 100
argv: issue create --title chore: run the test suite on every push and pull request --label proposed --body-file ISSUE_BODY.md
title: chore: run the test suite on every push and pull request
labels: proposed
parent: 
---
Decide: Every push and pull request runs the test suite on a clean machine. Today the repository has no workflow, so tests run only when someone remembers. Pushing a workflow file can fail if the token lacks workflow permission.

## Summary

Add one GitHub Actions workflow that runs `./test.sh`. A change that breaks the suite then shows a failed check on the push that caused it. The script already exits 1 when a test fails, so it needs no changes.

## Why now

VISION.md says "Nothing checks it on a clean machine", and that a broken suite "is found by the next person rather than by the push that caused it". Landing this first means later changes to `greet.sh` get checked too.

## Acceptance criteria

- A workflow under `.github/workflows/` runs on every push and every pull request.
- It checks out the repository and runs `./test.sh` on a GitHub-hosted Linux runner.
- The job fails when `./test.sh` exits non-zero.
- The workflow asks for read-only access to the repository contents and nothing more.
- The check passes on the pull request that adds it.

## Pointers

- `test.sh` is the whole suite. It moves to its own directory first, so it runs from anywhere.
- `greet.sh` is the script under test. It uses plain `sh`, so there is nothing to install.
- There is no `.github/` directory yet.

## Out of scope

- Linting, and testing on several operating systems. The document doesn't ask for either.
- New test cases. Each feature issue brings its own.

Estimate: S — likely 1 run

Proposed by polako plan from VISION.md @ 888d356 — edit freely; remove the `proposed` label to queue it.

=== issue 101 ===
number: 101
argv: issue create --title feat: greet in another language with --lang --label proposed --body-file ISSUE_BODY.md
title: feat: greet in another language with --lang
labels: proposed
parent: 
---
Decide: People can ask for a greeting in Spanish or French with `--lang`. Today "Hello" is hardcoded in `greet.sh`. English stays the default, but someone whose name is literally `--lang` would no longer be greeted.

## Summary

Add a `--lang <code>` option before the name, supporting `en`, `es` and `fr`. Without it, the output stays exactly as it is now. The document leaves the flag's spelling and the languages open, so both are this proposal's suggestion. Change them here before queueing if you prefer others.

## Why now

VISION.md says "There should be a way to ask for a different language, with English staying the default so nothing that works today stops working."

## Acceptance criteria

- `./greet.sh --lang es Ada` prints `Hola, Ada!`, and `--lang fr` prints `Bonjour, Ada!`.
- `--lang en` prints the same greeting as leaving the option out.
- An unsupported or missing code prints an error to stderr that lists the supported codes, then exits 2.
- `test.sh` covers each language, the default and both error cases.
- The README shows one `--lang` example.
- Try: `./greet.sh World` — it still prints `Hello, World!`.
- Try: `./greet.sh --lang es` with no name — it prints `greet: needs a name` and exits 2.

## Pointers

- `greet.sh` line 9 holds the hardcoded greeting, and lines 4 to 7 hold the missing-name check.
- `test.sh` has the `check` helper, and its last case shows how to assert an exit code.
- #1 adds `--help` to the same script. If it has landed, add `--lang` to its usage line.

## Out of scope

- Reading the language from the system locale. That could change today's output for existing users.
- Translation files or a configuration file. The document rules out configuration.
- Greeting several names, which needs a decision first.

Estimate: S — likely 1 run

Proposed by polako plan from VISION.md @ 888d356 — edit freely; remove the `proposed` label to queue it.
