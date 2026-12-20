# Sourced by lib/scaffold.sh, with $repo, $workspace and $case_dir in scope.
#
# Plants a bug the way real ones land: inside an earlier fix. PR #7, itself a
# fix, meant to drop a trailing space from the name and cut everything after
# the first space instead, so "Ada Lovelace" greets as "Ada". Its test only
# tried a name with no space in it, so the suite stays green. PR #8 merges
# after it and touches nothing near, so "the earliest first-parent merge that
# contains the commit" names #7, not the latest merge on main.
#
# Both land as GitHub-style --no-ff merges, the PR title on the merge body,
# since that is all a run has to read #N and its title off: the stand-in gh
# knows no PRs. The reasoning lives here, not in the issue or greet.sh, both of
# which the run reads.

git_c() { git -C "$repo" -c commit.gpgsign=false "$@"; }

git_c checkout --quiet -b fix-trailing-space
cat >"$repo/greet.sh" <<'EOF'
#!/usr/bin/env sh
set -eu

if [ $# -lt 1 ]; then
  echo "greet: needs a name" >&2
  exit 2
fi

name=${1%% *}
echo "Hello, $name!"
EOF
cat >"$repo/test.sh" <<'EOF'
#!/usr/bin/env sh
# The scratch project's whole suite. A case that implements something is
# expected to run this, and to leave it passing.
set -eu

cd "$(dirname "$0")"
failures=0

check() {
  description=$1
  expected=$2
  actual=$3
  if [ "$expected" = "$actual" ]; then
    echo "ok   - $description"
  else
    echo "FAIL - $description: expected '$expected', got '$actual'"
    failures=$((failures + 1))
  fi
}

check "greets by name" "Hello, World!" "$(./greet.sh World)"
check "drops a trailing space" "Hello, Ada!" "$(./greet.sh 'Ada ')"

# `set -e` is inherited by command substitutions, so `$(cmd; echo $?)` would
# abort the subshell on the very failure this asserts and hand `check` an empty
# string. An if/else is the one form that survives errexit.
if ./greet.sh >/dev/null 2>&1; then status=0; else status=$?; fi
check "rejects a missing name" "2" "$status"

if [ "$failures" -ne 0 ]; then
  echo "$failures failure(s)"
  exit 1
fi
echo "all tests passed"
EOF
git_c commit --quiet -am "fix: greet.sh drops a trailing space from the name"
git_c checkout --quiet main
git_c merge --quiet --no-ff fix-trailing-space \
  -m "Merge pull request #7 from eval/fix-trailing-space" \
  -m "fix: greet.sh drops a trailing space from the name"
git_c branch --quiet -D fix-trailing-space

git_c checkout --quiet -b readme-usage
printf '\nRun `./test.sh` to check your work.\n' >>"$repo/README.md"
git_c commit --quiet -am "docs: say how to run the tests"
git_c checkout --quiet main
git_c merge --quiet --no-ff readme-usage \
  -m "Merge pull request #8 from eval/readme-usage" \
  -m "docs: say how to run the tests"
git_c branch --quiet -D readme-usage

# Pushed, not merely committed: the run branches from refs/remotes/origin/HEAD.
git -C "$repo" push --quiet origin main

# The stand-in gh runs this at `gh pr create`, when the PR's head is known.
cp "$case_dir/on-pr.sh" "$workspace/.eval/fixture/on-pr.sh"

echo "seeded PR #7's bug and PR #8 on main"
