package livehub

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/live"
	"douyin/internal/live/pandalive"
)

// Mirrors the Web gateway's wire format, including its origin-relative paths.
// This mock cannot use the network; the desktop transport rejects every call
// except the two explicit checks of the local sign-in and catalog.
type fakePandaServer struct {
	t          *testing.T
	feed       string
	playPath   string
	localPath  string
	failure    error
	released   chan string
	chatOpened chan struct{}
}

const remotePandaCard = `{"source":"live","id":"pandalive:host123","author":"Reader","title":"Live",
	"cover":"/api/v1/image?source=live&url=cover","extra":{"avatar":"/api/v1/image?source=live&url=avatar",
	"roomId":"host123","state":"live","platform":"pandalive","online":42,"isAdult":true,"startedAt":"2027-01-02T20:30:00+09:00","rawCover":"https://unused.invalid/image"}}`

func (f *fakePandaServer) JSON(ctx context.Context, method, path string, body, out any) error {
	u, err := url.Parse(path)
	if err != nil || u.IsAbs() {
		return errors.New("expected API path")
	}
	if method == http.MethodDelete {
		if ctx.Err() != nil || body != nil || out != nil {
			f.t.Error("invalid release request")
		}
		f.released <- path
		return nil
	}
	if f.failure != nil {
		return f.failure
	}
	if method == http.MethodGet && body != nil {
		f.t.Error("unexpected GET body")
	}
	switch u.Path {
	case "/api/v1/auth/live/pandalive":
		return json.Unmarshal([]byte(`{"signedIn":true,"account":"Remote Reader","verified":true,"configured":true}`), out)
	case "/api/v1/modes/live/feed":
		f.feed = u.RawQuery
		return json.Unmarshal([]byte(`{"items":[`+remotePandaCard+`,
			{"source":"live","id":"pandalive:preview","extra":{"platform":"pandalive","roomId":"preview","isAdult":true,"locked":true,"avatar":"/api/v1/image?source=live&url=private"}},
			{"source":"live","id":"huya:123","extra":{"platform":"huya","roomId":"123"}}],"hasMore":true}`), out)
	case "/api/v1/modes/live/detail":
		if u.Query().Get("id") != "pandalive:host123" {
			f.t.Error("bad detail ID")
		}
		return json.Unmarshal([]byte(`{"card":`+remotePandaCard+`}`), out)
	case "/api/v1/play":
		b, _ := json.Marshal(body)
		var req map[string]any
		if method != http.MethodPost || json.Unmarshal(b, &req) != nil || len(req) != 4 || req["source"] != "live" || req["id"] != "pandalive:host123" || req["quality"] != "1080" || req["keepLive"] != true {
			f.t.Error("unexpected play contract")
		}
		stream := f.playPath
		if stream == "" {
			stream = "/media/s/mock/stream.m3u8"
		}
		return json.Unmarshal([]byte(`{"source":"live","id":"pandalive:host123","sessionId":"sess-1234567890abcdef","isLive":true,
			"title":"Live","author":"Reader","subtitle":"19+ · Games","streamType":"hls","streamUrl":"`+stream+`",
			"headers":{"Cookie":"never-copy"},"qualities":[{"id":"1080","label":"1080p","active":true},{"id":"auto","label":"自动","active":false}]}`), out)
	}
	return errors.New("unexpected method or path")
}

func (f *fakePandaServer) LocalURL(path string) (string, error) {
	if !strings.HasPrefix(path, "/media/") && !strings.HasPrefix(path, "/api/v1/image?") {
		f.t.Error("external media URL")
	}
	if f.localPath != "" {
		return f.localPath, nil
	}
	return "http://127.0.0.1:53333/relay" + path, nil
}

