'use strict';
// What each page may ask for. A page gets only its own few calls.
const { contextBridge, ipcRenderer } = require('electron');
const role = (process.argv.find((a) => a.startsWith('--strata-role=')) || '').slice(14);
if (role === 'ui') contextBridge.exposeInMainWorld('Native', { call: (m, a, b) => ipcRenderer.sendSync('native', String(m), String(a), String(b)) });
if (role === 'vault') contextBridge.exposeInMainWorld('Vault', {
  http: (id, url, method, body) => ipcRenderer.send('vault-http', String(id), String(url), String(method), String(body || '')),
  done: (id, result, phrase) => ipcRenderer.send('vault-done', String(id), String(result), String(phrase || '')),
});
if (role === 'audio') contextBridge.exposeInMainWorld('Sound', { mic: (b) => ipcRenderer.send('mic', b), play: (f) => ipcRenderer.on('play', (e, b) => f(b)), ring: (f) => ipcRenderer.on('ring', (e, b) => f(b)) });
if (role === 'prompt') contextBridge.exposeInMainWorld('Prompt', { reply: (s) => ipcRenderer.send('secret', String(s)) });
