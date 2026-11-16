<#
.SYNOPSIS
  Starts the DEV stack: Redis + LiveKit in Docker, and the backend in Docker
  (default) or natively on Windows (-Native).

.EXAMPLE
  .\scripts\dev\start.ps1                # Redis, LiveKit, backend container on http://localhost:58080
  .\scripts\dev\start.ps1 -Native        # Redis, LiveKit in Docker; backend via `go run` on this PC
  .\scripts\dev\start.ps1 -Recording     # additionally LiveKit Egress (recording pipeline, heavy)

  DEV recordings are stored in D:\MeetingApplication\Recordings in both modes
  (Docker: bind mount to /app/data/recordings). Nothing is ever deleted.
#>
param([switch]$Native, [switch]$Recording)
. "$PSScriptRoot\_common.ps1"

Assert-Command docker
$null = Assert-DevEnvironment
Initialize-RecordingDirectory

$profiles = @()
if (-not $Native) { $profiles += '--profile', 'app' }
if ($Recording) { $profiles += '--profile', 'recording' }

# LiveKit must advertise this PC's CURRENT LAN address in its ICE candidates.
# A stale address (e.g. after joining another Wi-Fi) makes every client stay at
# "not connected", so it is detected on every start (the shell value overrides
# LIVEKIT_NODE_IP in .env.dev) and LiveKit is recreated when it changed.
$lanIp = Get-LanIPv4
if ($lanIp) {
    $env:LIVEKIT_NODE_IP = $lanIp
    Write-Host "LiveKit media address: $lanIp (this PC's current LAN IP)"
} else {
    Write-Warning 'Could not detect a LAN IP; using LIVEKIT_NODE_IP from .env.dev.'
}

Write-Host 'Starting DEV containers...' -ForegroundColor Cyan
Invoke-DevCompose ($profiles + @('up', '-d', '--build'))

if ($Native) {
    Assert-Command go
    Write-Host 'Starting the backend natively (Ctrl+C to stop)...' -ForegroundColor Cyan
    # Native runs use the Windows recording path directly.
    $env:LOCAL_RECORDING_PATH = $RecordingDir
    Push-Location (Join-Path $RepoRoot 'backend')
    try { & go run ./cmd/api --env-file ../.env.dev } finally { Pop-Location }
    return
}

Write-Host 'Waiting for the backend to become healthy...'
for ($i = 0; $i -lt 40; $i++) {
    $state = (& docker inspect -f '{{.State.Health.Status}}' voicemeeting-backend-1 2>$null)
    if ($state -eq 'healthy') { break }
    Start-Sleep -Seconds 3
}
if ($state -ne 'healthy') { throw "Backend did not become healthy (state: $state). See: docker compose -f deploy/dev/docker-compose.yml --env-file .env.dev logs backend" }
Write-Host 'DEV is running:' -ForegroundColor Green
Write-Host '  Backend API      http://localhost:58080  (health: /readyz)'
Write-Host '  Recordings       D:\MeetingApplication\Recordings'
Write-Host '  Admin Dashboard  .\scripts\dev\build-admin.ps1 -Run    (http://localhost:58100)'
Write-Host '  User App (web)   .\scripts\dev\build-user-app.ps1 -Target web -Run  (http://localhost:58200)'
