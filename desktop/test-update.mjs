// Puts a real build in place of an older copy of itself, the way an update does. Usage: test-update.mjs DIST
// The older copy carries a mark that is gone afterwards. On Windows and Linux with a .deb this installs Strata on this computer.
import { createRequire } from 'module';
import { spawn, execFileSync } from 'child_process';
import crypto from 'crypto';
import fs from 'fs';
import os from 'os';
import path from 'path';
const make = createRequire(import.meta.url)('./update.js'), dist = path.resolve(process.argv[2]), version = JSON.parse(fs.readFileSync(new URL('./package.json', import.meta.url))).version;
const ok = (c, what) => { if (!c) { console.log('FAILED:', what); process.exit(1); } console.log('ok ', what); };
const until = async (f, what, s = 90) => { for (let i = 0; i < s * 2; i++) { if (f()) return ok(true, what); await new Promise((r) => setTimeout(r, 500)); } ok(false, what); };
const room = fs.mkdtempSync(path.join(os.tmpdir(), 'strata update '));  // with a space, like many real folders
/** The file as the core would leave it: in a folder named after its hash. */
const fetched = (name) => { const b = fs.readFileSync(path.join(dist, name)), d = path.join(room, crypto.createHash('sha256').update(b).digest('hex')); fs.mkdirSync(d, { recursive: true }); fs.writeFileSync(path.join(d, name), b); return path.join(d, name); };
const fails = async (f) => { try { await f(); return false; } catch (e) { console.log('   ' + e.message.split('\n')[0]); return true; } };
const processes = () => process.platform === 'win32' ? execFileSync('tasklist', { encoding: 'utf8' }) : execFileSync('ps', ['-axww', '-o', 'args'], { encoding: 'utf8' });

if (process.platform === 'darwin') {
  const app = path.join(room, 'Strata.app'), exe = path.join(app, 'Contents', 'MacOS', 'Strata'), mark = path.join(app, 'Contents', 'old'), u = make({ exe });
  ok(u.file === 'Strata-mac.dmg', 'a Mac gets the disk image');
  const dmg = fetched(u.file), disk = path.join(room, 'disk');
  execFileSync('hdiutil', ['attach', '-nobrowse', '-readonly', '-mountpoint', disk, dmg]); execFileSync('ditto', [path.join(disk, 'Strata.app'), app]); execFileSync('hdiutil', ['detach', disk]);
  fs.writeFileSync(mark, '');
  ok(await fails(() => u.prepare(dmg, '9.9.9')) && fs.existsSync(mark) && fs.readdirSync(room).every((n) => !n.startsWith('.Strata')), 'a disk image with another version is refused, and nothing is left behind');
  const broken = path.join(room, 'broken.dmg'); fs.writeFileSync(broken, 'no');
  ok(await fails(() => u.prepare(broken, version)) && fs.existsSync(mark), 'so is one that does not open');
  const place = await u.prepare(dmg, version);
  ok(fs.existsSync(mark), 'until the last step the old one stays');
  await place(false);
  ok(!fs.existsSync(mark) && fs.existsSync(exe) && fs.readdirSync(room).every((n) => !n.startsWith('.Strata')), 'then the new one is in its place, and the old one is gone');
  execFileSync('codesign', ['--verify', '--deep', '--strict', app]);
  execFileSync(exe, ['--quit', '--user-data-dir=' + path.join(room, 'data')], { timeout: 60000, stdio: 'ignore' });
  ok(true, 'its signature is whole and it runs');
} else if (process.platform === 'win32') {
  const home = path.join(process.env.LOCALAPPDATA, 'Programs', 'strata'), exe = path.join(home, 'Strata.exe'), mark = path.join(home, 'old.txt'), u = make({ exe });
  ok(u.file === 'Strata-windows-setup.exe', 'Windows gets the installer');
  const setup = fetched(u.file);
  execFileSync(setup, ['/S']); await until(() => fs.existsSync(exe), 'an older one is installed');
  fs.writeFileSync(mark, '');
  await (await u.prepare(setup, version))(false);
  await until(() => !fs.existsSync(mark) && fs.existsSync(exe), 'the new one takes its place without a question');
  await new Promise((r) => setTimeout(r, 8000));
  ok(!processes().includes('Strata.exe'), 'and stays closed if Strata was closed');
  fs.writeFileSync(mark, '');
  await (await u.prepare(setup, version))(true);
  await until(() => !fs.existsSync(mark) && processes().includes('Strata.exe'), 'or opens again after a restart from the settings');
  execFileSync('taskkill', ['/F', '/IM', 'Strata.exe']);
} else {
  const arm = process.arch === 'arm64' ? '-arm64' : '', one = path.join(room, 'My Strata.AppImage'), u = make({ exe: '/tmp/.mount/strata', appimage: one });
  ok(u.file === `Strata-linux${arm}.AppImage`, 'an AppImage gets an AppImage');
  const next = path.join(room, 'next'); fs.writeFileSync(next, '#!/bin/sh\necho "$APPIMAGE" > "$(dirname "$0")/ran"\nsleep 1\n');
  fs.writeFileSync(one, 'old', { mode: 0o755 });
  // This process has to end before the new one opens, so another one plays the old version.
  const old = spawn(process.execPath, ['-e', `const u = require(${JSON.stringify(path.resolve('update.js'))})({ exe: '/x', appimage: ${JSON.stringify(one)} }); u.prepare(${JSON.stringify(next)}, '1.0.0').then((p) => p(true)).then(() => setTimeout(() => {}, 1500))`], { env: { ...process.env, APPIMAGE: one }, stdio: 'inherit', cwd: path.dirname(new URL(import.meta.url).pathname) });
  await until(() => fs.readFileSync(one, 'utf8') !== 'old', 'it takes the place of the old file');
  ok(!fs.existsSync(path.join(room, 'ran')) && old.exitCode === null, 'and waits until the old one has ended');
  await until(() => fs.existsSync(path.join(room, 'ran')), 'before it opens');
  ok(fs.readFileSync(path.join(room, 'ran'), 'utf8') === '\n', 'without the old one\'s settings');
  if (fs.existsSync(path.join(dist, `Strata-linux${arm}.deb`))) {
    const d = make({ exe: '/opt/Strata/strata', pkexec: 'sudo' }), deb = fetched(d.file);  // sudo in place of the question for a password
    ok(d.file === `Strata-linux${arm}.deb`, 'a package gets a package');
    const bad = path.join(room, '0'.repeat(64), d.file); fs.mkdirSync(path.dirname(bad)); fs.copyFileSync(deb, bad);
    execFileSync('sudo', ['mkdir', '-p', '/opt/Strata']);
    ok(await fails(() => d.prepare(bad, version)), 'a package that is not the checked one is refused');
    await d.prepare(deb, version);
    ok(execFileSync('dpkg-query', ['-W', '-f', '${Version}', 'strata'], { encoding: 'utf8' }) === version, 'the checked one is installed');
  }
}
try { fs.rmSync(room, { recursive: true, force: true, maxRetries: 10, retryDelay: 1000 }); } catch (e) { /* Windows: the installer may still be ending */ }
console.log('\nThe update takes its place.');
process.exit(0);
