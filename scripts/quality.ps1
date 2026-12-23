# Print how often merged PRs needed fixing, what each fix repaired, the files
# whose PRs were most often fixes, and how much there is to read by month.
# Reads git only — see scripts/quality/.
#
# Not part of check.ps1 and not in CI: it gates on nothing.
$ErrorActionPreference = 'Stop'
Set-Location (Join-Path $PSScriptRoot '..')

go run ./scripts/quality @args
exit $LASTEXITCODE
