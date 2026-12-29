#!/bin/sh
# The last step of a release: makes release/update.txt, the signed list that tells every Strata there is a new version.
# Commit it to main, and GitHub attaches it to the release (.github/workflows/update-list.yml). Until then nobody is offered it. Usage, on the computer that has the signing key and never on GitHub:
#   KEYSTORE=… KEYPASS_FILE=… APK_SIGNER_SHA256=… REPO=owner/name ci/sign-update.sh VERSION
# It signs what is on the Releases page only after checking that GitHub's build made it, from this very revision.
set -e
V=${1#v}; cd "$(dirname "$0")/.."; HERE=$PWD
: "${REPO:?}" "${KEYSTORE:?}" "${KEYPASS_FILE:?}" "${APK_SIGNER_SHA256:?}"
echo "$V" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$'
D=$(mktemp -d); trap 'rm -rf "$D"' EXIT; mkdir "$D/files"
gh api "repos/$REPO/releases/tags/v$V" > "$D/release.json"
python3 -c 'import json, sys; [print(a["id"], a["name"]) for a in json.load(open(sys.argv[1]))["assets"]]' "$D/release.json" | while read -r id name; do
  gh api -H 'Accept: application/octet-stream' "repos/$REPO/releases/assets/$id" > "$D/files/$name"
done
rm -f "$D/files/update.txt"
(cd "$D/files" && sha256sum -c SHA256SUMS.txt)
# Each file has a public record of the build that made it. GitHub looks it up by the file's hash.
# This reads the record as GitHub keeps it. "gh attestation verify FILE --repo $REPO" also checks the record's own signature.
[ -z "$COMMIT" ] && COMMIT=$(git rev-parse HEAD)
[ "$(gh api "repos/$REPO/commits/v$V" --jq .sha)" = "$COMMIT" ] || { echo "The release was not made from $COMMIT."; exit 1; }
for f in "$D"/files/*; do
  gh api "repos/$REPO/attestations/sha256:$(sha256sum "$f" | cut -d' ' -f1)" --jq '.attestations[0].bundle.dsseEnvelope.payload' | base64 -d | python3 -c '
import json, sys
p = json.load(sys.stdin)["predicate"]["buildDefinition"]
w, made = p["externalParameters"]["workflow"], [d["digest"].get("gitCommit") for d in p["resolvedDependencies"]]
if w["path"] != ".github/workflows/build.yml" or made != [sys.argv[1]]: sys.exit("%s was made by %s from %s" % (sys.argv[2], w, made))' "$COMMIT" "$(basename "$f")"
  echo "$(basename "$f"): made by our build, from $COMMIT"
done
"$HERE/ci/verify-apk.sh" "$D/files/Strata-android.apk"
[ "$(unzip -p "$D/files/Strata-android.apk" AndroidManifest.xml | python3 -c 'import sys; print(sys.stdin.buffer.read().decode("utf-16-le", "ignore").count(sys.argv[1]) + 0)' "$V")" -ge 1 ] || { echo "The Android app is not version $V."; exit 1; }
python3 - "$V" "$D/files" docs/WHATSNEW.txt > "$D/signed" <<'P'
import hashlib, json, os, sys
v, d, notes = sys.argv[1:]
text = open(notes, encoding="utf-8").read().strip()
assert text.split("\n")[0] == v, "docs/WHATSNEW.txt is about another version"
files = {n: {"size": os.path.getsize(f"{d}/{n}"), "sha256": hashlib.sha256(open(f"{d}/{n}", "rb").read()).hexdigest()} for n in sorted(os.listdir(d)) if n.startswith("Strata-")}
assert len(files) == 8
sys.stdout.write("Strata update 1\n" + json.dumps({"version": v, "notes": text.split("\n", 1)[1].strip(), "files": files}))
P
# The key goes from the key store straight into openssl, and never onto the disk.
P="-sigopt rsa_padding_mode:pss -sigopt rsa_pss_saltlen:32"
openssl pkcs12 -in "$KEYSTORE" -passin "file:$KEYPASS_FILE" -nocerts -nodes 2>/dev/null | openssl dgst -sha256 $P -sign /dev/stdin -out "$D/sig" "$D/signed"
openssl dgst -sha256 $P -verify native/net/transport/update.pem -signature "$D/sig" "$D/signed"
{ base64 -w0 "$D/sig"; echo; cat "$D/signed"; } > "$D/update.txt"
(cd native/net && STRATA_LIST="$D/update.txt" STRATA_VERSION="$V" go test -count=1 -run '^TestSignedList$' ./transport)
mkdir -p release && cp "$D/update.txt" release/update.txt
echo "Signed: release/update.txt. Once it is on main, every Strata older than $V learns about it."
