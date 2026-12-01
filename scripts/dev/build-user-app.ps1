<#
.SYNOPSIS
  Builds (or runs) the User App for DEV.
    -Target web          config/dev.json                   -> user-app\build\web-dev
    -Target apk          config/dev-android-emulator.json  -> APK for the Android emulator
    -Target apk-device   config/dev-device.local.json      -> APK for a phone on the LAN
                         (copy dev-android-emulator.json to dev-device.local.json, set the PC's LAN IP)
  DEV only: UAT/PROD builds use scripts/<env>/build.sh. The APK is never installed automatically.

  Builds are optimized by default: web -Run serves a release build and the APK
  is a profile build (compiled ahead of time, release speed). Debug builds
  (-DebugBuild) are much slower and only meant for hot reload / debugging.
.EXAMPLE
  .\scripts\dev\build-user-app.ps1 -Target apk
  .\scripts\dev\build-user-app.ps1 -Target web -Run      # http://localhost:58200
  .\scripts\dev\build-user-app.ps1 -Target apk -DebugBuild
#>
param([ValidateSet('web', 'apk', 'apk-device')][string]$Target = 'web', [switch]$Run, [switch]$DebugBuild)
. "$PSScriptRoot\_common.ps1"
Assert-Command flutter
$null = Assert-DevEnvironment

$configFile = switch ($Target) {
    'web' { 'config/dev.json' }
    'apk' { 'config/dev-android-emulator.json' }
    'apk-device' { 'config/dev-device.local.json' }
}
Push-Location (Join-Path $RepoRoot 'user-app')
try {
    if (-not (Test-Path $configFile)) { throw "$configFile not found (see user-app/config/README.md)" }
    $cfg = Get-Content $configFile -Raw | ConvertFrom-Json
    if ($cfg.APP_ENV -ne 'dev') { throw "$configFile must have APP_ENV=dev" }
    & flutter pub get; if ($LASTEXITCODE -ne 0) { throw 'flutter pub get failed' }
    if ($Target -eq 'web') {
        $mode = if ($DebugBuild) { '--debug' } else { '--release' }
        if ($Run) { & flutter run -d chrome $mode --web-port 58200 "--dart-define-from-file=$configFile"; return }
        & flutter build web --release "--dart-define-from-file=$configFile" -o build/web-dev
        if ($LASTEXITCODE -ne 0) { throw 'flutter build web failed' }
        Write-Host "Built user-app\build\web-dev (API $($cfg.API_BASE_URL))" -ForegroundColor Green
    } else {
        $mode = if ($DebugBuild) { 'debug' } else { 'profile' }
        & flutter build apk "--$mode" "--dart-define-from-file=$configFile"
        if ($LASTEXITCODE -ne 0) { throw 'flutter build apk failed' }
        Write-Host "Built user-app\build\app\outputs\flutter-apk\app-$mode.apk (API $($cfg.API_BASE_URL)); not installed." -ForegroundColor Green
    }
} finally { Pop-Location }
