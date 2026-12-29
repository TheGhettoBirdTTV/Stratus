'use strict';
// Sound for calls: 16 kHz, 20 ms at a time, with the system's echo cancellation.
if (location.hash === '#ring') {
  Sound.ring(async (b) => {
    const c = new AudioContext(), s = c.createBufferSource();
    s.buffer = await c.decodeAudioData(new Uint8Array(b).slice().buffer); s.loop = true; s.connect(c.destination); s.start(); document.title = 'ringing';
  });
} else (async () => {
  const c = new AudioContext({ sampleRate: 16000, latencyHint: 'interactive' });
  await c.audioWorklet.addModule('worklet.js');
  const n = new AudioWorkletNode(c, 'strata', { numberOfInputs: 1, numberOfOutputs: 1, outputChannelCount: [1] });
  n.port.onmessage = (e) => Sound.mic(new Uint8Array(e.data));
  Sound.play((b) => { const a = new Uint8Array(b).slice().buffer; n.port.postMessage(a, [a]); });
  n.connect(c.destination);
  const s = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true, channelCount: 1 } });
  c.createMediaStreamSource(s).connect(n);
})();
