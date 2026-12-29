// Pays with every coin against simulated chains that enforce the real rules (test/chains.py), and checks every cent of the fee.
import { spawn } from 'node:child_process';
import { createEngine, serviceFee, PAY_TO, BRACKETS } from './engine.js';
import * as btc from '@scure/btc-signer'; import { hex } from '@scure/base';
const PORT = 18090, py = spawn('python3', [new URL('../test/chains.py', import.meta.url).pathname, String(PORT)], { stdio: 'inherit' });
const chain = async (call, ...args) => (await fetch(`http://127.0.0.1:${PORT}/`, { method: 'POST', body: JSON.stringify({ call, args }) })).json();
for (let i = 0; ; i++) { try { await chain('get', 'lie'); break; } catch (e) { if (i > 100) throw e; await new Promise((r) => setTimeout(r, 200)); } }
let n = 0; const ok = (c, what) => { if (!c) { console.error('FAILED: ' + what); py.kill(); process.exit(1); } n++; console.log('ok  ' + what); };
let clock = 0;
const mk = (o = {}) => createEngine({ http: async (u, m, b) => { const [status, body] = await chain('handle', u, m, b); if (!status) throw new Error('down'); return { status, body }; }, now: () => Date.now() + clock, pause: async () => {}, ...o });
const E = mk(), bad = async (op, a, re, s) => { const r = await E(op, a, s); return r.error && re.test(r.error); };
try {
  // ---- the fee table, to the smallest unit ----
  const P = 90000n * 1000000n;
  for (const [usd, pct] of [[0.01, .75], [5, .75], [10, .75], [10.01, .65], [100, .65], [100.01, .5], [500, .5], [500.01, .4], [1000, .4], [1000.01, .3], [5000, .3], [5000.01, .2], [10000, .2], [10000.01, .1], [1e6, .1]]) {
    const one = 10n ** 18n, amount = BigInt(Math.round(usd * 100)) * one / 100n, r = serviceFee('eth', amount, 1000000n);
    ok(Number(r.rate) / 100 === pct && r.fee === amount * BigInt(Math.round(pct * 100)) / 10000n, `$${usd}: ${pct}%`);
  }
  // ---- keys: the published example phrase must give the addresses every other wallet gives ----
  const std = 'abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about';
  const w = await E('restore', { phrase: '  ' + std.toUpperCase().replace(/ /g, '   ') + '\n' });
  ok(w.pub.eth === '0x9858EfFD232B4033E47d90003D41EC34EcaEda94', 'Ethereum address matches other wallets');
  ok(w.pub.sol === 'HAgk14JpMQLgt6rVgv7cBQFJWFto5Dqxi472uT3DKpqk', 'Solana address matches other wallets');
  ok((await E('address', { coin: 'btc', net: 'real', pub: w.pub })).address === 'bc1qcr8te4kr609gcawutmrza0j4xv80jy8z306fyu', 'Bitcoin address matches the BIP84 standard');
  ok(await bad('address', { coin: 'btc', net: 'test', pub: w.pub }, /no longer/) && await bad('address', { coin: 'btc', net: 'toString', pub: w.pub }, /Unknown/), 'test networks are gone');
  ok(await bad('restore', { phrase: std.replace('about', 'abuot') }, /abuot/) && await bad('restore', { phrase: std.replace('about', 'abandon') }, /order/) && await bad('restore', { phrase: 'one two' }, /12 or 24/), 'mistyped phrases explained');
  const a = await E('create'), b = await E('create');
  ok(a.secret.split(' ').length === 12 && a.secret !== b.secret && !JSON.stringify(a.pub).includes(a.secret.split(' ')[0] + ' '), 'new wallets are random');
  // ---- addresses ----
  const pubB = b.pub, base = { net: 'real', pub: a.pub }, addrB = {}, addrA = {};
  for (const coin of ['btc', 'eth', 'sol']) { addrB[coin] = (await E('address', { coin, net: 'real', pub: pubB })).address; addrA[coin] = (await E('address', { coin, ...base })).address; }
  ok(await bad('check', { coin: 'btc', net: 'real', to: btc.Address(btc.TEST_NETWORK).encode(btc.Address(btc.NETWORK).decode(PAY_TO.btc)) }, /test coins/) && await bad('check', { coin: 'btc', net: 'real', to: addrB.btc.slice(0, -1) + (addrB.btc.endsWith('q') ? 'p' : 'q') }, /typing/) &&
    await bad('check', { coin: 'eth', net: 'real', to: PAY_TO.eth.replace('a077F', 'a077f') }, /typing/) && await bad('check', { coin: 'sol', net: 'real', to: 'hello' }, /typing/) && await bad('check', { coin: 'eth', net: 'real', to: '0x' + '0'.repeat(40) }, /nobody/), 'wrong and mistyped addresses refused');
  ok((await E('check', { coin: 'btc', net: 'real', to: 'bitcoin:' + addrB.btc.toUpperCase() + '?amount=1' })).address === addrB.btc, 'payment links understood');
  // ---- gifts to the fee address ----
  const gifts = await E('support', {});
  ok(Object.keys(gifts).every((c) => gifts[c].real === PAY_TO[c]), 'support page shows your three addresses');
  // ---- Bitcoin ----
  const feeBtc = PAY_TO.btc, script = (x) => hex.encode(btc.OutScript.encode(btc.Address(btc.NETWORK).decode(x)));
  ok(await bad('quote', { ...base, coin: 'btc', to: addrB.btc, amount: '0.001' }, /do not have/), 'cannot spend nothing');
  await chain('fund_btc', addrA.btc, 300000); await chain('fund_btc', addrA.btc, 500000);
  let q = await E('quote', { ...base, coin: 'btc', to: addrB.btc, amount: '400', inDollars: true });
  ok(!q.error && q.amount.coin === '0.00444444' && q.rate === .5 && q.service.coin === '0.00002222' && q.gets.coin === '0.00442222', `$400 of Bitcoin: ${q.gets.coin} arrives, ${q.service.coin} fee`);
  ok(q.prompt.startsWith('Pay 0.00442222 BTC ($398.00) to ' + addrB.btc + '. In total, up to 0.0044') && q.prompt.includes('leaves your wallet'), 'the confirmation names what arrives, who gets it and what it costs in all: ' + q.prompt);
  let s = await E('sign', { id: q.id }, a.secret), r = await E('broadcast', s);
  let last = await chain('get', 'last_btc'), out = Object.fromEntries(last.outs);
  ok(r.state === 'sent' && out[script(addrB.btc)] === 442222 && out[script(feeBtc)] === 2222 && last.outs.length === 3, 'accepted by Bitcoin Core: recipient, your fee address and change are exact');
  ok(last.fee / last.vsize >= 7 && last.fee / last.vsize < 7.6, `network fee is what was asked for (${(last.fee / last.vsize).toFixed(2)} per byte)`);
  ok((await E('sign', { id: q.id }, a.secret)).error, 'a confirmation works once');
  ok((await E('broadcast', s)).state === 'sent', 'sending the same payment again does nothing new');
  ok((await E('status', { ...s })).state.confirmed === false, 'waiting to confirm'); await chain('mine_btc'); ok((await E('status', { ...s })).state.confirmed === true, 'then confirmed');
  let o = await E('overview', base); const st = o.btc.state;
  ok(st.r === 1 && st.c === 1 && o.btc.receive !== addrA.btc && Math.abs(Number(o.btc.balance) - (800000 - 444444 - last.fee) / 1e8) < 1e-12, 'balance right, and a fresh address to receive on');
  q = await E('quote', { ...base, coin: 'btc', to: addrB.btc, amount: '20', inDollars: true, btcState: st });
  ok(q.waived === 'small' && q.service.coin === '0' && q.gets.coin === q.amount.coin, 'under about $40 the fee is too small for Bitcoin to carry, so it is dropped');
  await E('broadcast', await E('sign', { id: q.id }, a.secret)); ok((await chain('get', 'last_btc')).outs.length === 2, 'and the payment still goes through'); await chain('mine_btc');
  await chain('set', 'lie', 99999999); ok(await bad('quote', { ...base, coin: 'btc', to: addrB.btc, amount: '0.5', btcState: st }, /wrong information/), 'a server lying about coin values is caught'); await chain('set', 'lie', null);
  q = await E('quote', { ...base, coin: 'btc', to: addrB.btc, amount: 'all', btcState: st }); await E('broadcast', await E('sign', { id: q.id }, a.secret)); await chain('mine_btc');
  o = await E('overview', { ...base, btcState: st }); ok(o.btc.balance === '0', 'send everything leaves nothing');
  const again = await E('restore', { phrase: b.secret }), ob = await E('overview', { net: 'real', pub: again.pub }); ok(ob.btc.units === undefined && Number(ob.btc.balance) > .0044, 'a restored wallet finds its Bitcoin');
  await chain('fund_btc', addrA.btc, 100000); q = await E('quote', { ...base, coin: 'btc', to: gifts.btc.real, amount: '0.0005', btcState: st }); r = await E('broadcast', await E('sign', { id: q.id }, a.secret)); last = await chain('get', 'last_btc');
  ok(r.state === 'sent' && q.waived === 'support' && q.gets.coin === '0.0005' && Object.fromEntries(last.outs)[script(feeBtc)] === 50000 && last.outs.length === 2, 'a Bitcoin gift arrives whole, without a service fee'); await chain('mine_btc');
  // ---- Ethereum ----
  await chain('fund_eth', addrA.eth, 1);
  const wei = async (x) => BigInt(await chain('eth_balance', x)); let f0 = await wei(PAY_TO.eth), b0 = await wei(addrB.eth), a0 = await wei(addrA.eth);
  q = await E('quote', { ...base, coin: 'eth', to: addrB.eth, amount: '10', inDollars: true }); s = await E('sign', { id: q.id }, a.secret); r = await E('broadcast', s);
  const ten = 10n ** 18n * 10n / 3000n; ok(q.rate === .75 && r.state === 'sent' && s.raw.length === 2, '$10 of Ethereum sent, 0.75%');
  ok(await wei(PAY_TO.eth) - f0 === ten * 75n / 10000n && await wei(addrB.eth) - b0 === ten - ten * 75n / 10000n, 'recipient and your fee address are exact to the last unit');
  ok(a0 - await wei(addrA.eth) - ten <= 42000n * 10n ** 10n && a0 - await wei(addrA.eth) > ten, 'the sender pays the amount plus only the network fee'); ok((await E('status', s)).state.confirmed, 'confirmed');
  f0 = await wei(PAY_TO.eth); a0 = await wei(addrA.eth); q = await E('quote', { ...base, coin: 'eth', to: PAY_TO.eth.toLowerCase(), amount: '0.01' }); s = await E('sign', { id: q.id }, a.secret); r = await E('broadcast', s);
  ok(r.state === 'sent' && q.waived === 'support' && s.raw.length === 1 && await wei(PAY_TO.eth) - f0 === 10n ** 16n && (await E('status', s)).state.confirmed, 'an Ethereum gift arrives whole, in one transaction');
  q = await E('quote', { ...base, coin: 'eth', to: addrB.eth, amount: 'all' }); s = await E('sign', { id: q.id }, a.secret); r = await E('broadcast', s); ok(r.state === 'sent' && q.rate === .4 || q.rate === .3, 'send everything'); 
  ok(await bad('quote', { ...base, coin: 'eth', to: addrB.eth, amount: '5' }, /do not have/), 'cannot overspend');
  // ---- Solana ----
  await chain('fund_sol', addrA.sol, 10); const lam = (x) => chain('sol_balance', x);
  q = await E('quote', { ...base, coin: 'sol', to: addrB.sol, amount: '10', inDollars: true }); ok(q.waived === 'account' && q.gets.coin === q.amount.coin, 'while your Solana fee address is empty, a tiny fee is dropped so the payment does not fail');
  r = await E('broadcast', await E('sign', { id: q.id }, a.secret)); ok(r.state === 'sent', 'and it goes through ' + (r.why || ''));
  await chain('fund_sol', PAY_TO.sol, .01); f0 = await lam(PAY_TO.sol); b0 = await lam(addrB.sol); a0 = await lam(addrA.sol);
  q = await E('quote', { ...base, coin: 'sol', to: addrB.sol, amount: '2.5' }); s = await E('sign', { id: q.id }, a.secret); r = await E('broadcast', s);
  ok(r.state === 'sent' && q.rate === .5 && await lam(PAY_TO.sol) - f0 === 12500000 && await lam(addrB.sol) - b0 === 2487500000 && a0 - await lam(addrA.sol) === 2500005000, '$375 of Solana: exact for recipient, your fee address and sender, in one transaction');
  f0 = await lam(PAY_TO.sol); q = await E('quote', { ...base, coin: 'sol', to: PAY_TO.sol, amount: '0.2' }); r = await E('broadcast', await E('sign', { id: q.id }, a.secret)); ok(r.state === 'sent' && q.waived === 'support' && await lam(PAY_TO.sol) - f0 === 200000000, 'a Solana gift arrives whole');
  const c2 = await E('create'); ok(await bad('quote', { ...base, coin: 'sol', to: c2.pub.sol, amount: '0.0001' }, /first Solana/), 'too little for a new Solana account explained');
  q = await E('quote', { ...base, coin: 'sol', to: addrB.sol, amount: 'all' }); r = await E('broadcast', await E('sign', { id: q.id }, a.secret)); ok(r.state === 'sent' && await lam(addrA.sol) === 0, 'send everything');
  // ---- when things go wrong ----
  await chain('fund_sol', addrA.sol, 1);
  q = await E('quote', { ...base, coin: 'sol', to: addrB.sol, amount: '0.1' }); s = await E('sign', { id: q.id }, a.secret); await chain('set', 'down', ['*']);
  ok((await E('broadcast', s)).state === 'unknown', 'no answer is reported as unknown, never as failed'); ok(await bad('quote', { ...base, coin: 'sol', to: addrB.sol, amount: '0.1' }, /could not be/i), 'offline explained'); await chain('set', 'down', []);
  ok((await E('broadcast', s)).state === 'sent' && (await E('status', s)).state.confirmed, 'and retrying sends the same payment, once');
  q = await E('quote', { ...base, coin: 'sol', to: addrB.sol, amount: '0.1' }); clock += 200000; ok(await bad('sign', { id: q.id }, /took a while/, a.secret), 'an old confirmation expires');
  q = await E('quote', { ...base, coin: 'sol', to: addrB.sol, amount: '0.1' }); ok(await bad('sign', { id: q.id }, /does not match/, b.secret), 'another wallet cannot sign it');
  await chain('set', 'down', ['api.coinbase.com', 'api.kraken.com', 'api.coingecko.com']); clock += 100000; ok(await bad('quote', { ...base, coin: 'sol', to: addrB.sol, amount: '0.1' }, /price could not/), 'no price, no payment: the fee would be a guess');
  console.log(n + ' wallet checks passed');
} finally { py.kill(); }
