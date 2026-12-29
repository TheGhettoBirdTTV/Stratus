#!/bin/bash
# Puts the programs the desktop app needs into desktop/bin.  Usage: desktop-parts.sh mac-arm64|mac-x64|win-x64|linux-x64|linux-arm64
set -e
cd "$(dirname "$0")/.."
OUT="desktop/bin/$1" EXE=
case "$1" in
  mac-arm64) TOR=macos-aarch64 OS=darwin ARCH=arm64 SWIFT=arm64 ;;
  mac-x64) TOR=macos-x86_64 OS=darwin ARCH=amd64 SWIFT=x86_64 ;;
  win-x64) TOR=windows-x86_64 OS=windows ARCH=amd64 EXE=.exe ;;
  linux-x64) TOR=linux-x86_64 OS=linux ARCH=amd64 ;;
  linux-arm64) TOR=linux-aarch64 OS=linux ARCH=arm64 ;;
  *) echo "mac-arm64, mac-x64, win-x64, linux-x64 or linux-arm64?"; exit 1 ;;
esac
ci/tor-bundle.sh $TOR "$OUT"
ci/speech-bundle.sh "$(echo "$1" | sed s/^mac/darwin/)" "$OUT"
(cd native/net && CGO_ENABLED=0 GOOS=$OS GOARCH=$ARCH go build -trimpath -ldflags '-s -w' -o "../../$OUT/strata-core$EXE" ./desktop)
# The Bluetooth radio
if [ $OS = windows ]; then
  VS="$("$(cygpath "$PROGRAMFILES (x86)")/Microsoft Visual Studio/Installer/vswhere.exe" -latest -products '*' -property installationPath)"
  printf '@call "%s\\VC\\Auxiliary\\Build\\vcvars64.bat"\r\ncl /nologo /std:c++20 /EHsc /O2 /MT /W3 desktop\\ble\\windows.cpp /Fe:desktop\\bin\\win-x64\\strata-ble.exe windowsapp.lib\r\n' "$VS" > ble.bat
  MSYS2_ARG_CONV_EXCL='*' cmd.exe /c ble.bat
  rm -f ble.bat windows.obj
elif [ $OS = linux ]; then
  (cd desktop/ble/linux && CGO_ENABLED=0 GOOS=linux GOARCH=$ARCH go build -trimpath -ldflags '-s -w' -o "../../../$OUT/strata-ble" .)
else
  swiftc -O -target $SWIFT-apple-macos12.0 ios/Strata/BLE.swift desktop/ble/main.swift -o "$OUT/strata-ble" -Xlinker -sectcreate -Xlinker __TEXT -Xlinker __info_plist -Xlinker desktop/ble/Info.plist
fi
