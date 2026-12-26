#!/usr/bin/env bash
# Builds Jarvis.exe (and the installer, if Inno Setup is available) from Linux or macOS.
# Requirements: Go 1.24+. Optional: Wine + Inno Setup 6 ISCC.exe for the installer.
set -euo pipefail
cd "$(dirname "$0")"
VERSION="${VERSION:-5.0.0}"
OUT=build/out
mkdir -p "$OUT"

echo "==> Running tests"
go test ./...

echo "==> Building $OUT/Jarvis.exe (Windows x64, self-contained)"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -mod=vendor -trimpath \
  -ldflags "-s -w -H windowsgui -X jarvis/internal/config.Version=$VERSION" \
  -o "$OUT/Jarvis.exe" ./cmd/jarvis

echo "==> Building the update package and $OUT/Jarvis-Update-$VERSION.exe"
go run ./cmd/build-update -exe "$OUT/Jarvis.exe" -version "$VERSION"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -mod=vendor -trimpath -ldflags "-s -w" \
  -o "$OUT/Jarvis-Update-$VERSION.exe" ./cmd/jarvis-update
rm -f cmd/jarvis-update/payload/update.zip

ISCC="${ISCC:-}"
if [[ -n "$ISCC" ]]; then
  echo "==> Building installer with Inno Setup"
  WINEDEBUG=-all wine "$ISCC" /Qp "/DAppVersion=$VERSION" installer/jarvis.iss
  echo "Installer: $OUT/Jarvis_Setup.exe"
else
  echo "Set ISCC=/path/to/ISCC.exe (run through Wine) to also build Jarvis_Setup.exe"
fi
