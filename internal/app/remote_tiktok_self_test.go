package app

import (
	"errors"
	"net/url"
	"testing"

	"douyin/internal/core"
	"douyin/internal/tiktok"
)

func TestServerTikTokSelfAndPosts(t *testing.T) {
	const id = "MS4w_reader"
	const avatar = "/api/v1/image?source=tiktok&url=https%3A%2F%2Fp16.tiktokcdn.com%2Fme.jpg"
	pending := true
	checks := 0
	g := &mockVideoGateway{request: func(method string, u *url.URL, body any) (any, error) {
		if body != nil {
			t.Fatal("unexpected payload")
		}
		switch method + " " + u.Path {
		case "GET /api/v1/auth/status":
			state := map[string]any{"signedIn": true}
			if !pending {
				state["account"], state["handle"], state["avatar"], state["authorId"] = "Reader", "reader", avatar, id
			}
			return map[string]any{"modes": map[string]any{"tiktok": state}}, nil
		case "POST /api/v1/auth/tiktok/verified":
			checks++
			pending = false
			return map[string]bool{"ok": true}, nil
		case "GET /api/v1/modes/tiktok/feed":
			if u.Query().Get("channel") != "author:"+id {
				t.Fatal("posts requested with the wrong identity")
			}
			return core.FeedPage{Items: []core.MediaCard{{ID: "video", AuthorID: id}}}, nil
		}
		t.Fatalf("unexpected operation %s %s", method, u.Path)
		return nil, nil
	}}
	server := &serverTT{serverVideoClient{api: g, mode: core.ModeTikTok}}
	for range 2 {
		me, err := server.Self()
		if err != nil || me.ID != id || me.Name != "Reader" || me.Handle != "reader" || me.Avatar != avatar || checks != 1 {
			t.Fatal("incorrect profile or extra verification", err)
		}
		items, err := server.Posts(me.ID)()
		if err != nil || len(items) != 1 || items[0].AuthorID != id {
			t.Fatal("own posts unavailable", err)
		}
	}
}

func TestServerTikTokSelfBoundaries(t *testing.T) {
	state := core.AuthState{SignedIn: true, Account: "Reader"}
	g := &mockVideoGateway{request: func(method string, u *url.URL, _ any) (any, error) {
		switch method + " " + u.Path {
		case "GET /api/v1/auth/status":
			return map[string]any{"modes": map[string]core.AuthState{"tiktok": state}}, nil
		case "POST /api/v1/auth/tiktok/verified":
			return nil, tiktok.ErrVerify
		}
		t.Fatal("unexpected operation")
		return nil, nil
	}}
	server := &serverTT{serverVideoClient{api: g, mode: core.ModeTikTok}}
	for _, avatar := range []string{
		"", "https://untrusted.test/image",
		"/api/v1/image?source=live&url=https://p16.tiktokcdn.com/photo",
		"/api/v1/image?source=tiktok&url=https://untrusted.test/photo",
		"/api/v1/image?source=tiktok&url=https://p16.tiktokcdn.com/photo&token=private",
		"/api/v1/image?source=tiktok&url=https://p16.tiktokcdn.com/photo&url=https://other.test",
	} {
		state.Avatar = avatar
		if u, err := server.Self(); err != nil || u.Name != "Reader" || u.Avatar != "" || u.ID != "" {
			t.Fatal("invalid avatar accepted or author ID invented")
		}
	}
	state = core.AuthState{SignedIn: true}
	if u, err := server.Self(); !errors.Is(err, tiktok.ErrVerify) || u.ID != "" || u.Name != "" {
		t.Fatal("verification failure silently ignored")
	}
	state = core.AuthState{}
	if _, err := server.Self(); !errors.Is(err, tiktok.ErrNeedLogin) || server.HasSession() {
		t.Fatal("signed out session still active")
	}
}
