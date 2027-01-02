package douyu

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// #1938: a node of danmuproxy refused 8506 while its other ports served, and
// every reconnect went back to 8506. A refused endpoint hands over to the next
// at once, and a dropped session goes on at the one after it.
func TestDanmakuMovesOffRefusedEndpoint1938(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	refused := "ws://" + ln.Addr().String()
	ln.Close()

	serve := func(text string) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
			if err != nil {
				return
			}
			defer conn.CloseNow()
			for range 2 { // loginreq, joingroup
				if _, _, err := conn.Read(r.Context()); err != nil {
					return
				}
			}
			_ = conn.Write(r.Context(), websocket.MessageBinary, EncodeSTT("type@=chatmsg/nn@=水友/txt@="+text+"/"))
		}))
		t.Cleanup(srv.Close)
		return "ws" + strings.TrimPrefix(srv.URL, "http")
	}

	api := httptest.NewServer(http.NotFoundHandler())
	defer api.Close()
	c := NewClient(api.Client(), nil)
	c.WebBaseURL, c.MobileBaseURL = api.URL, api.URL
	c.WSURLs = []string{refused, serve("第一个备用"), serve("第二个备用")}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var got []string
	c.sleepFn = func(ctx context.Context, _ time.Duration) error {
		if len(got) == 0 {
			t.Error("waited before trying the other endpoints")
			cancel()
		}
		return ctx.Err()
	}
	err = c.ConnectDanmaku(ctx, "5135383", func(m DanmakuMsg) {
		if got = append(got, m.Text); len(got) == 2 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || strings.Join(got, ",") != "第一个备用,第二个备用" {
		t.Fatalf("got %q, err %v", got, err)
	}
}
