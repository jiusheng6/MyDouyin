package livehub

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"douyin/internal/dy"
	"douyin/internal/live"
)

// Signed in, MyLive reads a Douyin room's chat with the login, and as a guest
// in 无痕模式 (#1622).
func TestDouyinDanmakuGuestInIncognito1622(t *testing.T) {
	seen := make(chan string, 16) // "<what>" with " signed-in" when it carried the login
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who := ""
		if strings.Contains(r.Header.Get("Cookie"), "sessionid=me") {
			who = " signed-in"
		}
		switch r.URL.Path {
		case "/":
			http.SetCookie(w, &http.Cookie{Name: "ttwid", Value: "guest", Path: "/"})
		case "/webcast/room/web/enter/":
			w.Write([]byte(`{"status_code":0,"data":{"room_status":0,"data":[{"id_str":"73001","status":2,"title":"开播","owner":{"id_str":"9","nickname":"主播","web_rid":"656"},"stream_url":{"hls_pull_url":"https://stream.example.invalid/live.m3u8"}}]}}`))
		case "/webcast/im/push/v2/":
			conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
			if err != nil {
				return
			}
			seen <- "push" + who
			_, _, _ = conn.Read(r.Context())
		case "/webcast/im/fetch/":
			seen <- "poll" + who
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c, err := dy.NewAt(t.TempDir(), &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SaveCookies([]dy.Cookie{{Name: "sessionid", Value: "me", Domain: ".douyin.com", Path: "/"}}); err != nil {
		t.Fatal(err)
	}
	guest := func(on bool) func() bool { return func() bool { return on } }
	for _, tt := range []struct {
		name  string
		guest func() bool
		want  string
	}{
		{"signed in", guest(false), "poll signed-in"},
		{"无痕模式", guest(true), "push"},
		{"unset", nil, "poll signed-in"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h, err := New(Config{Douyin: c, DouyinGuest: tt.guest, DouyinWSSign: func(context.Context, string, string, string) (string, error) { return "sig", nil }})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan struct{})
			go func() {
				defer close(done)
				_ = h.ConnectDanmaku(ctx, live.PlatformDouyin, "656", func(live.DanmakuMsg) {})
			}()
			select {
			case got := <-seen:
				if got != tt.want {
					t.Errorf("got %q, want %q", got, tt.want)
				}
			case <-time.After(5 * time.Second):
				t.Errorf("no %q", tt.want)
			}
			cancel()
			<-done
		})
	}
}
