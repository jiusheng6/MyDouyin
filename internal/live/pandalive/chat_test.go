package pandalive

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"douyin/internal/live"
)

var chatPlay = `{"playMode":"play","chatMode":"chat","token":"test-watch","channel":"42",` + playing[1:]

type chatTransport func(*http.Request) (*http.Response, error)

func (f chatTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Route only the fixed web player socket to a local server. The API and
// the WebSocket handshake must both use the configured transport.
func chatFixture(t *testing.T, signed bool, handler func(context.Context, *websocket.Conn)) *Provider {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: []string{"www.pandalive.co.kr"}})
		if err != nil {
			t.Error("local socket rejected")
			return
		}
		defer conn.CloseNow()
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		handler(ctx, conn)
	}))
	t.Cleanup(server.Close)
	target, _ := url.Parse(server.URL)
	p := NewProvider(&http.Client{Transport: chatTransport(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Origin") != origin || r.Header.Get("User-Agent") != live.DesktopUA {
			t.Error("missing web player headers")
		}
		if r.URL.String() == "https://chat-ws.neolive.kr/connection/websocket" {
			if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
				t.Error("website credentials sent to chat host")
			}
			req := r.Clone(r.Context())
			req.URL.Host, req.URL.Scheme = target.Host, target.Scheme
			return server.Client().Transport.RoundTrip(req)
		}
		if r.URL.Host != "api.pandalive.co.kr" || r.Method != http.MethodPost {
			t.Fatal("unexpected request")
		}
		if signed != (r.Header.Get("Cookie") == "sessKey=sample") {
			t.Fatal("wrong API session")
		}
		switch r.URL.Path {
		case "/v1/member/login_info":
			return reply(verifiedLogin), nil
		case "/v1/live/bj_list":
			return reply(profiles), nil
		case "/v1/live/play":
			if r.FormValue("action") != "watch" || r.FormValue("userId") != "42" {
				t.Fatal("wrong watch action")
			}
			return reply(chatPlay), nil
		case "/v1/chat/refresh_token":
			if r.FormValue("channel") != "42" || r.FormValue("token") != "test-watch" {
				t.Fatal("wrong refresh request")
			}
			return reply(`{"result":true,"token":"test-renewed"}`), nil
		default:
			t.Fatal("unexpected API endpoint")
		}
		return nil, nil
	})})
	if signed {
		if _, err := p.SignIn(t.Context(), testCookies()); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func chatHandshake(t *testing.T, ctx context.Context, conn *websocket.Conn, ttl int) bool {
	t.Helper()
	var connect, sub chatCommand
	if wsjson.Read(ctx, conn, &connect) != nil || connect.ID != 1 || connect.Method != 0 || connect.Params["token"] != "test-watch" {
		t.Error("missing connect")
		return false
	}
	result := fmt.Sprintf(`{"id":1,"result":{"client":"fixture","expires":true,"ttl":%d}}`, ttl)
	if conn.Write(ctx, websocket.MessageText, []byte(result)) != nil || wsjson.Read(ctx, conn, &sub) != nil ||
		sub.Method != 1 || sub.ID != 2 || sub.Params["channel"] != "42" {
		t.Error("missing room subscription")
		return false
	}
	return true
}

func TestChatPublicMessagesAndRefresh(t *testing.T) {
	p := chatFixture(t, true, func(ctx context.Context, conn *websocket.Conn) {
		if !chatHandshake(t, ctx, conn, 1) {
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"id":2,"result":{}}`))
		var refresh chatCommand
		if wsjson.Read(ctx, conn, &refresh) != nil || refresh.Method != 10 || refresh.Params["token"] != "test-renewed" {
			t.Error("expected a token refresh")
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"id":3,"result":{"expires":true,"ttl":60}}
{"result":{"channel":"99","data":{"offset":1,"data":{"type":"chatter","message":"other room"}}}}
{"result":{"type":2,"channel":"42","data":{"data":{"type":"chatter","message":"not a publication"}}}}
{"result":{"channel":"42","data":{"data":{"type":"personal","message":"not public"}}}}
{"result":{"channel":"42","data":{"data":{"type":"FanIn","message":"entry"}}}}
{"result":{"channel":"42","data":{"data":{"type":"chatter","message":{}}}}}
{"result":{"channel":"42","data":{"data":{"type":"chatter","message":"  "}}}}
{"result":{"channel":"42","data":{"offset":9007199254740993,"data":{"type":"chatter","nk":"샘플","message":" 안녕 "}}}}
{"result":{"type":0,"channel":"42","data":{"offset":8,"data":{"type":"bj","nk":"Host","message":"chat"}}}}`))
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var events []string
	ctx = live.WithDanmakuStatus(ctx, func(up bool, err error) {
		if up {
			events = append(events, "online")
		}
	})
	err := p.ConnectDanmaku(ctx, "host", func(m live.DanmakuMsg) {
		if m.Platform != live.PlatformPandaLive || m.At.IsZero() {
			t.Fatal("incomplete message metadata")
		}
		events = append(events, m.ID+"/"+m.User+"/"+m.Text)
		if len(events) == 3 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || !reflect.DeepEqual(events, []string{"online", "9007199254740993/샘플/안녕", "8/Host/chat"}) {
		t.Fatalf("events=%v err=%v", events, err)
	}
}

func TestChatReconnectAndSignOut(t *testing.T) {
	var opens atomic.Int32
	p := chatFixture(t, true, func(ctx context.Context, conn *websocket.Conn) {
		if !chatHandshake(t, ctx, conn, 60) {
			return
		}
		opened := opens.Add(1)
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"id":2,"result":{}}`))
		if opened == 2 {
			_, _, _ = conn.Read(ctx)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var status []bool
	ctx = live.WithDanmakuStatus(ctx, func(up bool, err error) {
		status = append(status, up)
		if len(status) == 3 {
			p.SignOut()
		}
	})
	err := p.ConnectDanmaku(ctx, "host", nil)
	if !errors.Is(err, context.Canceled) || ctx.Err() != nil || !reflect.DeepEqual(status, []bool{true, false, true}) || opens.Load() != 2 {
		t.Fatalf("reconnect or idle sign-out failed: status=%v err=%v", status, err)
	}
}

func TestChatSubscriptionDenied(t *testing.T) {
	p := chatFixture(t, false, func(ctx context.Context, conn *websocket.Conn) {
		if chatHandshake(t, ctx, conn, 60) {
			_ = conn.Write(ctx, websocket.MessageText, []byte(`{"id":2,"error":{"code":103,"message":"test-watch"}}`))
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	ctx = live.WithDanmakuStatus(ctx, func(up bool, err error) {
		if up || err != errChatDenied {
			t.Fatal("unconfirmed or unsanitized status")
		}
	})
	if err := p.ConnectDanmaku(ctx, "host", nil); err != errChatDenied {
		t.Fatalf("denial returned %v", err)
	}
}

func TestChatRoomAccessChanges(t *testing.T) {
	for _, tc := range []struct {
		kind, message string
		want          error
	}{
		{"RoomEnd", "null", errCastEnd},
		{"ServiceCastBlock", "null", errChatDenied},
		{"personal", `{"name":"OverLapLogin"}`, errChatDenied},
		{"personal", `{"name":"UserStop"}`, errChatDenied},
		{"personal", `{"name":"support"}`, nil},
		{"MemberKickOut", `{"idx":37}`, nil},
		{"MemberKickOut", `{"idx":"36"}`, errChatDenied},
		{"ModifyRoom", `{"title":"new"}`, nil},
		{"ModifyRoom", `{"isAdult":true}`, errUnverified},
		{"ModifyRoom", `"{\"isPw\":true}"`, errRestricted},
		{"ModifyRoom", `{"type":"paid"}`, errRestricted},
		{"ModifyRoom", `null`, errChatDenied},
	} {
		s := session{name: "test", idx: 36}
		data := fmt.Sprintf(`{"data":{"type":%q,"message":%s}}`, tc.kind, tc.message)
		if err := s.chatPublication([]byte(data), func(live.DanmakuMsg) {
			t.Fatal("control packet shown as a public comment")
		}); err != tc.want {
			t.Fatalf("%s %s: got %v, want %v", tc.kind, tc.message, err, tc.want)
		}
	}
}

func TestChatRequiresAuthorizedWatch(t *testing.T) {
	for _, tc := range []struct {
		field, replace string
		want           error
	}{
		{`"playMode":"play"`, `"playMode":"preview"`, errChatUnavailable},
		{`"chatMode":"chat"`, `"chatMode":"hide"`, errChatUnavailable},
		{`"chatMode":"chat"`, `"chatMode":"disable"`, errChatUnavailable},
		{`"channel":"42"`, `"channel":"43"`, errChatUnavailable},
		{`"token":"test-watch"`, `"token":""`, errChatUnavailable},
		{`"type":"free"`, `"type":"free","isAdult":true`, errUnverified},
		{`"type":"free"`, `"type":"free","isPw":true`, errRestricted},
		{`"type":"free"`, `"type":"paid"`, errRestricted},
		{`"isLive":true`, `"isLive":false`, errCastEnd},
		{`"result":true`, `"result":false,"message":"test-watch"`, errChatDenied},
	} {
		p := NewProvider(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
			switch r.URL.Path {
			case "/v1/live/bj_list":
				return reply(profiles)
			case "/v1/live/play":
				return reply(strings.Replace(chatPlay, tc.field, tc.replace, 1))
			default:
				t.Fatal("attempted unauthorized chat")
			}
			return nil
		})})
		if err := p.ConnectDanmaku(t.Context(), "host", nil); err != tc.want {
			t.Fatalf("access case %s: got %v", tc.field, err)
		}
	}
}

func TestChatPublicationDecorations(t *testing.T) {
	var got live.DanmakuMsg
	err := new(session).chatPublication([]byte(`{"data":{"type":"manager","nk":"tester","userImg":"https://cdn.pandalive.co.kr/a.jpg","lev":"12","badgeIcon":"https://cdn.pandalive.co.kr/m.png","message":"hi"}}`), func(m live.DanmakuMsg) { got = m })
	if err != nil || got.Author == nil || got.Author.Avatar == "" || len(got.Author.Badges) != 2 || got.Author.Badges[0].Icon == "" || got.Author.Badges[1].Label != "Lv.12" {
		t.Fatalf("author %+v, err %v", got.Author, err)
	}
}

func TestChatMalformedDecorationsKeepText(t *testing.T) {
	const packet = `{"data":{"type":"chatter","nk":"viewer","userImg":{},"avatar":false,"thumbURL":"https://cdn.pandalive.co.kr/thumb","badgeIcon":12,"levelIcon":[],"lev":5,"message":"hello"}}`
	var got live.DanmakuMsg
	err := new(session).chatPublication([]byte(packet), func(m live.DanmakuMsg) { got = m })
	if err != nil || got.Text != "hello" || got.User != "viewer" || got.Author == nil || got.Author.Avatar != "https://cdn.pandalive.co.kr/thumb" || len(got.Author.Badges) != 1 || got.Author.Badges[0].Label != "Lv.5" {
		t.Fatalf("lost valid chat fields: %+v, %v", got, err)
	}
}
