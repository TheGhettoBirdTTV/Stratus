package transport

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"io"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"
)

// The wallet's only way out: these servers, through Tor, over HTTPS or at an onion address, which Tor itself encrypts and
// proves. Whatever goes wrong in the wallet page, it has
// nowhere else to send anything. Each server gets its own Tor circuit.
var walletHosts = map[string]bool{
	"mempoolhqx4isw62xs7abwphsq7ldayuidyx2v2oethdhhj6mlo2r6ad.onion": true,
	"explorerzydxu5ecjrkwceayqybizmpjjznk5izmitf2modhcusuqlid.onion": true, "blockstream.info": true,
	"ethereum-rpc.publicnode.com": true, "ethereum-sepolia-rpc.publicnode.com": true, "solana-rpc.publicnode.com": true,
	"eth.drpc.org": true, "sepolia.drpc.org": true,
	"api.devnet.solana.com": true, "api.mainnet-beta.solana.com": true,
	"api.coinbase.com": true, "api.kraken.com": true, "api.coingecko.com": true,
}

//go:embed roots.pem
var mozilla []byte

// roots: Windows and Apple systems may go online by themselves to complete a certificate chain, around Tor. So there we
// check certificates ourselves, against Mozilla's list. Elsewhere Go reads the system's own list without help.
func roots() *tls.Config {
	switch runtime.GOOS {
	case "windows", "darwin", "ios":
	default:
		return nil
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(mozilla)
	return &tls.Config{RootCAs: pool}
}

const maxReply = 1 << 19

func (a *app) client(conf *tls.Config) *http.Client {
	return &http.Client{
		Timeout:       60 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			TLSClientConfig: conf, ForceAttemptHTTP2: true, MaxIdleConnsPerHost: 4, IdleConnTimeout: 90 * time.Second,
			DialContext: func(_ context.Context, _, addr string) (net.Conn, error) {
				host, port, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				number := uint16(443)
				if port == "80" {
					number = 80
				}
				c, err := dialSocks(a.socks, host, number, a.circuits+"-"+host)
				if err == nil {
					c.SetDeadline(time.Time{})
				}
				return c, err
			},
		},
	}
}

// fetch returns status 0 if the server could not be reached or is not on the list.
func (a *app) fetch(method, address, body string) (int, []byte) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" && !(u.Scheme == "http" && strings.HasSuffix(u.Host, ".onion")) || u.User != nil || u.Port() != "" || !walletHosts[u.Host] || method != "GET" && method != "POST" {
		return 0, nil
	}
	a.httpOnce.Do(func() {
		if a.http == nil {
			a.http = a.client(roots())
		}
	})
	req, err := http.NewRequest(method, u.String(), strings.NewReader(body))
	if err != nil {
		return 0, nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	if strings.HasPrefix(body, "{") {
		req.Header.Set("Content-Type", "application/json")
	}
	r, err := a.http.Do(req)
	if err != nil {
		return 0, nil
	}
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, maxReply+1))
	if err != nil || len(b) > maxReply {
		return 0, nil
	}
	return r.StatusCode, b
}
