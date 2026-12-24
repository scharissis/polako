## Summary

You can now ask `greet.sh` what it does. Running it with `--help` or `-h` prints a usage line and a short description, then exits 0. Before this, the only hint was the error you got for leaving out the name.

## Evidence

Both flags print the same text:

```
$ ./greet.sh --help
usage: greet.sh <name>
Print a greeting for <name>.

$ ./greet.sh -h
usage: greet.sh <name>
Print a greeting for <name>.
```

## Scope

The flag only counts as the first argument, as the issue asks. The missing-name error is unchanged.

`test.sh` grew from 33 to 41 lines, over this repo's median file length of 21. I left it whole because it is the entire suite and splitting it would make it harder to read.

## Verification

- The whole test suite passes. It has new cases for the output and exit status of both flags.
- The repo has no typecheck or lint to run.
- I reviewed the diff by hand, because it is only 17 lines, and found nothing to fix.

Closes #1

🤖 Generated with [Claude Code](https://claude.com/claude-code)
