'use strict';
// The Mac, Windows and Linux app. It draws assets/ui, runs the core (native/net/desktop) as a program beside it, and does what
// only the computer can: windows, notifications, sound, files and keeping one key safe. No page here can reach any network.
require('./guard');
const { app, BrowserWindow, Menu, Notification, Tray, clipboard, dialog, ipcMain, nativeImage, powerMonitor, session, shell, systemPreferences } = require('electron');
const { spawn } = require('child_process');
const fs = require('fs'), os = require('os'), path = require('path');

const MAC = process.platform === 'darwin', WINDOWS = process.platform === 'win32', LINUX = process.platform === 'linux', HOME = 'https://strata.invalid/', RELEASES = 'https://github.com/TheGhettoBirdTTV/Stratus/releases';
const DEV = app.isPackaged ? null : JSON.parse(process.env.STRATA_DEV || '{}');  // test settings; an installed app has none
const inside = app.isPackaged ? process.resourcesPath : path.join(__dirname, '..'), icons = app.isPackaged ? path.join(process.resourcesPath, 'icons') : path.join(__dirname, 'icons');
const TYPES = { html: 'text/html', css: 'text/css', js: 'text/javascript', svg: 'image/svg+xml', woff2: 'font/woff2' };
const TUNE = /^(tone|ring)-[a-z]{1,20}$/;

// Chromium itself must stay silent too: with no name lookups and a proxy that is not there, nothing can leave around Tor.
for (const [k, v] of [['host-resolver-rules', 'MAP * ~NOTFOUND'], ['proxy-server', '127.0.0.1:9'], ['disable-background-networking'], ['disable-component-update'], ['disable-domain-reliability'],
  ['force-webrtc-ip-handling-policy', 'disable_non_proxied_udp'], ['autoplay-policy', 'no-user-gesture-required']]) app.commandLine.appendSwitch(k, v);
if (app.commandLine.hasSwitch('user-data-dir')) app.setPath('userData', app.commandLine.getSwitchValue('user-data-dir'));
if (!app.requestSingleInstanceLock() || process.argv.includes('--quit')) app.exit(0);
let win, tray, audio, vault, invite, quitting = false, ready = false;

// ---- the core ----
let core, asked = 0;
const waiting = new Map();
const tell = (m) => { if (core && core.stdin.writable) core.stdin.write(JSON.stringify(m) + '\n'); };
const ask = (m) => new Promise((ok) => { m.id = 'q' + ++asked; waiting.set(m.id, ok); tell(m); });

// ---- the key to everything, and the lock ----
const keys = require('./lock')(app.getPath('userData')), prefs = path.join(app.getPath('userData'), 'lock.json');
let master, away = false, after = 5;  // minutes without anyone here, then it locks; 0 for never
try { after = Number(JSON.parse(fs.readFileSync(prefs)).after) || 0; } catch (e) { /* the usual */ }

async function getMaster() {
  if (DEV && DEV.master) return DEV.master;
  if (keys.locked()) {
    for (let note = ''; ; note = 'That is not the password.') {
      const p = await appPassword(false, note);
      if (!p) return null;
      const key = keys.unlock(p);
      if (key) return key;
    }
  }
  if (!keys.isNew()) return keys.read();
  const key = require('crypto').randomBytes(32).toString('hex');
  if (keys.needed() && !LINUX) throw new Error('This computer has no safe place for keys, so Strata cannot start.');
  const p = keys.needed() ? await appPassword(true, '') : '';
  if (keys.needed() && !p) return null;
  keys.keep(key, p);
  return key;
}

