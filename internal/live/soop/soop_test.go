package soop

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"douyin/internal/live"
)

func testPlayerData(broadcasting bool, typ string) playerData {
	data := playerData{
		IsBroadcasting: broadcasting,
		BroadNo:        299590169,
		BJID:           "khm11903",
		BJNick:         "Faker",
		Title:          "Ranked",
		CategoryTags:   []string{"League of Legends"},
		ChannelDomain:  "chat-test.sooplive.com",
		ChannelPort:    8000,
		ChatNo:         7158,
		CDN:            "gcp_cdn",
		ViewPresets: []viewPreset{
			{Label: "360p", Name: "sd", Bitrate: 500, Resolution: "360"},
			{Label: "720p", Name: "hd4k", Bitrate: 4000, Resolution: "720"},
			{Label: "1080p", Name: "original", Bitrate: 7000, Resolution: "1080"},
		},
	}
	if typ == "aid" {
		data.AID = "aid-token"
	}
	return data
}

func newTestClient(t *testing.T, handler http.Handler) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	c := NewClient(srv.Client())
	c.APIURL = srv.URL + "/api/v1/live"
	c.SearchURL = srv.URL + "/search"
	c.ManagerURL = srv.URL + "/manager"
	return c, srv
}

func TestClientStatusStreamSearchAndHot(t *testing.T) {
	c, srv := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/live/player-view":
			typ := r.URL.Query().Get("type")
			_ = json.NewEncoder(w).Encode(apiEnvelope{Code: 0, Message: "OK", Data: testPlayerData(true, typ)})
		case r.URL.Path == "/api/v1/live/broadcast-main-list":
			_ = json.NewEncoder(w).Encode(hotEnvelope{Code: 0, Data: struct {
				TotalCount int            `json:"totalCount"`
				Count      int            `json:"count"`
				Broadcasts []hotBroadcast `json:"broadcasts"`
			}{TotalCount: 1, Count: 1, Broadcasts: []hotBroadcast{{UserID: "faker", UserNick: "Faker", BroadTitle: "Live", BroadThumb: "//liveimg.sooplive.com/m/1", CurrentViewCnt: 99}}}})
		case r.URL.Path == "/manager":
			_ = json.NewEncoder(w).Encode(managerResponse{Result: "1", ViewURL: "https://cdn.sooplive.com/live.m3u8"})
		case r.URL.Path == "/search":
			_, _ = w.Write([]byte(`{"RESULT":"1","HAS_MORE_LIST":false,"TOTAL_CNT":"1","REAL_BROAD":[{"broad_title":"LOL","broad_img":"https://liveimg.sooplive.com/m/2","station_name":"Faker","broad_cate_name":"LOL","user_id":"faker","current_view_cnt":"42"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	status, err := c.CheckStatus(t.Context(), "Faker")
	if err != nil || status.State != live.StateLive || status.RoomID != "khm11903" {
		t.Fatalf("status = %+v, %v", status, err)
	}
	plan, err := c.ResolveStream(t.Context(), live.StreamRequest{Platform: live.PlatformSOOP, RoomID: "khm11903", QualityID: "hd4k"})
	if err != nil {
		t.Fatal(err)
	}
	if plan.HlsURL == "" || !strings.Contains(plan.HlsURL, "aid=aid-token") || plan.Qualities[1].ID != "hd4k" || !plan.Qualities[1].Active {
		t.Fatalf("plan = %+v", plan)
	}
	if got := plan.Headers["Origin"]; got != originURL {
		t.Fatalf("Origin = %q", got)
	}
	rooms, err := c.Search(t.Context(), "faker", 10)
	if err != nil || len(rooms) != 1 || rooms[0].RoomID != "faker" {
		t.Fatalf("search = %+v, %v", rooms, err)
	}
	hot, more, err := c.HotRooms(t.Context(), 1)
	if err != nil || more || len(hot) != 1 || hot[0].Cover != "https://liveimg.sooplive.com/m/1" {
		t.Fatalf("hot = %+v, %v, %v", hot, more, err)
	}
}

func TestChatProtocol(t *testing.T) {
	var chatServer *httptest.Server
	chatServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/live/player-view" {
			_ = json.NewEncoder(w).Encode(apiEnvelope{Code: 0, Message: "OK", Data: testPlayerData(true, "live")})
			return
		}
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"chat"}, InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		_, packet, err := conn.Read(r.Context())
		if err != nil {
			return
		}
		service, _, ok := parseChatPacket(packet)
		if !ok || service != 1 {
			return
		}
		_ = conn.Write(r.Context(), websocket.MessageBinary, chatPacket(1, "guest", "16"))
		_, join, err := conn.Read(r.Context())
		if err != nil {
			return
		}
		service, fields, ok := parseChatPacket(join)
		if !ok || service != 2 || len(fields) == 0 || fields[0] != "7158" {
			return
		}
		_ = conn.Write(r.Context(), websocket.MessageBinary, chatPacket(5, "hello SOOP", "msg-1", "16711680", "0", "0", "Faker", "0"))
		<-r.Context().Done()
	}))
	defer chatServer.Close()

	c := NewClient(chatServer.Client())
	c.APIURL = chatServer.URL + "/api/v1/live"
	c.ChatURL = "ws" + strings.TrimPrefix(chatServer.URL, "http") + "/chat"
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx = live.WithDanmakuStatus(ctx, func(online bool, err error) {
		if err != nil {
			t.Logf("chat status: %v", err)
		}
	})
	messages := make(chan live.DanmakuMsg, 1)
	go func() { _ = c.ConnectDanmaku(ctx, "khm11903", func(msg live.DanmakuMsg) { messages <- msg; cancel() }) }()
	select {
	case msg := <-messages:
		if msg.Platform != live.PlatformSOOP || msg.User != "Faker" || msg.Text != "hello SOOP" || msg.ID != "msg-1" {
			t.Fatalf("message = %+v", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("chat message timeout")
	}
}

func TestChatPacketRejectsTruncatedBody(t *testing.T) {
	packet := chatPacket(5, "text", "id", "0", "0", "0", "name")
	packet = packet[:len(packet)-1]
	if _, _, ok := parseChatPacket(packet); ok {
		t.Fatal("truncated packet accepted")
	}
}
