param(
    [string]$SignalingUrl = "ws://127.0.0.1:8443/ws",
    [switch]$AutoStart
)

$installDir = Join-Path $env:LOCALAPPDATA "PocketPC"
New-Item -ItemType Directory -Force -Path $installDir | Out-Null

$srcExe = Join-Path $PSScriptRoot "pocketpc-agent.exe"
if (-not (Test-Path $srcExe)) {
    Write-Error "pocketpc-agent.exe not found. Build it first with: go build -o pocketpc-agent.exe ./cmd/pocketpc-agent"
    exit 1
}

$dstExe = Join-Path $installDir "pocketpc-agent.exe"
Copy-Item -Force $srcExe $dstExe
Write-Host "Installed PocketPC Agent to $dstExe"

if ($AutoStart) {
    $runKey = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Run"
    $cmd = "`"$dstExe`" --signaling `"$SignalingUrl`""
    Set-ItemProperty -Path $runKey -Name "PocketPCAgent" -Value $cmd
    Write-Host "Enabled user-level startup entry (HKCU\...\Run\PocketPCAgent)."
} else {
    Write-Host "AutoStart not enabled. Re-run with -AutoStart if desired."
}
