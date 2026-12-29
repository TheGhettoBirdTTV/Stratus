// Runs two copies of the desktop app against each other and drives their real windows.
//   node test.mjs SHOTS            this folder, with test settings from STRATA_DEV
//   APP=path/to/Strata node test.mjs SHOTS     an installed or packaged app, over the real Tor network
import { _electron } from 'playwright-core';
import { mkdirSync, mkdtempSync, writeFileSync, readdirSync, readFileSync, statSync, unlinkSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
const out = process.argv[2] || 'shots', APP = process.env.APP, PATIENCE = APP ? 240000 : 90000;
mkdirSync(out, { recursive: true });
let passed = 0;
const ok = (c, what) => { if (!c) throw new Error('FAILED: ' + what); passed++; console.log('ok ', what); };
const until = async (f, what, ms = PATIENCE) => { const end = Date.now() + ms; for (;;) { try { if (await f()) return; } catch (e) { if (Date.now() > end) throw e; } if (Date.now() > end) throw new Error('timed out: ' + what); await new Promise((r) => setTimeout(r, 300)); } };

async function open(name) {
  const dir = mkdtempSync(path.join(tmpdir(), 'strata-'));
  const args = ['--user-data-dir=' + dir, '--use-fake-ui-for-media-stream', '--use-fake-device-for-media-stream', ...(process.platform === 'linux' && (process.getuid() === 0 || !APP) ? ['--no-sandbox'] : [])];
  const app = await _electron.launch({ executablePath: APP || undefined, args: APP ? args : ['.', ...args], timeout: 60000, env: { ...process.env, STRATA_ADAPTER: name === 'Ann' ? 'hci0' : 'hci1' } });
  const page = await app.firstWindow(), problems = [];
  page.on('pageerror', (e) => problems.push(String(e))); page.on('console', (m) => { if (m.type() === 'error') problems.push(m.text()); });
  await page.getByLabel('Your name').fill(name); await page.getByRole('button', { name: 'Start' }).click();
  app.on('window', (w) => w.on('pageerror', (e) => problems.push(w.url() + ' ' + e)));
  const call = async (m, a = '', b = '') => { const r = JSON.parse(await page.evaluate(([m, a, b]) => Native.call(m, a, b), [m, String(a), String(b)])); if (r.error) throw new Error(r.error); return r; };
  return { app, page, dir, call, problems, tap: (n) => page.getByRole('button', { name: n, exact: true }).last().click(), see: (t) => until(async () => await page.getByText(t).count() > 0, t), shot: (n) => page.screenshot({ path: path.join(out, n + '.png') }) };
}
const everything = (d) => readdirSync(d, { recursive: true, withFileTypes: true }).filter((f) => f.isFile()).map((f) => path.join(f.parentPath, f.name));

const a = await open('Ann'), b = await open('Ben');
try {
  await a.shot('1-first'); ok(true, 'both windows open');
  await until(async () => (await a.call('state')).ready && (await b.call('state')).ready, 'connected to Tor');
  ok(true, 'both connect to ' + (APP ? 'the real Tor network' : 'the test network'));
  const invite = (await a.call('invite')).text, A = (await a.call('state')).fp, B = (await b.call('state')).fp;
  await b.call('add', invite); await a.see('wants to connect'); await a.tap('Accept'); await a.see('Connected. Say hello'); ok(true, 'an invite connects them');
  await a.page.locator('.chat', { hasText: 'Ben' }).click(); await a.page.getByLabel('Message', { exact: true }).fill('hello from the desktop'); await a.page.keyboard.press('Enter');
  await until(async () => (await b.call('chat', A)).messages.some((m) => m.text === 'hello from the desktop'), 'message'); await a.see(', delivered'); ok(true, 'Enter sends, and it arrives');
  // A file, through the core and back out to disk.
  const id = (await b.call('begin')).blob, data = Buffer.alloc(300000, 7); await b.call('bytes', id, data.subarray(0, 196608).toString('base64')); await b.call('bytes', id, data.subarray(196608).toString('base64'));
  await b.call('sendFile', A, [id, 'file', 'notes.bin', 'application/octet-stream', 0, 0, 0, '', '', ''].join('\n')); await a.see('Tap to download'); await a.page.locator('.doc').click();
  await until(async () => (await a.call('chat', B)).messages.some((m) => m.file && m.file.done), 'file'); const saved = path.join(a.dir, 'saved.bin');
  await a.app.evaluate(({ dialog }, p) => { dialog.showSaveDialog = async () => ({ canceled: false, filePath: p }); }, saved); await until(async () => (await a.page.locator('.doc').innerText()).endsWith('\n300 KB'), 'shown as here'); await a.page.locator('.doc').click(); await a.tap('Save to phone'); await until(() => statSync(saved).size === 300000, 'saved'); ok(readFileSync(saved).equals(data), 'a file arrives and can be saved');
  // A meeting and a call.
  await a.call('plan', B, ['', 'meeting', Date.now() + 86400000, 60, 'Coffee', ''].join('\n')); await until(async () => (await b.call('plans', A)).plans.length === 1, 'meeting'); ok(true, 'a meeting arrives');
  ok(JSON.parse(await a.page.evaluate(() => Native.call('tune', 'tone-harp', ''))).data.length > 50000 && await a.page.evaluate(() => Native.call('tune', '../main', '')) === '{}', 'its sounds can be heard before choosing'); await a.call('set', 'ring', 'ring-lantern'); await a.call('set', 'tone', 'tone-harp');
  await b.call('startCall', A); await a.see('Wants to talk'); await until(async () => { const w = a.app.windows().find((x) => x.url().includes('audio.invalid')); return w && await w.title() === 'ringing'; }, 'ringtone', 20000); ok(true, 'the chosen ringtone plays'); await a.tap('Answer'); await a.see('Mute');
  let loud = 0; await until(async () => { const l = await a.call('levels'); loud = Math.max(loud, l.me); return loud > 5 && l.peers.some((p) => p.level > 5); }, 'sound both ways', 60000); await a.shot('2-call'); ok(true, 'a call carries sound both ways'); await a.tap('Hang up'); await until(async () => !(await a.call('state')).call && await a.page.getByRole('button', { name: 'Hang up' }).count() === 0, 'call over');
  // The wallet and its password window.
  await a.page.keyboard.press('Escape'); await a.tap('You'); await a.tap('Wallet'); let w = a.app.waitForEvent('window'); await a.tap('Create a wallet'); let p = await w; await p.waitForLoadState();
  if (p.url().includes('vault')) p = await a.app.waitForEvent('window');
  await p.getByLabel('Wallet password', { exact: true }).fill('short'); await p.getByRole('button', { name: 'Continue' }).click(); ok(await p.getByText('at least 8').count() === 1, 'a short wallet password is refused'); await p.screenshot({ path: path.join(out, '3-password.png') });
  await p.getByLabel('Wallet password', { exact: true }).fill('correct horse'); await p.getByLabel('Same password again').fill('correct horse'); await p.getByRole('button', { name: 'Continue' }).click();
  const answer = async (word) => { let q; await until(async () => { q = a.app.windows().find((x) => x.url().includes('prompt.invalid')); return q && await q.getByLabel('Wallet password', { exact: true }).count(); }, 'password window'); await q.getByLabel('Wallet password', { exact: true }).fill(word); await q.getByRole('button', { name: 'Continue' }).click().catch((e) => { if (!q.isClosed()) throw e; }); };
  await until(async () => (await a.call('state')).wallet, 'wallet made'); await answer('correct horse'); await a.see('Write these words'); const words = await a.page.locator('.phrase li').allInnerTexts(); await a.shot('4-phrase'); ok(words.length === 12, 'a wallet is made'); await a.tap('I have written them down');
  await a.page.getByRole('button', { name: 'Show recovery phrase' }).click(); await answer('wrong horse'); await a.see('did not unlock'); ok(true, 'a wrong password shows nothing');
  const plain = everything(a.dir).filter((f) => { try { const t = readFileSync(f); return t.includes(words.slice(0, 3).join(' ')) || t.includes('hello from the desktop'); } catch (e) { return false; } }); ok(plain.length === 0, 'nothing readable on disk ' + plain);
  if (APP) { await until(async () => { const t = await a.page.locator('.chat.money').allInnerTexts(); return t.length === 3 && t.every((x) => /\n0 (BTC|ETH|SOL)/.test(x)); }, 'live balances', 180000).catch(async (e) => { console.log(await a.page.locator('.chat.money').allInnerTexts()); throw e; }); ok(true, 'the live networks answer for all three coins'); await a.shot('5-wallet'); }
  if (!APP) {  // see test/desktop.sh
    await a.page.setViewportSize({ width: 440, height: 880 }).catch(() => {}); await a.tap('Back'); writeFileSync(JSON.parse(process.env.STRATA_DEV).offline, ''); await a.see('No internet'); await a.call('send', B, 'still here?');
    await until(async () => (await b.call('chat', A)).messages.some((m) => m.text === 'still here?'), 'message over Bluetooth', 180000); ok((await a.call('chat', B)).nearby, 'without internet, messages go over Bluetooth'); await a.shot('7-bluetooth');
    unlinkSync(JSON.parse(process.env.STRATA_DEV).offline); await until(async () => { const c = await a.call('chat', B); return c.online && !c.nearby; }, 'back on the internet'); ok(true, 'and back again when it returns'); await a.tap('You'); await a.tap('Profile and settings');
  } else console.log('Bluetooth here:', JSON.stringify((await a.call('state')).bluetooth));
  await a.page.setViewportSize({ width: 1200, height: 800 }).catch(() => {}); await a.tap('Back'); await a.shot('6-wide');
  ok(!a.problems.length && !b.problems.length, 'no errors ' + [...a.problems, ...b.problems].slice(0, 4));
  console.log(passed, 'desktop checks passed');
} catch (e) {
  await a.shot('failed-a').catch(() => {}); await b.shot('failed-b').catch(() => {}); console.error(e, a.problems, b.problems); process.exitCode = 1;
} finally {
  for (const x of [a, b]) { await x.app.evaluate(({ app }) => app.quit()).catch(() => {}); }
  setTimeout(() => process.exit(), 3000);
}
