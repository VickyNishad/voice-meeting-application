<#
.SYNOPSIS
  Verifies and builds the backend for DEV: gofmt, go vet, unit tests, a
  configuration check against .env.dev, and the Docker image.
.EXAMPLE
  .\scripts\dev\build-backend.ps1
  .\scripts\dev\build-backend.ps1 -SkipTests
#>
param([switch]$SkipTests)
. "$PSScriptRoot\_common.ps1"
Assert-Command go
Assert-Command docker
$null = Assert-DevEnvironment

Push-Location (Join-Path $RepoRoot 'backend')
try {
    $unformatted = & gofmt -l .
    if ($unformatted) { throw "gofmt: unformatted files:`n$unformatted" }
    & go vet ./...; if ($LASTEXITCODE -ne 0) { throw 'go vet failed' }
    if (-not $SkipTests) { & go test ./...; if ($LASTEXITCODE -ne 0) { throw 'go test failed' } }
    & go build ./...; if ($LASTEXITCODE -ne 0) { throw 'go build failed' }
    & go run ./cmd/api --env-file ../.env.dev --check-config; if ($LASTEXITCODE -ne 0) { throw '.env.dev failed validation' }
} finally { Pop-Location }

Invoke-DevCompose @('--profile', 'app', 'build', 'backend')
Write-Host 'Backend built (image voicemeeting-backend:dev).' -ForegroundColor Green
