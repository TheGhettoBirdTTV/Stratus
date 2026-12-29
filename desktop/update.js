'use strict';
// Puts a new version of Strata in place. By the time a file gets here, the core has checked it against the signed list of the
// release (native/net/transport/update.go), and its folder is named after its SHA-256.
const { spawn } = require('child_process');
const fs = require('fs'), os = require('os'), path = require('path');

/** exe: the program that is running. appimage: the file it came from, on a Linux without packages. */
module.exports = ({ exe, appimage, platform = process.platform, arch = process.arch, pkexec = 'pkexec' }) => {
  const kind = platform === 'win32' ? 'win' : platform === 'darwin' ? 'mac' : appimage ? 'appimage' : exe.startsWith('/opt/') ? 'deb' : '';
  const file = { win: 'Strata-windows-setup.exe', mac: 'Strata-mac.dmg', appimage: `Strata-linux${arch === 'arm64' ? '-arm64' : ''}.AppImage`, deb: `Strata-linux${arch === 'arm64' ? '-arm64' : ''}.deb` }[kind] || '';

  const run = (cmd, args, patience = 180000) => new Promise((ok, no) => {
    const p = spawn(cmd, args, { stdio: ['ignore', 'pipe', 'pipe'] });
    let said = '', out = '';
    p.stdout.on('data', (b) => { out += b; });
    p.stderr.on('data', (b) => { said += b; });
    const end = (code) => { clearTimeout(limit); if (code !== 0) no(Object.assign(new Error(`${path.basename(cmd)}: ${said.trim() || code}`), { code })); else ok(out.trim()); };
    // Something these programs start in the background, such as macOS's helper for disk images, may hold on to our pipes. So
    // their own end counts, and what they said just before it gets a moment to arrive.
    const limit = setTimeout(() => { p.kill('SIGKILL'); end('it did not finish'); }, patience);
    p.on('error', (e) => { clearTimeout(limit); no(e); });
    p.on('exit', (code) => setTimeout(() => { p.stdout.destroy(); p.stderr.destroy(); end(code); }, 300));
  });
  const free = (cmd, args, env) => new Promise((ok, no) => {
    const p = spawn(cmd, args, { detached: true, stdio: 'ignore', cwd: os.homedir(), env: env || process.env });
    p.on('error', no);
    p.on('spawn', () => { p.unref(); ok(); });
  });
  /** Opens the new version as soon as this one has ended. */
  const reopen = (...cmd) => {
    const env = { ...process.env };
    for (const k of ['APPDIR', 'APPIMAGE', 'ARGV0', 'OWD', 'APPIMAGE_UUID']) delete env[k];  // they belong to the old file
    return free('/bin/sh', ['-c', 'n=0; while kill -0 "$1" 2>/dev/null && [ $n -lt 150 ]; do sleep 0.2; n=$((n+1)); done; shift; exec "$@"', 'sh', String(process.pid), ...cmd], env);
  };

  /**
   * Does everything that can fail while the old version still runs, and returns the last step, to be taken when it is about
   * to end: put it in place, and with again, open it.
   */
  async function prepare(from, version) {
    if (kind === 'win') return async (again) => free(from, ['--updated', '/S', ...(again ? ['--force-run'] : [])]);
    if (kind === 'appimage') {
      const next = path.join(path.dirname(appimage), '.' + path.basename(appimage) + '.new');
      try {
        fs.copyFileSync(from, next);
        fs.chmodSync(next, fs.statSync(appimage).mode | 0o100);
      } catch (e) { fs.rmSync(next, { force: true }); throw e; }
      return async (again) => { fs.renameSync(next, appimage); if (again) await reopen(appimage); };
    }
    if (kind === 'deb') {
      // As root, on a copy that only root can change, checked again there.
      await run(pkexec, ['/bin/sh', '-c', 'set -e; d=$(mktemp -d); trap \'rm -rf "$d"\' EXIT; cp "$1" "$d/strata.deb"; echo "$2  $d/strata.deb" | sha256sum -c --quiet -; export DEBIAN_FRONTEND=noninteractive; dpkg -i "$d/strata.deb" || apt-get install -f -y', 'sh', from, path.basename(path.dirname(from))], 900000);  // someone has to type a password
      return async (again) => { if (again) await reopen(exe); };
    }
    if (kind === 'mac') {
      const app = path.resolve(exe, '..', '..', '..'), home = path.dirname(app), next = path.join(home, '.Strata-new.app'), old = path.join(home, '.Strata-old.app');
      if (!app.endsWith('.app') || app.includes('/AppTranslocation/')) throw new Error('Strata is not in the Applications folder.');
      const disk = fs.mkdtempSync(path.join(os.tmpdir(), 'strata-'));
      try {
        await run('/usr/bin/hdiutil', ['attach', '-nobrowse', '-readonly', '-noautoopen', '-mountpoint', disk, from]);
        try {
          fs.rmSync(next, { recursive: true, force: true });
          await run('/usr/bin/ditto', [path.join(disk, 'Strata.app'), next]);
        } finally { await run('/usr/bin/hdiutil', ['detach', '-force', disk]).catch(() => {}); }
        await run('/usr/bin/codesign', ['--verify', '--deep', '--strict', next]);
        const is = await run('/usr/bin/plutil', ['-extract', 'CFBundleShortVersionString', 'raw', path.join(next, 'Contents', 'Info.plist')]);
        if (is !== version) throw new Error('That is version ' + is);
      } catch (e) { fs.rmSync(next, { recursive: true, force: true }); throw e; } finally { try { fs.rmdirSync(disk); } catch (e) { /* still in use */ } }
      return async (again) => {
        fs.rmSync(old, { recursive: true, force: true });
        fs.renameSync(app, old);
        try { fs.renameSync(next, app); } catch (e) { fs.renameSync(old, app); throw e; }
        if (again) await reopen('/usr/bin/open', '-n', app);
        fs.rmSync(old, { recursive: true, force: true });
      };
    }
    throw new Error('This copy of Strata cannot replace itself.');
  }
  return { kind, file, prepare };
};
