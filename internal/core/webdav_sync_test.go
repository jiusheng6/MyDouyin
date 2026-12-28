package core

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/webdav"

	"douyin/internal/hub"
)

// Two devices on one folder: 立即同步 on each brings the other's login, watch
// history, MyTV sources and settings, with MyTV open all along, and a source
// removed on one goes from the other.
func TestWebDAVSyncBetweenDevices(t *testing.T) {
	srv := httptest.NewServer(&webdav.Handler{Prefix: "/dav", FileSystem: webdav.NewMemFS(), LockSystem: webdav.NewMemLS()})
	defer srv.Close()
	phone, tv := startCore(t, Config{}), startCore(t, Config{})

	writeProfileFile(t, phone, "Douyin/cookies.json", `[{"name":"sessionid","value":"phone-login","domain":".douyin.com","path":"/"}]`)
	writeProfileFile(t, phone, "Douyin/tvbox/tvbox-state.json", `{"subscriptions":[{"id":"p1","name":"手机源","url":"http://127.0.0.1:1/a.json"}],"activeSubId":"p1"}`)
	writeProfileFile(t, phone, "Douyin/bilibili-accounts.json", biliAccountsFile("1"))
	writeProfileFile(t, tv, "Douyin/bilibili-accounts.json", biliAccountsFile("2"))
	phone.env.hub.Record(hub.Item{Source: hub.Bili, ID: "BV1", Title: "手机看过", Progress: time.Minute})
	writeProfileFile(t, tv, "Douyin/tvbox/tvbox-state.json", `{"subscriptions":[{"id":"t1","name":"电视源","url":"http://127.0.0.1:1/tv.json"}],"activeSubId":"t1","tmdbKey":"tv-own-key"}`)
	var sources tvSourcesView
	call(t, tv, "GET", "/api/v1/tvbox/sources", nil, &sources) // MyTV is open now
	call(t, phone, "PUT", "/api/v1/settings", map[string]any{"defaultSpeed": 1.5, "danmakuBlock": []string{"剧透"}}, nil)

	for _, c := range []*Core{phone, tv} {
		if code := call(t, c, "PUT", "/api/v1/webdav", map[string]any{"url": srv.URL + "/dav/", "autoSync": true}, nil); code != http.StatusBadRequest {
			t.Fatalf("automatic sync without a passphrase: %d", code)
		}
		call(t, c, "PUT", "/api/v1/webdav", map[string]any{"url": srv.URL + "/dav/", "passphrase": "correct horse"}, nil)
	}
	sync := func(c *Core) (v WebDAVView) {
		t.Helper()
		if code := call(t, c, "POST", "/api/v1/webdav/sync", map[string]any{}, &v); code != http.StatusOK || v.SyncedAt == 0 || v.SyncError != "" {
			t.Fatalf("sync: %d %+v", code, v)
		}
		return v
	}
	sync(phone)
	if v := sync(tv); v.SyncUp == 0 || v.SyncDown == 0 {
		t.Fatalf("the TV's first sync: %+v", v)
	}
	sync(phone)
	sync(tv) // which had the phone's account lists join its own
	sync(phone)
	for _, c := range []*Core{phone, tv} {
		if b, _ := os.ReadFile(filepath.Join(c.env.profileDir, "bilibili-accounts.json")); !strings.Contains(string(b), "sess-1") || !strings.Contains(string(b), "sess-2") {
			t.Fatalf("an account is lost: %s", b)
		}
	}

	if b, _ := os.ReadFile(filepath.Join(tv.env.profileDir, "cookies.json")); !strings.Contains(string(b), "phone-login") {
		t.Fatalf("the TV's login: %s", b)
	}
	if got := tv.env.hub.Recent(0); len(got) != 1 || got[0].ID != "BV1" || got[0].Progress != time.Minute {
		t.Fatalf("the TV's history: %+v", got)
	}
	if s := tv.env.settings.Get(); s.DefaultSpeed != 1.5 || !slices.Equal(s.DanmakuBlock, []string{"剧透"}) {
		t.Fatalf("the TV's settings: %v %v", s.DefaultSpeed, s.DanmakuBlock)
	}
	urls := func(c *Core) []string {
		var v tvSourcesView
		call(t, c, "GET", "/api/v1/tvbox/sources", nil, &v)
		return slices.Sorted(slices.Values(v.urls()))
	}
	both := []string{"http://127.0.0.1:1/a.json", "http://127.0.0.1:1/tv.json"}
	if !slices.Equal(urls(tv), both) || !slices.Equal(urls(phone), both) {
		t.Fatalf("MyTV sources: %v and %v", urls(tv), urls(phone))
	}

	if code := call(t, tv, "DELETE", "/api/v1/tvbox/sources/t1?kind=sub", nil, nil); code != http.StatusOK {
		t.Fatalf("remove a source: %d", code)
	}
	sync(tv)
	sync(phone)
	if got := urls(phone); !slices.Equal(got, both[:1]) {
		t.Fatalf("the phone keeps %v", got)
	}
	if v := sync(phone); v.SyncUp != 0 || v.SyncDown != 0 {
		t.Fatalf("a sync of nothing: %+v", v)
	}
}
