param([switch]$RemoveData)

$runKey = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Run"
if (Get-ItemProperty -Path $runKey -Name "PocketPCAgent" -ErrorAction SilentlyContinue) {
    Remove-ItemProperty -Path $runKey -Name "PocketPCAgent"
    Write-Host "Removed PocketPCAgent startup entry."
}

Get-Process -Name "pocketpc-agent" -ErrorAction SilentlyContinue | Stop-Process -Force

$installDir = Join-Path $env:LOCALAPPDATA "PocketPC"
if (Test-Path $installDir) {
    Remove-Item -Recurse -Force $installDir
    Write-Host "Removed $installDir"
}

if ($RemoveData) {
    $dataDir = Join-Path $env:APPDATA "PocketPC"
    if (Test-Path $dataDir) {
        Remove-Item -Recurse -Force $dataDir
        Write-Host "Removed $dataDir"
    }
}
Write-Host "PocketPC Agent uninstalled."