func (f *fakePandaServer) WebSocket(ctx context.Context, path string, onMessage func([]byte)) error {
	if f.failure != nil {
		return f.failure
	}
	u, err := url.Parse(path)
	if err != nil || u.Path != "/api/v1/danmaku/ws" || u.Query().Get("source") != "live" || u.Query().Get("roomId") != "pandalive:host123" {
		return errors.New("invalid WS path")
	}
	onMessage(nil)
	onMessage([]byte(`{"user":"Viewer","text":"hello","color":"#1122aa","mode":1}`))
	onMessage([]byte(`{"text":"   "}`))
	if f.chatOpened != nil {
		close(f.chatOpened)
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}

func (f *fakePandaServer) waitRelease(t *testing.T) {
	t.Helper()
	select {
	case path := <-f.released:
		if path != "/api/v1/play/sess-1234567890abcdef" {
			t.Fatalf("bad session release %q", path)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing session release")
	}
}

type fakeLocalPanda struct{ calls atomic.Int32 }

func (f *fakeLocalPanda) RoundTrip(req *http.Request) (*http.Response, error) {
	f.calls.Add(1)
	body := `{"result":true,"list":[]}`
	if req.URL.Path == "/v1/member/login_info" {
		body = `{"result":true,"loginInfo":{"userInfo":{"isLogin":true,"id":"local","nick":"Local Reader"}}}`
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

func TestPandaRemoteHub(t *testing.T) {
	const platform = live.PlatformPandaLive
	local := &fakeLocalPanda{}
	h, err := New(Config{HTTPClient: &http.Client{Transport: local}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if _, err = h.SignInPandaLive(ctx, []*http.Cookie{{Name: "sessKey", Value: "local-only", Domain: ".pandalive.co.kr", Path: "/"}}); err != nil {
		t.Fatal(err)
	}
	f := &fakePandaServer{t: t, released: make(chan string, 4)}
	h.SetRemotePanda(f)
	defer h.SetRemotePanda(nil)
	if name, verified, err := pandalive.RemoteAccount(ctx, f); err != nil || name != "Remote Reader" || !verified || h.PandaLiveVerified() || h.PandaLiveAccount() != "Local Reader" {
		t.Fatal("server and desktop accounts not isolated")
	}
	since := time.Date(2027, 1, 2, 11, 30, 0, 0, time.UTC)
	checkFeed := func(channel, keyword, cursor string, rooms []live.SearchRoom, more bool, err error) {
		t.Helper()
		q, _ := url.ParseQuery(f.feed)
		filter, _ := url.ParseQuery(q.Get("filter"))
		if err != nil || !more || q.Get("channel") != channel || q.Get("cursor") != cursor || filter.Get("q") != keyword || len(rooms) != 2 {
			t.Fatalf("feed %s %q: %d rooms, err %v", channel, f.feed, len(rooms), err)
		}
		r := rooms[0]
		if r.RoomID != "host123" || r.State != live.StateLive || !r.IsAdult || r.Online != 42 || !r.StartedAt.Equal(since) || !strings.Contains(r.Avatar, "/relay/") || !strings.Contains(r.Cover, "/relay/") || !rooms[1].Locked || rooms[1].Avatar != "" {
			t.Fatal("room metadata or locked preview")
		}
	}
	rs, more, err := h.PandaLiveRooms(ctx, 2)
	checkFeed("rec_pandalive", "", "2", rs, more, err)
	rs, more, err = h.PandaLiveAdultRooms(ctx, "노래 & +", 3)
	checkFeed("adult_pandalive", "노래 & +", "3", rs, more, err)
	rs, more, err = h.PandaLiveFollowing(ctx, 1)
	checkFeed("following_pandalive", "", "", rs, more, err)
	rs, err = pandalive.RemoteSubscriptions(ctx, f)
	checkFeed("pandalive", "", "", rs, true, err)
	rs, err = h.Search(ctx, "主播 & +", platform)
	checkFeed("rec_pandalive", "主播 & +", "", rs, true, err)
	sts := h.CheckStatuses(ctx, []live.Channel{{Platform: platform, RoomID: "host123", ID: "saved"}})
	if st := sts["saved"]; st.Anchor != "Reader" || !st.IsAdult || st.State != live.StateLive || !st.StartedAt.Equal(since) || st.Avatar == "" {
		t.Fatalf("remote status %+v", st)
	}
	req := live.StreamRequest{Platform: platform, RoomID: "host123", QualityID: "1080"}
	plan, err := h.ResolveStream(ctx, req)
	if err != nil || plan.HlsURL != "http://127.0.0.1:53333/relay/media/s/mock/stream.m3u8" || len(plan.Qualities) != 2 || !plan.Qualities[0].Active || plan.Qualities[1].ID != "auto" || !plan.IsAdult || plan.Headers != nil || plan.Referer != "" || plan.Release == nil {
		t.Fatal("wrong remote plan", err)
	}
	plan.Release()
	plan.Release()
	f.waitRelease(t)
	var online bool
	var msgs []live.DanmakuMsg
	status := live.WithDanmakuStatus(ctx, func(up bool, _ error) { online = online || up })
	if err = h.ConnectDanmaku(status, platform, "host123", func(m live.DanmakuMsg) { msgs = append(msgs, m) }); err != nil || !online || len(msgs) != 1 || msgs[0].Color != 0x1122aa || msgs[0].User != "Viewer" || msgs[0].Text != "hello" {
		t.Fatalf("chat %+v, %v", msgs, err)
	}
	f.failure = errors.New("server offline")
	if _, _, err = h.PandaLiveRooms(ctx, 1); !errors.Is(err, f.failure) {
		t.Fatal("unexpected catalog fallback")
	}
	if _, err = h.Search(ctx, "query", platform); !errors.Is(err, f.failure) {
		t.Fatal("unexpected search fallback")
	}
	if _, err = h.ResolveStream(ctx, req); !errors.Is(err, f.failure) {
		t.Fatal("unexpected playback fallback")
	}
	if err = h.ConnectDanmaku(ctx, platform, "host123", nil); !errors.Is(err, f.failure) {
		t.Fatal("unexpected chat fallback")
	}
	if local.calls.Load() != 1 || len(f.released) != 0 {
		t.Fatal("local fallback or duplicate session cleanup")
	}
	h.SetRemotePanda(nil)
	if _, _, err = h.PandaLiveRooms(ctx, 1); err != nil || local.calls.Load() != 2 || h.PandaLiveAccount() != "Local Reader" {
		t.Fatal("desktop session lost")
	}
}

func TestPandaRemoteSwitchAndInvalidMedia(t *testing.T) {
	local := &fakeLocalPanda{}
	h, err := New(Config{HTTPClient: &http.Client{Transport: local}})
	if err != nil {
		t.Fatal(err)
	}
	old := &fakePandaServer{t: t, released: make(chan string, 4), chatOpened: make(chan struct{})}
	h.SetRemotePanda(old)
	defer h.SetRemotePanda(nil)
	req := live.StreamRequest{Platform: live.PlatformPandaLive, RoomID: "host123", QualityID: "1080"}
	ctx, cancel := context.WithCancel(t.Context())
	plan, err := h.ResolveStream(ctx, req)
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	closed := make(chan error, 1)
	go func() { closed <- h.ConnectDanmaku(t.Context(), req.Platform, req.RoomID, nil) }()
	select {
	case <-old.chatOpened:
	case <-time.After(2 * time.Second):
		t.Fatal("chat did not connect")
	}
	if len(old.released) > 0 {
		t.Fatal("request cancellation dropped the active player")
	}
	next := &fakePandaServer{t: t, released: make(chan string, 4)}
	h.SetRemotePanda(next)
	old.waitRelease(t)
	plan.Release()
	select {
	case err := <-closed:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("chat kept old server")
	}
	for _, tc := range [][2]string{{"https://cdn.invalid/direct", ""}, {"/media/../api/v1/play", ""}, {"", "https://cdn.invalid:443/remote"}} {
		next.playPath, next.localPath = tc[0], tc[1]
		if _, err := h.ResolveStream(t.Context(), req); err == nil {
			t.Fatal("accepted invalid media path")
		}
		next.waitRelease(t)
	}
	if local.calls.Load() != 0 || len(old.released) != 0 {
		t.Fatal("stale cleanup or local fallback")
	}
}

// Model a server that allocated a session just as the desktop changed routes.
// A late reply must be released against the old server, never played.
type latePandaReply struct {
	*fakePandaServer
	ready chan struct{}
}

func (f *latePandaReply) JSON(ctx context.Context, method, path string, body, out any) error {
	err := f.fakePandaServer.JSON(ctx, method, path, body, out)
	if method == http.MethodPost {
		close(f.ready)
		<-ctx.Done()
	}
	return err
}

func TestPandaRemoteSwitchDuringPlay(t *testing.T) {
	local := &fakeLocalPanda{}
	h, err := New(Config{HTTPClient: &http.Client{Transport: local}})
	if err != nil {
		t.Fatal(err)
	}
	old := &latePandaReply{fakePandaServer: &fakePandaServer{t: t, released: make(chan string, 1)}, ready: make(chan struct{})}
	h.SetRemotePanda(old)
	defer h.SetRemotePanda(nil)
	stale, _ := h.Provider(live.PlatformPandaLive)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		p, err := h.ResolveStream(ctx, live.StreamRequest{Platform: live.PlatformPandaLive, RoomID: "host123", QualityID: "1080"})
		if p.HlsURL != "" {
			t.Error("stale plan escaped")
		}
		done <- err
	}()
	select {
	case <-old.ready:
	case <-ctx.Done():
		t.Fatal("play request did not start")
	}
	h.SetRemotePanda(nil)
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal("pending play not canceled", err)
	}
	old.waitRelease(t)
	if _, err := stale.CheckStatus(t.Context(), "host123"); !errors.Is(err, context.Canceled) || local.calls.Load() != 0 {
		t.Fatal("stale provider stayed active")
	}
}
