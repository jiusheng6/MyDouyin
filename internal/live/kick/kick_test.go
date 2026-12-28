package kick

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"

	"douyin/internal/live"
)

func TestClientResolveSearchAndHot(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v2/channels/tester":
			if r.URL.Query().Get("query") != "" {
				t.Fatal("channel endpoint received query")
			}
			_, _ = w.Write([]byte(fmt.Sprintf(`{"slug":"tester","playback_url":%q,"user":{"username":"Tester","profile_pic":"https://files.kick.com/avatar.webp"},"livestream":{"session_title":"Live title","is_live":true,"viewer_count":321,"thumbnail":{"url":"https://files.kick.com/cover.jpg"},"categories":[{"name":"Games"}]},"chatroom":{"id":77}}`, srv.URL+"/stream/master.m3u8")))
		case r.URL.Path == "/stream/master.m3u8":
			_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-MEDIA:TYPE=VIDEO,GROUP-ID=\"720p60\",NAME=\"720p60\"\n#EXT-X-STREAM-INF:BANDWIDTH=2000000,RESOLUTION=1280x720,VIDEO=\"720p60\"\n720.m3u8\n#EXT-X-MEDIA:TYPE=VIDEO,GROUP-ID=\"360p30\",NAME=\"360p\"\n#EXT-X-STREAM-INF:BANDWIDTH=500000,RESOLUTION=640x360,VIDEO=\"360p30\"\nhttps://cdn.example/360.m3u8\n"))
		case r.URL.Path == "/api/v1/search":
			_, _ = w.Write([]byte(`{"data":{"livestreams":[{"slug":"tester","title":"Live title","thumbnail":{"src":"https://files.kick.com/cover.jpg"},"is_live":true}],"channels":[{"slug":"offline","username":"Offline","profile_picture":"https://files.kick.com/offline.webp","is_live":false}]}}`))
		case r.URL.Path == "/api/v1/top-channels":
			_, _ = w.Write([]byte(`{"data":[{"slug":"tester","username":"Tester","profile_pic":"https://files.kick.com/avatar.webp","is_live":true,"followers_count":99}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.Client())
	c.BaseURL, c.SearchURL, c.WebURL = srv.URL, srv.URL, srv.URL
	st, err := c.CheckStatus(t.Context(), "TESTER")
	if err != nil || st.State != live.StateLive || st.Anchor != "Tester" || st.Category != "Games" {
		t.Fatalf("status = %+v, err = %v", st, err)
	}
	plan, err := c.ResolveStream(t.Context(), live.StreamRequest{Platform: live.PlatformKick, RoomID: "tester", QualityID: "360p30"})
	if err != nil || len(plan.Qualities) != 2 || !strings.HasSuffix(plan.HlsURL, "/360.m3u8") || !plan.Qualities[1].Active {
		t.Fatalf("plan = %+v, err = %v", plan, err)
	}
	rooms, err := c.Search(t.Context(), "tester", 10)
	if err != nil || len(rooms) != 2 || rooms[0].State != live.StateLive || rooms[1].RoomID != "offline" {
		t.Fatalf("search = %+v, err = %v", rooms, err)
	}
	hot, more, err := c.HotRooms(t.Context(), 1)
	if err != nil || more || len(hot) != 1 || hot[0].RoomID != "tester" {
		t.Fatalf("hot = %+v, more = %v, err = %v", hot, more, err)
	}
}

type fakeSocket struct {
	mu     sync.Mutex
	reads  [][]byte
	writes [][]byte
	ctx    context.Context
	cancel context.CancelFunc
}

func (s *fakeSocket) Write(ctx context.Context, _ websocket.MessageType, data []byte) error {
	s.mu.Lock()
	s.writes = append(s.writes, append([]byte(nil), data...))
	s.mu.Unlock()
	return nil
}

func (s *fakeSocket) Read(ctx context.Context) (websocket.MessageType, []byte, error) {
	if len(s.reads) == 0 {
		<-ctx.Done()
		return websocket.MessageText, nil, ctx.Err()
	}
	data := s.reads[0]
	s.reads = s.reads[1:]
	return websocket.MessageText, data, nil
}

func (s *fakeSocket) CloseNow() error    { return nil }
func (s *fakeSocket) SetReadLimit(int64) {}

func TestClientConnectDanmaku(t *testing.T) {
	pushData, _ := json.Marshal(map[string]any{
		"id": "message-1", "type": "message", "content": "hello Kick",
		"created_at": "2026-12-26T13:43:44+00:00",
		"sender":     map[string]any{"username": "viewer", "identity": map[string]string{"color": "#55FFC7"}},
	})
	push, _ := json.Marshal(map[string]any{"push": map[string]any{"pub": map[string]any{"data": map[string]string{
		"event": `App\Events\ChatMessageEvent`, "data": string(pushData),
	}}}})
	sock := &fakeSocket{reads: [][]byte{[]byte(`{"id":1,"connect":{}}`), []byte(`{"id":2,"subscribe":{}}`), push}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v2/channels/tester":
			_, _ = w.Write([]byte(`{"slug":"tester","user":{"username":"Tester"},"livestream":{"is_live":true},"chatroom":{"id":77}}`))
		case "/api/v1/realtime/auth/connection":
			_, _ = w.Write([]byte(`{"data":{"token":"guest-token"}}`))
		case "/api/v1/realtime/channels/77/chat/connection":
			_, _ = w.Write([]byte(`{"data":{"connections":[{"credentials":{"url":"wss://chat.example/connect"}}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.Client())
	c.BaseURL, c.WebURL = srv.URL, srv.URL
	c.Dial = func(context.Context, string, *websocket.DialOptions) (socket, *http.Response, error) {
		return sock, nil, nil
	}
	ctx, cancel := context.WithCancel(t.Context())
	var got live.DanmakuMsg
	err := c.ConnectDanmaku(ctx, "tester", func(msg live.DanmakuMsg) {
		got = msg
		cancel()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("ConnectDanmaku error = %v", err)
	}
	if got.Platform != live.PlatformKick || got.User != "viewer" || got.Text != "hello Kick" || got.Color != 0x55ffc7 {
		t.Fatalf("message = %+v", got)
	}
	sock.mu.Lock()
	defer sock.mu.Unlock()
	if len(sock.writes) < 2 || !strings.Contains(string(sock.writes[1]), "chatrooms.77.v2") {
		t.Fatalf("writes = %q", sock.writes)
	}
}

func TestNormalizeSlugAndChatColor(t *testing.T) {
	if got, ok := NormalizeSlug(" @Some_Channel "); !ok || got != "some_channel" {
		t.Fatalf("slug = %q, ok = %v", got, ok)
	}
	if _, ok := NormalizeSlug("bad slug"); ok {
		t.Fatal("space accepted in slug")
	}
	if got := parseColor("#abc123"); got != 0xabc123 {
		t.Fatalf("color = %#x", got)
	}
	if _, ok := parseChatMessage(`{"type":"system","content":"hello"}`); ok {
		t.Fatal("system event became chat")
	}
}
