package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"douyin/internal/core"
	"douyin/internal/tiktok"
)

// nativeVideoAPI is the same gateway used by MyLive. It owns the website
// session. Neither native player gets website credentials or CDN URLs.
type nativeVideoAPI interface {
	JSON(context.Context, string, string, any, any) error
	LocalURL(string) (string, error)
	HTTPClient() *http.Client
}

type serverVideoClient struct {
	api  nativeVideoAPI
	mode core.Mode
	mu   sync.RWMutex
	auth core.AuthState
}

var errVideoServerOnly = errors.New("服务器线路暂不支持该操作")
var errVideoServerURL = errors.New("服务器没有返回有效的媒体地址")
var errVideoServerResource = errors.New("服务器资源暂不可用")

// Native media errors may include the private playback URL in logs or UI.
func serverStreamError(err error, raw string) error {
	if err != nil && (strings.Contains(err.Error(), "://") || strings.Contains(err.Error(), raw)) {
		return errVideoServerResource
	}
	return err
}

func (s *serverVideoClient) status(ctx context.Context) (core.AuthState, error) {
	var result struct{ Modes map[core.Mode]core.AuthState }
	if err := s.api.JSON(ctx, "GET", "/api/v1/auth/status", nil, &result); err != nil {
		return core.AuthState{}, err
	}
	state := result.Modes[s.mode]
	s.mu.Lock()
	s.auth = state
	s.mu.Unlock()
	return state, nil
}
func (s *serverVideoClient) account() core.AuthState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.auth
}
func (s *serverVideoClient) HasSession() bool          { return s.account().SignedIn }
func (s *serverVideoClient) SetProxy(string) error     { return nil }
func (s *serverVideoClient) MediaClient() *http.Client { return s.api.HTTPClient() }
func (s *serverVideoClient) Logout() error             { return errVideoServerOnly }

func (s *serverVideoClient) feed(ctx context.Context, channel, cursor string) (core.FeedPage, error) {
	return s.filteredFeed(ctx, channel, cursor, nil)
}

func (s *serverVideoClient) filteredFeed(ctx context.Context, channel, cursor string, filters url.Values) (core.FeedPage, error) {
	var page core.FeedPage
	q := url.Values{"channel": {channel}, "cursor": {cursor}}
	if len(filters) != 0 {
		q.Set("filter", filters.Encode())
	}
	err := s.api.JSON(ctx, "GET", "/api/v1/modes/"+string(s.mode)+"/feed?"+q.Encode(), nil, &page)
	return page, err
}
func (s *serverVideoClient) search(ctx context.Context, query, cursor string) (core.FeedPage, error) {
	var result struct{ Sections []core.SearchSection }
	q := url.Values{"mode": {string(s.mode)}, "q": {query}, "cursor": {cursor}}
	if err := s.api.JSON(ctx, "GET", "/api/v1/search?"+q.Encode(), nil, &result); err != nil {
		return core.FeedPage{}, err
	}
	for _, section := range result.Sections {
		if section.Source != s.mode {
			continue
		}
		if msg := section.Error; msg != "" {
			if len(msg) >= 512 || strings.Contains(msg, "://") || strings.ContainsAny(msg, "\r\n") {
				return core.FeedPage{}, errVideoServerResource
			}
			return core.FeedPage{}, errors.New(msg)
		}
		return core.FeedPage{Items: section.Items, NextCursor: section.NextCursor, HasMore: section.NextCursor != ""}, nil
	}
	return core.FeedPage{}, nil
}
func (s *serverVideoClient) detail(ctx context.Context, id string) (core.Detail, error) {
	var d core.Detail
	err := s.api.JSON(ctx, "GET", "/api/v1/modes/"+string(s.mode)+"/detail?id="+url.QueryEscape(id), nil, &d)
	return d, err
}
func (s *serverVideoClient) comments(ctx context.Context, id, reply, cursor string) (core.CommentPage, error) {
	q := url.Values{"id": {id}, "replyId": {reply}, "cursor": {cursor}}
	var p core.CommentPage
	err := s.api.JSON(ctx, "GET", "/api/v1/modes/"+string(s.mode)+"/comments?"+q.Encode(), nil, &p)
	return p, err
}
func (s *serverVideoClient) interact(ctx context.Context, id, author, action string, on bool) error {
	var out core.PlayActions
	return s.api.JSON(ctx, "POST", "/api/v1/play/interact", core.Interaction{Source: s.mode, ID: id, AuthorID: author, Action: action, On: on}, &out)
}

