'use strict';
// Sound for calls: 16 kHz, 20 ms at a time, with the system's echo cancellation.
if (location.hash === '#ring') {
  const c = new AudioContext();
  setInterval(function chime() {
    [659, 784, 988].forEach((f, i) => { const o = c.createOscillator(), g = c.createGain(), t = c.currentTime + i * .16; o.frequency.value = f; g.gain.setValueAtTime(0, t); g.gain.linearRampToValueAtTime(.16, t + .02); g.gain.exponentialRampToValueAtTime(.001, t + .5); o.connect(g).connect(c.destination); o.start(t); o.stop(t + .5); });
    return chime;
  }(), 2200);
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
