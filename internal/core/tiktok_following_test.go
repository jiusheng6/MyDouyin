package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"douyin/internal/dy"
	"douyin/internal/tiktok"
)

type ttFollowingBrowser struct {
	rendered    string
	lostSession bool
	reads       int
}

func (b *ttFollowingBrowser) Eval(_ context.Context, page, js string, blank bool, cookies []dy.Cookie) (json.RawMessage, []dy.Cookie, error) {
	if !blank && page == ttFollowingPage && strings.Contains(js, ttFollowingPreview) && tiktok.LoggedIn(cookies) {
		b.reads++
		if b.lostSession {
			cookies = nil
		}
		return json.RawMessage(b.rendered), cookies, nil
	}
	if page == webHome["tiktok"] && strings.Contains(js, "/api/user/list/") && strings.Contains(js, "secUid=MS4w_reader") {
		return json.RawMessage(`{"status":200,"text":""}`), cookies, nil
	}
	if strings.Contains(js, "return null") && !strings.Contains(js, "const [method") {
		return json.RawMessage("null"), cookies, nil
	}
	return nil, nil, errors.New("unexpected request")
}

type ttPreviewAPI struct {
	ttIdentityAPI
	requested []string
}

func (a *ttPreviewAPI) Posts(id string) dy.Pager[dy.Video] {
	a.requested = append(a.requested, id)
	return a.fakeTTAPI.Posts(id)
}

func ttFollowingFixture(t *testing.T) (*ttMode, *ttFollowingBrowser, *ttPreviewAPI) {
	t.Helper()
	root := t.TempDir()
	key := filepath.Join(root, "key")
	if err := os.WriteFile(key, bytes.Repeat([]byte{5}, 32), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := tiktok.OpenWebCookieStore(root, key)
	if err != nil {
		t.Fatal(err)
	}
	b := &ttFollowingBrowser{}
	e := &env{token: "fixture", events: &events{}, tiktokStore: store, bridge: &bridge{browser: b}, settings: openSettings(filepath.Join(root, "settings.json")), profileDir: filepath.Join(root, "Douyin")}
	a, err := newTTMode(e)
	if err != nil {
		t.Fatal(err)
	}
	m := a.(*ttMode)
	t.Cleanup(func() { m.Close() })
	api := &ttPreviewAPI{}
	api.self = dy.User{UID: "123", ID: "MS4w_reader", Handle: "reader", Name: "Reader"}
	api.profile = dy.User{UID: "456", ID: "MS4w_alice", Handle: "alice", Name: "Alice"}
	m.testAPI = api
	if err := m.c.SaveCookies([]dy.Cookie{{Name: "sessionid", Value: "fixture-session", Domain: ".tiktok.com", Path: "/"}}); err != nil {
		t.Fatal(err)
	}
	if err := m.Verified(t.Context()); err != nil {
		t.Fatal(err)
	}
	return m, b, api
}

func TestTikTokFollowingFromPage(t *testing.T) {
	m, b, api := ttFollowingFixture(t)
	b.rendered = `{"state":"ready","secUid":"MS4w_reader","accounts":[{"handle":"alice","name":"Alice","avatar":"https://untrusted.example/a"},{"handle":"Alice"},{"handle":"../bad"},{"handle":"reader"}]}`
	out, err := m.Feed(t.Context(), FeedQuery{Channel: "following_users"})
	if err != nil || b.reads != 1 || len(out.Items) != 1 || out.Notice == "" || out.HasMore || out.NextCursor != "" {
		t.Fatalf("page: %+v, %v, reads=%d", out, err, b.reads)
	}
	item := out.Items[0]
	if item.ID != "author:@alice" || item.Extra["canFollow"] != false || item.Cover != "" || len(api.lookups) > 0 {
		t.Fatalf("wrong preview: %+v", item)
	}
	first, err := m.Feed(t.Context(), FeedQuery{Channel: item.ID})
	if err != nil || first.Hero == nil || first.Hero.AuthorID != "MS4w_alice" || !first.HasMore {
		t.Fatalf("creator: %+v %v", first, err)
	}
	last, err := m.Feed(t.Context(), FeedQuery{Channel: item.ID, Cursor: first.NextCursor})
	if err != nil || len(last.Items) != 1 || len(api.lookups) != 1 || len(api.requested) != 1 || api.requested[0] != "MS4w_alice" {
		t.Fatalf("pagination: %+v, %v requests=%v", last, err, api.requested)
	}
	for _, id := range []string{"@bob", "@../bad", "@alice"} {
		api.profile.ID = "123"
		if _, err := m.authorFeed(t.Context(), id, ""); err == nil || len(api.requested) != 1 {
			t.Fatalf("unsafe author %s", id)
		}
	}
}

func TestTikTokFollowingPageDoesNotMaskFailures(t *testing.T) {
	m, b, _ := ttFollowingFixture(t)
	empty := &tiktok.BrowserReplyError{Status: 200, Cause: tiktok.ErrEmptyResponse}
	for _, failure := range []error{tiktok.ErrVerify, tiktok.ErrNeedLogin, &tiktok.BrowserReplyError{Status: 429, Cause: tiktok.ErrEmptyResponse}, &tiktok.BrowserReplyError{Status: 200, Cause: tiktok.ErrVerify}} {
		if _, _, err := m.followingFromPage(t.Context(), failure); err != failure || b.reads > 0 {
			t.Fatal("unexpected alternate request", err)
		}
	}
	b.rendered = `{"state":"verification"}`
	if _, _, err := m.followingFromPage(t.Context(), empty); !errors.Is(err, tiktok.ErrVerify) {
		t.Fatal(err)
	}
	for _, rendered := range []string{
		`{"state":"ready","handle":"reader","accounts":[]}`,
		`{"state":"ready","handle":"reader","secUid":"MS4w_wrong","accounts":[{"handle":"someone"}]}`,
		`{"state":"ready","accounts":[{"handle":"someone"}]}`,
		`{"state":"unavailable"}`,
	} {
		b.rendered = rendered
		var report *Error
		if _, _, err := m.followingFromPage(t.Context(), empty); !errors.As(err, &report) ||
			report.Code != "tiktok_empty_response" || !strings.Contains(report.Message, "官网") || strings.Contains(report.Message, "MS4w") {
			t.Fatal("lost upstream error", err)
		}
	}
	b.lostSession = true
	b.rendered = `{"state":"ready","handle":"reader","accounts":[{"handle":"someone"}]}`
	c := &Core{env: m.e, modes: map[Mode]*lazyMode{ModeTikTok: {mode: ModeTikTok, a: m}}}
	c.sync = newWebDAVSync(c)
	req := httptest.NewRequest("GET", "/api/v1/modes/tiktok/feed?channel=following_users", nil)
	req.Header.Set("Authorization", "Bearer "+m.e.token)
	w := httptest.NewRecorder()
	c.routes().ServeHTTP(w, req)
	if w.Code != 502 || !strings.Contains(w.Body.String(), "tiktok_empty_response") || !strings.Contains(w.Body.String(), "会话发生变化") || strings.Contains(w.Body.String(), "fixture-session") {
		t.Fatalf("upstream details %d %s", w.Code, w.Body)
	}
}
