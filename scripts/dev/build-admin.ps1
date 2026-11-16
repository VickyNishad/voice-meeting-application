<#
.SYNOPSIS
  Builds (or runs) the Admin Dashboard web app for DEV (config/dev.json:
  API http://localhost:58080). DEV only: UAT/PROD builds use scripts/<env>/build.sh.
.EXAMPLE
  .\scripts\dev\build-admin.ps1          # release build -> admin-dashboard\build\web-dev
  .\scripts\dev\build-admin.ps1 -Run     # flutter run in Chrome on http://localhost:58100
#>
param([switch]$Run)
. "$PSScriptRoot\_common.ps1"
Assert-Command flutter
$null = Assert-DevEnvironment

Push-Location (Join-Path $RepoRoot 'admin-dashboard')
try {
    $cfg = Get-Content config\dev.json -Raw | ConvertFrom-Json
    if ($cfg.APP_ENV -ne 'dev') { throw 'config/dev.json must have APP_ENV=dev' }
    & flutter pub get; if ($LASTEXITCODE -ne 0) { throw 'flutter pub get failed' }
    if ($Run) {
        & flutter run -d chrome --web-port 58100 --dart-define-from-file=config/dev.json
    } else {
        & flutter build web --release --dart-define-from-file=config/dev.json -o build/web-dev
        if ($LASTEXITCODE -ne 0) { throw 'flutter build web failed' }
        Write-Host "Built admin-dashboard\build\web-dev (API $($cfg.API_BASE_URL))" -ForegroundColor Green
    }
} finally { Pop-Location }
