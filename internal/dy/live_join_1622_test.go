package dy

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
)

// Watching signed in, the account enters the room and stays connected to it
// under its own login; a guest's connection from the same client has none (#1622).
func TestLiveJoinHoldsTheAccountInTheRoom1622(t *testing.T) {
	t.Parallel()
	seen := make(chan *http.Request, 8)
	left := make(chan string, 2)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			http.SetCookie(w, &http.Cookie{Name: "ttwid", Value: "guest", Path: "/"})
			return
		case "/webcast/room/web/enter/":
			w.Write([]byte(`{"status_code":0,"data":{"enter_room_id":"73001"}}`))
		case "/aweme/v1/web/query/user/":
			w.Write([]byte(`{"status_code":0,"id":"7724000000000000001"}`))
		case "/webcast/im/push/v2/":
			conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
			if err != nil {
				return
			}
			seen <- r
			_ = conn.Write(r.Context(), websocket.MessageBinary, buildTestChatPushFrame(t, 1, "ext", false, 9001, "观众", "你好"))
			_, _, _ = conn.Read(r.Context()) // until the viewer leaves
			left <- r.URL.Query().Get("user_unique_id")
			return
		default:
			http.NotFound(w, r)
		}
		seen <- r
	}))
	defer srv.Close()
	c, err := NewAt(t.TempDir(), &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SaveCookies([]Cookie{
		{Name: "sessionid", Value: "me", Domain: ".douyin.com", Path: "/"},
		{Name: "ttwid", Value: "mine", Domain: ".douyin.com", Path: "/"},
	}); err != nil {
		t.Fatal(err)
	}
	next := func(path string) *http.Request {
		t.Helper()
		select {
		case r := <-seen:
			if r.URL.Path != path {
				t.Fatalf("got %s, want %s", r.URL.Path, path)
			}
			return r
		case <-time.After(5 * time.Second):
			t.Fatalf("no %s", path)
			return nil
		}
	}
	sign := func(_ context.Context, room, uid, stub string) (string, error) {
		if stub != LiveWSStub(room, uid) {
			t.Errorf("stub %q is not of room %s and viewer %s", stub, room, uid)
		}
		return "sig", nil
	}
	got := make(chan []LiveMessage, 2)

	stop, err := c.LiveJoin(t.Context(), Live{RoomID: "73001", WebRID: "656"}, sign, func(m []LiveMessage) { got <- m })
	if err != nil {
		t.Fatal(err)
	}
	enter := next("/webcast/room/web/enter/")
	if q := enter.URL.Query(); q.Get("web_rid") != "656" || q.Get("enter_type") != "1" || !strings.Contains(enter.Header.Get("Cookie"), "sessionid=me") {
		t.Fatalf("entered with %v, cookie %q", q, enter.Header.Get("Cookie"))
	}
	next("/aweme/v1/web/query/user/")
	push := next("/webcast/im/push/v2/")
	if q := push.URL.Query(); q.Get("room_id") != "73001" || q.Get("user_unique_id") != "7724000000000000001" || !strings.Contains(push.Header.Get("Cookie"), "sessionid=me") {
		t.Fatalf("connected with %v, cookie %q", q, push.Header.Get("Cookie"))
	}
	if m := <-got; len(m) != 1 || m[0].Text != "你好" {
		t.Fatalf("messages = %+v", m)
	}
	select {
	case <-left:
		t.Fatal("the account left while still watching")
	case <-time.After(100 * time.Millisecond):
	}
	stop()
	select {
	case <-left:
	case <-time.After(5 * time.Second):
		t.Fatal("the account stayed in the room after leaving it")
	}

	stop, err = c.LiveConnectWS(t.Context(), LiveWSConfig{RoomID: "73001", Sign: sign}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if ck := next("/webcast/im/push/v2/").Header.Get("Cookie"); ck != "ttwid=guest" {
		t.Fatalf("a guest connected with cookie %q", ck)
	}
}
