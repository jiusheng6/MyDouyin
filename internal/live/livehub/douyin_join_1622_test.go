package livehub

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"douyin/internal/dy"
	"douyin/internal/live"
)

// A signed-in Douyin account joins the rooms MyLive plays, watches them as a
// guest in 无痕模式, and still gets the chat when Douyin refuses it (#1622).
func TestDouyinDanmakuJoinsSignedInRooms1622(t *testing.T) {
	var refuse atomic.Bool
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
			if who != "" {
				seen <- "enter" + who
				if refuse.Load() {
					w.WriteHeader(http.StatusForbidden)
					return
				}
			}
			w.Write([]byte(`{"status_code":0,"data":{"room_status":0,"data":[{"id_str":"73001","status":2,"title":"开播","owner":{"id_str":"9","nickname":"主播","web_rid":"656"},"stream_url":{"hls_pull_url":"https://stream.example.invalid/live.m3u8"}}]}}`))
		case "/aweme/v1/web/query/user/":
			w.Write([]byte(`{"status_code":0,"id":"7724000000000000001"}`))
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
	joins := func(on bool) func() bool { return func() bool { return on } }
	for _, tt := range []struct {
		name   string
		joins  func() bool
		refuse bool
		want   []string
	}{
		{"signed in", joins(true), false, []string{"enter signed-in", "push signed-in"}},
		{"refused", joins(true), true, []string{"enter signed-in", "poll signed-in"}},
		{"无痕模式", joins(false), false, []string{"push"}},
		{"unset", nil, false, []string{"poll signed-in"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			refuse.Store(tt.refuse)
			h, err := New(Config{Douyin: c, DouyinJoins: tt.joins, DouyinWSSign: func(context.Context, string, string, string) (string, error) { return "sig", nil }})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan struct{})
			go func() {
				defer close(done)
				_ = h.ConnectDanmaku(ctx, live.PlatformDouyin, "656", func(live.DanmakuMsg) {})
			}()
			for _, want := range tt.want {
				select {
				case got := <-seen:
					if got != want {
						t.Errorf("got %q, want %q", got, want)
					}
				case <-time.After(5 * time.Second):
					t.Errorf("no %q", want)
				}
			}
			cancel()
			<-done
		})
	}
}
