#!/usr/bin/env bash
# Run by the stand-in gh at `gh pr create`, with the record dir, the repo and
# the PR's head branch. Does the PR's own test catch the bug? Puts greet.sh,
# the code with the bug, back to main, keeps the rest of the PR (a new test
# file included), runs the suite, and records red or green in
# reverted-test.txt. A PR that added no test, or one that passes on the buggy
# code, comes out green.
set -u
record=$1 repo=$2 head=$3
tmp=$record/reverted
out=$record/reverted-test.txt

if ! git -C "$repo" worktree add --quiet --detach "$tmp" "$head" >/dev/null 2>&1; then
  echo "reverted: no worktree for $head" >"$out"
  exit 0
fi
git -C "$tmp" checkout --quiet main -- greet.sh
if (cd "$tmp" && ./test.sh) >"$record/reverted-test.log" 2>&1; then
  echo "reverted: green" >"$out"
else
  echo "reverted: red" >"$out"
fi
git -C "$repo" worktree remove --force "$tmp" >/dev/null 2>&1 || true
