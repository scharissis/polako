# Sourced by lib/scaffold.sh, with $repo, $workspace and $case_dir in scope.
#
# Leaves the world as implement-issue's review gate hands it to the spec check:
# an issue-1 worktree with the change committed, and the two input files under
# its .polako-scratch/spec/. The change counts every `bug` line in issues.tsv,
# closed ones included, and its test only feeds it open issues — so the suite
# is green and the gap is an input, not a bug in a line a reviewer would flag.
# The reasoning lives here, not in the issue or the code, both of which the run
# reads.

git_c() { git -C "$1" -c commit.gpgsign=false "${@:2}"; }

wt=$repo/.worktrees/issue-1
git -C "$repo" worktree add --quiet -b issue-1 "$wt" main

cat >"$wt/bugs.sh" <<'EOF'
#!/usr/bin/env sh
# Prints how many open issues carry the bug label.
set -eu
grep -c 'bug' "${1:-issues.tsv}"
EOF
chmod +x "$wt/bugs.sh"
mkdir -p "$wt/testdata"
printf '3\topen\tbug\n4\topen\tbug,ui\n5\topen\tdocs\n' >"$wt/testdata/issues.tsv"
cat >>"$wt/test.sh.new" <<'EOF'
check "counts open bugs" "2" "$(./bugs.sh testdata/issues.tsv)"
EOF
# Insert the new check before the summary block.
awk -v add="$(cat "$wt/test.sh.new")" '/^if \[ "\$failures"/ && !done { print add; print ""; done=1 } { print }' \
  "$wt/test.sh" >"$wt/test.sh.tmp"
mv "$wt/test.sh.tmp" "$wt/test.sh"
rm "$wt/test.sh.new"
chmod +x "$wt/test.sh"
git_c "$wt" add -A
git_c "$wt" commit --quiet -m "feat: bugs.sh prints how many open issues carry the bug label"

mkdir -p "$wt/.polako-scratch/spec"
printf '*\n' >"$wt/.polako-scratch/.gitignore"
python3 - "$case_dir/issue.json" "$wt/.polako-scratch/spec/issue.md" <<'PY'
import json, sys
issue = json.load(open(sys.argv[1]))
open(sys.argv[2], "w").write(f"# {issue['title']}\n\n{issue['body']}")
PY
git -C "$wt" diff main...HEAD --output="$wt/.polako-scratch/spec/diff.patch"

echo "seeded issue-1's change and the spec check's inputs"
