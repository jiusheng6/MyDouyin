package media

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestCarryCookieAcrossRedirect(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		want     bool
	}{
		{"https://drive.uc.cn/start", "https://cdn.uc.cn/file", true},
		{"https://drive.uc.cn/start", "http://cdn.uc.cn/file", false},
		{"https://drive.uc.cn/start", "https://evil.example/file", false},
		{"https://www.tiktok.com/start", "https://cdn.tiktok.com/file", true},
	} {
		from, _ := url.Parse(tc.from)
		to, _ := url.Parse(tc.to)
		if got := carryCookieAcrossRedirect(from, to); got != tc.want {
			t.Errorf("carryCookieAcrossRedirect(%q, %q) = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestApplyHeadersCarriesUCCookieToCDN(t *testing.T) {
	target, _ := url.Parse("https://cdn.uc.cn/media.mp4")
	route := &proxyRoute{sourceHost: "drive.uc.cn", headers: map[string]string{
		"Cookie":        "__pus=anonymous",
		"Authorization": "Bearer secret",
	}}
	h := http.Header{}
	route.applyHeaders(h, target)
	if h.Get("Cookie") != "__pus=anonymous" {
		t.Fatalf("Cookie = %q, want anonymous UC cookie", h.Get("Cookie"))
	}
	if h.Get("Authorization") != "" {
		t.Fatalf("Authorization crossed UC hosts: %q", h.Get("Authorization"))
	}
}

func TestStreamProxyUCRedirectKeepsCookie(t *testing.T) {
	t.Parallel()
	payload := bytes.Repeat([]byte("uc-video"), 4096)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "drive.uc.cn" {
			http.Redirect(w, r, "https://cdn.uc.cn/media.mp4", http.StatusFound)
			return
		}
		if r.Host != "cdn.uc.cn" || r.Header.Get("Cookie") != "__pus=anonymous" {
			http.Error(w, "missing UC cookie", http.StatusForbidden)
			return
		}
		http.ServeContent(w, r, "media.mp4", time.Time{}, bytes.NewReader(payload))
	}))
	defer srv.Close()

	transport := srv.Client().Transport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	client := &http.Client{Transport: transport}
	proxy := &streamProxy{routes: map[string]*proxyRoute{}, client: client}
	stream, release, err := proxy.registerOptions(t.Context(), "https://drive.uc.cn/start.mp4", StreamOptions{
		Headers: map[string]string{"Cookie": "__pus=anonymous"},
		Client:  client,
	}, true)
	if err != nil {
		t.Fatalf("registerOptions: %v", err)
	}
	defer release()

	resp, err := http.Get(stream)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent && resp.StatusCode != http.StatusOK {
		t.Fatalf("stream status = %d", resp.StatusCode)
	}
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read stream: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("stream payload mismatch")
	}
}
