package tiktok

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestClientSetProxySupportsAuthenticatedHTTPSProxy(t *testing.T) {
	var seenAuth, seenHost string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth, seenHost = r.Header.Get("Proxy-Authorization"), r.Host
		r.Header.Set("Authorization", seenAuth)
		if u, p, ok := r.BasicAuth(); !ok || u != "alice" || p != "s3cr:et" {
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		_, _ = io.WriteString(w, "proxied-over-https")
	}))
	defer srv.Close()
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(srv.URL)
	u.User = url.UserPassword("alice", "s3cr:et")
	if err := c.SetProxy(u.String()); err != nil {
		t.Fatalf("SetProxy https: %v", err)
	}
	c.http.Transport.(*http.Transport).TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	resp, err := c.http.Get("http://www.tiktok.com/test-proxy")
	if err != nil {
		t.Fatalf("GET via authenticated HTTPS proxy: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "proxied-over-https" || !strings.HasPrefix(seenAuth, "Basic ") || seenHost != "www.tiktok.com" {
		t.Fatalf("status=%d body=%q auth=%q host=%q", resp.StatusCode, body, seenAuth, seenHost)
	}
}
