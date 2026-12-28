'use strict';
// The Mac and Windows app. It draws assets/ui, runs the core (native/net/desktop) as a program beside it, and does what
// only the computer can: windows, notifications, sound, files and keeping one key safe. No page here can reach any network.
const { app, BrowserWindow, Menu, Notification, Tray, clipboard, dialog, ipcMain, nativeImage, powerMonitor, protocol, safeStorage, session, shell, systemPreferences } = require('electron');
const { spawn } = require('child_process');
const crypto = require('crypto'), fs = require('fs'), os = require('os'), path = require('path');

const MAC = process.platform === 'darwin', WINDOWS = process.platform === 'win32', HOME = 'https://strata.invalid/', RELEASES = 'https://github.com/magwiredavid-gif/Stratus/releases';
const DEV = app.isPackaged ? null : JSON.parse(process.env.STRATA_DEV || '{}');  // test settings; an installed app has none
const inside = app.isPackaged ? process.resourcesPath : path.join(__dirname, '..'), icons = app.isPackaged ? path.join(process.resourcesPath, 'icons') : path.join(__dirname, 'icons');
const TYPES = { html: 'text/html', css: 'text/css', js: 'text/javascript', svg: 'image/svg+xml', woff2: 'font/woff2' };

// Chromium itself must stay silent too: with no name lookups and a proxy that is not there, nothing can leave around Tor.
for (const [k, v] of [['host-resolver-rules', 'MAP * ~NOTFOUND'], ['proxy-server', '127.0.0.1:9'], ['disable-background-networking'], ['disable-component-update'], ['disable-domain-reliability'],
  ['force-webrtc-ip-handling-policy', 'disable_non_proxied_udp'], ['autoplay-policy', 'no-user-gesture-required']]) app.commandLine.appendSwitch(k, v);
if (app.commandLine.hasSwitch('user-data-dir')) app.setPath('userData', app.commandLine.getSwitchValue('user-data-dir'));
if (!app.requestSingleInstanceLock()) app.exit(0);
app.setAsDefaultProtocolClient('strata');

let win, tray, audio, vault, invite, quitting = false, ready = false;

// ---- the core ----
let core, asked = 0;
const waiting = new Map();
const tell = (m) => { if (core && core.stdin.writable) core.stdin.write(JSON.stringify(m) + '\n'); };
const ask = (m) => new Promise((ok) => { m.id = 'q' + ++asked; waiting.set(m.id, ok); tell(m); });

/** One random key, sealed by the Mac's Keychain or the Windows account. Everything on disk depends on it. */
function master() {
  if (DEV && DEV.master) return DEV.master;
  const file = path.join(app.getPath('userData'), 'master.bin');
  if (!safeStorage.isEncryptionAvailable()) throw new Error('This computer has no safe place for keys, so Strata cannot start.');
  if (fs.existsSync(file)) return safeStorage.decryptString(fs.readFileSync(file));
  const key = crypto.randomBytes(32).toString('hex');
  fs.writeFileSync(file, safeStorage.encryptString(key), { mode: 0o600 });
  return key;
}

function startCore() {
  const bin = DEV && DEV.bin || path.join(app.isPackaged ? process.resourcesPath : __dirname, 'bin'), exe = WINDOWS ? '.exe' : '';
  core = spawn(path.join(bin, 'strata-core' + exe), [], { stdio: ['pipe', 'pipe', 'ignore'], windowsHide: true });
  tell({ Dir: path.join(app.getPath('userData'), 'data'), Master: master(), Tor: DEV && DEV.tor || path.join(bin, 'tor', 'tor' + exe), TorConfig: DEV && DEV.torConfig || '' });
  let rest = [];
  core.stdout.on('data', (b) => {
    for (let at; (at = b.indexOf(10)) >= 0; b = b.subarray(at + 1)) { rest.push(b.subarray(0, at)); const line = Buffer.concat(rest).toString(); rest = []; heard(JSON.parse(line)); }
    if (b.length) rest.push(b);
  });
  const net = () => tell({ t: 'online', a: online() ? '1' : '0' });
  net();
  setInterval(net, 5000);
  core.on('error', () => fatal('The heart of Strata is missing. Install it again.'));
  core.on('exit', () => { if (!quitting) fatal('Strata stopped unexpectedly. Open it again.'); });
}
function fatal(text) { quitting = true; dialog.showErrorBox('Strata', text); app.exit(1); }

