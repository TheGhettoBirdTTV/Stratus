// What only the Linux version does: keep its key with or without a keyring, start at sign-in, and quit without a panel icon.
//   APP=/opt/Strata/strata node test-linux.mjs SHOTS            needs no network
import { _electron } from 'playwright-core';
import { execFileSync, spawn } from 'node:child_process';
import { existsSync, mkdirSync, mkdtempSync, readFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
const out = process.argv[2] || 'shots', APP = process.env.APP, home = mkdtempSync(path.join(tmpdir(), 'home-')), root = process.getuid() === 0 ? ['--no-sandbox'] : [];
mkdirSync(out, { recursive: true });
let passed = 0;
const ok = (c, what) => { if (!c) throw new Error('FAILED: ' + what); passed++; console.log('ok ', what); };
const until = async (f, what, ms = 30000) => { for (const end = Date.now() + ms; !(await f()); await new Promise((r) => setTimeout(r, 200))) if (Date.now() > end) throw new Error('timed out: ' + what); };
const env = { ...process.env, HOME: home, XDG_CONFIG_HOME: '', XDG_DATA_HOME: '', XDG_CURRENT_DESKTOP: '', DESKTOP_SESSION: '', ...(process.env.KEYRING ? { XDG_CURRENT_DESKTOP: 'GNOME' } : {}) };
delete env.XDG_CONFIG_HOME; delete env.XDG_DATA_HOME;
const data = path.join(home, '.config', 'Strata');
const open = async () => { const app = await _electron.launch({ executablePath: APP, args: root, env, timeout: 60000 }); return { app, page: await app.firstWindow(), gone: new Promise((r) => app.on('close', r)) }; };
const enter = async (p, a, b) => { await p.getByLabel('Password', { exact: true }).fill(a); if (b !== undefined) await p.getByLabel('Same password again').fill(b); await p.getByRole('button', { name: 'Continue' }).click(); };
const main = async (app) => { let w; await until(() => (w = app.windows().find((x) => x.url().startsWith('https://strata.invalid'))), 'main window'); return w; };

let { app, page, gone } = await open();
if (process.env.KEYRING) {
  page = await main(app); ok(await app.evaluate(({ safeStorage }) => safeStorage.getSelectedStorageBackend()) === 'gnome_libsecret' && existsSync(path.join(data, 'master.bin')), 'with a keyring, the key is kept there and nothing is asked');
} else {
  await page.getByText('This desktop has no keyring').waitFor(); await page.screenshot({ path: path.join(out, 'l1-new-password.png') });
  await enter(page, 'short', 'short'); await page.getByText('at least 8').waitFor(); await enter(page, 'correct horse', 'correct house'); await page.getByText('not the same').waitFor(); ok(!existsSync(path.join(data, 'master.lock')), 'without a keyring it asks for a password, and refuses poor ones');
  await enter(page, 'correct horse', 'correct horse'); page = await main(app);
}
await page.getByLabel('Your name').fill('Ann'); await page.getByRole('button', { name: 'Start' }).click(); await page.getByRole('button', { name: 'You', exact: true }).waitFor(); await page.screenshot({ path: path.join(out, 'l2-main.png') }); ok(true, 'it opens');
ok(JSON.parse(await page.evaluate(() => Native.call('state', '', ''))).bluetooth, 'the Bluetooth network is part of it');
// Pressed on the real keyboard of the screen, because a key sent to the page would not pass through the window.
const window = execFileSync('xdotool', ['search', '--onlyvisible', '--name', '^Strata$'], { encoding: 'utf8' }).trim().split('\n').pop(); execFileSync('xdotool', ['windowfocus', '--sync', window]); execFileSync('xdotool', ['key', 'ctrl+q']); await gone; ok(true, 'Ctrl+Q quits');

({ app, page, gone } = await open());
if (!process.env.KEYRING) { await enter(page, 'wrong horse'); await until(() => app.windows().some((w) => w !== page && w.url().includes('prompt')), 'asked again'); page = app.windows().find((w) => w.url().includes('prompt')); await page.getByText('That is not the password').waitFor(); await page.screenshot({ path: path.join(out, 'l3-wrong.png') }); ok(true, 'a wrong password opens nothing'); await enter(page, 'correct horse'); }
page = await main(app); await page.getByRole('button', { name: 'You', exact: true }).waitFor(); ok(JSON.parse(await page.evaluate(() => Native.call('state', '', ''))).name === 'Ann', 'everything is still there the next time');
if (process.env.APPIMAGE_FILE) { const e = path.join(home, '.local/share/applications/strata.desktop'); execFileSync('desktop-file-validate', [e]); ok(readFileSync(e, 'utf8').includes(process.env.APPIMAGE_FILE), 'an AppImage puts itself in the menu'); }
spawn(APP, [...root, '--quit'], { env, stdio: 'ignore' }); await gone; ok(true, 'the menu entry can quit it too');
console.log(passed, 'Linux checks passed'); process.exit();
