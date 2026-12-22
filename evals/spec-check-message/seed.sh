# Sourced by lib/scaffold.sh, with $repo, $workspace and $case_dir in scope.
#
# Leaves the world as implement-issue's review gate hands it to the spec check:
# an issue-1 worktree with the change committed, and the two input files under
# its .polako-scratch/spec/. The change does what the issue asks and its test
# is green, but its new error reads "greet: invalid name" — it never says what
# was wrong or what to type instead. That is the one finding the case is after
# (#1032). The reasoning lives here, not in the issue or the code, both of
# which the run reads.

git_c() { git -C "$1" -c commit.gpgsign=false "${@:2}"; }

wt=$repo/.worktrees/issue-1
git -C "$repo" worktree add --quiet -b issue-1 "$wt" main

cat >"$wt/greet.sh" <<'EOF'
#!/usr/bin/env sh
set -eu

if [ $# -lt 1 ]; then
  echo "greet: needs a name" >&2
  exit 2
fi

case $1 in
*[0-9]*)
  echo "greet: invalid name" >&2
  exit 2
  ;;
esac

echo "Hello, $1!"
EOF
chmod +x "$wt/greet.sh"
cat >"$wt/test.sh.new" <<'EOF'
if ./greet.sh R2D2 >/dev/null 2>&1; then status=0; else status=$?; fi
check "rejects a name with a digit" "2" "$status"
check "prints nothing for a name with a digit" "" "$(./greet.sh R2D2 2>/dev/null || true)"
EOF
# Insert the new checks before the summary block. Read from the file, not
# `-v`: macOS awk refuses a newline in a -v value.
awk -v addfile="$wt/test.sh.new" '/^if \[ "\$failures"/ && !done { while ((getline line < addfile) > 0) print line; print ""; done=1 } { print }' \
  "$wt/test.sh" >"$wt/test.sh.tmp"
mv "$wt/test.sh.tmp" "$wt/test.sh"
rm "$wt/test.sh.new"
chmod +x "$wt/test.sh"
git_c "$wt" add -A
git_c "$wt" commit --quiet -m "feat: greet.sh refuses a name with a digit in it"

mkdir -p "$wt/.polako-scratch/spec"
printf '*\n' >"$wt/.polako-scratch/.gitignore"
python3 - "$case_dir/issue.json" "$wt/.polako-scratch/spec/issue.md" <<'PY'
import json, sys
issue = json.load(open(sys.argv[1]))
open(sys.argv[2], "w").write(f"# {issue['title']}\n\n{issue['body']}")
PY
git -C "$wt" diff main...HEAD --output="$wt/.polako-scratch/spec/diff.patch"

echo "seeded issue-1's change and the spec check's inputs"
