package remotejp

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func mockGateway(t *testing.T, handler http.HandlerFunc, source func() (string, error)) *Client {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	c := New(server.URL, source)
	c.up.Transport = server.Client().Transport
	t.Cleanup(c.Close)
	return c
}

func TestGatewaySession(t *testing.T) {
	var reads atomic.Int32
	var attempts atomic.Int32
	c := mockGateway(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "https://"+r.Host || r.URL.Path != "/api/v1/account" || r.Method != "GET" {
			t.Error("bad gateway request")
		}
		if attempts.Add(1) == 1 {
			if r.Header.Get("Cookie") != "mydouyin_web=old" {
				t.Error("initial session missing")
			}
			w.Header().Set("X-Web-Login", "required")
			w.WriteHeader(401)
			return
		}
		if r.Header.Get("Cookie") != "mydouyin_web=fresh" {
			t.Error("new session missing")
		}
		io.WriteString(w, `{"ok":true}`)
	}, func() (string, error) {
		if reads.Add(1) == 1 {
			return "old", nil
		}
		return "fresh", nil
	})
	var result struct{ OK bool }
	call := func() error { return c.JSON(t.Context(), "GET", "/api/v1/account", nil, &result) }
	if err := call(); !errors.Is(err, ErrLogin) {
		t.Fatal(err)
	}
	for range 2 {
		if err := call(); err != nil || !result.OK {
			t.Fatal("refresh", err)
		}
	}
	if reads.Load() != 2 {
		t.Fatal("session should be reused")
	}
	c.Close()
	if err := call(); !errors.Is(err, errClosed) {
		t.Fatal(err)
	}
}

func TestGatewayTikTokVerification(t *testing.T) {
	c := mockGateway(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		if r.URL.Query().Has("ordinary") {
			io.WriteString(w, `{"error":{"code":"other","message":"tiktok_verification"}}`)
			return
		}
		io.WriteString(w, `{"error":{"code":"tiktok_verification","message":"https://example.invalid/private"}}`)
	}, func() (string, error) { return "session", nil })
	const path = "/api/v1/modes/tiktok/comments"
	if err := c.JSON(t.Context(), "GET", path, nil, nil); !errors.Is(err, ErrTikTokVerification) || strings.Contains(err.Error(), "private") {
		t.Fatalf("unexpected verification error: %v", err)
	}
	if err := c.JSON(t.Context(), "GET", path+"?ordinary=1", nil, nil); err == nil || errors.Is(err, ErrTikTokVerification) {
		t.Fatalf("wrongly treated an ordinary error as verification: %v", err)
	}
}

func TestGatewaySegmentErrors(t *testing.T) {
	for _, tc := range []struct {
		code         int
		marker, want string
	}{
		{403, "youtube_rejected", "youtube_rejected"},
		{403, "other", ""},
		{401, "youtube_rejected", ""},
	} {
		c := mockGateway(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Playback-Error", tc.marker)
			if tc.code == 401 {
				w.Header().Set("X-Web-Login", "required")
			}
			http.Error(w, "private details", tc.code)
		}, func() (string, error) { return "demo", nil })
		u, err := c.LocalURL("/media/example/seg_1.m4s")
		if err != nil {
			t.Fatal(err)
		}
		res, err := c.HTTPClient().Get(u)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != tc.code || res.Header.Get("X-Playback-Error") != tc.want || len(b) != 0 {
			t.Errorf("unexpected error forwarding for status %d", tc.code)
		}
	}
}

