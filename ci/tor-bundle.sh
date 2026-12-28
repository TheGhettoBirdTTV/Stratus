#!/bin/sh
# Fetches the Tor Project's own build of Tor and checks their signature.  Usage: tor-bundle.sh windows-x86_64|macos-aarch64|macos-x86_64|linux-x86_64|linux-aarch64 OUTDIR
set -e
V=16.0.4 N="tor-expert-bundle-$1-$V.tar.gz" U="https://archive.torproject.org/tor-package-archive/torbrowser/$V"
KEY=EF6E286DDA85EA2A4BA7DE684E2C6E8793298290  # Tor Browser Developers, https://support.torproject.org/tbb/how-to-verify-signature/
W=$(mktemp -d) && mkdir -p "$2" && OUT=$(cd "$2" && pwd) && cd "$W"
curl -fsSL --retry 5 -O "$U/$N" -O "$U/$N.asc"
curl -fsSL --retry 5 -o key.asc "https://keys.openpgp.org/vks/v1/by-fingerprint/$KEY"
mkdir "$W/g" && { chmod 700 "$W/g" || true; } && gpg --homedir "$W/g" --quiet --import key.asc
gpg --homedir "$W/g" --status-fd 1 --verify "$N.asc" "$N" | grep -q "VALIDSIG .*$KEY" || { echo "The signature on Tor is not right."; exit 1; }
tar xzf "$N" tor && rm -rf tor/pluggable_transports && rm -rf "$OUT/tor" && mv tor "$OUT/tor" && ls "$OUT/tor"
