param(
  [Parameter(Mandatory=$true)][string]$Server,
  [Parameter(Mandatory=$true)][string]$Token,
  [string]$Name = $env:COMPUTERNAME
)

$ErrorActionPreference = 'Stop'
$ServerUrl = $Server.TrimEnd('/')
$InstallDir = Join-Path $env:LOCALAPPDATA 'Fleet'
New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null

$BinPath = Join-Path $InstallDir 'fleet-agent.exe'
$DlUrl = "$ServerUrl/downloads/fleet-agent-windows-amd64.exe"
Write-Host "Downloading fleet-agent from $DlUrl..."
Invoke-WebRequest -Uri $DlUrl -OutFile $BinPath

$Runner = Join-Path $InstallDir 'start-agent.cmd'
@"
@echo off
set FLEET_SERVER=$ServerUrl
set FLEET_TOKEN=$Token
set FLEET_NODE_NAME=$Name
"$BinPath"
"@ | Set-Content -Path $Runner -Encoding ASCII

$Action = New-ScheduledTaskAction -Execute $Runner
$Trigger = New-ScheduledTaskTrigger -AtLogOn
Register-ScheduledTask -TaskName 'FleetAgent' -Action $Action -Trigger $Trigger -Force | Out-Null
Start-ScheduledTask -TaskName 'FleetAgent'
Write-Host "Installed and started FleetAgent scheduled task ($BinPath)."
