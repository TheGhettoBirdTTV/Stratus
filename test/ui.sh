#!/bin/sh
# Usage: test/ui.sh SHOTS_DIR   (same needs as test.sh, plus Chrome and playwright for python)
set -e
cd "$(dirname "$0")/.."
rm -rf out/test && mkdir -p out/test
T=$(mktemp -d /tmp/tn.XXXX)
(cd native/net && CGO_ENABLED=0 go build -o "$T/net" .)
javac -d out/test src/app/strata/core/*.java test/UiServer.java
python3 test/tornet.py "$T" "$(command -v tor)" & N=$!
trap 'kill $N $J 2>/dev/null; wait 2>/dev/null; rm -rf "$T"' EXIT
while [ ! -f "$T/client.conf" ]; do sleep 0.2; done
export SSL_CERT_FILE="$T/ca.pem"  # written by ui.py before the first web request
(cd native/net && go build -race -o "$T/core" ./desktop)
java -cp out/test UiServer "$T/net" "$(command -v tor)" "$T/client.conf" & J=$!
sleep 2
RELAYS=$N CORE="$T/core" TORCONF="$T/client.conf" CERTS="$T" python3 test/ui.py "$1"
