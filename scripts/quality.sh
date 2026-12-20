#!/usr/bin/env bash
# Print how often merged PRs needed fixing, what each fix repaired, and the
# files whose PRs were most often fixes. Reads git only — see scripts/quality/.
#
# Not part of check.sh and not in CI: it gates on nothing.
set -euo pipefail
cd "$(dirname "$0")/.."

exec go run ./scripts/quality "$@"
