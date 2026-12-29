#!/bin/sh
# One number for everything the Android app is built from. build.sh puts it inside the APK, where the signature covers it, and
# ci/verify-apk.sh works it out again from a checkout. So an APK can only pass for the source it was really built from.
cd "$(dirname "$0")/.."
export LC_ALL=C
find AndroidManifest.xml build.sh manifest.py src res assets native/net native/build-tor.sh ci/source-hash.sh -type f ! -name .DS_Store ! -path '*/__pycache__/*' | sort | xargs sha256sum | sha256sum | cut -d' ' -f1
