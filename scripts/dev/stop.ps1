<#
.SYNOPSIS
  Stops the DEV containers. Containers, volumes, the DEV database and
  D:\MeetingApplication\Recordings are kept (this never runs `down -v`).
#>
. "$PSScriptRoot\_common.ps1"
Assert-Command docker
$null = Assert-DevEnvironment
Invoke-DevCompose @('--profile', 'app', '--profile', 'recording', 'stop')
Write-Host 'DEV containers stopped (data kept).' -ForegroundColor Green
