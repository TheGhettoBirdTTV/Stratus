#!/bin/sh
# Builds a copy of the desktop app that the tests can hold on to, in desktop/dist-test. Usage: testable.sh BUILDER_FLAGS
# The app people get refuses debuggers (desktop/guard.js and the fuses), which is what tests use. Nothing in it can turn that
# off, so this is a separate build: the same files, an empty guard, and one fuse the other way. It is never published.
set -e
cd "$(dirname "$0")/../desktop"
cp guard.js guard.keep
trap 'mv guard.keep guard.js' EXIT
echo "'use strict';" > guard.js
npx electron-builder --publish never --dir "$@" -c.directories.output=dist-test -c.electronFuses.enableNodeCliInspectArguments=true
