"""Stand-ins for the public blockchain servers. Payments are judged by real rules, not by us: Bitcoin Core's
libbitcoinkernel, the py-evm Ethereum machine, and the Solana runtime (LiteSVM).
Needs: pip install py-bitcoinkernel embit eth-tester py-evm eth-account solders"""
import base64, http.server, json, os, re, sys, threading
import pbk
from embit import script as bs
from embit.transaction import Transaction as BTx, TransactionInput as BIn, TransactionOutput as BOut
from eth_account import Account
from eth_tester import EthereumTester, PyEVMBackend
from solders.litesvm import LiteSVM
from solders.pubkey import Pubkey
from solders.transaction import VersionedTransaction as STx

class Chains:
    price = dict(btc=90000.0, eth=3000.0, sol=150.0)
    def __init__(s):
        s.txs, s.utxo, s.lie, s.down, s.log = {}, {}, None, set(), []
        be = PyEVMBackend(); be.chain.chain_id = 1; type(be.chain).chain_id = 1
        s.eth = EthereumTester(be); s.rich = s.eth.get_accounts()[0]; s.ethtx = {}
        s.svm = LiteSVM(); s.soltx = {}
    # ---- Bitcoin ----
    def fund_btc(s, address, sats, confirmed=True):
        tx = BTx(vin=[BIn(os.urandom(32), 0)], vout=[BOut(1234, bs.p2wpkh_from_hash(os.urandom(20)) if hasattr(bs, "p2wpkh_from_hash") else bs.Script(b"\x00\x14" + os.urandom(20))), BOut(sats, bs.address_to_scriptpubkey(address))])
        s._add(tx, confirmed); return tx.txid().hex()
    def _add(s, tx, confirmed):
        i = tx.txid().hex(); s.txs[i] = [tx, confirmed]
        for n, o in enumerate(tx.vout): s.utxo[(i, n)] = o
        return i
    def mine_btc(s):
        for t in s.txs.values(): t[1] = True
    def _btc(s, path, method, body):
        if path == "/v1/fees/recommended": return 200, dict(fastestFee=9, halfHourFee=7, hourFee=5, minimumFee=1)
        if path == "/tx" and method == "POST":
            raw = bytes.fromhex(body)
            tx = BTx.parse(raw); i = tx.txid().hex()
            if i in s.txs: return 400, "sendrawtransaction RPC error: txn-already-known"
            spent = []
            for v in tx.vin:
                k = (v.txid.hex(), v.vout)
                if k not in s.utxo: return 400, "bad-txns-inputs-missingorspent"
                spent.append(s.utxo[k])
            k = pbk.Transaction(raw); outs = [pbk.TransactionOutput(pbk.ScriptPubkey(o.script_pubkey.data), o.value) for o in spent]
            pre = pbk.script.PrecomputedTransactionData(k, outs)
            for n, o in enumerate(spent):
                if not pbk.ScriptPubkey(o.script_pubkey.data).verify(o.value, k, pre, n, pbk.ScriptVerificationFlags.ALL): return 400, "mandatory-script-verify-flag-failed"
            fee = sum(o.value for o in spent) - sum(o.value for o in tx.vout)
            weight = len(raw) + 3 * len(BTx(tx.version, [BIn(v.txid, v.vout, sequence=v.sequence) for v in tx.vin], tx.vout, tx.locktime).serialize())
            if fee * 4 < weight: return 400, "min relay fee not met"
            if any(o.value < 294 for o in tx.vout): return 400, "dust"
            for v in tx.vin: del s.utxo[(v.txid.hex(), v.vout)]
            s._add(tx, False); s.last_btc = dict(fee=fee, vsize=weight / 4, outs=[(o.script_pubkey.data.hex(), o.value) for o in tx.vout]); return 200, i
        p = path.strip("/").split("/")
        if p[0] == "tx":
            if p[1] not in s.txs: return 404, "Transaction not found"
            tx, ok = s.txs[p[1]]
            return (200, tx.serialize().hex()) if p[2] == "hex" else (200, dict(confirmed=ok))
        if p[0] == "address":
            want = bs.address_to_scriptpubkey(p[1]).data
            st = {c: dict(funded_txo_sum=0, spent_txo_sum=0, tx_count=0) for c in (True, False)}
            for i, (tx, ok) in s.txs.items():
                hit = False
                for n, o in enumerate(tx.vout):
                    if o.script_pubkey.data == want: st[ok]["funded_txo_sum"] += o.value; hit = True
                for v in tx.vin:
                    src = s.txs.get(v.txid.hex())
                    if src and src[0].vout[v.vout].script_pubkey.data == want: st[ok]["spent_txo_sum"] += src[0].vout[v.vout].value; hit = True
                st[ok]["tx_count"] += hit
            if len(p) == 2: return 200, dict(chain_stats=st[True], mempool_stats=st[False])
            return 200, [dict(txid=i, vout=n, value=s.lie or o.value, status=dict(confirmed=s.txs[i][1])) for (i, n), o in s.utxo.items() if o.script_pubkey.data == want]
        return 404, "?"
    # ---- Ethereum ----
    def fund_eth(s, a, eth): s.eth.send_transaction(dict(**{"from": s.rich}, to=a, value=int(eth * 10**18), gas=21000, max_fee_per_gas=10**10, max_priority_fee_per_gas=10**9)); s.eth.mine_block()
    def _eth(s, m, p):
        if m == "eth_chainId": return hex(1)
        if m == "eth_getBalance": return hex(s.eth.get_balance(p[0]))
        if m == "eth_getTransactionCount": return hex(s.eth.get_nonce(p[0]))
        if m == "eth_getCode": return "0x"
        if m == "eth_maxPriorityFeePerGas": return hex(10**9)
        if m == "eth_getBlockByNumber": return dict(baseFeePerGas=hex(s.eth.get_block_by_number("latest")["base_fee_per_gas"]))
        if m == "eth_sendRawTransaction":
            h = s.eth.send_raw_transaction(p[0]); s.ethtx[h] = s.eth.get_transaction_by_hash(h); return h
        if m == "eth_getTransactionReceipt":
            if p[0] not in s.ethtx: return None
            return dict(status=hex(s.eth.get_transaction_receipt(p[0])["status"]))
        raise ValueError("method not found " + m)
    # ---- Solana ----
    def fund_sol(s, a, sol): s.svm.airdrop(Pubkey.from_string(a), int(sol * 10**9))
    def sol_balance(s, a): return s.svm.get_balance(Pubkey.from_string(a)) or 0
    def _sol(s, m, p):
        if m == "getGenesisHash": return "5eykt4UsFv8P8NJdTREpY1vzqKqZKvdpKuc147dw2N9d"
        if m == "getBalance": return dict(value=s.sol_balance(p[0]))
        if m == "getMinimumBalanceForRentExemption": return s.svm.minimum_balance_for_rent_exemption(p[0])
        if m == "getLatestBlockhash": return dict(value=dict(blockhash=str(s.svm.latest_blockhash())))
        if m == "sendTransaction":
            tx = STx.from_bytes(base64.b64decode(p[0])); r = s.svm.send_transaction(tx); i = str(tx.signatures[0])
            if type(r).__name__ == "FailedTransactionMetadata": raise ValueError("Transaction simulation failed: " + str(r.err()))
            s.soltx[i] = 1; s.svm.expire_blockhash(); return i
        if m == "getSignatureStatuses": return dict(value=[dict(err=None, confirmationStatus="confirmed") if p[0][0] in s.soltx else None])
        raise ValueError("method not found " + m)

    def handle(s, url, method="GET", body=""):
        """-> (status, body); status 0 means the server could not be reached."""
        s.log.append((method, url)); host = url.split("/")[2]
        if host in s.down or "*" in s.down: return 0, ""
        if "coinbase" in host: c = url.split("/")[5][:3].lower(); return 200, json.dumps(dict(data=dict(amount=str(s.price[c]))))
        if "kraken" in host: c = dict(XBTUSD="btc", ETHUSD="eth", SOLUSD="sol")[url.split("=")[1]]; return 200, json.dumps(dict(error=[], result=dict(X=dict(c=[str(s.price[c] * 1.001), "1"]))))
        if "coingecko" in host: c = url.split("=")[-1]; return 200, json.dumps({c: dict(usd=s.price[dict(bitcoin="btc", ethereum="eth", solana="sol")[c]] * .999)})
        if host.endswith(".onion") or host == "blockstream.info":
            st, r = s._btc(url.split("/api", 1)[1], method, body); return st, r if isinstance(r, str) else json.dumps(r)
        q = json.loads(body)
        try: r = (s._sol if "solana" in host else s._eth)(q["method"], q["params"]); return 200, json.dumps(dict(jsonrpc="2.0", id=1, result=r))
        except Exception as e: return 200, json.dumps(dict(jsonrpc="2.0", id=1, error=dict(code=-32000, message=str(e))))