func (s *serverVideoClient) resource(ctx context.Context, path string, limit int64) ([]byte, error) {
	local, err := s.api.LocalURL(path)
	if err != nil {
		return nil, errVideoServerURL
	}
	req, err := http.NewRequestWithContext(ctx, "GET", local, nil)
	if err != nil {
		return nil, errVideoServerURL
	}
	resp, err := s.MediaClient().Do(req)
	if err != nil {
		return nil, errors.New("无法获取服务器资源")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errVideoServerResource
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if int64(len(data)) > limit {
		return nil, errors.New("服务器资源过大")
	}
	return data, err
}
func (s *serverVideoClient) image(ctx context.Context, raw string) ([]byte, error) {
	if !strings.HasPrefix(raw, "/api/v1/image?") {
		if !strings.HasPrefix(raw, "https://") {
			return nil, errVideoServerURL
		}
		raw = "/api/v1/image?source=" + string(s.mode) + "&url=" + url.QueryEscape(raw)
	}
	return s.resource(ctx, raw, 12<<20)
}
func (s *serverVideoClient) captions(ctx context.Context, path string) ([]tiktok.SubtitleCue, error) {
	if !strings.HasPrefix(path, "/api/v1/subtitle?") {
		return nil, errVideoServerURL
	}
	data, err := s.resource(ctx, path, 8<<20)
	if err != nil {
		return nil, err
	}
	return tiktok.ParseWebVTT(string(data)), nil
}

type serverVideoSession struct {
	core.PlaySession
	owner *serverVideoClient
	once  sync.Once
	relay *ytRelayTransport
}

var (
	errYTServerLogin    = errors.New("服务器登录已失效（HTTP 401），请在「设置 → 网络与互联 → 远程服务器」重新登录")
	errYTServerDenied   = errors.New("远程视频请求被拒绝（HTTP 403），请重试")
	errYTUpstreamDenied = errors.New("YouTube 拒绝了服务器的视频分片请求（HTTP 403），请重试")
)

// A read belonging to an earlier seek cannot change the current result.
// Keep only the relative leaf and a fixed message, never a signed URL.
type ytRelayRead struct {
	leaf string
	err  error
}

type ytRelayTransport struct {
	base      http.RoundTripper
	host, dir string
	read      atomic.Pointer[ytRelayRead]
}

func (s *serverVideoSession) youtubeClient(client *http.Client) *http.Client {
	if s.IsLive || client == nil || client.Transport == nil {
		return client
	}
	u, err := url.Parse(s.StreamURL)
	if err != nil || u.Hostname() != "127.0.0.1" || u.Scheme != "http" {
		return client
	}
	s.relay = &ytRelayTransport{base: client.Transport, host: u.Host, dir: u.Path[:strings.LastIndexByte(u.Path, '/')+1]}
	s.relay.read.Store(&ytRelayRead{})
	clone := *client
	clone.Transport = s.relay
	return &clone
}

func (t *ytRelayTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	leaf, ok := strings.CutPrefix(req.URL.Path, t.dir)
	if !ok || req.URL.Host != t.host || req.Method != http.MethodGet || strings.Contains(leaf, "/") ||
		!(leaf == "stream.m3u8" || leaf == "init.mp4" || strings.HasSuffix(leaf, ".m4s")) {
		return t.base.RoundTrip(req)
	}
	before := t.read.Load()
	res, err := t.base.RoundTrip(req)
	if before == nil || err != nil || req.Context().Err() != nil {
		return res, err
	}
	var denied error
	switch res.StatusCode {
	case http.StatusUnauthorized:
		denied = errYTServerLogin
	case http.StatusForbidden:
		denied = errYTServerDenied
		if res.Header.Get("X-Playback-Error") == "youtube_rejected" {
			denied = errYTUpstreamDenied
		}
	case http.StatusOK, http.StatusPartialContent:
		if before.leaf == leaf {
			t.read.CompareAndSwap(before, &ytRelayRead{})
		}
	}
	if denied != nil && before.err == nil {
		t.read.CompareAndSwap(before, &ytRelayRead{leaf: leaf, err: denied})
	}
	return res, nil
}

func (s *serverVideoSession) relayError() error {
	if s != nil && s.relay != nil {
		if result := s.relay.read.Load(); result != nil {
			return result.err
		}
	}
	return nil
}

func (s *serverVideoClient) play(ctx context.Context, id, quality, audio string) (*serverVideoSession, error) {
	var result core.PlaySession
	req := core.PlayRequest{Source: s.mode, ID: id, Quality: quality, AudioTrack: audio, KeepLive: true}
	ctx, cancel := context.WithTimeout(ctx, 100*time.Second)
	defer cancel()
	if err := s.api.JSON(ctx, "POST", "/api/v1/play", req, &result); err != nil {
		return nil, err
	}
	if result.SessionID == "" || strings.ContainsAny(result.SessionID, "./?#\\") {
		return nil, errVideoServerURL
	}
	sess := &serverVideoSession{PlaySession: result, owner: s}
	if result.Source != s.mode || !strings.HasPrefix(result.StreamURL, "/media/") || result.AudioURL != "" {
		sess.release()
		return nil, errVideoServerURL
	}
	local, err := s.api.LocalURL(result.StreamURL)
	if err != nil {
		sess.release()
		return nil, err
	}
	sess.StreamURL = local
	return sess, nil
}

func (s *serverVideoSession) release() {
	if s == nil {
		return
	}
	s.once.Do(func() {
		if s.relay != nil {
			s.relay.read.Store(nil)
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			_ = s.owner.api.JSON(ctx, "DELETE", "/api/v1/play/"+url.PathEscape(s.SessionID), nil, nil)
		}()
	})
}
func (s *serverVideoSession) progress(pos, dur time.Duration, flush, finished bool) {
	if s == nil || s.IsLive || pos <= 0 {
		return
	}
	if dur <= 0 {
		dur = time.Duration(s.DurationSec) * time.Second
	}
	p := core.ProgressReport{
		SessionID: s.SessionID, Source: s.Source, ID: s.ID,
		DurationSec: int(dur.Seconds()), PositionSec: int(pos.Seconds()), Finished: finished, Flush: flush,
		Card: core.MediaCard{Source: s.Source, ID: s.ID, Title: s.Title, Author: s.Author, AuthorID: s.AuthorID, Cover: s.Cover, DurationSec: s.DurationSec},
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		_ = s.owner.api.JSON(ctx, "POST", "/api/v1/play/progress", p, nil)
	}()
}
func serverText(c core.MediaCard, k string) string { v, _ := c.Extra[k].(string); return v }
func serverCount(c core.MediaCard, k string) int {
	switch v := c.Extra[k].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	case string:
		n, _ := strconv.Atoi(v)
		return n
	}
	return 0
}