func TestGatewayMedia(t *testing.T) {
	c := mockGateway(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "mydouyin_web=app" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected credentials")
		}
		w.Header().Set("Set-Cookie", "internal=private")
		switch r.URL.Path {
		case "/media/h/main.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			io.WriteString(w, "#EXTM3U\n#EXT-X-MAP:URI=\"init.mp4\"\nchunk.ts?n=2\n/media/root.ts\nhttps://"+r.Host+"/media/last.ts\n")
		case "/media/h/chunk.ts":
			if r.URL.Query().Get("n") != "2" || r.Header.Get("Range") != "bytes=1-3" {
				t.Error("range/query lost")
			}
			w.Header().Set("Content-Range", "bytes 1-3/6")
			w.WriteHeader(206)
			io.WriteString(w, "abc")
		case "/media/redirect":
			http.Redirect(w, r, "https://other.invalid/", http.StatusFound)
		default:
			t.Error("unexpected media path")
			w.WriteHeader(404)
		}
	}, func() (string, error) { return "app", nil })
	get := func(raw string, want int) string {
		t.Helper()
		u, err := c.LocalURL(raw)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(u, "mydouyin_web") || !strings.HasPrefix(u, "http://127.0.0.1:") {
			t.Fatal("unexpected player address")
		}
		req, err := http.NewRequestWithContext(t.Context(), "GET", u, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "not-for-upstream")
		req.Header.Set("Cookie", "extra=private")
		if strings.Contains(raw, "chunk.ts") {
			req.Header.Set("Range", "bytes=1-3")
		}
		res, err := c.HTTPClient().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want || res.Header.Get("Set-Cookie") != "" || res.Header.Get("Location") != "" {
			t.Fatalf("unexpected response %v", res.StatusCode)
		}
		if want == 206 && res.Header.Get("Content-Range") != "bytes 1-3/6" {
			t.Fatal("missing content range")
		}
		b, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	hls := get("/media/h/main.m3u8", 200)
	for _, raw := range []string{"/media/h/init.mp4", "/media/h/chunk.ts?n=2", "/media/root.ts", "/media/last.ts"} {
		local, err := c.LocalURL(raw)
		if err != nil || !strings.Contains(hls, local) {
			t.Fatal("HLS path not rebased", raw)
		}
	}
	if get("/media/h/chunk.ts?n=2", 206) != "abc" {
		t.Fatal("wrong body")
	}
	get("/media/redirect", 502)
	for _, raw := range []string{"#EXT-X-KEY:METHOD=AES-128,URI=\"https://other.invalid/key\"", "//other.invalid/stream", "/api/v1/account", "../../login"} {
		if _, err := c.playlist("/media/h/main.m3u8", []byte(raw)); !errors.Is(err, errPath) {
			t.Error("accepted invalid HLS reference", raw)
		}
	}
}

func TestGatewayRejectInvalidPaths(t *testing.T) {
	deny := func() (string, error) { t.Fatal("session read for invalid request"); return "", ErrLogin }
	c := New("https://service.invalid", deny)
	defer c.Close()
	for _, raw := range []string{"//other.invalid/api/v1/x", "https://other.invalid/", "/api/v1/native/auth", "/api/v1/../auth", "/api/v1/%2e%2e/auth", "/api/v1/%255ctest"} {
		if err := c.JSON(t.Context(), "GET", raw, nil, nil); !errors.Is(err, errPath) {
			t.Error("accepted", raw)
		}
	}
	for _, raw := range []string{"/api/v1/auth/live/pandalive", "/media/../logout", "/media//bad", "/media/%5cfoo", "//other.invalid/media/x"} {
		if _, err := c.LocalURL(raw); !errors.Is(err, errPath) {
			t.Error("accepted", raw)
		}
	}
	if _, err := c.HTTPClient().Get("https://other.invalid/video"); !errors.Is(err, errPath) {
		t.Fatal("unrestricted decoder access")
	}
	bad := New("http://example.invalid", deny)
	defer bad.Close()
	if err := bad.WebSocket(t.Context(), "/api/v1/danmaku/ws", func([]byte) {}); !errors.Is(err, errPath) {
		t.Fatal(err)
	}
}

func TestGatewayDanmaku(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	c := mockGateway(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "mydouyin_web=app" || r.URL.Path != "/api/v1/danmaku/ws" {
			t.Error("unexpected handshake")
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.CloseNow()
		if err := conn.Write(ctx, websocket.MessageText, []byte("hi")); err != nil {
			t.Error(err)
			return
		}
		_, _, _ = conn.Read(ctx)
	}, func() (string, error) { return "app", nil })
	var ready, got bool
	_ = c.WebSocket(ctx, "/api/v1/danmaku/ws?roomId=pandalive:test", func(b []byte) {
		if b == nil {
			ready = true
			return
		}
		got = ready && string(b) == "hi"
		cancel()
	})
	if !got {
		t.Fatal("no message after handshake")
	}
}
