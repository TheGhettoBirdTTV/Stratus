// The whole way, for real: an installed copy with a lower version number finds the newest release through Tor, checks it,
// fetches it and is replaced by it.   APP=path/to/Strata node test-live-update.mjs SHOTS
// It needs a published release with its signed list (ci/sign-update.sh). See .github/workflows/update-check.yml.
import { _electron } from 'playwright-core';
import { execFileSync } from 'node:child_process';
import crypto from 'node:crypto';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
const out = process.argv[2] || 'shots', APP = path.resolve(process.env.APP), WINDOWS = process.platform === 'win32', MAC = process.platform === 'darwin', IMAGE = APP.endsWith('.AppImage');
fs.mkdirSync(out, { recursive: true });
const ok = (c, what) => { if (!c) throw new Error('FAILED: ' + what); console.log('ok ', what); };
const wait = (ms) => new Promise((r) => setTimeout(r, ms));
const until = async (f, what, s) => { const end = Date.now() + s * 1000; for (;;) { const r = await f(); if (r) return r; if (Date.now() > end) throw new Error('timed out: ' + what); await wait(1000); } };
const hash = (f) => crypto.createHash('sha256').update(fs.readFileSync(f)).digest('hex');
/** The version that is installed now, as the system sees it. */
const installed = () => { try {
  if (MAC) return execFileSync('plutil', ['-extract', 'CFBundleShortVersionString', 'raw', path.join(APP, '..', '..', 'Info.plist')], { encoding: 'utf8' }).trim();
  if (WINDOWS) return execFileSync('powershell', ['-NoProfile', '-Command', `(Get-Item '${APP}').VersionInfo.ProductVersion`], { encoding: 'utf8' }).trim().split('.').slice(0, 3).join('.');
  return IMAGE ? hash(APP) : execFileSync('dpkg-query', ['-W', '-f', '${Version}', 'strata'], { encoding: 'utf8' });
} catch (e) { return ''; } };
const running = () => (WINDOWS ? execFileSync('tasklist', { encoding: 'utf8' }) : execFileSync('ps', ['-axww', '-o', 'args'], { encoding: 'utf8' })).split('\n').filter((l) => WINDOWS ? l.startsWith('Strata.exe') : l.includes(IMAGE ? '/strata' : APP) && !l.includes('test-live')).length;

const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'strata-')), before = installed();
const app = await _electron.launch({ executablePath: APP, args: ['--user-data-dir=' + dir], timeout: 90000 }), page = await app.firstWindow();
await page.getByLabel('Your name').fill('Old'); await page.getByRole('button', { name: 'Start' }).click();
const state = async () => JSON.parse(await page.evaluate(() => Native.call('state', '', ''))).update;
let u = await state(); ok(u.now === await app.evaluate(({ app }) => app.getVersion()), 'this is Strata ' + u.now);
let shown = '';
u = await until(async () => { const s = await state(), t = s.state + ' ' + s.version + ' ' + Math.floor(s.percent / 10) * 10; if (t !== shown) console.log('   ', new Date().toISOString().slice(11, 19), shown = t); return s.state === 'ready' && s; }, 'an update', 1500);
ok(u.version !== u.now, 'it found, checked and fetched ' + u.version + ' by itself');
await page.screenshot({ path: path.join(out, 'update-home.png') });
const files = fs.readdirSync(path.join(dir, 'data', 'update')), file = path.join(dir, 'data', 'update', files[0], fs.readdirSync(path.join(dir, 'data', 'update', files[0]))[0]);
ok(files.length === 1 && hash(file) === files[0], 'the file is the one that was signed: ' + path.basename(file));
const over = new Promise((r) => app.process().once('exit', r));
await page.getByRole('button', { name: 'Restart', exact: true }).click();
await until(async () => Promise.race([over.then(() => true), wait(500)]), 'the old one ends', 300).catch(async (e) => {
  if (!WINDOWS) console.log(execFileSync('ps', ['-axww', '-o', 'pid,ppid,etime,args'], { encoding: 'utf8' }).split('\n').filter((l) => /hdiutil|diskimage|ditto|codesign|Strata/i.test(l)).join('\n').slice(0, 4000));
  await page.screenshot({ path: path.join(out, 'stuck.png'), timeout: 5000 }).catch(() => {});
  throw e;
});
await until(() => { const v = installed(); return IMAGE ? v === files[0] : v === u.version; }, 'the new one in its place', 180);
ok(true, `${IMAGE ? before.slice(0, 8) : before} became ${IMAGE ? files[0].slice(0, 8) : installed()}`);
await until(() => running() > 0, 'the new one opens', 90); await wait(5000);
ok(running() > 0, 'and it opened again by itself');
try { WINDOWS ? execFileSync('taskkill', ['/F', '/IM', 'Strata.exe']) : execFileSync('pkill', ['-f', IMAGE ? 'strata' : APP]); } catch (e) { /* ended */ }
console.log('\nAn old Strata became the newest one.');
process.exit(0);
