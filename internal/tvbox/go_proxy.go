package tvbox

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// goProxyAddr is where some netdisk JARs look for the "Go 代理", a download
// accelerator they unpack and run beside themselves (#1720). It is an Android
// executable, so on a computer the JAR's 配置中心 always shows it 离线, and
// playerContent falls back to a relay inside the JAR that fails with a 502.
//
// All the JAR asks of it is GET /api/ping answering "ok". playerContent then
// hands out http://127.0.0.1:5266?url=<link>&thread=<n>&header=<JSON>, which
// goProxyLink takes apart: MyDouyin's own media proxy reads the netdisk link.
var goProxyAddr = "127.0.0.1:5266"

// startGoProxy answers the JARs' ping until the returned stop. It does
// nothing where the address is taken, as by an accelerator that does run.
func startGoProxy() (stop func()) {
	l, err := net.Listen("tcp", goProxyAddr)
	if err != nil {
		return func() {}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/ping", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") })
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go srv.Serve(l)
	return func() { srv.Close() }
}

// goProxyLink is the netdisk link and its request headers in raw, an address
// on the Go accelerator; ok is false for any other URL.
func goProxyLink(raw string) (link string, headers map[string]string, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || !isLoopbackHost(u.Hostname()) || u.Port() != "5266" || strings.Trim(u.Path, "/") != "" {
		return "", nil, false
	}
	q := u.Query()
	if link = strings.TrimSpace(q.Get("url")); !isHTTP(link) {
		return "", nil, false
	}
	return link, parseHeaderValue(json.RawMessage(q.Get("header"))), true
}

// runsGoProxy reports whether the JARs run on this device's own Android
// engine, where the accelerator they unpack does start.
func (m *companion) runsGoProxy() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.android != nil && (!m.extHealthy || !m.android.online())
}
