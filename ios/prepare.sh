#!/bin/sh
# Fetches Tor and builds the core for iPhones and the Simulator. Needs a Mac with Xcode, and Go.
set -e
cd "$(dirname "$0")"
mkdir -p build && cd build
if [ ! -d tor.xcframework ]; then
  curl -fsSLo tor.zip https://github.com/iCepa/Tor.framework/releases/download/409.18.1/tor.xcframework.zip
  echo "30626596379e8873f7867c90d5c598398c92161eabff6c273f8dc62f7a5ea832  tor.zip" | shasum -a 256 -c
  unzip -q tor.zip && rm tor.zip
fi
build() {  # sdk, clang target
  mkdir -p "$1"
  (cd ../../native/net && CGO_ENABLED=1 GOOS=ios GOARCH=arm64 CC="$(xcrun --sdk "$1" --find clang)" \
    CGO_CFLAGS="-isysroot $(xcrun --sdk "$1" --show-sdk-path) -target $2" CGO_LDFLAGS="-isysroot $(xcrun --sdk "$1" --show-sdk-path) -target $2" \
    go build -trimpath -ldflags '-s -w' -buildmode=c-archive -o "../../ios/build/$1/libstrata.a" ./ios)
  mkdir -p "$1/include" && mv "$1/libstrata.h" "$1/include/"
}
build iphoneos arm64-apple-ios17.0
build iphonesimulator arm64-apple-ios17.0-simulator
rm -rf StrataCore.xcframework
xcodebuild -create-xcframework -library iphoneos/libstrata.a -library iphonesimulator/libstrata.a -output StrataCore.xcframework
