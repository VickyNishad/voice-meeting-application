<#
.SYNOPSIS
  Runs database migrations against the DEV cloud database only.
  Default command is `version` (read-only). Changing commands must be named explicitly.
.EXAMPLE
  .\scripts\dev\migrate.ps1                  # show target and version
  .\scripts\dev\migrate.ps1 up               # apply pending migrations to DEV
  .\scripts\dev\migrate.ps1 down -steps 1    # roll back one migration (DEV only)
#>
param([Parameter(ValueFromRemainingArguments = $true)][string[]]$Command = @('version'))
. "$PSScriptRoot\_common.ps1"
Assert-Command go
$null = Assert-DevEnvironment
Push-Location (Join-Path $RepoRoot 'backend')
try {
    & go run ./cmd/migrate --env dev --env-file ../.env.dev @Command
    if ($LASTEXITCODE -ne 0) { throw 'migrate failed' }
} finally { Pop-Location }
