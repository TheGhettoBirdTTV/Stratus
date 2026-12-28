#!/usr/bin/env node
// Stands in for desktop's strata-ble in tests: two copies find each other through a socket instead of the air.
const net = require('net'), fs = require('fs'), rl = require('readline');
const at = process.env.STRATA_AIR;
let peer, on = false, up = false, id;
const say = (s) => process.stdout.write(s + '\n');
function sync(theirs) { const now = on && theirs; if (now !== up) { up = now; say(up ? `up ${id} 244` : `down ${id}`); } }
function meet(s, mine) {
  peer = s; id = mine; let theirs = false;
  s.write(on ? 'on\n' : 'off\n');
  s.on('error', () => {}); s.on('close', () => { sync(false); peer = null; if (id === 1) join(); });
  rl.createInterface({ input: s }).on('line', (l) => { if (l === 'on' || l === 'off') sync(theirs = l === 'on'); else if (up) say(`data ${id} ${l}`); });
  meet.sync = () => sync(theirs);
}
function join() {
  const c = net.connect(at, () => meet(c, 1));
  c.once('error', () => { try { fs.unlinkSync(at); } catch (e) {} net.createServer((s) => meet(s, 2)).on('error', () => setTimeout(join, 300)).listen(at); });
}
rl.createInterface({ input: process.stdin }).on('line', (l) => {
  const f = l.split(' ');
  if (f[0] === 'on' || f[0] === 'off') { on = f[0] === 'on'; if (on) say('state on'); if (peer) { peer.write(f[0] + '\n'); meet.sync(); } }
  else if (f[0] === 'send' && up) peer.write(f[2] + '\n');
}).on('close', () => process.exit());
join();
