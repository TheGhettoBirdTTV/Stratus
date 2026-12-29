'use strict';
// Hearing and speaking, for calls that an AI takes. Both happen on this computer: speech-worker.js writes down what people
// say with a small model that comes with the app, and the system's own voice reads out the answers. No sound goes anywhere else.
const { utilityProcess } = require('electron');
const { spawn } = require('child_process');
const fs = require('fs'), os = require('os'), path = require('path');

module.exports = (folder, heard) => {
  let worker = null, dead = 0;
  function open() {
    if (worker || Date.now() - dead < 5000) return;
    const w = worker = utilityProcess.fork(path.join(__dirname, 'speech-worker.js'), [folder], { serviceName: 'Strata speech', stdio: 'ignore' });
    w.on('message', (m) => { if (worker === w) heard(m); });
    w.on('exit', () => { if (worker === w) { worker = null; dead = Date.now(); heard({ failed: true }); } });  // it only leaves by itself when something is wrong
  }
  function close() { if (worker) { const w = worker; worker = null; w.kill(); } }
  /** 20 ms of sound, and who was the loudest in it. */
  function hear(pcm, who) { open(); if (worker) worker.postMessage({ pcm, who }); }

  const SPEAK = {
    darwin: (file) => ['/usr/bin/say', ['-o', file, '--file-format=WAVE', '--data-format=LEI16@16000', '-f', '-']],
    win32: (file) => [path.join(process.env.SystemRoot || 'C:\\Windows', 'System32', 'WindowsPowerShell', 'v1.0', 'powershell.exe'), ['-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'Bypass', '-Command',
      '[Console]::InputEncoding=[Text.Encoding]::UTF8; Add-Type -AssemblyName System.Speech; $s=New-Object System.Speech.Synthesis.SpeechSynthesizer; ' +
      '$s.SetOutputToWaveFile($env:STRATA_WAV,(New-Object System.Speech.AudioFormat.SpeechAudioFormatInfo(16000,[System.Speech.AudioFormat.AudioBitsPerSample]::Sixteen,[System.Speech.AudioFormat.AudioChannel]::Mono))); $s.Speak([Console]::In.ReadToEnd()); $s.Dispose()'], { STRATA_WAV: file }],
    linux: (file) => ['espeak-ng', ['-v', 'en-us', '-s', '160', '-w', file, '--stdin']],
  };

  /** Resolves to samples as calls want them: 16 kHz, one channel, 16 bits. */
  function say(text) {
    return new Promise((ok, no) => {
      const file = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'strata-voice-')), 'said.wav'), [exe, args, env] = SPEAK[process.platform](file);
      const end = (e) => { let b; try { if (!e) b = samples(fs.readFileSync(file)); } catch (x) { e = x; } fs.rmSync(path.dirname(file), { recursive: true, force: true }); if (e) no(e); else ok(b); };
      const p = spawn(exe, args, { stdio: ['pipe', 'ignore', 'ignore'], windowsHide: true, env: { ...process.env, ...env } });
      const limit = setTimeout(() => p.kill(), 25000);
      p.on('error', () => { clearTimeout(limit); end(new Error(process.platform === 'linux' ? 'This computer has no voice yet. Install the package espeak-ng, and it can speak in calls.' : 'This computer could not speak.')); });
      p.on('exit', (code) => { clearTimeout(limit); if (code !== null || p.killed) end(code === 0 ? null : new Error('This computer could not speak.')); });
      p.stdin.on('error', () => {});
      p.stdin.end(text);
    });
  }
  return { hear, say, close };
};

/** The samples in a WAV file, brought to 16 kHz. */
function samples(b) {
  let at = 12, rate = 16000, channels = 1, bits = 16;
  while (at + 8 <= b.length) {
    const kind = b.toString('latin1', at, at + 4), size = Math.min(b.readUInt32LE(at + 4), b.length - at - 8), body = at + 8;
    if (kind === 'fmt ') { channels = b.readUInt16LE(body + 2); rate = b.readUInt32LE(body + 4); bits = b.readUInt16LE(body + 14); }
    if (kind === 'data') {
      if (bits !== 16 || channels !== 1 || rate < 8000 || rate > 48000) throw new Error('unknown sound');
      const from = Math.floor(size / 2), n = Math.floor(from * 16000 / rate), out = Buffer.alloc(n * 2), step = rate / 16000;
      for (let i = 0; i < n; i++) {  // the average of what falls into each new sample, which also keeps out what would be too high
        let sum = 0, k = 0;
        for (let j = Math.floor(i * step); j < Math.max(Math.floor(i * step) + 1, Math.floor((i + 1) * step)) && j < from; j++) { sum += b.readInt16LE(body + 2 * j); k++; }
        out.writeInt16LE(k ? Math.round(sum / k) : 0, i * 2);
      }
      return out;
    }
    at = body + size + (size & 1);
  }
  throw new Error('no sound');
}
module.exports.samples = samples;
