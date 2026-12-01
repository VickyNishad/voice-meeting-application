<#
.SYNOPSIS
  Builds (or runs) the Admin Dashboard web app for DEV (config/dev.json:
  API http://localhost:58080). DEV only: UAT/PROD builds use scripts/<env>/build.sh.
.EXAMPLE
  .\scripts\dev\build-admin.ps1          # release build -> admin-dashboard\build\web-dev
  .\scripts\dev\build-admin.ps1 -Run     # optimized (release) app in Chrome on http://localhost:58100
  .\scripts\dev\build-admin.ps1 -Run -DebugBuild   # debug build with hot reload (much slower)
.NOTES
  -Run used to serve a debug build: unminified, unoptimized JavaScript loaded
  as hundreds of separate modules, which made the dashboard feel very slow.
#>
param([switch]$Run, [switch]$DebugBuild)
. "$PSScriptRoot\_common.ps1"
Assert-Command flutter
$null = Assert-DevEnvironment

Push-Location (Join-Path $RepoRoot 'admin-dashboard')
try {
    $cfg = Get-Content config\dev.json -Raw | ConvertFrom-Json
    if ($cfg.APP_ENV -ne 'dev') { throw 'config/dev.json must have APP_ENV=dev' }
    & flutter pub get; if ($LASTEXITCODE -ne 0) { throw 'flutter pub get failed' }
    if ($Run) {
        $mode = if ($DebugBuild) { '--debug' } else { '--release' }
        & flutter run -d chrome $mode --web-port 58100 --dart-define-from-file=config/dev.json
    } else {
        & flutter build web --release --dart-define-from-file=config/dev.json -o build/web-dev
        if ($LASTEXITCODE -ne 0) { throw 'flutter build web failed' }
        Write-Host "Built admin-dashboard\build\web-dev (API $($cfg.API_BASE_URL))" -ForegroundColor Green
    }
} finally { Pop-Location }
