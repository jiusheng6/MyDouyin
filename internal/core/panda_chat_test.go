package core

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"douyin/internal/netproxy"
)

// All upstream HTTP requests terminate in the fake transport. Only the
// WebSocket upgrade is sent over a socket, to the local fixture.
func TestPandaChatSubscription(t *testing.T) {
	key := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(key, bytes.Repeat([]byte{42}, 32), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MYDOUYIN_PANDA_KEY_FILE", key)
	t.Setenv("MYDOUYIN_WEB_PASSWORD", "test-only")
	upstream := make(chan *websocket.Conn, 3)
	ws := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: []string{"www.pandalive.co.kr"}})
		if err != nil {
			t.Error("fixture handshake failed")
			return
		}
		defer conn.CloseNow()
		upstream <- conn
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		for _, reply := range []string{
			`{"id":1,"result":{"client":"test-only"}}`,
			`{"id":2,"result":{}}`,
		} {
			if _, _, err := conn.Read(ctx); err != nil {
				t.Error("missing handshake")
				return
			}
			if conn.Write(ctx, websocket.MessageText, []byte(reply)) != nil {
				t.Error("failed handshake")
				return
			}
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"result":{"channel":"42","data":{"offset":9007199254740993,"data":{"type":"chatter","nk":"Viewer","message":"hello"}}}}`))
		_, _, _ = conn.Read(ctx)
	}))
	t.Cleanup(ws.Close)
	u, _ := url.Parse(ws.URL)
	var sends atomic.Int32
	const room = `{"userId":"host","userIdx":42,"code":"12345","userNick":"test","isLive":true,"type":"free"}`
	swap(t, &newLiveHTTPClient, func(*netproxy.Resolver) *http.Client {
		return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == "chat-ws.neolive.kr" && r.URL.Path == "/connection/websocket" {
				req := r.Clone(r.Context())
				req.URL.Host, req.URL.Scheme = u.Host, u.Scheme
				return ws.Client().Transport.RoundTrip(req)
			}
			var body string
			switch r.URL.Path {
			case "/v1/member/login_info":
				body = `{"result":true,"loginInfo":{"userInfo":{"isLogin":true,"isAdult":true,"id":"reader","nick":"Reader","idx":45}}}`
			case "/v1/live/bj_list":
				body = `{"result":true,"list":[{"userId":"host","userIdx":42,"media":` + room + `}]}`
			case "/v1/live/play":
				body = `{"result":true,"media":` + room + `,"playMode":"play","chatMode":"chat","token":"fixture-private","channel":"42","chatServer":{"t":123,"token":"fixture-chat"},"playList":{"hls":[{"url":"https://test.playback.live-video.net/live.m3u8"}]}}`
			case "/v1/config/block":
				body = `{"result":true,"adWords":[]}`
			case "/v1/chat/message":
				sends.Add(1)
				if r.FormValue("message") == "hello" {
					body = `{"result":true}`
				} else {
					body = `{"result":false,"message":"fixture-private"}`
				}
			default:
				t.Error("unexpected route")
				return nil, errors.New("wrong route")
			}
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
		})}
	})
	c := startCore(t, Config{})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	connect := func(query string) *websocket.Conn {
		t.Helper()
		h := http.Header{}
		h.Set("Authorization", "Bearer "+c.Info().Token)
		h.Set(pandaChatHeader, "site-session")
		target := strings.Replace(c.Info().APIBaseURL, "http://", "ws://", 1) + "/api/v1/danmaku/ws?source=live&roomId=pandalive:host" + query
		conn, _, err := websocket.Dial(ctx, target, &websocket.DialOptions{HTTPHeader: h})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.CloseNow() })
		return conn
	}
	read := func(conn *websocket.Conn) map[string]any {
		t.Helper()
		var data map[string]any
		if err := wsjson.Read(ctx, conn, &data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	old := connect("")
	if msg := read(old); msg["id"] != "9007199254740993" || msg["text"] != "hello" || msg["user"] != "Viewer" || msg["type"] != nil {
		t.Fatal("legacy stream changed or lost message ID")
	}
	old.CloseNow()
	<-upstream
	guest := connect("&status=1")
	if st := read(guest); st["type"] != "pandaStatus" || st["online"] != true || st["canSend"] != false || len(st) != 3 {
		t.Fatal("guest status should be read-only")
	}
	guest.CloseNow()
	<-upstream
	if call(t, c, "POST", pandaAuthURL, map[string]string{"cookie": "sessKey=fixture-only"}, nil) != 200 {
		t.Fatal("fixture account failed")
	}
	stream := connect("&status=1")
	st := read(stream)
	id, _ := st["chatId"].(string)
	if _, err := hex.DecodeString(id); err != nil || len(id) != 32 || len(st) != 4 || st["type"] != "pandaStatus" || st["online"] != true || st["canSend"] != true {
		t.Fatal("missing authenticated subscription")
	}
	if msg := read(stream); msg["text"] != "hello" || msg["chatId"] != nil {
		t.Fatal("unexpected chat payload")
	}
	up := <-upstream
	freeze := func(action string) map[string]any {
		t.Helper()
		packet := `{"result":{"channel":"42","data":{"data":{"type":"` + action + `"}}}}`
		if err := up.Write(ctx, websocket.MessageText, []byte(packet)); err != nil {
			t.Fatal(err)
		}
		return read(stream)
	}
	post := func(owner, raw string, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/v1/pandalive/chat/send", strings.NewReader(raw))
		r.Header.Set(pandaChatHeader, owner)
		r.Header.Set("Authorization", "Bearer "+c.Info().Token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		c.routes().ServeHTTP(w, r)
		if w.Code != want || strings.Contains(w.Body.String(), "fixture-") || strings.Contains(w.Body.String(), id) {
			t.Fatalf("chat reply HTTP %d, want %d with no private fields", w.Code, want)
		}
		if want == 200 {
			var result map[string]any
			if json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result) != 1 || result["ok"] != true {
				t.Fatal("ack must not echo a message")
			}
		}
	}
	valid := `{"roomId":"host","text":"hello","chatId":"` + id + `"}`
	if state := freeze("FreezeOn"); state["online"] != true || state["canSend"] != false || state["chatId"] != nil {
		t.Fatal("freeze did not revoke write permission")
	}
	post("site-session", valid, 403)
	thawed := freeze("FreezeOff")
	newID, _ := thawed["chatId"].(string)
	if thawed["canSend"] != true || len(newID) != 32 || newID == id {
		t.Fatal("thaw did not issue a fresh capability")
	}
	post("site-session", valid, 403)
	valid = strings.Replace(valid, id, newID, 1)
	id = newID
	post("", valid, 403)
	post("other", valid, 403)
	post("site-session", strings.Replace(valid, "host", "wrong", 1), 403)
	post("site-session", strings.Replace(valid, id, strings.Repeat("0", 32), 1), 403)
	for _, bad := range []string{valid + "{}", strings.Replace(valid, "hello", "/mute", 1), strings.Replace(valid, "hello", strings.Repeat("a", 101), 1), strings.Replace(valid, "hello", `x","text":"y`, 1), strings.Replace(valid, "hello", `x","token":"y`, 1)} {
		post("site-session", bad, 400)
	}
	post("site-session", valid, 200)
	post("site-session", valid, 429)
	post("site-session", strings.Replace(valid, "hello", "refuse", 1), 502)
	if sends.Load() != 2 {
		t.Fatal("unexpected duplicate or retry")
	}
	stream.CloseNow()
	a, _ := c.modeLocked(ModeLive)
	reg := &a.(*liveMode).pandaChats
	for {
		reg.mu.Lock()
		pending := len(reg.active)
		reg.mu.Unlock()
		if pending == 0 {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("chat lease remained after disconnect")
		}
		time.Sleep(10 * time.Millisecond)
	}
	post("site-session", valid, 403)
}
