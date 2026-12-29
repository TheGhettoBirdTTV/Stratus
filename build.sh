#!/bin/sh
# Builds Strata.apk on Ubuntu 24.04:
#   apt-get install aapt apksigner zipalign dalvik-exchange android-sdk-platform-23 openjdk-17-jdk
# plus Go 1.27+, and native/out/libtor.so from:  native/build-tor.sh /tmp/torbuild && mkdir -p native/out && cp /tmp/torbuild/libtor.so native/out/
# Set KEYSTORE and KEYPASS to keep using one signing key (needed to install updates over an old copy).
set -e
cd "$(dirname "$0")"
JAR=${ANDROID_JAR:-/usr/lib/android-sdk/platforms/android-23/android.jar}
KEYSTORE=${KEYSTORE:-$HOME/.strata-signing.jks}
: "${KEYPASS:?set KEYPASS to a password for the signing keystore}"
export KEYPASS
[ -f native/out/libtor.so ] || { echo "build native/out/libtor.so first, see above"; exit 1; }
rm -rf out && mkdir -p out/classes out/lib/arm64-v8a out/res/raw
# Android plays sounds from its own kind of folder, so they move there instead of being packed twice.
cp -r assets out/assets
# What this was built from, for ci/verify-apk.sh.
printf 'source %s\nlibtor %s\n' "$(ci/source-hash.sh)" "$(sha256sum native/out/libtor.so | cut -d' ' -f1)" > out/assets/source.txt
for f in out/assets/ui/*.wav; do mv "$f" "out/res/raw/$(basename "$f" | tr - _)"; done
cp native/out/libtor.so out/lib/arm64-v8a/
(cd native/net && CGO_ENABLED=0 GOOS=android GOARCH=arm64 go build -trimpath -ldflags '-s -w' -o ../../out/lib/arm64-v8a/libstratanet.so .)
javac --release 8 -encoding utf-8 -classpath "$JAR" -d out/classes $(find src -name '*.java')
dalvik-exchange --dex --min-sdk-version=26 --output=out/classes.dex out/classes
aapt package -f -M AndroidManifest.xml -S res -S out/res --auto-add-overlay -A out/assets -I "$JAR" -F out/unaligned.apk
python3 manifest.py out/unaligned.apk
(cd out && aapt add unaligned.apk classes.dex lib/arm64-v8a/libtor.so lib/arm64-v8a/libstratanet.so >/dev/null)
zipalign -f 4 out/unaligned.apk out/aligned.apk
[ -f "$KEYSTORE" ] || keytool -genkeypair -keystore "$KEYSTORE" -storepass:env KEYPASS -keypass:env KEYPASS \
    -alias strata -keyalg RSA -keysize 3072 -validity 10000 -dname CN=Strata
apksigner sign --ks "$KEYSTORE" --ks-pass env:KEYPASS --out out/Strata.apk out/aligned.apk
apksigner verify --min-sdk-version 26 out/Strata.apk
echo "Built out/Strata.apk"
