// The wallet engine: keys, addresses, payments. It has no screen and no network of its own. It asks the app to fetch
// things (through Tor, from a fixed list of servers) and the app gives it the recovery phrase only while it is needed.
import { hex, base58, base64 } from '@scure/base';
import { HDKey } from '@scure/bip32';
import * as bip39 from '@scure/bip39';
import { wordlist } from '@scure/bip39/wordlists/english.js';
import * as btc from '@scure/btc-signer';
import { addr as ethAddr, Transaction as EthTx } from 'micro-eth-signer';
import * as sol from 'micro-sol-signer';
import { hmac } from '@noble/hashes/hmac.js';
import { sha512 } from '@noble/hashes/sha2.js';

// ---- the service fee: taken out of the amount, never added to it ----
export const PAY_TO = {
  btc: 'bc1qrekfv7sy48jjzn4h24knxay9yqqvghz6rrc0jr',
  eth: '0xa077FE4139b64FBC0C59e95aAf0e242aE06b28de',
  sol: 'B5CqgfEVh53naGgC9buzRNDBRvur9FDexVksq8EJ2e3b',
};
// Up to and including this many dollars: this many hundredths of a percent, of the whole amount.
export const BRACKETS = [[10, 75n], [100, 65n], [500, 50n], [1000, 40n], [5000, 30n], [10000, 20n], [Infinity, 10n]];

const DECIMALS = { btc: 8, eth: 18, sol: 9 };
const unit = (coin) => 10n ** BigInt(DECIMALS[coin]);

/** price: millionths of a dollar for one whole coin. */
export function serviceFee(coin, amount, price) {
  const micro = amount * price;  // dollars, times a million, times the coin's units
  for (const [limit, rate] of BRACKETS)
    if (limit === Infinity || micro <= BigInt(limit) * 1000000n * unit(coin)) return { rate, fee: amount * rate / 10000n };
}

// ---- networks ----
// Both explorers' own Tor addresses: their ordinary ones turn Tor users away. An onion address is itself the proof of who answers.
const MEMPOOL = 'http://mempoolhqx4isw62xs7abwphsq7ldayuidyx2v2oethdhhj6mlo2r6ad.onion', BLOCKSTREAM = 'http://explorerzydxu5ecjrkwceayqybizmpjjznk5izmitf2modhcusuqlid.onion';
export const NETS = {
  test: {
    btc: { urls: [MEMPOOL + '/signet/api', BLOCKSTREAM + '/signet/api'], net: btc.TEST_NETWORK, path: "m/84'/1'/0'" },
    eth: { urls: ['https://ethereum-sepolia-rpc.publicnode.com', 'https://sepolia.drpc.org'], chain: 11155111n },
    sol: { urls: ['https://api.devnet.solana.com'], genesis: 'EtWTRABZaYq6iMfeYKouRu166VU2xqa1wcaWoxPkrZBG' },
  },
  real: {
    btc: { urls: [MEMPOOL + '/api', BLOCKSTREAM + '/api', 'https://blockstream.info/api'], net: btc.NETWORK, path: "m/84'/0'/0'" },
    eth: { urls: ['https://ethereum-rpc.publicnode.com', 'https://eth.drpc.org'], chain: 1n },
    sol: { urls: ['https://api.mainnet-beta.solana.com', 'https://solana-rpc.publicnode.com'], genesis: '5eykt4UsFv8P8NJdTREpY1vzqKqZKvdpKuc147dw2N9d' },
  },
};
const PRICES = [
  ['https://api.coinbase.com/v2/prices/', (c) => c.toUpperCase() + '-USD/spot', (j) => j.data.amount],
  ['https://api.kraken.com/0/public/Ticker?pair=', (c) => ({ btc: 'XBTUSD', eth: 'ETHUSD', sol: 'SOLUSD' })[c], (j) => Object.values(j.result)[0].c[0]],
  ['https://api.coingecko.com/api/v3/simple/price?vs_currencies=usd&ids=', (c) => ({ btc: 'bitcoin', eth: 'ethereum', sol: 'solana' })[c], (j) => Object.values(j)[0].usd],
];

export class Problem extends Error {}  // something to tell the user, in plain words
const say = (text) => { throw new Problem(text); };