/** A computer always has a loopback address, and some have addresses of virtual machines. Neither gets anyone online. */
function online() { return !(DEV && DEV.offline && fs.existsSync(DEV.offline)) && Object.entries(os.networkInterfaces()).some(([n, l]) => !/^(vEthernet \((Default|WSL)|vmnet|VMware|VirtualBox|vboxnet|bridge|docker|awdl|llw|utun)/i.test(n) && l.some((i) => !i.internal && !/^(fe80|169\.254)/.test(i.address))); }

// ---- Bluetooth: a small program of its own, because Electron cannot be found by others. It speaks the lines of the core. ----
let ble, bleTries = 0;
function radio(said) {
  if (!ble && said !== 'on') return;
  if (!ble) {
    const heard = (line) => tell({ t: 'radio', a: line });
    const p = ble = spawn(DEV && DEV.ble || path.join(app.isPackaged ? process.resourcesPath : path.join(__dirname, 'bin'), app.isPackaged ? 'bin' : '', 'strata-ble' + (WINDOWS ? '.exe' : '')), [], { stdio: ['pipe', 'pipe', 'ignore'], windowsHide: true });
    let rest = '';
    p.stdout.on('data', (b) => { const l = (rest + b).split(/\r?\n/); rest = l.pop(); l.forEach(heard); });
    p.stdin.on('error', () => {});
    p.on('error', () => { if (ble === p) ble = null; heard('state none'); });
    p.on('exit', () => {
      if (ble !== p || quitting) return;
      ble = null;
      // The core forgets its links when it says "on" again; ask it to, a few times at most.
      if (bleTries++ < 3) setTimeout(() => tell({ t: 'radio', a: 'state restart' }), 5000); else heard('state none');
    });
  }
  ble.stdin.write(said + '\n');
}

const run = (script) => { if (ready && win && !win.isDestroyed()) win.webContents.executeJavaScript(script).catch(() => {}); };
const say = (text) => run('app.say(' + JSON.stringify(text) + ')');

function heard(m) {
  switch (m.t) {
    case 'reply': { const f = waiting.get(m.id); waiting.delete(m.id); if (f) f(m); break; }
    case 'changed': run('app.changed()'); if (MAC) app.dock.setBadge(m.unread ? String(m.unread) : ''); break;
    case 'line': line(m); break;
    case 'play': if (audio && !audio.isDestroyed()) audio.webContents.send('play', Buffer.from(m.a, 'base64')); break;
    case 'news': news(m); break;
    case 'radio': radio(m.a); break;
    case 'askBluetooth': shell.openExternal(MAC ? 'x-apple.systempreferences:com.apple.preference.security?Privacy_Bluetooth' : 'ms-settings:bluetooth'); break;
    case 'push': run(m.script); break;
    case 'copy': clipboard.writeText(m.text); break;
    case 'share': clipboard.writeText(m.text); say('Copied. Paste it into a message, email or chat to send it.'); break;
    case 'shareApp': clipboard.writeText(RELEASES); say('Link copied. It has Strata for every kind of phone and computer.'); break;
    case 'look': if (win && !win.isDestroyed()) win.setBackgroundColor(m.color); break;
    case 'icon': wear(m.name); break;
    case 'camera': case 'mic': allowed(m.t === 'mic' ? 'microphone' : 'camera').then((ok) => run(`app.${m.t}(${ok})`)); break;
    case 'withMic': allowed('microphone').then((ok) => { tell({ t: 'answer', id: m.id, a: ok ? '1' : '' }); if (!ok) say('Strata needs the microphone for calls. You can allow it in your computer\'s settings.'); }); break;
    case 'save': save(m); break;
    case 'confirm': password(m); break;
    case 'engine': engine(m); break;
    case 'failed': fatal('Strata could not open its data.\n\n' + m.text); break;
  }
}

async function allowed(what) { return MAC ? systemPreferences.askForMediaAccess(what) : !WINDOWS || systemPreferences.getMediaAccessStatus(what) !== 'denied'; }

async function save(m) {
  const r = await dialog.showSaveDialog(win, { defaultPath: path.join(app.getPath('downloads'), m.name) });
  if (r.canceled) return;
  say((await ask({ t: 'save', who: m.who, a: m.blob, b: r.filePath })).ok ? 'Saved' : 'It could not be saved there. Try another place.');
}

// ---- windows ----
const secure = (part, preload) => ({ preload: path.join(__dirname, 'preload.js'), additionalArguments: ['--strata-role=' + preload], partition: part, sandbox: true, contextIsolation: true, nodeIntegration: false, spellcheck: false, backgroundThrottling: false, devTools: !!DEV });

/** Each kind of page gets files from inside the app and nothing else. */
function serve(part, answer) {
  const s = session.fromPartition(part, { cache: false });
  s.setSpellCheckerEnabled(false);
  s.setPermissionRequestHandler((c, what, done, d) => done(what === 'media' && (part === 'ui' || part === 'audio') && /^https:\/\/(strata|audio)\.invalid\/?/.test(d.requestingUrl || d.securityOrigin || '')));
  s.setPermissionCheckHandler((c, what) => what === 'media' && (part === 'ui' || part === 'audio'));
  s.protocol.handle('https', async (r) => (await answer(r.url)) || new Response('', { status: 404 }));
  s.protocol.handle('http', () => new Response('', { status: 404 }));
}
function file(folder, name) {
  const type = TYPES[name.split('.').pop()];
  try { return type && /^[a-z0-9.-]+$/.test(name) ? new Response(fs.readFileSync(path.join(folder, name)), { headers: { 'content-type': type } }) : null; } catch (e) { return null; }
}

function openWindow() {
  if (win && !win.isDestroyed()) { win.show(); win.focus(); return; }
  ready = false;
  win = new BrowserWindow({ width: 440, height: 880, minWidth: 340, minHeight: 540, title: 'Strata', backgroundColor: '#3a1022', autoHideMenuBar: true, icon: path.join(icons, 'geode.png'), webPreferences: secure('ui', 'ui') });
  win.setContentProtection(!DEV);  // like the phone app: screenshots and screen sharing show nothing
  win.webContents.on('will-navigate', (e) => e.preventDefault());
  win.webContents.setWindowOpenHandler(() => ({ action: 'deny' }));
  win.webContents.on('did-finish-load', () => { ready = true; openInvite(); });
  win.on('close', (e) => { if (!quitting) { e.preventDefault(); win.hide(); hint(); } });
  win.loadURL(HOME + 'index.html');
}
function hint() {
  const file = path.join(app.getPath('userData'), 'hinted');
  if (MAC || fs.existsSync(file)) return;
  fs.writeFileSync(file, '');
  new Notification({ title: 'Strata is still running', body: 'So that people can reach you. To stop it, right-click its icon by the clock and choose Quit.' }).show();
}
function openInvite() { if (invite && ready) { run('app.open(' + JSON.stringify(invite) + ')'); invite = null; } }
function invited(url) { if (url && url.startsWith('strata:')) invite = url; openWindow(); openInvite(); }

ipcMain.on('native', async (e, method, a, b) => { e.returnValue = win && e.sender === win.webContents ? (await ask({ t: 'call', m: method, a, b })).a : '{}'; });

function wear(name) {
  if (!['geode', 'pebble', 'overlap'].includes(name)) return;
  const i = nativeImage.createFromPath(path.join(icons, name + '.png'));
  if (MAC) app.dock.setIcon(i); else if (win && !win.isDestroyed()) win.setIcon(i);
}

const shown = new Set();
function news(m) {
  if (!m.always && win && !win.isDestroyed() && win.isFocused()) return;
  const n = new Notification({ title: m.title, body: m.text });
  shown.add(n);  // or it is thrown away before it is clicked
  n.on('click', () => { openWindow(); if (m.calendar) run('app.calendar()'); });
  n.on('close', () => shown.delete(n));
  n.show();
  if (!MAC && win && !win.isDestroyed()) win.flashFrame(true);
}

// ---- calls ----
let ring;
function line(m) {
  run('app.changed()');
  if (m.ringing && !ring) { ring = new Notification({ title: 'Incoming call', body: 'Open Strata to answer', urgency: 'critical', timeoutType: 'never' }); ring.on('click', openWindow); ring.show(); openWindow(); if (MAC) app.dock.bounce('critical'); else win.flashFrame(true); }
  if (!m.ringing && ring) { ring.close(); ring = null; }
  const wanted = m.ringing ? 'ring' : m.talking ? 'talk' : '';
  if (!wanted) { if (audio) audio.destroy(); audio = null; return; }
  if (audio && audio.mode === wanted) return;
  if (audio) audio.destroy();
  audio = new BrowserWindow({ show: false, webPreferences: secure('audio', 'audio') });
  audio.mode = wanted;
  audio.loadURL('https://audio.invalid/audio.html#' + wanted);
}
ipcMain.on('mic', (e, b) => { if (audio && !audio.isDestroyed() && e.sender === audio.webContents) tell({ t: 'mic', a: Buffer.from(b).toString('base64') }); });

// ---- the wallet: its engine has a page of its own, never shown, which the screens cannot reach ----
function engine(m) {
  if (vault && vault.who !== m.who) { vault.destroy(); vault = null; }
  const go = () => vault.webContents.executeJavaScript(`vault.run(${[m.id, m.op, m.args, m.phrase].map((x) => JSON.stringify(x)).join(',')});0`).catch(() => {});
  if (vault) { vault.loading ? vault.webContents.once('did-finish-load', go) : go(); return; }
  vault = new BrowserWindow({ show: false, webPreferences: secure('vault', 'vault') });
  vault.who = m.who; vault.loading = true;
  vault.webContents.once('did-finish-load', () => { vault.loading = false; go(); });
  vault.loadURL('https://vault.invalid/index.html');
}
ipcMain.on('vault-http', async (e, id, url, method, body) => {
  if (!vault || e.sender !== vault.webContents) return;
  const r = await ask({ t: 'http', who: vault.who, m: method, a: url, b: body || '' });
  if (vault && !vault.isDestroyed() && e.sender === vault.webContents) vault.webContents.executeJavaScript(`vault.answer(${JSON.stringify(id)},${r.status},${JSON.stringify(r.a)});0`).catch(() => {});
});
ipcMain.on('vault-done', (e, job, result, phrase) => { if (vault && e.sender === vault.webContents) tell({ t: 'engineDone', id: job, a: result, b: phrase || '' }); });

/** A computer has no screen lock we can ask for, so the wallet has a password. It never enters the screens' own page. */
let prompt;
function password(m) {
  const answer = (a, b) => { tell({ t: 'answer', id: m.id, a, b }); };
  if (prompt) { answer('', 'Finish the confirmation that is already open.'); return; }
  let done = false;
  prompt = new BrowserWindow({ parent: win, modal: true, width: 400, height: m.fresh ? 400 : 300, useContentSize: true, resizable: false, minimizable: false, maximizable: false, title: 'Strata wallet', autoHideMenuBar: true, backgroundColor: '#3a1022', webPreferences: secure('prompt', 'prompt') });
  prompt.setContentProtection(!DEV);
  prompt.reply = (secret) => { done = true; answer(secret || '', secret ? '' : 'Not confirmed, so nothing was done.'); prompt.destroy(); prompt = null; };
  prompt.on('close', () => { if (!done) prompt.reply(''); });
  prompt.loadURL('https://prompt.invalid/prompt.html#' + encodeURIComponent((m.fresh ? '1' : '0') + m.why));
}
ipcMain.on('secret', (e, secret) => { if (prompt && e.sender === prompt.webContents) prompt.reply(String(secret)); });

// ---- life ----
app.on('second-instance', (e, argv) => invited(argv.find((a) => a.startsWith('strata:'))));
app.on('open-url', (e, url) => { e.preventDefault(); if (app.isReady()) invited(url); else invite = url; });
app.on('activate', openWindow);
app.on('window-all-closed', () => {});
app.on('before-quit', () => { quitting = true; if (core) core.stdin.end(); if (ble) ble.stdin.end(); });

app.whenReady().then(() => {
  const ui = path.join(inside, 'assets', 'ui');
  serve('ui', async (url) => {
    if (!url.startsWith(HOME)) return null;
    const name = url.slice(HOME.length);
    if (!/^(blob|thumb|face)\//.test(name)) return file(ui, name);
    const r = await ask({ t: 'picture', a: name });
    return r.kind ? new Response(Buffer.from(r.a, 'base64'), { headers: { 'content-type': r.kind } }) : null;
  });
  serve('vault', (url) => url.startsWith('https://vault.invalid/') && file(path.join(inside, 'assets', 'vault'), url.slice(22)));
  serve('audio', (url) => url.startsWith('https://audio.invalid/') && file(__dirname, url.slice(22).split('#')[0]));
  serve('prompt', (url) => url.startsWith('https://prompt.invalid/') && file(__dirname, url.slice(23).split('#')[0]));
  try { startCore(); } catch (e) { fatal(e.message); return; }
  invite = invite || process.argv.find((a) => a.startsWith('strata:'));
  Menu.setApplicationMenu(MAC ? Menu.buildFromTemplate([{ role: 'appMenu' }, { role: 'editMenu' }, { role: 'windowMenu' }]) : null);
  openWindow();
  if (!MAC) {
    tray = new Tray(nativeImage.createFromPath(path.join(icons, 'geode.png')).resize({ width: 16, height: 16 }));
    tray.setToolTip('Strata');
    tray.on('click', openWindow);
    tray.setContextMenu(Menu.buildFromTemplate([{ label: 'Open Strata', click: openWindow },
      { label: 'Start when I sign in', type: 'checkbox', checked: app.getLoginItemSettings().openAtLogin, click: (i) => app.setLoginItemSettings({ openAtLogin: i.checked }) }, { type: 'separator' }, { label: 'Quit', click: () => app.quit() }]));
  }
  // Rebuild connections at once after sleep or a change of network, instead of waiting for them to time out.
  const where = () => JSON.stringify(Object.values(os.networkInterfaces()).flat().filter((i) => !i.internal && !i.address.startsWith('fe80')).map((i) => i.address).sort());
  let here = where();
  powerMonitor.on('resume', () => { tell({ t: 'network' }); });
  setInterval(() => { const now = where(); if (now !== here) { here = now; tell({ t: 'network' }); } }, 10000);
});
