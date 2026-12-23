#!/usr/bin/env bash
# Print how often merged PRs needed fixing, what each fix repaired, the files
# whose PRs were most often fixes, and how much there is to read by month.
# Reads git only — see scripts/quality/.
#
# Not part of check.sh and not in CI: it gates on nothing.
set -euo pipefail
cd "$(dirname "$0")/.."

exec go run ./scripts/quality "$@"
