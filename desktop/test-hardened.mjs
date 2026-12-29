// The app people get: it starts, and other programs cannot make it run something of theirs or read its windows.
//   node test-hardened.mjs PATH/TO/Strata
import { spawn } from 'node:child_process';
import { copyFileSync, cpSync, existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { createConnection } from 'node:net';
import { tmpdir } from 'node:os';
import path from 'node:path';
const APP = path.resolve(process.argv[2]), home = mkdtempSync(path.join(tmpdir(), 'hard-')), mark = path.join(home, 'ran'), evil = path.join(home, 'evil.js'), LINUX = process.platform === 'linux';
let passed = 0;
const ok = (c, what) => { if (!c) { console.error('FAILED: ' + what); process.exit(1); } passed++; console.log('ok ', what); };
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
writeFileSync(evil, `require('fs').writeFileSync(${JSON.stringify(mark)}, 'x')`);
let n = 0;
function start(args = [], env = {}, exe = APP) {
  const data = path.join(home, 'd' + ++n), p = spawn(exe, ['--user-data-dir=' + data, ...(LINUX && process.getuid() === 0 ? ['--no-sandbox'] : []), ...args], { env: { ...process.env, ...env }, stdio: ['ignore', 'pipe', 'pipe'] });
  p.data = data; p.said = ''; p.over = new Promise((r) => p.on('exit', (c) => { p.done = true; r(c); })); p.stdout.on('data', (b) => { p.said += b; }); p.stderr.on('data', (b) => { p.said += b; });
  return p;
}
const end = async (p) => { if (!p.done) { p.kill('SIGKILL'); await p.over; } };
const listens = (port) => new Promise((r) => { const c = createConnection({ port, host: '127.0.0.1' }); c.on('connect', () => { c.destroy(); r(true); }); c.on('error', () => r(false)); });

let p = start();
for (let i = 0; i < 60 && !p.done && !existsSync(path.join(p.data, 'data')) && !(LINUX && p.said.includes('prompt')); i++) await sleep(1000);
await sleep(3000);
// A Linux without a keyring first asks for a password, and only starts its core after that.
ok(!p.done && (existsSync(path.join(p.data, 'data', 'identities.txt')) || LINUX && !process.env.KEYRING), 'it starts'); await end(p);

p = start([evil], { ELECTRON_RUN_AS_NODE: '1' }); await sleep(6000); ok(!existsSync(mark), 'it cannot be used to run a script'); await end(p);
p = start([], { NODE_OPTIONS: '--require ' + JSON.stringify(evil) }); await sleep(6000); ok(!existsSync(mark), 'nor made to load one'); await end(p);
for (const [flag, port] of [['--inspect=', 19331], ['--inspect-brk=', 19332], ['--remote-debugging-port=', 19333], ['--Remote-Debugging-Port=', 19334]]) {
  p = start([flag + port]); let open = false; for (let i = 0; i < 16 && !p.done; i++) { await sleep(500); open ||= await listens(port); }
  ok(!open && p.done, 'it does not start with ' + flag.slice(0, -1)); await end(p);
}
// A changed program file. Linux has no such check in Electron: there, files in /opt belong to the system.
if (!LINUX) {
  const mac = process.platform === 'darwin', root = mac ? path.resolve(APP, '../../..') : path.dirname(APP), copy = path.join(home, mac ? 'Strata.app' : 'copy');
  cpSync(root, copy, { recursive: true, verbatimSymlinks: true });
  const exe = mac ? path.join(copy, 'Contents/MacOS/Strata') : path.join(copy, path.basename(APP)), asar = path.join(copy, mac ? 'Contents/Resources' : 'resources', 'app.asar'), b = readFileSync(asar), at = b.lastIndexOf('will-navigate');
  if (at < 0) throw new Error('nothing to change'); b[at] ^= 1; writeFileSync(asar, b);
  p = start([], {}, exe); for (let i = 0; i < 40 && !p.done; i++) await sleep(500);
  ok(p.done || !existsSync(path.join(p.data, 'data')), 'with a changed program file it does not run'); await end(p);
  rmSync(path.join(path.dirname(asar), 'app.asar')); p = start([], {}, exe); await sleep(5000); ok(p.done || !existsSync(path.join(p.data, 'data')), 'nor without it'); await end(p);
}
console.log(passed, 'checks of the finished app passed');
rmSync(home, { recursive: true, force: true, maxRetries: 5 });
process.exit();