/** Strata goes on receiving, but shows nothing and does nothing until the password is given. */
function lockNow() { if (!keys.locked() || away || !core) return; away = true; if (prompt) prompt.reply(''); tell({ t: 'lock', a: '1' }); run('app.changed()'); }
async function unlock() {
  if (!away || prompt) { if (prompt) prompt.focus(); return; }
  for (let note = ''; ; note = 'That is not the password.') {
    const p = await appPassword(false, note, win);
    if (!p) return;
    if (keys.unlock(p)) break;
  }
  away = false;
  tell({ t: 'lock', a: '' });
  run('app.changed()');
}
/** What the page may ask of the lock. The passwords themselves never pass through it. */
async function lockSettings(what) {
  if (what === 'now') { lockNow(); return; }
  if (/^after \d{1,3}$/.test(what)) { after = Number(what.slice(6)); fs.writeFileSync(prefs, JSON.stringify({ after })); return; }
  if (!['set', 'off'].includes(what) || prompt) return;
  if (keys.locked()) { const p = await appPassword(false, 'First, the password you have now.', win); if (!p) return; if (!keys.unlock(p)) { say('That is not the password. Nothing was changed.'); return; } }
  const p = what === 'set' ? await appPassword(true, '', win) : '';
  if (what === 'set' && !p) return;
  try { keys.keep(master, p); say(p ? 'Strata now opens with your password' : 'The password is gone'); } catch (e) { say(e.message); }
  run('app.changed()');
}

// ---- new versions of Strata: the core finds, checks and fetches them, and they are put in place when Strata ends ----
const updater = require('./update')({ exe: process.execPath, appimage: process.env.APPIMAGE });
let fetched, making, back = false, leaving = false;  // what is here and checked; its preparation; whether to open again; whether nothing is left to do
const make = () => making = making || updater.prepare(fetched.path, fetched.version).catch((e) => { making = null; throw e; });
/** Someone pressed the button: now, and open the new version afterwards. */
async function installNow(m) {
  if (making) return;
  fetched = m;
  try { await make(); back = true; app.quit(); } catch (e) {
    if (e.code === 126 || e.code === 127 && /dismissed|authori/i.test(e.message)) say('Not installed. It stays here for when you want it.');
    else { shell.openPath(m.path); say(MAC ? 'Strata could not replace itself. Drag the new one into your Applications folder.' : 'Strata could not install it by itself, so the installer was opened.'); }
  }
}
/** Otherwise it happens unnoticed when Strata is closed, unless the system wants a password for it. */
app.on('will-quit', (e) => {
  if (leaving || !making && (!fetched || updater.kind === 'deb')) return;
  e.preventDefault();
  const go = async () => (await make())(back), gone = !core || core.exitCode !== null ? null : new Promise((ok) => { core.once('exit', ok); setTimeout(ok, 15000); });
  Promise.resolve(gone).then(go).catch(() => { if (back) app.relaunch(); }).then(() => app.exit(0));  // not quit(): on a Mac that does nothing the second time
});

