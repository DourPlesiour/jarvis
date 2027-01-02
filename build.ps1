# Builds the Windows setup file and the Mac app on Windows.
# Requirements: Go 1.24+ (https://go.dev/dl/) and Inno Setup 6 (https://jrsoftware.org/isdl.php).
# Usage (PowerShell, in this folder):   .\build.ps1            or   .\build.ps1 -Version 6.0.0
param([string]$Version = "6.0.0")
$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot
New-Item -ItemType Directory -Force -Path build\out | Out-Null

Write-Host "==> Running tests"
go test ./...

Write-Host "==> Building build\out\Jarvis.exe"
$env:GOOS = "windows"; $env:GOARCH = "amd64"; $env:CGO_ENABLED = "0"
go build -mod=vendor -trimpath -ldflags "-s -w -H windowsgui -X jarvis/internal/config.Version=$Version" -o build\out\Jarvis.exe .\cmd\jarvis

$setup = "build\out\Jarvis-$Version-Windows-Setup.exe"
Write-Host "==> Building $setup"
Remove-Item Env:GOOS, Env:GOARCH -ErrorAction SilentlyContinue
go run .\cmd\build-update -exe build\out\Jarvis.exe -version $Version
$iscc = @("$env:ISCC", "${env:ProgramFiles(x86)}\Inno Setup 6\ISCC.exe", "$env:ProgramFiles\Inno Setup 6\ISCC.exe", "$env:LOCALAPPDATA\Programs\Inno Setup 6\ISCC.exe") | Where-Object { $_ -and (Test-Path $_) } | Select-Object -First 1
if ($iscc) { & $iscc /Qp "/DAppVersion=$Version" installer\jarvis.iss }
else { Write-Warning "Inno Setup 6 not found - this setup file can update Jarvis, but not install it for the first time." }
$env:GOOS = "windows"; $env:GOARCH = "amd64"
go build -mod=vendor -trimpath -ldflags "-s -w -H windowsgui" -o $setup .\cmd\jarvis-setup
Remove-Item cmd\jarvis-setup\payload\update.zip, cmd\jarvis-setup\payload\core.exe -ErrorAction SilentlyContinue

Write-Host "==> Building the Mac version"
Remove-Item Env:GOOS, Env:GOARCH -ErrorAction SilentlyContinue
go run .\cmd\build-mac -version $Version -out "build\out\Jarvis-$Version-Mac.zip"
Write-Host "Done: $setup and build\out\Jarvis-$Version-Mac.zip"
