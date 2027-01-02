#!/usr/bin/env bash
# Builds the Windows setup file and the Mac app from Linux or macOS.
# Requirements: Go 1.24+. Optional: Wine + Inno Setup 6 ISCC.exe for the installer.
set -euo pipefail
cd "$(dirname "$0")"
VERSION="${VERSION:-6.0.0}"
OUT=build/out
mkdir -p "$OUT"

echo "==> Running tests"
go test ./...

echo "==> Building $OUT/Jarvis.exe (Windows x64, self-contained)"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -mod=vendor -trimpath \
  -ldflags "-s -w -H windowsgui -X jarvis/internal/config.Version=$VERSION" \
  -o "$OUT/Jarvis.exe" ./cmd/jarvis

SETUP="$OUT/Jarvis-$VERSION-Windows-Setup.exe"
echo "==> Building $SETUP"
go run ./cmd/build-update -exe "$OUT/Jarvis.exe" -version "$VERSION"
if [[ -n "${ISCC:-}" ]]; then
  WINEDEBUG=-all wine "$ISCC" /Qp "/DAppVersion=$VERSION" installer/jarvis.iss
else
  echo "Set ISCC=/path/to/ISCC.exe (run through Wine), or this setup file can only update, not install for the first time"
fi
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -mod=vendor -trimpath -ldflags "-s -w -H windowsgui" -o "$SETUP" ./cmd/jarvis-setup
rm -f cmd/jarvis-setup/payload/update.zip cmd/jarvis-setup/payload/core.exe

echo "==> Building the Mac version"
go run ./cmd/build-mac -version "$VERSION" -out "$OUT/Jarvis-$VERSION-Mac.zip"