function startCore(key) {
  const bin = DEV && DEV.bin || path.join(app.isPackaged ? process.resourcesPath : __dirname, 'bin'), exe = WINDOWS ? '.exe' : '';
  core = spawn(path.join(bin, 'strata-core' + exe), [], { stdio: ['pipe', 'pipe', 'ignore'], windowsHide: true });
  tell({ Dir: path.join(app.getPath('userData'), 'data'), Master: key, Tor: DEV && DEV.tor || path.join(bin, 'tor', 'tor' + exe), TorConfig: DEV && DEV.torConfig || '', Version: app.isPackaged ? app.getVersion() : DEV.version || '', Update: updater.file });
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
function online() { const virtual = LINUX ? /^(docker|br-|veth|virbr|vmnet|vboxnet|lxc|lxd|cni|podman|tun|tap|wg|tailscale|zt)/ : /^(vEthernet \((Default|WSL)|vmnet|VMware|VirtualBox|vboxnet|bridge|docker|awdl|llw|utun)/i; return !(DEV && DEV.offline && fs.existsSync(DEV.offline)) && Object.entries(os.networkInterfaces()).some(([n, l]) => !virtual.test(n) && l.some((i) => !i.internal && !/^(fe80|169\.254)/.test(i.address))); }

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
    case 'changed': run('app.changed()'); if (MAC) app.dock.setBadge(m.unread ? String(m.unread) : ''); else if (LINUX) app.setBadgeCount(m.unread || 0); break;
    case 'line': line(m); break;
    case 'play': if (robot) speech.hear(Buffer.from(m.a, 'base64'), m.who); else if (audio && !audio.isDestroyed()) audio.webContents.send('play', Buffer.from(m.a, 'base64')); break;
    case 'say': speech.say(m.text).then((b) => tell({ t: 'answer', id: m.id, a: b.toString('base64'), b: '' }), (e) => tell({ t: 'answer', id: m.id, a: '', b: e.message })); break;
    case 'news': news(m); break;
    case 'updateReady': fetched = m.path ? m : null; news({ title: 'Strata ' + m.version + ' is ready', text: updater.kind === 'deb' ? 'Open Strata to install it' : 'Open Strata to restart it, or it is installed when you quit', sound: '' }); break;
    case 'install': installNow(m); break;
    case 'radio': radio(m.a); break;
    case 'askBluetooth': if (LINUX) { if (m.state === 'off' && ble) ble.stdin.write('power\n'); else say('Your system does not let Strata use Bluetooth. Look in its Bluetooth settings.'); } else shell.openExternal(MAC ? 'x-apple.systempreferences:com.apple.preference.security?Privacy_Bluetooth' : 'ms-settings:bluetooth'); break;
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
  if (LINUX) win.webContents.on('before-input-event', (e, k) => { if (k.type === 'keyDown' && k.control && k.key.toLowerCase() === 'q') app.quit(); });  // not every Linux desktop shows the icon in the panel
  if (WINDOWS) win.on('session-end', () => { leaving = true; });
  win.on('close', (e) => { if (!quitting) { e.preventDefault(); win.hide(); hint(); } });
  win.loadURL(HOME + 'index.html');
}
function hint() {
  const file = path.join(app.getPath('userData'), 'hinted');
  if (MAC || fs.existsSync(file)) return;
  fs.writeFileSync(file, '');
  new Notification({ title: 'Strata is still running', body: 'So that people can reach you. To stop it, ' + (LINUX ? 'press Ctrl+Q in its window.' : 'right-click its icon by the clock and choose Quit.') }).show();
}
function openInvite() { if (invite && ready) { run('app.open(' + JSON.stringify(invite) + ')'); invite = null; } }
function invited(url) { if (url && url.startsWith('strata:')) invite = url; if (!core) { if (prompt) prompt.focus(); return; } openWindow(); openInvite(); }

ipcMain.on('native', async (e, method, a, b) => { 
  if (!win || e.sender !== win.webContents) { e.returnValue = '{}'; return; }
  if (method === 'tune') { e.returnValue = JSON.stringify(TUNE.test(a) ? { data: tune(a).toString('base64') } : {}); return; }
  if (method === 'lock') { e.returnValue = JSON.stringify({ on: keys.locked(), needed: keys.needed(), after }); if (a) lockSettings(a); return; }
  if (method === 'aiConnect') { e.returnValue = JSON.stringify(connect(a, b)); return; }
  if (method === 'unlock') { e.returnValue = '{}'; unlock(); return; }
  e.returnValue = (await ask({ t: 'call', m: method, a, b })).a;
});
/** Claude and ChatGPT on this computer: whether they know of Strata, and changing that. */
function connect(who, on) {
  try {
    const bin = DEV && DEV.bin || path.join(app.isPackaged ? process.resourcesPath : __dirname, 'bin'), c = require('./connect')(app.getPath('userData'), path.join(app.getPath('userData'), 'data'), path.join(bin, 'strata-core' + (WINDOWS ? '.exe' : '')), DEV && DEV.home || undefined);
    if (away) return {};
    if (who) c.set(who === 'claude' ? 'claude' : 'chatgpt', on === '1');
    else if (fs.existsSync(c.bridge)) c.refresh();
    return c.state();
  } catch (e) { return { error: e.message }; }
}
const tune = (name) => fs.readFileSync(path.join(inside, 'assets', 'ui', name + '.wav'));

function wear(name) {
  if (!['geode', 'pebble', 'overlap'].includes(name)) return;
  const i = nativeImage.createFromPath(path.join(icons, name + '.png'));
  if (MAC) app.dock.setIcon(i); else if (win && !win.isDestroyed()) win.setIcon(i);
}

const shown = new Set();
function news(m) {
  if (!m.always && win && !win.isDestroyed() && win.isFocused()) return;
  const n = new Notification({ title: m.title, body: m.text, silent: !!m.sound });  // with a sound of our own, the system's stays quiet
  if (TUNE.test(m.sound)) run(`app.chime(${JSON.stringify(m.sound)})`);
  shown.add(n);  // or it is thrown away before it is clicked
  n.on('click', () => { openWindow(); if (m.calendar) run('app.calendar()'); });
  n.on('close', () => shown.delete(n));
  n.show();
  if (!MAC && win && !win.isDestroyed()) win.flashFrame(true);
}

// ---- calls ----
let ring, robot = false;
const speech = require('./speech')(path.join(DEV && DEV.bin || path.join(app.isPackaged ? process.resourcesPath : __dirname, 'bin'), 'speech'), (m) => tell(m.failed ? { t: 'speechFailed' } : { t: 'speech', a: m.text, who: m.who }));
function line(m) {
  run('app.changed()');
  if (m.ringing && !ring) { ring = new Notification({ title: 'Incoming call', body: 'Open Strata to answer', silent: true, urgency: 'critical', timeoutType: 'never' }); ring.on('click', openWindow); ring.show(); openWindow(); if (MAC) app.dock.bounce('critical'); else win.flashFrame(true); }
  if (!m.ringing && ring) { ring.close(); ring = null; }
  robot = !!(m.robot && m.talking);  // then our microphone stays closed, and what the others say is written down
  if (!robot) speech.close();
  const wanted = m.ringing && !m.robot ? 'ring' : m.talking && !m.robot ? 'talk' : '';
  if (!wanted) { if (audio) audio.destroy(); audio = null; return; }
  if (audio && audio.mode === wanted) return;
  if (audio) audio.destroy();
  audio = new BrowserWindow({ show: false, webPreferences: secure('audio', 'audio') });
  audio.mode = wanted;
  const mine = audio, song = m.ring || 'ring-geode';
  if (wanted === 'ring' && TUNE.test(song)) audio.webContents.once('did-finish-load', () => { if (!mine.isDestroyed()) mine.webContents.send('ring', tune(song)); });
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
  prompt = new BrowserWindow({ parent: win, modal: true, width: 400, height: m.fresh ? 400 : m.detail ? 410 : 300, useContentSize: true, resizable: false, minimizable: false, maximizable: false, title: 'Strata wallet', autoHideMenuBar: true, backgroundColor: '#3a1022', webPreferences: secure('prompt', 'prompt') });
  prompt.setContentProtection(!DEV);
  prompt.reply = (secret) => { done = true; answer(secret || '', secret ? '' : 'Not confirmed, so nothing was done.'); prompt.destroy(); prompt = null; };
  prompt.on('close', () => { if (!done) prompt.reply(''); });
  prompt.loadURL('https://prompt.invalid/prompt.html#' + encodeURIComponent((m.fresh ? '1' : '0') + m.why + '\n' + (m.detail || '')));
}
ipcMain.on('secret', (e, secret) => { if (prompt && e.sender === prompt.webContents) prompt.reply(String(secret)); });

/** The password for Strata itself, where someone wants one or Linux has no keyring. */
function appPassword(fresh, note, over) {
  return new Promise((ok) => {
    let done = false;
    const w = prompt = new BrowserWindow({ ...(over && !over.isDestroyed() && over.isVisible() ? { parent: over, modal: true } : {}), width: 400, height: fresh ? 420 : 300, useContentSize: true, resizable: false, minimizable: false, maximizable: false, title: 'Strata', autoHideMenuBar: true, icon: path.join(icons, 'geode.png'), backgroundColor: '#3a1022', webPreferences: secure('prompt', 'prompt') });
    w.reply = (secret) => { done = true; w.destroy(); prompt = null; ok(secret); };
    w.on('close', () => { if (!done) w.reply(''); });
    w.loadURL('https://prompt.invalid/prompt.html#' + encodeURIComponent((fresh ? keys.needed() ? '3' : '4' : '2') + note));
  });
}

// ---- Linux: what the other systems do for an app by themselves ----
const share = (...p) => path.join(process.env.XDG_DATA_HOME || path.join(os.homedir(), '.local', 'share'), ...p), startup = path.join(process.env.XDG_CONFIG_HOME || path.join(os.homedir(), '.config'), 'autostart', 'strata.desktop');
const entry = () => { const exe = '"' + (process.env.APPIMAGE || process.execPath).replace(/(["`$\\])/g, '\\$1').replace(/%/g, '%%') + '"'; return `[Desktop Entry]\nType=Application\nName=Strata\nComment=Private messages and calls, with no server\nExec=${exe} %u\nIcon=${process.env.APPIMAGE ? share('icons', 'strata.png') : 'strata'}\nTerminal=false\nStartupWMClass=Strata\nCategories=Network;InstantMessaging;\nMimeType=x-scheme-handler/strata;\nActions=Quit;\n\n[Desktop Action Quit]\nName=Quit Strata\nExec=${exe} --quit\n`; };
function put(file, data) { try { if (fs.existsSync(file) && fs.readFileSync(file).equals(Buffer.from(data))) return; fs.mkdirSync(path.dirname(file), { recursive: true }); fs.writeFileSync(file, data); } catch (e) { /* only a convenience */ } }
/** An AppImage is one file that nothing knows about. This puts it in the menu, and lets invite links open it. */
function integrate() {
  if (!process.env.APPIMAGE || fs.existsSync('/usr/share/applications/strata.desktop')) return;
  put(share('icons', 'strata.png'), fs.readFileSync(path.join(icons, 'icon.png')));
  put(share('applications', 'strata.desktop'), entry());
}
const startsAtLogin = () => LINUX ? fs.existsSync(startup) : app.getLoginItemSettings().openAtLogin;
function startAtLogin(yes) { if (!LINUX) app.setLoginItemSettings({ openAtLogin: yes }); else if (yes) put(startup, entry()); else fs.rmSync(startup, { force: true }); }

if (LINUX) integrate();
app.setAsDefaultProtocolClient('strata');

// ---- life ----
app.on('second-instance', (e, argv) => quitting ? back = back || !argv.includes('--quit') : argv.includes('--quit') ? app.quit() : invited(argv.find((a) => a.startsWith('strata:'))));
app.on('open-url', (e, url) => { e.preventDefault(); if (app.isReady()) invited(url); else invite = url; });
app.on('activate', () => { if (core) openWindow(); });
app.on('window-all-closed', () => {});
app.on('before-quit', () => { quitting = true; speech.close(); if (core) core.stdin.end(); if (ble) ble.stdin.end(); });

app.whenReady().then(async () => {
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
  try { master = await getMaster(); if (!master) { app.exit(0); return; } startCore(master); } catch (e) { fatal(e.message); return; }
  setInterval(() => { if (after && powerMonitor.getSystemIdleTime() >= after * 60) lockNow(); }, 10000);
  powerMonitor.on('lock-screen', lockNow);
  powerMonitor.on('suspend', lockNow);
  powerMonitor.on('shutdown', () => { leaving = true; });
  connect('');  // after an update, the copy that others start is updated too
  invite = invite || process.argv.find((a) => a.startsWith('strata:'));
  Menu.setApplicationMenu(MAC ? Menu.buildFromTemplate([{ role: 'appMenu' }, { role: 'editMenu' }, { role: 'windowMenu' }]) : null);
  openWindow();
  if (!MAC) {
    tray = new Tray(nativeImage.createFromPath(path.join(icons, 'geode.png')).resize(LINUX ? { width: 24, height: 24 } : { width: 16, height: 16 }));
    tray.setToolTip('Strata');
    tray.on('click', openWindow);
    tray.setContextMenu(Menu.buildFromTemplate([{ label: 'Open Strata', click: openWindow }, { label: 'Lock Strata', click: lockNow },
      { label: 'Start when I sign in', type: 'checkbox', checked: startsAtLogin(), click: (i) => startAtLogin(i.checked) }, { type: 'separator' }, { label: 'Quit', click: () => app.quit() }]));
  }
  // Rebuild connections at once after sleep or a change of network, instead of waiting for them to time out.
  const where = () => JSON.stringify(Object.values(os.networkInterfaces()).flat().filter((i) => !i.internal && !i.address.startsWith('fe80')).map((i) => i.address).sort());
  let here = where();
  powerMonitor.on('resume', () => { tell({ t: 'network' }); });
  setInterval(() => { const now = where(); if (now !== here) { here = now; tell({ t: 'network' }); } }, 10000);
});
