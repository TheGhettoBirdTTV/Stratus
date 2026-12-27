#!/bin/sh
# Cross-compiles Tor for arm64 Android as one static executable (musl libc), from Ubuntu's signed source packages.
# Needs: deb-src enabled, apt-get install dpkg-dev autoconf automake libtool pkg-config; pip install ziglang
# Usage: build-tor.sh WORKDIR   ->  WORKDIR/libtor.so  (an executable; the name is what lets Android unpack it)
set -e
W=$(mkdir -p "$1" && cd "$1" && pwd); cd "$W"
[ -d "$(ls -d tor-*/ 2>/dev/null | head -1)" ] || apt-get source -q tor openssl libevent zlib
mkdir -p bin prefix
for t in cc:cc ar:ar ranlib:ranlib; do
  n=${t%%:*}
  case $n in cc) x="-target aarch64-linux-musl -fPIE -O2 -UNDEBUG -fstack-protector-strong";; *) x="";; esac
  printf '#!/bin/sh\nexec python3 -m ziglang %s %s "$@"\n' "$n" "$x" > bin/$n; chmod +x bin/$n
done
export CC="$W/bin/cc" AR="$W/bin/ar" RANLIB="$W/bin/ranlib" PKG_CONFIG=false
P="$W/prefix"; J=$(nproc)
[ -f "$P/lib/libz.a" ] || (cd zlib-*/ && sh ./configure --static --prefix="$P" && make -j$J libz.a \
  && mkdir -p "$P/lib" "$P/include" && cp libz.a "$P/lib" && cp zlib.h zconf.h "$P/include")
[ -f "$P/lib/libcrypto.a" ] || (cd openssl-*/ && ./Configure linux-aarch64 no-shared no-tests no-engine no-dso no-legacy \
  no-comp no-afalgeng no-ui-console --prefix="$P" --libdir=lib --openssldir=/nonexistent && make -j$J build_libs \
  && cp libssl.a libcrypto.a "$P/lib" && cp -r include/openssl "$P/include")
[ -f "$P/lib/libevent.a" ] || (cd libevent-*/ && autoreconf -fi && ./configure --host=aarch64-linux-musl --prefix="$P" \
  --disable-shared --enable-static --disable-openssl --disable-samples --disable-libevent-regress && make -j$J && make install)
(cd tor-*/ && autoreconf -fi && ./configure --host=aarch64-linux-musl --disable-asciidoc --disable-manpage --disable-html-manual \
  --disable-unittests --disable-system-torrc --disable-seccomp --disable-libscrypt --disable-lzma --disable-zstd --disable-systemd \
  --disable-module-relay --disable-module-dirauth --disable-tool-name-check --enable-static-libevent --with-libevent-dir="$P" \
  --enable-static-openssl --with-openssl-dir="$P" --enable-static-zlib --with-zlib-dir="$P" \
  LDFLAGS="-static-pie -s -Wl,-z,max-page-size=16384 -Wl,-z,relro,-z,now" && make -j$J src/app/tor)
cp tor-*/src/app/tor libtor.so
ls -l "$W/libtor.so"
