// Runs in its own page with no screen. Only the app talks to it.
import { createEngine } from './engine.js';
const waiting = new Map();
let count = 0;
const engine = createEngine({
  realMoney: REAL_MONEY,
  http: (url, method, body) => new Promise((ok, no) => { const id = String(++count); waiting.set(id, [ok, no]); Vault.http(id, url, method, body); }),
});
window.vault = {
  run: (id, op, args, secret) => {
    engine(op, JSON.parse(args), secret).then((r) => { const s = r.secret || ''; delete r.secret; Vault.done(id, JSON.stringify(r), s); });
  },
  answer: (id, status, body) => { const w = waiting.get(id); waiting.delete(id); if (w) { if (status > 0) w[0]({ status, body }); else w[1](new Error('unreachable')); } },
};