def https(chains, directory, port=443):
    """Plays the wallet's servers with a made-up certificate authority; the helper is told of it in SSL_CERT_FILE."""
    import datetime, ssl, threading
    from cryptography import x509
    from cryptography.hazmat.primitives import hashes, serialization
    from cryptography.hazmat.primitives.asymmetric import ec
    hosts = re.findall(r'"([a-z0-9.-]+)": +true', open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "../native/net/transport/http.go")).read())
    key, name, now = ec.generate_private_key(ec.SECP256R1()), x509.Name([x509.NameAttribute(x509.NameOID.COMMON_NAME, "test")]), datetime.datetime.now(datetime.timezone.utc)
    cert = (x509.CertificateBuilder().subject_name(name).issuer_name(name).public_key(key.public_key()).serial_number(1).not_valid_before(now - datetime.timedelta(1)).not_valid_after(now + datetime.timedelta(9))
        .add_extension(x509.SubjectAlternativeName([x509.DNSName(h) for h in hosts if not h.endswith(".onion")]), False).add_extension(x509.BasicConstraints(True, None), True).sign(key, hashes.SHA256()))
    pem = cert.public_bytes(serialization.Encoding.PEM)
    open(directory + "/ca.pem", "wb").write(pem)
    open(directory + "/server.pem", "wb").write(pem + key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8, serialization.NoEncryption()))
    lock = threading.Lock()
    class H(http.server.BaseHTTPRequestHandler):
        protocol_version = "HTTP/1.1"
        def log_message(s, *a): pass
        def go(s):
            body = s.rfile.read(int(s.headers.get("content-length") or 0)).decode()
            with lock: st, r = chains.handle("https://" + s.headers["host"] + s.path, s.command, body)
            if not st: s.close_connection = True; return  # dead line
            s.send_response(st); s.send_header("content-length", str(len(r.encode()))); s.end_headers(); s.wfile.write(r.encode())
        do_GET = do_POST = go
    plain = http.server.ThreadingHTTPServer(("127.0.0.1", 80), H); plain.daemon_threads = True; threading.Thread(target=plain.serve_forever, daemon=True).start()  # onion addresses
    srv = http.server.ThreadingHTTPServer(("127.0.0.1", port), H); srv.daemon_threads = True
    ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER); ctx.load_cert_chain(directory + "/server.pem"); srv.socket = ctx.wrap_socket(srv.socket, server_side=True, do_handshake_on_connect=False)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    return hosts

if __name__ == "__main__":  # for wallet/test.mjs: POST {"call": name, "args": [...]}
    c = Chains()
    class H(http.server.BaseHTTPRequestHandler):
        def log_message(s, *a): pass
        def do_POST(s):
            q = json.loads(s.rfile.read(int(s.headers["content-length"])))
            if q["call"] == "set": setattr(c, q["args"][0], set(q["args"][1]) if q["args"][0] == "down" else q["args"][1]); r = None
            elif q["call"] == "get": r = getattr(c, q["args"][0]); 
            elif q["call"] == "eth_balance": r = str(c.eth.get_balance(q["args"][0]))
            else: r = getattr(c, q["call"])(*q["args"])
            b = json.dumps(r, default=str).encode(); s.send_response(200); s.send_header("content-length", str(len(b))); s.end_headers(); s.wfile.write(b)
    http.server.HTTPServer(("127.0.0.1", int(sys.argv[1])), H).serve_forever()
