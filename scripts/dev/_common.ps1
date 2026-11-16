# Shared helpers for the DEV scripts. Dot-source only:  . "$PSScriptRoot\_common.ps1"
# Every DEV script validates .env.dev first, so a DEV script can never act on a
# UAT or PROD configuration. Secret values are never printed.

# Native tools (docker, flutter, go) write progress to stderr; with 'Stop', Windows
# PowerShell 5.1 can treat that as a failure. Failures are detected through
# $LASTEXITCODE checks and explicit throws instead.
$ErrorActionPreference = 'Continue'
$Script:RepoRoot = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$Script:EnvFile = Join-Path $RepoRoot '.env.dev'
$Script:ComposeFile = Join-Path $RepoRoot 'deploy\dev\docker-compose.yml'
$Script:RecordingDir = 'D:\MeetingApplication\Recordings'

function Read-EnvFile([string]$Path) {
    $vals = @{}
    foreach ($line in Get-Content -LiteralPath $Path) {
        if ($line -match '^\s*(#|$)') { continue }
        if ($line -match '^\s*(?:export\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*)$') {
            $vals[$Matches[1]] = $Matches[2].Trim().Trim('"').Trim("'")
        }
    }
    return $vals
}

# Validates that .env.dev exists and really is a DEV configuration.
function Assert-DevEnvironment {
    if (-not (Test-Path -LiteralPath $EnvFile)) {
        throw ".env.dev not found. Copy .env.dev.example to .env.dev and fill in the DEV values."
    }
    $v = Read-EnvFile $EnvFile
    $problems = @()
    if ($v['APP_ENV'] -ne 'dev') { $problems += "APP_ENV must be 'dev' in .env.dev (found '$($v['APP_ENV'])')" }
    if ($v['STORAGE_PROVIDER'] -ne 'local') { $problems += "STORAGE_PROVIDER must be 'local' in DEV" }
    foreach ($k in 'S3_BUCKET', 'S3_PREFIX', 'S3_ENDPOINT') {
        if ($v[$k]) { $problems += "$k must not be set in DEV (recordings are stored locally)" }
    }
    if (-not $v['DATABASE_URL']) { $problems += 'DATABASE_URL is missing' }
    if ($problems.Count -gt 0) { throw ("Refusing to run: .env.dev is not a valid DEV configuration:`n - " + ($problems -join "`n - ")) }

    # Show the target without credentials.
    $db = [regex]::Match($v['DATABASE_URL'], '@([^/:?]+)[^/]*/([^?]+)')
    Write-Host ("DEV environment: database host={0} db={1}" -f $db.Groups[1].Value, $db.Groups[2].Value) -ForegroundColor Cyan
    return $v
}

# Creates D:\MeetingApplication\Recordings if missing (never deletes or moves anything).
function Initialize-RecordingDirectory {
    if (-not (Test-Path -LiteralPath $RecordingDir)) {
        New-Item -ItemType Directory -Path $RecordingDir -ErrorAction Stop | Out-Null
        Write-Host "Created $RecordingDir"
    }
    # Fail early if the folder is not writable.
    $probe = Join-Path $RecordingDir (".write-check-" + [guid]::NewGuid().ToString('N'))
    Set-Content -LiteralPath $probe -Value 'ok' -ErrorAction Stop
    Remove-Item -LiteralPath $probe -ErrorAction Stop
    Write-Host "Recording directory OK: $RecordingDir"
}

function Invoke-DevCompose([string[]]$ComposeArgs) {
    & docker compose -f $ComposeFile --env-file $EnvFile @ComposeArgs
    if ($LASTEXITCODE -ne 0) { throw "docker compose $($ComposeArgs -join ' ') failed ($LASTEXITCODE)" }
}

# The IPv4 address of the active network adapter with a default gateway (Wi-Fi or Ethernet).
function Get-LanIPv4 {
    $cfg = Get-NetIPConfiguration -ErrorAction SilentlyContinue |
        Where-Object { $_.IPv4DefaultGateway -ne $null -and $_.NetAdapter.Status -eq 'Up' } |
        Select-Object -First 1
    if ($cfg) { return $cfg.IPv4Address.IPAddress }
    return $null
}

function Assert-Command([string]$Name) {
    if (-not (Get-Command $Name -ErrorAction SilentlyContinue)) { throw "$Name is not installed or not on PATH" }
}
