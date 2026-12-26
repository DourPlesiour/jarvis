# Builds Jarvis.exe and Jarvis_Setup.exe on Windows.
# Requirements: Go 1.24+ (https://go.dev/dl/) and Inno Setup 6 (https://jrsoftware.org/isdl.php).
# Usage (PowerShell, in this folder):   .\build.ps1            or   .\build.ps1 -Version 1.1.1
param([string]$Version = "1.1.0")
$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot
New-Item -ItemType Directory -Force -Path build\out | Out-Null

Write-Host "==> Running tests"
go test ./...

Write-Host "==> Building build\out\Jarvis.exe"
$env:GOOS = "windows"; $env:GOARCH = "amd64"; $env:CGO_ENABLED = "0"
go build -mod=vendor -trimpath -ldflags "-s -w -H windowsgui -X jarvis/internal/config.Version=$Version" -o build\out\Jarvis.exe .\cmd\jarvis

Write-Host "==> Building the update package and build\out\Jarvis-Update-$Version.exe"
Remove-Item Env:GOOS, Env:GOARCH -ErrorAction SilentlyContinue
go run .\cmd\build-update -exe build\out\Jarvis.exe -version $Version
$env:GOOS = "windows"; $env:GOARCH = "amd64"
go build -mod=vendor -trimpath -ldflags "-s -w" -o "build\out\Jarvis-Update-$Version.exe" .\cmd\jarvis-update
Remove-Item cmd\jarvis-update\payload\update.zip -ErrorAction SilentlyContinue

$iscc = @("${env:ProgramFiles(x86)}\Inno Setup 6\ISCC.exe", "$env:ProgramFiles\Inno Setup 6\ISCC.exe", "$env:LOCALAPPDATA\Programs\Inno Setup 6\ISCC.exe") | Where-Object { Test-Path $_ } | Select-Object -First 1
if ($iscc) {
  Write-Host "==> Building installer"
  & $iscc /Qp "/DAppVersion=$Version" installer\jarvis.iss
  Write-Host "Installer: build\out\Jarvis_Setup.exe"
} else {
  Write-Warning "Inno Setup 6 not found - only Jarvis.exe was built."
}
