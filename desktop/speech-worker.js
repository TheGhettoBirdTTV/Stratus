'use strict';
// Writes down speech. A process of its own, so that a fault in the model's code cannot reach the rest of the app.
const path = require('path');
const folder = process.argv[2], RATE = 16000, WINDOW = 512;
const lib = require(path.join(folder, 'sherpa-onnx.node')), f = (n) => path.join(folder, n);

const asr = lib.createOfflineRecognizer({ featConfig: { sampleRate: RATE, featureDim: 80 }, modelConfig: { moonshine: { encoder: f('encoder_model.ort'), mergedDecoder: f('decoder_model_merged.ort') }, tokens: f('tokens.txt'), numThreads: 2, provider: 'cpu', debug: 0 } });
const vad = lib.createVoiceActivityDetector({ sileroVad: { model: f('vad.onnx'), threshold: 0.5, minSilenceDuration: 0.5, minSpeechDuration: 0.25, windowSize: WINDOW, maxSpeechDuration: 14 }, sampleRate: RATE, numThreads: 1, provider: 'cpu', debug: 0 }, 60);

let rest = new Float32Array(0), votes = new Map();
process.parentPort.on('message', ({ data: { pcm, who } }) => {
  const b = Buffer.from(pcm), all = new Float32Array(rest.length + b.length / 2);
  all.set(rest);
  for (let i = 0; i < b.length / 2; i++) all[rest.length + i] = b.readInt16LE(2 * i) / 32768;
  if (who) votes.set(who, (votes.get(who) || 0) + 1);
  let at = 0;
  for (; at + WINDOW <= all.length; at += WINDOW) lib.voiceActivityDetectorAcceptWaveform(vad, all.slice(at, at + WINDOW));
  rest = all.slice(at);
  while (!lib.voiceActivityDetectorIsEmpty(vad)) {
    const { samples } = lib.voiceActivityDetectorFront(vad, false);
    lib.voiceActivityDetectorPop(vad);
    const s = lib.createOfflineStream(asr);
    lib.acceptWaveformOffline(s, { samples, sampleRate: RATE });
    lib.decodeOfflineStream(asr, s);
    const text = JSON.parse(lib.getOfflineStreamResultAsJson(s)).text.trim(), most = [...votes].sort((a, b) => b[1] - a[1])[0];
    votes = new Map();
    if (/[\p{L}\p{N}]/u.test(text)) process.parentPort.postMessage({ text, who: most ? most[0] : '' });
  }
});