export function createEngine({ http, realMoney = false, now = Date.now, pause = (ms) => new Promise((ok) => setTimeout(ok, ms)) }) {
  const quotes = new Map(), prices = {};

  function net(name) {
    if (name === 'real' && !realMoney) say('This version of Strata only handles test coins.');
    return NETS[name] || say('Unknown network.');
  }

  // ---- fetching ----
  async function first(urls, get) {
    let last;
    // Public servers turn people away when they are busy, so ask again before giving up. Only for questions, never for payments.
    for (const wait of [0, 2000, 6000]) {
      if (wait) await pause(wait * (1 + Math.random()));
      for (const u of urls) { try { return await get(u); } catch (e) { if (e instanceof Problem) throw e; last = e; } }
      if (last && last.refused) break;
    }
    throw new Problem('The network could not be reached. Check that Strata is connected, then try again.' + (last && last.detail ? ' (' + last.detail + ')' : ''));
  }
  async function text(url, method = 'GET', body = '') {
    const r = await http(url, method, body);
    if (r.status !== 200) { const e = new Error('status ' + r.status); e.status = r.status; e.body = r.body; throw e; }
    return r.body;
  }
  const json = async (url) => JSON.parse(await text(url));
  async function rpcAt(url, method, params) {
    const r = await http(url, 'POST', JSON.stringify({ jsonrpc: '2.0', id: 1, method, params }));
    let j;
    try { j = JSON.parse(r.body); } catch (e) { throw new Error('status ' + r.status); }
    if (j.error) { const e = new Error(String(j.error.message || 'refused')); e.refused = e.detail = String(j.error.message || 'refused').slice(0, 140); throw e; }
    if (j.result === undefined) throw new Error('no result');
    return j.result;
  }
  const rpc = (c, method, params = []) => first(c.urls, (u) => rpcAt(u, method, params));

  /** The middle of what several sources say, so that one wrong source cannot set the fee. */
  async function price(coin) {
    const have = prices[coin];
    if (have && now() - have.at < 60000) return have.value;
    const got = (await Promise.all(PRICES.map(async ([base, path, pick]) => {
      try {
        const n = Number(pick(await json(base + path(coin))));
        return n > 0 && n < 1e9 ? BigInt(Math.round(n * 1e6)) : null;
      } catch (e) { return null; }
    }))).filter((x) => x).sort((a, b) => (a < b ? -1 : 1));
    if (!got.length) say('The current ' + coin.toUpperCase() + ' price could not be found, so the fee cannot be worked out. Try again in a moment.');
    if (got.length === 2 && got[1] * 100n > got[0] * 110n) say('Price sources disagree at the moment. Try again shortly.');
    const value = got[got.length >> 1];
    prices[coin] = { value, at: now() };
    return value;
  }

  // ---- keys ----
  function ed25519Key(seed, path) {  // SLIP-0010, the way Solana wallets do it
    let I = hmac(sha512, new TextEncoder().encode('ed25519 seed'), seed);
    for (const i of path) {
      const d = new Uint8Array(37);
      d.set(I.subarray(0, 32), 1);
      new DataView(d.buffer).setUint32(33, (i | 0x80000000) >>> 0);
      I = hmac(sha512, I.subarray(32), d);
    }
    return I.slice(0, 32);
  }
  function keys(phrase) {
    const seed = bip39.mnemonicToSeedSync(phrase), root = HDKey.fromMasterSeed(seed);
    return { btc: (name) => root.derive(NETS[name].btc.path), eth: root.derive("m/44'/60'/0'/0/0").privateKey, sol: ed25519Key(seed, [44, 501, 0, 0]) };
  }
  function publicSide(phrase) {
    const k = keys(phrase);
    return { v: 1, btc: { test: k.btc('test').publicExtendedKey, real: k.btc('real').publicExtendedKey }, eth: ethAddr.fromPrivateKey(k.eth), sol: sol.getAddress(k.sol) };
  }
  const clean = (p) => p.normalize('NFKD').toLowerCase().trim().split(/\s+/).join(' ');

  function btcAddress(c, xpub, branch, index) {
    const p = btc.p2wpkh(HDKey.fromExtendedKey(xpub).deriveChild(branch).deriveChild(index).publicKey, c.net);
    return { address: p.address, script: p.script, branch, index };
  }

  // ---- addresses people type or scan ----
  function destination(coin, name, text) {
    const c = net(name)[coin];
    let a = text.trim().replace(/^(bitcoin|ethereum|solana):/i, '').split(/[?@]/)[0];
    if (coin === 'btc') {
      if (/^(bc1|tb1)/i.test(a)) a = a.toLowerCase();
      try { const script = btc.OutScript.encode(btc.Address(c.net).decode(a)); return { address: a, script }; } catch (e) { }
      let other = false;
      try { btc.Address(name === 'test' ? btc.NETWORK : btc.TEST_NETWORK).decode(a); other = true; } catch (e) { }
      say(other ? (name === 'test' ? 'That is a real Bitcoin address. Test coins need an address that starts with tb1.' : 'That is a test address.') : 'That is not a Bitcoin address. Check it for typing mistakes.');
    }
    if (coin === 'eth') {
      if (!/^0x[0-9a-fA-F]{40}$/.test(a) || !ethAddr.isValid(a)) say('That is not an Ethereum address. Check it for typing mistakes.');
      if (/^0x0{40}$/.test(a)) say('That address belongs to nobody. Coins sent there are lost.');
      return { address: ethAddr.addChecksum(a.toLowerCase()) };
    }
    let raw;
    try { raw = base58.decode(a); } catch (e) { }
    if (!raw || raw.length !== 32) say('That is not a Solana address. Check it for typing mistakes.');
    if (!sol.isOnCurve(a)) say('That Solana address belongs to a program, not a person. Ask for their wallet address.');
    return { address: a };
  }
  /** The fee address as it is written on the chosen network. Same owner, same key. */
  function feeAddress(coin, name) {
    if (coin !== 'btc' || name === 'real') return destination(coin, name, PAY_TO[coin]);
    return destination('btc', name, btc.Address(btc.TEST_NETWORK).encode(btc.Address(btc.NETWORK).decode(PAY_TO.btc)));
  }

  /** Gifts to the fee address itself carry no fee. */
  function feeOn(coin, name, to, amount, usd) {
    if (to.toLowerCase() === feeAddress(coin, name).address.toLowerCase() && (coin !== 'sol' || to === PAY_TO.sol)) return { fee: 0n, rate: 0n, gift: true };
    return serviceFee(coin, amount, usd);
  }

  // ---- Bitcoin ----
  /** Looks for used addresses until enough unused ones follow each other. */
  async function scan(c, xpub, branch, from, gap) {
    const seen = [];
    let next = from;
    for (let i = 0; i < next + gap; i += 4) {
      const batch = await Promise.all([0, 1, 2, 3].map(async (k) => {
        const a = btcAddress(c, xpub, branch, i + k), s = await first(c.urls, (u) => json(u + '/address/' + a.address));
        a.used = s.chain_stats.tx_count + s.mempool_stats.tx_count > 0;
        a.confirmed = BigInt(s.chain_stats.funded_txo_sum) - BigInt(s.chain_stats.spent_txo_sum);
        a.pending = BigInt(s.mempool_stats.funded_txo_sum) - BigInt(s.mempool_stats.spent_txo_sum);
        return a;
      }));
      for (const a of batch) { seen.push(a); if (a.used) next = Math.max(next, a.index + 1); }
    }
    return { seen, next };
  }
  async function btcLook(name, pub, state) {
    const c = net(name).btc, xpub = pub.btc[name], gap = state && state.done ? 3 : 20;
    const r = await scan(c, xpub, 0, (state && state.r) || 0, gap), ch = await scan(c, xpub, 1, (state && state.c) || 0, gap);
    const all = r.seen.concat(ch.seen);
    return { all, state: { r: r.next, c: ch.next, done: 1 }, receive: btcAddress(c, xpub, 0, r.next).address, change: btcAddress(c, xpub, 1, ch.next),
      confirmed: all.reduce((s, a) => s + a.confirmed, 0n), pending: all.reduce((s, a) => s + a.pending, 0n) };
  }
  const vsize = (inputs, scripts) => Math.ceil(10.5 + 68 * inputs + scripts.reduce((s, x) => s + 9 + x.length, 0));

  async function btcQuote(name, pub, to, want, usd, state) {
    const c = net(name).btc, look = await btcLook(name, pub, state), fee = feeAddress('btc', name);
    const coins = [];
    for (const a of look.all) if (a.confirmed + a.pending > 0n)
      for (const u of await first(c.urls, (x) => json(x + '/address/' + a.address + '/utxo')))
        if (u.status.confirmed || a.branch === 1) coins.push({ txid: u.txid, vout: u.vout, value: BigInt(u.value), at: a });
    let rate = await first(c.urls, async (u) => {
      try { return (await json(u + '/v1/fees/recommended')).halfHourFee; } catch (e) { return (await json(u + '/fee-estimates'))['3'] || 1; }
    });
    rate = Math.min(500, Math.max(1, Math.ceil(Number(rate) || 1)));
    const cost = (n, scripts) => BigInt(rate * vsize(n, scripts));
    coins.sort((a, b) => (a.value > b.value ? -1 : 1));
    const outs = [to.script, fee.script];
    let picked = [], sum = 0n, amount = want;
    if (want === 'all') {
      picked = coins.filter((x) => x.value > BigInt(68 * rate));
      sum = picked.reduce((s, x) => s + x.value, 0n);
      amount = sum - cost(picked.length, outs);
      if (amount <= 0n) say('There is not enough Bitcoin here to cover the network fee.');
    } else {
      for (const x of coins) { if (picked.length && sum >= amount + cost(picked.length, outs)) break; picked.push(x); sum += x.value; }
      if (sum < amount + cost(picked.length, outs)) {
        const waiting = look.confirmed + look.pending;
        say(waiting >= amount ? 'Not enough confirmed Bitcoin yet for that amount and the network fee. Wait for incoming payments to confirm, or send less.' : 'You do not have that much Bitcoin.');
      }
    }
    const s = feeOn('btc', name, to.address, amount, usd);
    // Bitcoin nodes refuse to pass on payments this tiny, so the fee is dropped rather than the payment.
    const waived = s.gift ? 'support' : s.fee < 294n ? 'small' : '';
    const gets = amount - (waived ? 0n : s.fee);
    if (gets < 546n) say('That is too small to send over Bitcoin.');
    const pay = [{ script: to.script, amount: gets }];
    if (!waived) pay.push({ script: fee.script, amount: s.fee });
    const scripts = pay.map((x) => x.script);
    let network = sum - amount;
    const withChange = cost(picked.length, scripts.concat([look.change.script])), change = sum - amount - withChange;
    if (want !== 'all' && change >= 294n) { pay.push({ script: look.change.script, amount: change }); network = withChange; }
    // Prove each coin's value from the transaction that made it: a lying server cannot trick us into a huge network fee.
    for (const x of picked) {
      const raw = hex.decode((await first(c.urls, (u) => text(u + '/tx/' + x.txid + '/hex'))).trim());
      const prev = btc.Transaction.fromRaw(raw, { allowUnknownOutputs: true, allowUnknownInputs: true, disableScriptCheck: true });
      const o = prev.id === x.txid && x.vout < prev.outputsLength ? prev.getOutput(x.vout) : null;
      if (!o || o.amount !== x.value || hex.encode(o.script) !== hex.encode(x.at.script)) say('A server sent wrong information about your coins. Nothing was sent. Try again later.');
    }
    return { amount, gets, service: waived ? 0n : s.fee, rate: s.rate, waived, network, total: amount + network, picked, pay, state: look.state };
  }
  function btcSign(q, phrase) {
    const c = net(q.net).btc, account = keys(phrase).btc(q.net), tx = new btc.Transaction();
    for (const x of q.picked) tx.addInput({ txid: x.txid, index: x.vout, sequence: 0xfffffffd, witnessUtxo: { script: x.at.script, amount: x.value } });
    for (const o of q.pay) tx.addOutput(o);
    q.picked.forEach((x, i) => tx.signIdx(account.deriveChild(x.at.branch).deriveChild(x.at.index).privateKey, i));
    tx.finalize();
    if (tx.fee !== q.network) say('The payment did not add up. Nothing was sent.');
    return { txid: tx.id, raw: [tx.hex] };
  }

  // ---- Ethereum: one transaction can only pay one person, so the fee is a second one ----
  const num = (h) => { if (!/^0x[0-9a-f]+$/i.test(h)) throw new Error('bad number'); return BigInt(h); };
  async function ethQuote(name, pub, to, want, usd) {
    const c = net(name).eth;
    if (num(await rpc(c, 'eth_chainId')) !== c.chain) say('The server is on the wrong Ethereum network. Nothing was sent.');
    const [balance, nonce, block, code] = await Promise.all([rpc(c, 'eth_getBalance', [pub.eth, 'latest']), rpc(c, 'eth_getTransactionCount', [pub.eth, 'pending']),
      rpc(c, 'eth_getBlockByNumber', ['latest', false]), rpc(c, 'eth_getCode', [to.address, 'latest'])]);
    let tip = 1000000000n;
    try { tip = num(await rpc(c, 'eth_maxPriorityFeePerGas')); } catch (e) { }
    const gwei = 1000000000n, base = num(block.baseFeePerGas);
    tip = tip > 5n * gwei ? 5n * gwei : tip;
    const max = base * 2n + tip;
    if (max > 500n * gwei) say('Ethereum network fees are extremely high right now. Try again later.');
    let gas = 21000n;
    if (code !== '0x') {
      gas = num(await rpc(c, 'eth_estimateGas', [{ from: pub.eth, to: to.address, value: '0x1' }])) * 12n / 10n;
      if (gas > 200000n) say('That address is a contract that does not take simple payments.');
    }
    const second = to.address.toLowerCase() === PAY_TO.eth.toLowerCase() ? 0n : 21000n;  // the fee's own transaction
    const network = (gas + second) * max, have = num(balance), amount = want === 'all' ? have - network : want;
    if (amount <= 0n || amount + network > have) say(amount > 0n && amount <= have ? 'You have enough Ethereum for the payment but not for the network fee on top. Send a little less.' : 'You do not have that much Ethereum.');
    const s = feeOn('eth', name, to.address, amount, usd);
    if (s.fee === 0n && !s.gift) say('That is too small to send.');
    return { amount, gets: amount - s.fee, service: s.fee, rate: s.rate, waived: s.gift ? 'support' : '', network, likely: (gas + second) * (base + tip), total: amount + network, gas, max, tip, nonce: num(nonce), to: to.address };
  }
  function ethSign(q, phrase) {
    const key = keys(phrase).eth, c = net(q.net).eth;
    const one = (to, value, nonce, gasLimit) => EthTx.prepare({ type: 'eip1559', to, value, nonce, gasLimit, maxFeePerGas: q.max, maxPriorityFeePerGas: q.tip, chainId: c.chain }).signBy(key);
    const a = one(q.to, q.gets, q.nonce, q.gas), b = q.service ? one(feeAddress('eth', q.net).address, q.service, q.nonce + 1n, 21000n) : null;
    return { txid: '0x' + a.hash.replace(/^0x/, ''), raw: b ? [a.toHex(), b.toHex()] : [a.toHex()] };
  }

  // ---- Solana: both payments in one transaction ----
  const SOL_FEE = 5000n;
  async function solQuote(name, pub, to, want, usd) {
    const c = net(name).sol, fee = feeAddress('sol', name);
    if (await rpc(c, 'getGenesisHash') !== c.genesis) say('The server is on the wrong Solana network. Nothing was sent.');
    const bal = async (a) => BigInt((await rpc(c, 'getBalance', [a, { commitment: 'confirmed' }])).value);
    const [have, theirs, ours, least] = await Promise.all([bal(pub.sol), bal(to.address), bal(fee.address), rpc(c, 'getMinimumBalanceForRentExemption', [0]).then(BigInt)]);
    const amount = want === 'all' ? have - SOL_FEE : want, left = have - amount - SOL_FEE;
    if (amount <= 0n || left < 0n) say('You do not have that much Solana.');
    if (left > 0n && left < least) say('That would leave too little Solana behind for the network to keep your account open. Send a bit less, or everything.');
    const s = feeOn('sol', name, to.address, amount, usd);
    // An empty account cannot receive less than the network's minimum, and the whole payment would fail with it.
    const waived = s.gift ? 'support' : s.fee === 0n ? 'small' : ours === 0n && s.fee < least ? 'account' : '';
    const gets = amount - (waived ? 0n : s.fee);
    if (theirs === 0n && gets < least) say('This is their first Solana, so the network needs it to be at least ' + format('sol', least + least / 50n) + ' SOL.');
    return { amount, gets, service: waived ? 0n : s.fee, rate: s.rate, waived, network: SOL_FEE, total: amount + SOL_FEE, to: to.address, from: pub.sol };
  }
  async function solSign(q, phrase) {
    const c = net(q.net).sol, key = keys(phrase).sol;
    if (sol.getAddress(key) !== q.from) say('The recovery phrase does not match this wallet.');
    const hash = (await rpc(c, 'getLatestBlockhash', [{ commitment: 'confirmed' }])).value.blockhash;
    const pay = [sol.sys.transferSol({ source: q.from, destination: q.to, amount: q.gets })];
    if (q.service) pay.push(sol.sys.transferSol({ source: q.from, destination: feeAddress('sol', q.net).address, amount: q.service }));
    const [txid, raw] = sol.signTx(key, sol.createTx(q.from, pay, hash, 'legacy'));
    return { txid, raw: [raw] };
  }

  // ---- sending what was signed ----
  /** sent: a server took it. refused: every server said no. unknown: it may or may not have gone out. */
  async function broadcast({ coin, net: name, raw }) {
    const c = net(name)[coin];
    async function push(tx) {
      let refused = '', silent = false;
      for (const u of c.urls) {
        try {
          if (coin === 'btc') await text(u + '/tx', 'POST', tx);
          else if (coin === 'eth') await rpcAt(u, 'eth_sendRawTransaction', [tx]);
          else await rpcAt(u, 'sendTransaction', [tx, { encoding: 'base64', preflightCommitment: 'confirmed' }]);
          return { state: 'sent' };
        } catch (e) {
          const why = String(e.refused || (e.status === 400 && e.body) || '');
          if (/already (known|in|been)|alreadyprocessed|txn-already|already_exists/i.test(why)) return { state: 'sent' };
          if (why) refused = why.slice(0, 200); else silent = true;
        }
      }
      return silent ? { state: 'unknown' } : { state: 'refused', why: refused };
    }
    const r = await push(raw[0]);
    if (r.state === 'sent') for (const more of raw.slice(1)) for (let i = 0; i < 3; i++) if ((await push(more)).state === 'sent') break;
    return r;
  }
  async function status({ coin, net: name, txid }) {
    const c = net(name)[coin];
    if (coin === 'btc') {
      try { return { state: (await first(c.urls, async (u) => { try { return await json(u + '/tx/' + txid + '/status'); } catch (e) { if (e.status === 404) return { missing: 1 }; throw e; } })) }; }
      catch (e) { throw e; }
    }
    if (coin === 'eth') { const r = await rpc(c, 'eth_getTransactionReceipt', [txid]).catch((e) => { if (/no result/.test(e.message)) return null; throw e; }); return { state: r ? { confirmed: r.status === '0x1', failed: r.status !== '0x1' } : { waiting: 1 } }; }
    const r = (await rpc(c, 'getSignatureStatuses', [[txid], { searchTransactionHistory: true }])).value[0];
    return { state: r ? { confirmed: !r.err && r.confirmationStatus !== 'processed', failed: !!r.err } : { missing: 1 } };
  }

  // ---- amounts as people write them ----
  function format(coin, units) {
    const d = DECIMALS[coin], s = units.toString().padStart(d + 1, '0');
    return (s.slice(0, -d) + '.' + s.slice(-d)).replace(/\.?0+$/, '');
  }
  function parse(coin, text) {
    const m = /^(\d{0,12})(?:\.(\d*))?$/.exec(text.trim());
    if (!m || !(m[1] || m[2])) say('Enter an amount, like 0.05.');
    if ((m[2] || '').length > DECIMALS[coin]) say('That has more decimal places than ' + coin.toUpperCase() + ' allows.');
    return BigInt(m[1] || '0') * unit(coin) + BigInt((m[2] || '').padEnd(DECIMALS[coin], '0') || '0');
  }
  const cents = (coin, units, usd) => Number(units * usd / unit(coin)) / 1e6;

  const ops = {
    create() { const phrase = bip39.generateMnemonic(wordlist, 128); return { secret: phrase, pub: publicSide(phrase) }; },
    restore({ phrase }) {
      const p = clean(phrase || '');
      if (![12, 15, 18, 21, 24].includes(p.split(' ').length)) say('A recovery phrase has 12 or 24 words.');
      const odd = p.split(' ').filter((w) => !wordlist.includes(w));
      if (odd.length) say('"' + odd[0] + '" is not one of the words used in recovery phrases. Check the spelling.');
      if (!bip39.validateMnemonic(p, wordlist)) say('Those words do not form a valid phrase. Check their order.');
      return { secret: p, pub: publicSide(p) };
    },
    async overview({ net: name, pub, btcState }) {
      const c = net(name), out = {};
      const part = async (coin, f) => {
        try {
          const r = await f(), usd = await price(coin).catch(() => 0n);
          out[coin] = { ...r, balance: format(coin, r.units), usd: usd ? cents(coin, r.units, usd) : null, price: usd ? Number(usd) / 1e6 : null };
          delete out[coin].units;
        } catch (e) { out[coin] = { error: e instanceof Problem ? e.message : 'Could not be loaded.' }; }
      };
      await Promise.all([
        part('btc', async () => { const l = await btcLook(name, pub, btcState); return { units: l.confirmed + l.pending, pending: l.pending ? format('btc', l.pending < 0n ? -l.pending : l.pending) : '', incoming: l.pending > 0n, receive: l.receive, state: l.state }; }),
        part('eth', async () => ({ units: num(await rpc(c.eth, 'eth_getBalance', [pub.eth, 'latest'])), receive: pub.eth })),
        part('sol', async () => ({ units: BigInt((await rpc(c.sol, 'getBalance', [pub.sol, { commitment: 'confirmed' }])).value), receive: pub.sol })),
      ]);
      return out;
    },
    address({ coin, net: name, pub, btcState }) { return { address: coin === 'btc' ? btcAddress(net(name).btc, pub.btc[name], 0, (btcState && btcState.r) || 0).address : (net(name), pub[coin]) }; },
    support() { return Object.fromEntries(['btc', 'eth', 'sol'].map((c) => [c, { real: PAY_TO[c], test: feeAddress(c, 'test').address }])); },
    check({ coin, net: name, to }) { return { address: destination(coin, name, to).address }; },
    async price({ coin }) { return { price: Number(await price(coin)) / 1e6 }; },
    /** amount in coins, or dollars with inDollars, or "all". What this returns is exactly what gets signed. */
    async quote({ coin, net: name, pub, to, amount, inDollars, btcState }) {
      const dest = destination(coin, name, to), usd = await price(coin);
      let want = 'all';
      if (amount !== 'all') {
        want = inDollars ? parse('eth', amount) * 1000000n * unit(coin) / usd / unit('eth') : parse(coin, amount);
        if (want <= 0n) say('Enter an amount above zero.');
      }
      const q = await { btc: btcQuote, eth: ethQuote, sol: solQuote }[coin](name, pub, dest, want, usd, btcState);
      Object.assign(q, { coin, net: name, at: now() });
      const id = hex.encode(crypto.getRandomValues(new Uint8Array(8)));
      quotes.clear();
      quotes.set(id, q);
      const show = (u) => ({ coin: format(coin, u), usd: cents(coin, u, usd) });
      return { id, coin, net: name, to: dest.address, amount: show(q.amount), service: show(q.service), rate: Number(q.rate) / 100, waived: q.waived, gets: show(q.gets), network: show(q.likely || q.network), networkMost: show(q.network), total: show(q.total), price: Number(usd) / 1e6, btcState: q.state };
    },
    async sign({ id }, secret) {
      const q = quotes.get(id);
      quotes.delete(id);  // one signature per confirmation
      if (!q || now() - q.at > 180000) say('That took a while and the numbers may have changed. Start the payment again.');
      return { coin: q.coin, net: q.net, ...(await { btc: btcSign, eth: ethSign, sol: solSign }[q.coin](q, secret)) };
    },
    broadcast, status,
  };

  return async (op, args, secret) => {
    try {
      if (!Object.prototype.hasOwnProperty.call(ops, op)) say('Unknown action.');
      return await ops[op](args || {}, secret);
    } catch (e) {
      return { error: e instanceof Problem ? e.message : 'Something went wrong in the wallet. Nothing was sent.' };
    }
  };
}
