package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"douyin/internal/dy"
	"douyin/internal/tiktok"
)

type ttSelfListAPI struct {
	ttIdentityAPI
	checks int
}

func (a *ttSelfListAPI) Self() (dy.User, error) {
	a.checks++
	return a.ttIdentityAPI.Self()
}

type ttSelfListBrowser struct {
	queries []url.Values
	feeds   int
}

func (b *ttSelfListBrowser) Eval(_ context.Context, page, js string, blank bool, cookies []dy.Cookie) (json.RawMessage, []dy.Cookie, error) {
	if strings.Contains(js, "return null") && !strings.Contains(js, "const [method") {
		return json.RawMessage("null"), cookies, nil
	}
	if page != webHome["tiktok"] || blank || !tiktok.LoggedIn(cookies) {
		return nil, nil, errors.New("wrong browser page or session")
	}
	if strings.Contains(js, "/api/following/item_list/?") {
		if strings.Contains(js, "secUid=") || strings.Contains(js, "uid=") {
			return nil, nil, errors.New("wrong account query on following feed")
		}
		b.feeds++
		return json.RawMessage(`{"status":200,"text":"{\"item_list\":[]}"}`), cookies, nil
	}
	idx := strings.Index(js, "/api/user/list/?")
	if idx < 0 {
		return nil, nil, errors.New("unexpected call")
	}
	query, _, _ := strings.Cut(js[idx:], `"`)
	u, err := url.Parse(strings.ReplaceAll(query, `\u0026`, "&"))
	if err != nil {
		return nil, nil, err
	}
	b.queries = append(b.queries, u.Query())
	return json.RawMessage(`{"status":200,"text":"{\"userList\":[]}"}`), cookies, nil
}

func TestTikTokSelfListRestoresOnce(t *testing.T) {
	root := t.TempDir()
	key := filepath.Join(root, "key")
	if err := os.WriteFile(key, bytes.Repeat([]byte{4}, 32), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := tiktok.OpenWebCookieStore(root, key)
	if err != nil {
		t.Fatal(err)
	}
	seed, err := tiktok.NewWithWebStore(store)
	if err != nil {
		t.Fatal(err)
	}
	if err := seed.SaveCookies([]dy.Cookie{{Name: "sessionid", Value: "synthetic", Domain: ".tiktok.com", Path: "/"}}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, id, want string
		verify         bool
		blocked        error
	}{
		{"restored", "MS4w_first", "MS4w_first", false, nil},
		{"already checked", "MS4w_first", "MS4w_first", true, nil},
		{"nickname", "reader", "", false, nil},
		{"numeric", "123", "", false, nil},
		{"injected", "MS4w_other&uid=3", "", false, nil},
		{"need login", "", "", false, tiktok.ErrNeedLogin},
		{"challenge", "", "", false, tiktok.ErrVerify},
		{"rate limit", "", "", false, &tiktok.BrowserReplyError{Status: 429, Cause: errors.New("limited")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &ttSelfListBrowser{}
			e := &env{settings: openSettings(filepath.Join(root, "settings.json")), bridge: &bridge{browser: b}, tiktokStore: store}
			a, err := newTTMode(e)
			if err != nil {
				t.Fatal(err)
			}
			m := a.(*ttMode)
			defer m.Close()
			api := &ttSelfListAPI{}
			api.self = dy.User{UID: "123", ID: tc.id, Handle: "reader", Name: "Reader"}
			api.profile = dy.User{UID: "4321", ID: "MS4w_other", Handle: "reader"}
			api.err = tc.blocked
			m.testAPI = api
			for _, channel := range []string{"following", "following_users"} {
				if _, err := m.Feed(t.Context(), FeedQuery{Channel: channel, Cursor: "author:MS4w_other#1"}); err == nil || api.checks != 0 {
					t.Fatal("unrelated creator cursor accepted")
				}
			}
			if tc.verify {
				if err := m.Verified(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			for _, channel := range []string{"following", "following_users", "following_users"} {
				_, err := m.Feed(t.Context(), FeedQuery{Channel: channel})
				if tc.blocked != nil {
					if err == nil || len(b.queries) != 0 || b.feeds != 0 || api.checks != 1 {
						t.Fatalf("blocked but retried %v, %d", err, api.checks)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if api.checks != 1 || len(b.queries) != 2 || b.feeds != 1 {
				t.Fatalf("checks=%d, queries=%d", api.checks, len(b.queries))
			}
			for _, q := range b.queries {
				if q.Get("scene") != "21" || q.Get("secUid") != tc.want || q.Has("uid") {
					t.Fatal("incorrect target", q)
				}
			}
		})
	}
}
