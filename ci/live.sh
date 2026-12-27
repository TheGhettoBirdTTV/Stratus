#!/bin/sh
# Shows how the wallet's public servers answer through the real Tor network.  Usage: live.sh TOR
set -e
D=$(mktemp -d); "$1" --SocksPort 127.0.0.1:19050 --DataDirectory "$D" --Log "notice file $D/log" >/dev/null & T=$!
trap 'kill $T' EXIT
for i in $(seq 120); do grep -q "Bootstrapped 100" "$D/log" 2>/dev/null && break; sleep 1; done
cd "$(dirname "$0")/../native/net" && STRATA_LIVE=127.0.0.1:19050 go test -count=1 -run TestLive -v -timeout 15m ./transport
