#!/usr/bin/env bash
# Rebuild Linux (and Windows if mingw is installed) executables into dist-go/.
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p dist-go
rm -f dist-go/DealWatcher-linux.upx dist-go/DealWatcher-windows.upx.exe

SYSO=cmd/dealwatcher/icon.syso
trap 'rm -f "$SYSO"' EXIT

echo "Building Linux..."
CGO_ENABLED=1 go build -ldflags="-s -w" -o dist-go/DealWatcher-linux ./cmd/dealwatcher

if command -v x86_64-w64-mingw32-gcc >/dev/null 2>&1; then
  echo "Building Windows..."
  x86_64-w64-mingw32-windres -i assets/icon.rc -o "$SYSO" -O coff
  CGO_ENABLED=1 GOOS=windows GOARCH=amd64 CC=x86_64-w64-mingw32-gcc \
    go build -ldflags="-s -w -H=windowsgui" -o dist-go/DealWatcher-windows.exe ./cmd/dealwatcher
else
  echo "Skipping Windows (install gcc-mingw-w64-x86-64 to enable)."
fi

if command -v upx >/dev/null 2>&1; then
  echo "Compressing with UPX..."
  upx --best -o dist-go/DealWatcher-linux.upx dist-go/DealWatcher-linux
  if [ -f dist-go/DealWatcher-windows.exe ]; then
    upx --best -o dist-go/DealWatcher-windows.upx.exe dist-go/DealWatcher-windows.exe
  fi
else
  echo "Skipping UPX compression (install upx to get under 20 MB)."
fi

stat -c '%n  %s bytes' dist-go/*
