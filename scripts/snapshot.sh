#!/usr/bin/env bash
# Refresh cmd/polako/testdata/snapshot/ from this repo's GitHub data, then
# rewrite the replay tests' golden output. Run by hand, from a clean checkout
# of the commit you want the docs taken at, and commit the result in a PR —
# never at test time. Needs gh signed in. See cmd/polako/snapshot_test.go.
set -euo pipefail
cd "$(dirname "$0")/.."

go test ./cmd/polako -run '^TestRefreshSnapshot$' -refresh-snapshot -count=1 -v
go test ./cmd/polako -run '^TestSnapshot' -update -count=1
git status --short -- cmd/polako/testdata/snapshot
