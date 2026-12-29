'use strict';
// Tells Claude and ChatGPT on this computer where to find Strata, when its owner asks for that. Each keeps a list of
// programs it may start, in a file of its own. We add one entry to it, or take it out again, and leave the rest as it is.
const { spawnSync } = require('child_process');
const fs = require('fs'), os = require('os'), path = require('path');
const MAC = process.platform === 'darwin', WINDOWS = process.platform === 'win32';

module.exports = (home, data, core, userHome = os.homedir()) => {
  const roaming = process.env.APPDATA || path.join(userHome, 'AppData', 'Roaming'), local = process.env.LOCALAPPDATA || path.join(userHome, 'AppData', 'Local');
  const bridge = path.join(home, 'strata-mcp' + (WINDOWS ? '.exe' : '')), socket = path.join(data, 'ai.sock');
  const codex = path.join(process.env.CODEX_HOME || path.join(userHome, '.codex'), 'config.toml');
  function claudeFiles() {
    if (MAC) return [path.join(userHome, 'Library', 'Application Support', 'Claude', 'claude_desktop_config.json')];
    if (!WINDOWS) return [path.join(process.env.XDG_CONFIG_HOME || path.join(userHome, '.config'), 'Claude', 'claude_desktop_config.json')];
    const l = [path.join(roaming, 'Claude', 'claude_desktop_config.json')], packages = path.join(local, 'Packages');  // the one from the Store sees a folder of its own
    try { for (const p of fs.readdirSync(packages)) if (/^Claude_/.test(p)) l.push(path.join(packages, p, 'LocalCache', 'Roaming', 'Claude', 'claude_desktop_config.json')); } catch (e) { /* none */ }
    return l;
  }
  /** They start this copy, not the app's own: an update could not replace a file that is in use, and an AppImage has none that stays. */
  function refresh() {
    const now = fs.readFileSync(core);
    if (fs.existsSync(bridge) && fs.readFileSync(bridge).equals(now)) return;
    fs.writeFileSync(bridge + '.new', now, { mode: 0o700 });
    try { fs.renameSync(bridge + '.new', bridge); } catch (e) { fs.rmSync(bridge + '.new', { force: true }); if (!fs.existsSync(bridge)) throw e; }  // in use: the old one still does
  }
  function write(file, text) {
    fs.mkdirSync(path.dirname(file), { recursive: true });
    if (fs.existsSync(file) && !fs.existsSync(file + '.before-strata')) fs.copyFileSync(file, file + '.before-strata');
    fs.writeFileSync(file + '.strata', text, { mode: fs.existsSync(file) ? fs.statSync(file).mode & 0o777 : 0o600 });
    fs.renameSync(file + '.strata', file);
  }
  const read = (file) => { try { return fs.readFileSync(file, 'utf8'); } catch (e) { return ''; } };

  function claude(on) {
    let done = 0;
    for (const file of claudeFiles()) {
      if (!fs.existsSync(path.dirname(file))) continue;
      const text = read(file).replace(/^\uFEFF/, '');
      let c;
      try { c = text.trim() ? JSON.parse(text) : {}; } catch (e) { throw new Error('Claude\'s settings file could not be read, so nothing was changed.'); }
      if (on) c.mcpServers = { ...c.mcpServers, strata: { command: bridge, args: ['mcp', socket] } };
      else if (c.mcpServers && c.mcpServers.strata) delete c.mcpServers.strata; else continue;
      write(file, JSON.stringify(c, null, 2) + '\n');
      done++;
    }
    // Claude Code keeps a list of its own, and has a command for it.
    const run = (...a) => spawnSync(program('claude'), a, { stdio: 'ignore', windowsHide: true, timeout: 20000 }).status === 0;
    if (program('claude')) { run('mcp', 'remove', '--scope', 'user', 'strata'); if (on && run('mcp', 'add', '--scope', 'user', 'strata', '--', bridge, 'mcp', socket)) done++; }
    return done;
  }
  function chatgpt(on) {
    const text = read(codex);
    if (!text && !fs.existsSync(path.dirname(codex))) return 0;
    // Only our own table goes: from its heading to the next one.
    const rest = text.split(/^(?=[ \t]*\[)/m).filter((t) => !/^[ \t]*\[\s*mcp_servers\s*\.\s*"?strata"?\s*[.\]]/.test(t)).join('').trimEnd();
    const s = (x) => JSON.stringify(x);  // TOML reads such strings the same way
    write(codex, (rest ? rest + '\n' : '') + (on ? `${rest ? '\n' : ''}[mcp_servers.strata]\ncommand = ${s(bridge)}\nargs = ["mcp", ${s(socket)}]\ntool_timeout_sec = 120\n` : ''));
    return 1;
  }
  function program(name) {
    const dirs = [...(process.env.PATH || '').split(path.delimiter), path.join(userHome, '.local', 'bin'), '/opt/homebrew/bin', '/usr/local/bin'];
    for (const d of dirs) { const p = path.join(d, name + (WINDOWS ? '.exe' : '')); try { if (d && fs.statSync(p).isFile()) return p; } catch (e) { /* not here */ } }
    return '';
  }
  return {
    bridge, socket, refresh,
    /** Whether each of them knows us. */
    state: () => ({
      claude: claudeFiles().some((f) => { try { return !!JSON.parse(read(f)).mcpServers.strata; } catch (e) { return false; } }) || (() => { try { return !!JSON.parse(read(path.join(userHome, '.claude.json'))).mcpServers.strata; } catch (e) { return false; } })(),
      chatgpt: /^[ \t]*\[\s*mcp_servers\s*\.\s*"?strata"?\s*\]/m.test(read(codex)), command: bridge + ' mcp "' + socket + '"',
    }),
    set(who, on) {
      if (on) refresh();
      if (!(who === 'claude' ? claude(on) : chatgpt(on)) && on) throw new Error(who === 'claude' ? 'Claude was not found on this computer. Install the Claude app or Claude Code and open it once, then try again.' : 'ChatGPT was not found on this computer. Install the ChatGPT desktop app or Codex and open it once, then try again.');
    },
  };
};
