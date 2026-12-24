#!/usr/bin/env bash
# Builds dist/TempMonitor-Mac.zip and dist/TempMonitor-Windows.zip on Linux or macOS.
# Needs Go, zip and rcodesign (https://github.com/indygreg/apple-platform-rs).
set -euo pipefail
cd "$(dirname "$0")"
export GOTOOLCHAIN=go1.24.11 # the last Go line that supports macOS 11
export CGO_ENABLED=0
rm -rf build dist && mkdir -p build dist
go run ./tools/genicon build

cp packaging/winres.json build/
(cd build && go run github.com/tc-hib/go-winres@v0.3.3 make --in winres.json --arch amd64 --out ../rsrc)

GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-H windowsgui" -o "build/Temp Monitor.exe" . &
GOOS=darwin GOARCH=arm64 go build -trimpath -o build/mac-arm64 . &
GOOS=darwin GOARCH=amd64 go build -trimpath -o build/mac-amd64 . &
wait %1 && wait %2 && wait %3
rm rsrc_windows_amd64.syso

app="build/Temp Monitor.app/Contents"
mkdir -p "$app/MacOS" "$app/Resources"
cp packaging/Info.plist "$app/"
cp build/icon.icns "$app/Resources/"
rcodesign macho-universal-create -o "$app/MacOS/TempMonitor" build/mac-arm64 build/mac-amd64
chmod +x "$app/MacOS/TempMonitor"
rcodesign sign "build/Temp Monitor.app" # ad-hoc: there is no Apple developer certificate

(cd build && zip -qry ../dist/TempMonitor-Mac.zip "Temp Monitor.app" && zip -q ../dist/TempMonitor-Windows.zip "Temp Monitor.exe")
ls -l dist
