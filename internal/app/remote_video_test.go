package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"testing"
	"time"

	"douyin/internal/core"
	"douyin/internal/dy"
	"douyin/internal/media"
	"douyin/internal/remotejp"
	"douyin/internal/yt"
)

type mockVideoGateway struct {
	client  http.Client
	request func(method string, u *url.URL, body any) (any, error)
}

func (g *mockVideoGateway) JSON(_ context.Context, method, path string, body, out any) error {
	u, err := url.Parse(path)
	if err != nil {
		return err
	}
	data, err := g.request(method, u, body)
	if err != nil || out == nil {
		return err
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}
func (g *mockVideoGateway) LocalURL(path string) (string, error) {
	return "http://127.0.0.1:9999/test" + path, nil
}
func (g *mockVideoGateway) HTTPClient() *http.Client { return &g.client }

func TestServerVideoYouTubeNativePlayback(t *testing.T) {
	const id = "M7lc1UVf-VE"
	released := make(chan struct{}, 2)
	g := &mockVideoGateway{request: func(method string, u *url.URL, body any) (any, error) {
		switch method + " " + u.Path {
		case "POST /api/v1/play":
			req := body.(core.PlayRequest)
			if req.Source != core.ModeYouTube || req.ID != id || req.Quality != "1080" || req.AudioTrack != "en" {
				t.Errorf("play request %#v", req)
			}
			return core.PlaySession{Source: core.ModeYouTube, ID: id, SessionID: "session-y", StreamURL: "/media/s/key/stream.m3u8", Title: "Remote title", DurationSec: 60, Qualities: []core.Quality{{ID: "1080", Label: "1080p", Active: true}}, AudioTracks: []core.Quality{{ID: "en", Label: "English", Active: true}}}, nil
		case "GET /api/v1/modes/youtube/detail":
			if u.Query().Get("id") != id {
				t.Errorf("detail query %v", u)
			}
			return core.Detail{Card: core.MediaCard{Title: "Remote title", ID: id}, Description: "remote description", Related: []core.MediaCard{{ID: "related", Title: "Related"}}}, nil
		case "GET /api/v1/modes/youtube/comments":
			if u.Query().Get("id") != id {
				t.Errorf("comments query %v", u)
			}
			return core.CommentPage{Items: []core.Comment{{ID: "c1", Text: "test comment"}}}, nil
		case "DELETE /api/v1/play/session-y":
			released <- struct{}{}
			return nil, nil
		default:
			t.Errorf("unexpected request %s %v", method, u)
			return nil, errors.New("unexpected request")
		}
	}}
	a := &app{mode: modeYouTube, posted: make(chan func(), 128), volume: 1, openYTStream: func(_ context.Context, raw string, opts media.StreamOptions, _ bool) (players, error) {
		if !opts.YouTubeRelay || opts.SABR != nil || opts.Client != g.HTTPClient() || raw != "http://127.0.0.1:9999/test/media/s/key/stream.m3u8" {
			t.Errorf("unexpected playback URL or options %q", raw)
		}
		return players{vp: &fakeHGVideoPlayer{dur: time.Minute, volume: 1, speed: 1}}, nil
	}}
	y := newYTApp(yt.Config{})
	y.svc = &serverYT{serverVideoClient{api: g, mode: core.ModeYouTube}}
	a.yt = y
	yp := &ytPlayer{video: yt.Video{ID: id}, wantHeight: 1080, wantAudioTrackID: "en", activeSubIdx: -1, comments: newYTCommentFeed()}
	y.player = yp
	a.ytLoadWatchAndPlay(yp, 0)
	deadline := time.After(3 * time.Second)
	for yp.loading || !yp.comments.loaded {
		select {
		case f := <-a.posted:
			f()
			if yp.errMsg != "" {
				t.Fatal(yp.errMsg)
			}
		case <-deadline:
			t.Fatal("server playback did not start")
		}
	}
	if yp.pl.vp == nil || yp.curHeight != 1080 || yp.curAudioTrackID != "en" || len(yp.detail.Related) != 1 || len(yp.comments.items) != 1 || yp.comments.items[0].Text != "test comment" {
		t.Fatal("missing native player, audio/quality selection, details or comments")
	}
	yp.releasePlayer()
	select {
	case <-released:
	case <-time.After(time.Second):
		t.Fatal("playback session leaked")
	}
}

func TestServerVideoTikTokFeedAndSearch(t *testing.T) {
	const id = "1234567890123456789"
	const next = "cursor&foo=1/?"
	pages := 0
	g := &mockVideoGateway{request: func(method string, u *url.URL, body any) (any, error) {
		switch method + " " + u.Path {
		case "GET /api/v1/modes/tiktok/feed":
			if u.Query().Get("channel") != "foryou" {
				t.Fatal(u)
			}
			pages++
			if pages == 1 {
				return core.FeedPage{Items: []core.MediaCard{{ID: id, Title: "News", DurationSec: 30}}, NextCursor: next, HasMore: true}, nil
			}
			if u.Query().Get("cursor") != next {
				t.Fatal(u)
			}
			return core.FeedPage{Items: []core.MediaCard{{ID: "live:123", IsLive: true}}}, nil
		case "GET /api/v1/search":
			if u.Query().Get("mode") != "tiktok" || u.Query().Get("q") != "1 + 2" {
				t.Fatal(u)
			}
			return map[string]any{"sections": []core.SearchSection{{Source: core.ModeTikTok, Items: []core.MediaCard{{ID: id, Title: "Result"}}}}}, nil
		case "GET /api/v1/modes/tiktok/detail":
			if u.Query().Get("id") != id {
				t.Fatal(u)
			}
			return core.Detail{Card: core.MediaCard{ID: id, Title: "Detail"}}, nil
		}
		t.Fatalf("unexpected request %s %v", method, u)
		return nil, nil
	}}
	s := &serverTT{serverVideoClient{api: g, mode: core.ModeTikTok}}
	p := s.ForYou()
	if vs, err := p(); err != nil || len(vs) != 1 || vs[0].PlayURL != "" || vs[0].Duration != 30*time.Second {
		t.Fatalf("feed %v %v", vs, err)
	}
	if vs, err := p(); err != nil || len(vs) != 1 || vs[0].Live == nil || vs[0].Live.RoomID != "123" {
		t.Fatalf("next page %v %v", vs, err)
	}
	if vs, err := p(); err != nil || len(vs) != 0 || pages != 2 {
		t.Fatal("extra request past last page")
	}
	for q, want := range map[string]string{"1 + 2": "Result", id: "Detail", "https://www.tiktok.com/@user/video/" + id + "?t=56": "Detail"} {
		vs, err := s.Search(q)()
		if err != nil || len(vs) != 1 || vs[0].Desc != want {
			t.Fatalf("search %q: %v %v", q, vs, err)
		}
	}
}

func TestServerVideoTikTokSocial(t *testing.T) {
	const photo = "/api/v1/image?source=tiktok&url=preview"
	var pages, writes int
	g := &mockVideoGateway{request: func(method string, u *url.URL, body any) (any, error) {
		q := u.Query()
		switch method + " " + u.Path {
		case "GET /api/v1/modes/tiktok/feed":
			pages++
			if q.Get("channel") != "following_users" {
				t.Fatalf("channel %v", u)
			}
			switch q.Get("cursor") {
			case "":
				return core.FeedPage{Items: []core.MediaCard{
					{ID: "author:first", AuthorID: "first", Title: "First", Cover: photo, Extra: map[string]any{"uid": "42", "handle": "one"}},
					{ID: "author:unrelated", AuthorID: "different"},
				}, NextCursor: "+ second"}, nil
			case "+ second":
				return core.FeedPage{Items: []core.MediaCard{{ID: "author:second", Title: "Second"}}}, nil
			}
		case "GET /api/v1/modes/tiktok/comments":
			if q.Get("id") == "v" && q.Get("replyId") == "parent" {
				return core.CommentPage{Items: []core.Comment{{ID: "reply", Images: []string{photo, "file:///ignored"}, Liked: true}}}, nil
			}
		case "POST /api/v1/play/interact":
			writes++
			if req := body.(core.Interaction); req.Source == core.ModeTikTok && req.Action == "follow" && req.AuthorID == "first" && req.On {
				return core.PlayActions{Followed: true}, nil
			}
		case "POST /api/v1/modes/tiktok/comments":
			writes++
			if req := body.(core.CommentPostRequest); req.ID == "v" && req.Text == "test" && req.ReplyID == "parent" {
				return core.Comment{ID: "confirmed"}, nil
			}
		case "POST /api/v1/modes/tiktok/comments/like":
			writes++
			if req := body.(core.CommentLikeRequest); req.ID == "v" && req.CommentID == "reply" && req.Like {
				return nil, nil
			}
		}
		t.Fatalf("unexpected %s %v", method, u)
		return nil, nil
	}}
	s := &serverTT{serverVideoClient{api: g, mode: core.ModeTikTok}}
	users, err := allUsers(s.Following())
	if err != nil || len(users) != 2 || users[0].UID != "42" || users[0].ID != "first" ||
		users[0].FollowStatus != 1 || users[0].Avatar != photo || users[1].ID != "second" || pages != 2 {
		t.Fatalf("following %+v: %v", users, err)
	}
	replies, err := s.Replies("v", "parent")()
	if err != nil || len(replies) != 1 || !replies[0].Liked || len(replies[0].Pics) != 1 || replies[0].Pics[0].Full() != photo {
		t.Fatalf("replies %+v: %v", replies, err)
	}
	if st, err := s.SetFollowed(users[0].UID, users[0].ID, true); err != nil || st != 1 {
		t.Fatalf("follow %d: %v", st, err)
	}
	if err := s.SetCommentLiked("v", "reply", false, true); err != nil {
		t.Fatal(err)
	}
	got, err := s.PublishComment(dy.PublishCommentReq{VideoID: "v", Text: "test", ReplyID: "parent"})
	if err != nil || got.ID != "confirmed" || writes != 3 {
		t.Fatalf("reply %+v: %v, %d writes", got, err, writes)
	}
}

func TestServerVideoTikTokPlaybackAndProgress(t *testing.T) {
	const id = "1234567890123456789"
	released := make(chan struct{}, 2)
	progress := make(chan core.ProgressReport, 1)
	g := &mockVideoGateway{request: func(method string, u *url.URL, body any) (any, error) {
		switch method + " " + u.Path {
		case "POST /api/v1/play":
			req := body.(core.PlayRequest)
			if req.ID != id || req.Source != core.ModeTikTok || req.Quality != "1080P" {
				t.Errorf("play request %#v", req)
			}
			return core.PlaySession{
				ID: id, SessionID: "session-t", Source: core.ModeTikTok, StreamURL: "/media/key/video.mp4",
				Title: "City walk", Author: "Walker", DurationSec: 30,
				Qualities: []core.Quality{{ID: "智能"}, {ID: "1080P", Active: true}, {ID: "720P"}},
				Subtitles: []core.Subtitle{{ID: "zh", URL: "/api/v1/subtitle?id=zh"}, {ID: "external", URL: "https://example.invalid/sub"}},
			}, nil
		case "POST /api/v1/play/progress":
			progress <- body.(core.ProgressReport)
		case "DELETE /api/v1/play/session-t":
			released <- struct{}{}
		default:
			t.Errorf("unexpected request %s %v", method, u)
		}
		return nil, nil
	}}
	client := serverVideoClient{api: g, mode: core.ModeTikTok}
	session, err := client.play(context.Background(), id, "1080P", "")
	if err != nil {
		t.Fatal(err)
	}
	v := session.tiktokVideo(serverTTCard(core.MediaCard{ID: id}))
	if v.PlayURL != "http://127.0.0.1:9999/test/media/key/video.mp4" || v.Desc != "City walk" || len(v.Qualities) != 2 || videoQuality(v, "4K").Name != "1080P" || len(v.Subtitles) != 1 || v.Subtitles[0].ID != "zh" {
		t.Fatalf("video %+v", v)
	}
	s := &slot{v: v, players: players{serverSession: session}, resume: 12 * time.Second}
	a := &app{}
	a.release(s)
	if s.v.PlayURL != "" || len(s.v.Subtitles) != 0 || len(s.v.Qualities) != 0 {
		t.Fatal("released resources still available for preload")
	}
	select {
	case p := <-progress:
		if p.PositionSec != 12 || p.Card.Title != "City walk" || p.Card.Author != "Walker" || p.DurationSec != 30 || !p.Flush {
			t.Fatalf("incomplete progress report: %+v", p)
		}
	case <-time.After(time.Second):
		t.Fatal("no playback progress")
	}
	select {
	case <-released:
	case <-time.After(time.Second):
		t.Fatal("playback session leaked")
	}
}

func TestServerVideoRejectDirectPlayback(t *testing.T) {
	released := make(chan struct{}, 1)
	g := &mockVideoGateway{request: func(method string, u *url.URL, body any) (any, error) {
		if method == "DELETE" && u.Path == "/api/v1/play/sess" {
			released <- struct{}{}
			return nil, nil
		}
		return core.PlaySession{Source: core.ModeTikTok, ID: "123", SessionID: "sess", StreamURL: "https://example.invalid/file.mp4"}, nil
	}}
	client := serverVideoClient{api: g, mode: core.ModeTikTok}
	if _, err := client.play(context.Background(), "123", "", ""); !errors.Is(err, errVideoServerURL) {
		t.Fatalf("unexpected playback result %v", err)
	}
	select {
	case <-released:
	case <-time.After(time.Second):
		t.Fatal("invalid playback session leaked")
	}
}

func TestServerVideoRouteIsolation(t *testing.T) {
	a := &app{newYTService: func(yt.Config) yt.Service { t.Fatal("local client created"); return nil }}
	a.remote.native.clients = map[remoteTarget]*nativeRemoteClient{}
	for _, target := range []remoteTarget{remoteYouTube, remoteTikTok} {
		a.remote.native.clients[target] = remotejp.New("", func() (string, error) { return "", remotejp.ErrLogin })
	}
	defer a.closeNativeRemote()
	if _, ok := a.ensureYT().svc.(*serverYT); !ok {
		t.Fatal("local YouTube route selected")
	}
	if _, ok := a.ensureTikTokClient().(*serverTT); !ok {
		t.Fatal("local TikTok route selected")
	}
	if _, err := a.tt.Video("123"); err == nil {
		t.Fatal("missing remote session should fail closed")
	}
}

func TestServerVideoYouTubeRelayScope(t *testing.T) {
	const dir = "http://127.0.0.1:9999/private/media/s/key/"
	s := &serverVideoSession{PlaySession: core.PlaySession{StreamURL: dir + "stream.m3u8"}}
	yp := &ytPlayer{pl: players{serverSession: s, vp: &fakeHGVideoPlayer{dur: time.Minute}}}
	status, reason := 403, "youtube_rejected"
	var duringRequest func()
	base := &http.Client{Transport: remoteTransportFunc(func(req *http.Request) (*http.Response, error) {
		if duringRequest != nil {
			duringRequest()
		}
		h := make(http.Header)
		h.Set("X-Playback-Error", reason)
		return &http.Response{StatusCode: status, Header: h, Body: http.NoBody}, nil
	})}
	client := s.youtubeClient(base)
	if client == base || client.Transport != s.relay {
		t.Fatal("transport was not scoped to a single playback")
	}
	get := func(ctx context.Context, raw string) {
		req, err := http.NewRequestWithContext(ctx, "GET", raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Transport.RoundTrip(req)
		if err != nil || resp.StatusCode != status {
			t.Fatal("changed the player's response")
		}
		resp.Body.Close()
	}
	seg := dir + "seg_4.m4s?secret=private"
	get(t.Context(), dir+"../other/seg_4.m4s")
	get(t.Context(), dir+"thumb.jpg")
	ctx, cancel := context.WithCancel(t.Context())
	duringRequest = cancel
	get(ctx, seg)
	duringRequest = func() { yp.jump(20 * time.Second) }
	get(t.Context(), seg)
	if s.relayError() != nil {
		t.Fatal("stale, cancelled or unrelated request marked playback denied")
	}
	duringRequest = nil
	get(t.Context(), seg)
	if s.relayError() != errYTUpstreamDenied {
		t.Fatal("upstream rejection not detected")
	}
	now := time.Now()
	for i := range 6 {
		at := time.Duration(20+i) * time.Second
		if err := yp.playbackError(now.Add(time.Duration(i)*time.Second), at, time.Minute); err != nil {
			t.Fatal("preload interrupted playback")
		}
		yp.lastAt = at
	}
	status = 206
	get(t.Context(), seg)
	if s.relayError() != nil {
		t.Fatal("successful retry did not clear rejection")
	}
	status, reason = 403, ""
	get(t.Context(), seg)
	if s.relayError() != errYTServerDenied {
		t.Fatal("wrong generic denial message")
	}
	yp.jump(30 * time.Second)
	status = 401
	get(t.Context(), seg)
	if s.relayError() != errYTServerLogin {
		t.Fatal("expired login treated as a YouTube rejection")
	}
	yp.paused = true
	if err := yp.playbackError(now.Add(20*time.Second), 30*time.Second, time.Minute); err != nil {
		t.Fatal("paused player treated as stalled")
	}
}

func TestServerVideoYouTubeRelayRetry(t *testing.T) {
	const id = "M7lc1UVf-VE"
	released := make(chan struct{}, 2)
	g := &mockVideoGateway{request: func(method string, u *url.URL, body any) (any, error) {
		switch method + " " + u.Path {
		case "POST /api/v1/play":
			return core.PlaySession{Source: core.ModeYouTube, ID: id, SessionID: "remote", StreamURL: "/media/s/key/stream.m3u8", DurationSec: 100}, nil
		case "DELETE /api/v1/play/remote":
			released <- struct{}{}
		}
		return nil, nil
	}}
	g.client.Transport = remoteTransportFunc(func(req *http.Request) (*http.Response, error) {
		h := make(http.Header)
		h.Set("X-Playback-Error", "youtube_rejected")
		return &http.Response{StatusCode: 403, Header: h, Body: http.NoBody}, nil
	})
	a, tt := allModesApp(t)
	a.now = tt.Now
	a.mode = modeYouTube
	y := newYTApp(yt.Config{})
	y.svc = &serverYT{serverVideoClient{api: g, mode: core.ModeYouTube}}
	a.yt = y
	y.initImages(a)
	defer a.ytClose()
	a.openYTStream = func(_ context.Context, raw string, opts media.StreamOptions, _ bool) (players, error) {
		if !opts.YouTubeRelay || opts.Client == g.HTTPClient() {
			t.Error("missing VOD relay or session-specific transport")
		}
		return players{vp: &fakeHGVideoPlayer{dur: 100 * time.Second, volume: 1, speed: 1}}, nil
	}
	a.ytOpenVideo(yt.Video{ID: id})
	yp := a.yt.player
	waitYTPost(t, a, tt, func() bool { return yp.pl.vp != nil })
	yp.jump(55 * time.Second)
	rt := yp.pl.serverSession.relay
	req, _ := http.NewRequestWithContext(t.Context(), "GET", "http://127.0.0.1:9999/test/media/s/key/seg_12.m4s", nil)
	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	tt.Frame()
	tt.Advance(2500 * time.Millisecond)
	if yp.pl.vp != nil || yp.errMsg != errYTUpstreamDenied.Error() || yp.resume != 55*time.Second || !tt.HasText(errYTUpstreamDenied.Error()) {
		t.Fatalf("stalled rejection did not reach overlay, error %q at %v", yp.errMsg, yp.resume)
	}
	if _, ok := tt.Find("正在缓冲"); ok {
		t.Fatal("spinner survived session close")
	}
	select {
	case <-released:
	case <-time.After(time.Second):
		t.Fatal("failed session not released")
	}
	if err := tt.Click("重试"); err != nil {
		t.Fatal(err)
	}
	waitYTPost(t, a, tt, func() bool { return yp.pl.vp != nil })
	if yp.pl.serverSession.relay == rt || yp.errMsg != "" || yp.at() != 55*time.Second {
		t.Fatal("retry did not resume the same video with a fresh session")
	}
}

func TestBrowserTikTokTabsHaveIndependentServerFeeds(t *testing.T) {
	var cursors []string
	g := &mockVideoGateway{request: func(method string, u *url.URL, body any) (any, error) {
		if method != "GET" || u.Path != "/api/v1/modes/tiktok/feed" || u.Query().Get("channel") != "foryou" {
			t.Fatalf("unexpected feed request %s %v", method, u)
		}
		cursors = append(cursors, u.Query().Get("cursor"))
		return core.FeedPage{NextCursor: "page2", HasMore: true}, nil
	}}
	a := &app{tt: &serverTT{serverVideoClient{api: g, mode: core.ModeTikTok}}}
	first, second := a.browserNewShortSession(modeTikTok), a.browserNewShortSession(modeTikTok)
	for _, p := range []*page{first.feed, second.feed, first.feed} {
		if _, err := p.next(); err != nil {
			t.Fatal(err)
		}
	}
	if len(cursors) != 3 || cursors[0] != "" || cursors[1] != "" || cursors[2] != "page2" {
		t.Fatalf("server cursors across tabs = %q", cursors)
	}
}

func TestBrowserVideoRouteChangeDropsOnlyAffectedSessions(t *testing.T) {
	a := &app{mode: modeBili}
	active := &browserTab{id: 1, kind: browserTabMode, mode: modeBili, bili: &biliApp{}}
	video := &browserTab{id: 2, kind: browserTabMode, mode: modeYouTube, yt: &ytApp{}, forward: []browserTabForwardEntry{{ytPage: &ytPage{}}}}
	closed := &browserTab{id: 3, kind: browserTabMode, mode: modeTikTok, short: &shortTabSession{}}
	a.browser = browserWorkspace{on: true, activeID: active.id, tabs: []*browserTab{active, video}, closed: []*browserTab{closed}, sharedYT: video.yt}
	a.applyRemoteVideoSettings(true, false)
	if video.yt != nil || len(video.forward) != 0 || a.browser.sharedYT != nil || closed.short == nil || active.bili == nil {
		t.Fatal("YouTube route change left stale state or discarded other tabs")
	}
	a.applyRemoteVideoSettings(false, true)
	if closed.short != nil || active.bili == nil {
		t.Fatal("undo close would restore the old TikTok pager")
	}
}
