#!/bin/sh
# Fetches what writes down speech in calls that an AI takes: sherpa-onnx (Apache-2.0), Moonshine's small English model (MIT)
# and Silero's voice detector (MIT). All of it runs on the computer itself. Usage: speech-bundle.sh darwin-arm64|darwin-x64|win-x64|linux-x64|linux-arm64 OUTDIR
set -e
V=2.0.4 G=https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models M=sherpa-onnx-moonshine-tiny-en-quantized-2026-02-27
case "$1" in  # as published on npm
  darwin-arm64) H='s4NckU2HXB+cdWVELMnSGcTEzPUXB4lHGipESIuCWnUdsLWE68YmGuxczykgaWqci5uHFp2Szd19YRcjsSAv4Q==' ;;
  darwin-x64) H='5xy7EAeHETMxumpvH9XVNCu6ObK9SuSdqgYUoU73Ov3POAh7VM0axUGjPrfenRrdfkoomcs2jaTg48NvHama1Q==' ;;
  win-x64) H='Lf1A2KpglbuiGpGDZYmZmsCmo52VzpKJD/3UU2ZGbva1vx2SdrOy6regSTJEJ5+qLS+eyJTYZ6O78gwWNFPR3g==' ;;
  linux-arm64) H='iou2bxfwlEhQ+mx5D44dBL3RtpkZGdPmpFUrNEy2wORZRVJHZKSI4o+GyafWw/IkCpRF9eCGGZtFM0K1Nx6eMA==' ;;
  linux-x64) H='jN2ZD8zg7WNLJtE9+qBytyQ6okyppEEfnjOZYE2dRQL1fLlfCwpA94y2W1RoF99dI6KxYHanvWILIqs0jsRSBQ==' ;;
  *) echo "Which system?"; exit 1 ;;
esac
W=$(mktemp -d) && mkdir -p "$2" && OUT=$(cd "$2" && pwd) && cd "$W"
curl -fsSL --retry 5 -o lib.tgz "https://registry.npmjs.org/sherpa-onnx-$1/-/sherpa-onnx-$1-$V.tgz"
curl -fsSL --retry 5 -o model.tar.bz2 "$G/$M.tar.bz2"
curl -fsSL --retry 5 -o vad.onnx "$G/silero_vad.onnx"
test "$(openssl dgst -sha512 -binary lib.tgz | openssl base64 -A)" = "$H" || { echo "sherpa-onnx is not what it should be."; exit 1; }
sum() { openssl dgst -sha256 -r "$1" | cut -c1-64; }
test "$(sum model.tar.bz2)" = 9ec31b342d8fa3240c3b81b8f82e1cf7e3ac467c93ca5a999b741d5887164f8d && test "$(sum vad.onnx)" = 9e2449e1087496d8d4caba907f23e0bd3f78d91fa552479bb9c23ac09cbb1fd6 || { echo "The speech model is not what it should be."; exit 1; }
tar xzf lib.tgz && tar xjf model.tar.bz2 && rm -rf "$OUT/speech" && mkdir "$OUT/speech"
for f in package/*.node package/*.so* package/*.dylib package/*.dll; do [ ! -e "$f" ] || cp "$f" "$OUT/speech/"; done
cp "$M/encoder_model.ort" "$M/decoder_model_merged.ort" "$M/tokens.txt" vad.onnx "$OUT/speech/" && cp "$M/LICENSE" "$OUT/speech/LICENSE-moonshine.txt"
ls "$OUT/speech"
