'use strict';
// Keeps the one key everything on disk depends on. The system seals it: the Mac's Keychain, the Windows account or the Linux
// keyring. With a password for Strata it is sealed once more under that, and where a Linux has no keyring, only under that.
const { safeStorage } = require('electron');
const crypto = require('crypto'), fs = require('fs'), path = require('path');
const LINUX = process.platform === 'linux';

module.exports = (folder) => {
  const plain = path.join(folder, 'master.bin'), sealed = path.join(folder, 'master.sealed'), old = path.join(folder, 'master.lock');
  // Some Linux desktops have no keyring. Electron would then use a password that everyone knows.
  const safe = () => safeStorage.isEncryptionAvailable() && (!LINUX || safeStorage.getSelectedStorageBackend() !== 'basic_text');
  const stretch = (p, salt) => crypto.scryptSync(p.normalize('NFKC'), salt, 32, { N: 1 << 17, r: 8, p: 1, maxmem: 1 << 28 });
  const lost = (e) => { throw new Error(LINUX ? 'The key to your data is in the keyring of the desktop you used before, and it cannot be reached now. Sign in to that desktop, or unlock its keyring, and open Strata again.' : 'This computer did not give Strata the key to its data. Sign in again, then open Strata.'); };

  /** The new file or the old one, never half of it. */
  function write(file, data) {
    const f = fs.openSync(file + '.tmp', 'w', 0o600);
    try { fs.writeSync(f, data); fs.fsyncSync(f); } finally { fs.closeSync(f); }
    fs.renameSync(file + '.tmp', file);
  }
  function lock(key, password) {
    const salt = crypto.randomBytes(16), iv = crypto.randomBytes(12), c = crypto.createCipheriv('aes-256-gcm', stretch(password, salt), iv), body = Buffer.concat([c.update(key, 'hex'), c.final()]);
    return Buffer.concat([salt, iv, c.getAuthTag(), body]);
  }
  /** Null for a wrong password. */
  function open(b, password) {
    try {
      const d = crypto.createDecipheriv('aes-256-gcm', stretch(password, b.subarray(0, 16)), b.subarray(16, 28));
      d.setAuthTag(b.subarray(28, 44));
      return Buffer.concat([d.update(b.subarray(44)), d.final()]).toString('hex');
    } catch (e) { return null; }
  }
  function stored() {
    if (fs.existsSync(sealed)) { if (!safe()) lost(); try { return Buffer.from(safeStorage.decryptString(fs.readFileSync(sealed)), 'hex'); } catch (e) { lost(); } }
    return fs.existsSync(old) ? fs.readFileSync(old) : null;
  }

  return {
    locked: () => fs.existsSync(sealed) || fs.existsSync(old),
    needed: () => !safe(),
    isNew: () => ![plain, sealed, old].some((f) => fs.existsSync(f)),
    unlock(password) { const b = stored(); return b && open(b, password); },
    /** Without a password. */
    read() { if (!safe()) lost(); try { return safeStorage.decryptString(fs.readFileSync(plain)); } catch (e) { lost(); } },
    /** Seals the key anew, under this password, or none. What was there before goes only once the new one opens again. */
    keep(key, password) {
      if (!password && !safe()) throw new Error('This computer has no safe place for keys, so Strata needs a password.');
      const file = !password ? plain : safe() ? sealed : old, body = password ? lock(key, password) : null;
      write(file, !password ? safeStorage.encryptString(key) : safe() ? safeStorage.encryptString(body.toString('hex')) : body);
      const back = password ? open(file === sealed ? Buffer.from(safeStorage.decryptString(fs.readFileSync(file)), 'hex') : fs.readFileSync(file), password) : safeStorage.decryptString(fs.readFileSync(file));
      if (back !== key) throw new Error('That could not be stored safely, so nothing was changed.');
      for (const f of [plain, sealed, old]) if (f !== file) fs.rmSync(f, { force: true });
    },
  };
};
