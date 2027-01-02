#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"

echo "[1/4] Running Go unit and integration tests..."
go test -v ./...

echo "[2/4] Cross-compiling DataAnalyticsAI.exe for Windows x64..."
mkdir -p staging/workspace staging/models staging/outputs ../dist
cp -f embed_data/*.csv staging/workspace/
cp -f python_runner.py staging/runtime/python_runner.py
cp -f utility_analytics.py staging/runtime/utility_analytics.py
GOOS=windows GOARCH=amd64 go build -ldflags="-H windowsgui -s -w" -o staging/DataAnalyticsAI.exe .
file staging/DataAnalyticsAI.exe

echo "[3/4] Creating portable Windows ZIP archive..."
rm -f ../dist/DataAnalyticsAI-Windows-x64.zip
(cd staging && zip -qr ../../dist/DataAnalyticsAI-Windows-x64.zip DataAnalyticsAI.exe engine runtime workspace models outputs)
ls -lh ../dist/DataAnalyticsAI-Windows-x64.zip

echo "[4/4] Building NSIS Windows Setup installer..."
rm -f ../dist/DataAnalyticsAI-Windows-Setup.exe
makensis installer.nsi
file ../dist/DataAnalyticsAI-Windows-Setup.exe
ls -lh ../dist/DataAnalyticsAI-Windows-Setup.exe
