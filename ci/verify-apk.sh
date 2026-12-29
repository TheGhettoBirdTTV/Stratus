#!/bin/sh
# Fails unless this APK is signed by the approved key and was built from exactly this source.  Usage: verify-apk.sh APK
# APK_SIGNER_SHA256 is the SHA-256 of the signing certificate. The repository's owner sets it by hand, after comparing it with
# the key itself, under Settings, Secrets and variables, Actions, Variables. It is not kept in the code, because whoever could
# change the APK here could then change it too.
set -e
APK=$1; WANT=$(printf %s "$APK_SIGNER_SHA256" | tr -d ': ' | tr A-F a-f)
[ ${#WANT} = 64 ] || { echo "APK_SIGNER_SHA256 is not set, so nobody has approved a signing key. Not publishing."; exit 1; }
SAID=$(apksigner verify --min-sdk-version 26 --print-certs "$APK") || { echo "The signature is not valid."; exit 1; }
GOT=$(printf '%s\n' "$SAID" | sed -n 's/^Signer #[0-9]* certificate SHA-256 digest: //p')
[ "$GOT" = "$WANT" ] || { echo "Signed by $GOT, which is not the approved key."; exit 1; }
SRC=$(unzip -p "$APK" assets/source.txt | sed -n 's/^source //p'); HERE=$("$(dirname "$0")/source-hash.sh")
[ -n "$SRC" ] && [ "$SRC" = "$HERE" ] || { echo "Built from ${SRC:-an unknown source}, but this is $HERE. Build it again from this revision."; exit 1; }
echo "Signed by the approved key, and built from this source ($HERE)."
