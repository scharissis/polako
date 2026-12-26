# Plan for issue #1

Approach: when `greet.sh` gets no argument and stdin isn't a terminal, read the
first line and greet that. Keep the error otherwise.

Files: `greet.sh`, `test.sh`.

## Review

Reviewed through: 4be19c07d2

- `read` returns 1 on a last line with no newline, so `printf World | ./greet.sh` stopped under `set -e` — fixed

Spec check: done

- Ask: `echo World | ./greet.sh` greets — `test.sh`, the piped case
- The issue asks that `./test.sh` passes. shown — `./test.sh` run on this branch, "all tests passed"
- With no argument and an open pipe that never sends a line, `greet.sh` waits forever where it used to exit 2. not fixed — the issue asks to read any stdin that isn't a terminal, and any command that reads stdin waits like this

Edge probe: skipped — no Go files changed