// Replace only the affected adapter. No server mode calls local Logout or
// writes credentials to local account storage.
func (a *app) applyRemoteVideoSettings(changedYT, changedTT bool) {
	// Browser tabs hold their own pagers and players, including those kept
	// for Undo Close. Never resume one against the previous server.
	affected := func(tab *browserTab) bool {
		return tab != nil && tab.kind == browserTabMode &&
			(changedYT && tab.mode == modeYouTube || changedTT && tab.mode == modeTikTok)
	}
	current := a.browserActiveTab()
	if changedYT {
		a.browser.sharedYT = nil
	}
	for _, tabs := range [][]*browserTab{a.browser.tabs, a.browser.closed} {
		for _, tab := range tabs {
			if !affected(tab) {
				continue
			}
			if tab != current {
				a.browserSuspendTabMedia(tab, true)
			}
			tab.forward = nil
			a.browserDetachTabSession(tab)
		}
	}
	if changedYT && a.yt != nil {
		a.ytClose()
		if a.ytWeb.v != nil {
			a.ytWeb.destroy()
		}
		if a.mode == modeYouTube || a.split.on && a.split.side == modeYouTube {
			a.enterMode(modeYouTube)
		}
	}
	if changedTT && a.tt != nil {
		active := a.isTikTok()
		if active {
			a.suspendMode(modeTikTok)
			a.sheet = nil
			a.swapVideoState(false)
		} else if a.ttSnap != nil {
			for _, p := range a.ttSnap.pages {
				for _, s := range p.list {
					a.release(s)
				}
			}
		}
		a.tt, a.ttSnap = nil, nil
		a.ttSync = accountSync{}
		a.ttFeed, a.ttFollow, a.ttLive = nil, nil, nil
		a.ttFollows, a.ttFollowMsg = nil, ""
		if a.ttWeb.v != nil {
			a.ttWeb.layout = false
			a.ttWeb.destroy()
		}
		if a.ensureTikTokClient() != nil && active {
			a.swapVideoState(true)
			a.paused = false
			a.enterMode(modeTikTok)
			a.fill()
		}
	}
	if affected(current) && current.mode == a.mode {
		a.browserCaptureCurrentIntoTab(current)
	}
}
