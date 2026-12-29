#!/bin/sh
# Needs Go 1.27+, a JDK, python3 and tor (apt-get install tor). TOR and NET override the binaries the peers run.
set -e
cd "$(dirname "$0")"
(cd native/net && go vet ./... && go test -race ./...)
rm -rf out/test && mkdir -p out/test
T=$(mktemp -d /tmp/tn.XXXX)
(cd native/net && CGO_ENABLED=0 go build -o "$T/net" .)
javac -d out/test src/app/strata/core/*.java test/CoreTest.java test/SaveTest.java test/GroupsTest.java
java -cp out/test SaveTest
java -cp out/test GroupsTest
JAR=${ANDROID_JAR:-/usr/lib/android-sdk/platforms/android-23/android.jar}
if [ -f "$JAR" ]; then
  javac -nowarn -d out/test -cp "$JAR" src/app/strata/core/*.java src/app/strata/android/Keys.java test/KeysTest.java
  java -cp "out/test:$JAR" app.strata.android.KeysTest
fi
[ -d wallet/node_modules ] && (cd wallet && node build.mjs && node test.mjs)  # needs: cd wallet && npm install, and see test/chains.py
python3 test/tornet.py "$T" "$(command -v tor)" & N=$!
trap 'kill $N; wait $N 2>/dev/null; rm -rf "$T"' EXIT
while [ ! -f "$T/client.conf" ]; do sleep 0.2; kill -0 $N; done
java -cp out/test CoreTest "${NET:-$T/net}" "${TOR:-$(command -v tor)}" "$T/client.conf"
