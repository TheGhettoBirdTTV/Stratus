// The app lock: setting a password, locking, unlocking, and what is on disk. Needs the testable build (ci/testable.sh), and
// on Linux a keyring (ci/keyring.sh).   APP=path/to/Strata node test-lock.mjs SHOTS
import { _electron } from 'playwright-core';
import { existsSync, mkdirSync, mkdtempSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
const out = process.argv[2] || 'shots', APP = process.env.APP, dir = mkdtempSync(path.join(tmpdir(), 'lock-'));
mkdirSync(out, { recursive: true });
let passed = 0;
const ok = (c, what) => { if (!c) throw new Error('FAILED: ' + what); passed++; console.log('ok ', what); };
const until = async (f, what, ms = 30000) => { for (const end = Date.now() + ms; ; await new Promise((r) => setTimeout(r, 200))) { try { if (await f()) return; } catch (e) { if (Date.now() > end) throw e; } if (Date.now() > end) throw new Error('timed out: ' + what); } };
const open = async () => { const app = await _electron.launch({ executablePath: APP, args: ['--user-data-dir=' + dir, ...(process.platform === 'linux' && process.getuid() === 0 ? ['--no-sandbox'] : [])], env: { ...process.env, ...(process.env.KEYRING ? { XDG_CURRENT_DESKTOP: 'GNOME' } : {}) }, timeout: 60000 }); await app.evaluate(({ powerMonitor }) => { powerMonitor.getSystemIdleTime = () => 0; });  /* nobody touches a build machine, so it would lock by itself */ return { app, gone: new Promise((r) => app.on('close', r)) }; };
const window = async (app, what) => { let w; await until(() => (w = app.windows().find((x) => x.url().includes(what))), what); return w; };
const enter = async (app, a, b) => { const p = await window(app, 'prompt.invalid'); await p.getByLabel('Password', { exact: true }).fill(a); if (b !== undefined) await p.getByLabel('Same password again').fill(b); await p.getByRole('button', { name: 'Continue' }).click().catch((e) => { if (!p.isClosed()) throw e; }); await until(() => p.isClosed(), 'password window closes'); };
const has = (f) => existsSync(path.join(dir, f));

let { app, gone } = await open(), page = await window(app, 'strata.invalid');
await page.getByLabel('Your name').fill('Ann'); await page.getByRole('button', { name: 'Start' }).click();
const state = () => page.evaluate(() => JSON.parse(Native.call('state', '', '')));
await page.getByRole('button', { name: 'You', exact: true }).click(); await page.getByRole('button', { name: 'Profile and settings' }).click();
ok(has('master.bin') && !has('master.sealed'), 'without a password, the system alone keeps the key');
await page.getByRole('button', { name: 'Set a password' }).click(); await enter(app, 'correct horse', 'correct horse'); await page.getByText('now opens with your password').waitFor();
ok(has('master.sealed') && !has('master.bin'), 'with one, the key is sealed under it too'); await page.getByRole('button', { name: 'Lock now' }).scrollIntoViewIfNeeded().catch(() => {});  // only for the picture; the screen may be redrawn at that moment
await page.screenshot({ path: path.join(out, 'k1-settings.png') });
await page.getByRole('button', { name: 'Lock now' }).click(); await page.getByText('Strata is locked').waitFor(); await page.screenshot({ path: path.join(out, 'k2-locked.png') });
const s = await state(); ok(s.locked && !s.chats && !s.name && await page.evaluate(() => Native.call('invite', '', '')) === '{}' && await page.getByText('Ann').count() === 0, 'locked, nothing can be seen or done');
await page.getByRole('button', { name: 'Unlock' }).click(); await enter(app, 'wrong horse'); await until(async () => (await (await window(app, 'prompt.invalid')).getByText('not the password').count()) === 1, 'asked again'); ok((await state()).locked, 'a wrong password opens nothing');
await enter(app, 'correct horse'); await page.getByRole('button', { name: 'You', exact: true }).waitFor(); ok((await state()).name === 'Ann', 'the right one does');
await app.evaluate(({ powerMonitor }) => powerMonitor.emit('lock-screen')); await page.getByText('Strata is locked').waitFor(); ok(true, 'it locks when the computer does');
await page.getByRole('button', { name: 'Unlock' }).click(); await enter(app, 'correct horse'); await page.getByRole('button', { name: 'You', exact: true }).waitFor();
await page.evaluate(() => Native.call('lock', 'after 1', '')); await app.evaluate(({ powerMonitor }) => { powerMonitor.getSystemIdleTime = () => 61; }); await page.getByText('Strata is locked').waitFor(); ok(true, 'and when nobody is there');
await app.evaluate(({ app }) => app.quit()).catch(() => {}); await gone;

({ app, gone } = await open()); let p = await window(app, 'prompt.invalid'); ok(!app.windows().some((w) => w.url().includes('strata.invalid')), 'after a restart it asks before anything else'); await p.screenshot({ path: path.join(out, 'k3-start.png') });
await enter(app, 'correct horse'); page = await window(app, 'strata.invalid'); await page.getByRole('button', { name: 'You', exact: true }).waitFor(); ok((await state()).name === 'Ann', 'and everything is still there');
await page.evaluate(() => Native.call('lock', 'off', '')); await enter(app, 'wrong horse'); await page.getByText('Nothing was changed').waitFor(); ok(has('master.sealed'), 'it cannot be removed without knowing it');
await page.evaluate(() => Native.call('lock', 'off', '')); await enter(app, 'correct horse'); await page.getByText('password is gone').waitFor(); ok(has('master.bin') && !has('master.sealed'), 'but with it, it can');
await app.evaluate(({ app }) => app.quit()).catch(() => {}); await gone;
({ app, gone } = await open()); page = await window(app, 'strata.invalid'); await page.getByRole('button', { name: 'You', exact: true }).waitFor(); ok((await state()).name === 'Ann', 'and then it opens by itself again');
await app.evaluate(({ app }) => app.quit()).catch(() => {});
console.log(passed, 'lock checks passed'); process.exit();
