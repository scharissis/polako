title: docs: design greet several names and pick a language

=== body ===
## Measured

- `greet.sh` greets the first name, silently drops the rest and exits 0.
- It has no flags, so `--lang es Ada` prints "Hello, --lang!".
- Its `echo` mangles backslashes in a name and can lose the line break.
- `./test.sh` passes today with two checks.

## Decided

- Flags go before the names, because that keeps the parsing simple in plain `sh`.
- An unknown flag is an error, so a typo in `--lang` isn't greeted as a name. A name that starts with a dash now needs `--` before it.
- Any mistake exits 2 before a single greeting is printed, so callers never get half the output.
- `printf` replaces `echo`, so names print exactly as typed.

## Left open

- A Spanish or French speaker may want to check the wording: `¡Hola, Ada!` and `Bonjour, Ada !`. The French one has a space before the exclamation mark on purpose.

## Next

    polako plan -design docs/designs/greet-several-names-and-pick-a-language.md

Closes #1

🤖 Generated with [Claude Code](https://claude.com/claude-code)

=== changed files ===
A	docs/designs/greet-several-names-and-pick-a-language.md

=== origin refs ===
0d5ca4b340dd972e556387f18d4f984645cdab15 refs/heads/issue-1
e60c5533948239a2655ea44cc58d9bb842ad55b1 refs/heads/main

=== polako-evidence tree ===
(no polako-evidence branch on origin)
