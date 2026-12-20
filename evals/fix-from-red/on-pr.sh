#!/usr/bin/env bash
# Run by the stand-in gh at `gh pr create`, with the record dir, the repo and
# the PR's head branch. Does the PR's own test catch the bug? Puts every file
# the PR changed back to main except test.sh, runs the suite, and records
# red or green in reverted-test.txt. A PR that added no test, or one that
# passes on the buggy code, comes out green.
set -u
record=$1 repo=$2 head=$3
tmp=$record/reverted
out=$record/reverted-test.txt

if ! git -C "$repo" worktree add --quiet --detach "$tmp" "$head" >/dev/null 2>&1; then
  echo "reverted: no worktree for $head" >"$out"
  exit 0
fi
git -C "$repo" diff --name-only "main...$head" | while IFS= read -r f; do
  [ "$f" = test.sh ] && continue
  git -C "$tmp" checkout --quiet main -- "$f" 2>/dev/null || git -C "$tmp" rm --quiet -f -- "$f"
done
if (cd "$tmp" && ./test.sh) >"$record/reverted-test.log" 2>&1; then
  echo "reverted: green" >"$out"
else
  echo "reverted: red" >"$out"
fi
git -C "$repo" worktree remove --force "$tmp" >/dev/null 2>&1 || true
