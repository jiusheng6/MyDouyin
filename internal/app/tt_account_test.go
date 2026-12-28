package app

import (
	"net/url"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/core"
	"douyin/internal/dy"
	"douyin/internal/tiktok"
	"github.com/egoist/mygo/ui"
)

func remoteTTAccountFixture(t *testing.T, me dy.User, signedIn bool) (*app, *ui.Tester) {
	t.Helper()
	if runtime.GOOS != "windows" {
		t.Skip("remote playback uses Windows settings")
	}
	testServerOrigin(t, "https://example.invalid")
	p := stub("For You", 1)
	a := withRoots(&app{mode: modeTikTok, pages: []*page{p}, ttFeed: p, tt: &serverTT{},
		me: me, signedIn: signedIn, posted: make(chan func(), 4)})
	a.remote.configure(remoteOptions{})
	a.ttFollow = &page{title: "关注", grid: true, done: true}
	a.ttSync.follows.at, a.ttSync.me.at = time.Now(), time.Now()
	tt := newTester(a)
	tt.Frame()
	return a, tt
}

func TestRemoteTikTokAccountMissingAuthorID(t *testing.T) {
	a, tt := remoteTTAccountFixture(t, dy.User{Name: "远程用户"}, true)
	click(t, tt, "远程用户")
	if !a.ttAccountOpen || !tt.HasText("无法查看我的作品") || !tt.HasText("本机登录") || !tt.HasText("同步本机登录") {
		t.Fatalf("missing account actions: %v", tt.Texts())
	}
	if _, ok := tt.Access("我的作品"); ok {
		t.Fatal("must not search for an author by display name")
	}
	click(t, tt, "账号与授权设置")
	if a.ttAccountOpen || !a.settingsOpen || a.settingsPage != settingsNetwork || !tt.HasText("管理授权") ||
		!tt.HasText("本机登录") || !tt.HasText("同步本机登录") || a.remote.confirm != "" || a.remote.busy || len(tt.OpenedURLs()) != 0 {
		t.Fatalf("management must stop at the native settings: %v", tt.Texts())
	}
}

func TestRemoteTikTokAccountPostsAndFollows(t *testing.T) {
	a, tt := remoteTTAccountFixture(t, dy.User{Name: "示例账号", Handle: "sample", ID: "MS4w_verified"}, true)
	var selectedID string
	a.openAuthorFn = func(_ *page, _, id string) { selectedID = id }
	click(t, tt, "示例账号")
	if !tt.HasText("@sample") || !tt.HasText("我的作品") || !tt.HasText("我的关注") {
		t.Fatalf("missing profile details: %v", tt.Texts())
	}
	click(t, tt, "我的作品")
	if a.ttAccountOpen || selectedID != "MS4w_verified" {
		t.Fatalf("wrong author %q", selectedID)
	}
	click(t, tt, "示例账号")
	click(t, tt, "我的关注")
	if a.ttAccountOpen || a.cur() != a.ttFollow {
		t.Fatal("following did not open in the native TikTok view")
	}
}

func TestRemoteTikTokAccountPending(t *testing.T) {
	a, tt := remoteTTAccountFixture(t, dy.User{}, false)
	a.tt.(*serverTT).auth = core.AuthState{SignedIn: true}
	tt.Frame()
	click(t, tt, "TikTok 账号")
	if !a.ttAccountOpen || a.signedIn || !tt.HasText(ttGrantPending) || tt.HasText("我的作品") || tt.HasText("请先授权 TikTok 账号") {
		t.Fatalf("saved, unverified session was misrepresented: %v", tt.Texts())
	}
}

func TestRemoteTikTokLoginGoesToAuthorization(t *testing.T) {
	a, tt := remoteTTAccountFixture(t, dy.User{}, false)
	click(t, tt, "登录")
	if !a.settingsOpen || a.settingsQuery != "TikTok 授权" || !tt.HasText("本机登录") ||
		!tt.HasText("同步本机登录") || a.remote.confirm != "" || a.remote.busy || a.ttWeb.layout || len(tt.OpenedURLs()) != 0 {
		t.Fatalf("login must not send a grant or open a browser: %v", tt.Texts())
	}
}

func TestRemoteTikTokAccountCustomSite(t *testing.T) {
	a, tt := remoteTTAccountFixture(t, dy.User{}, true)
	a.remote.configure(remoteOptions{Origin: "https://other.invalid"})
	click(t, tt, "TikTok 账号")
	if !a.ttAccountOpen || !tt.HasText("同步本机登录") || a.remote.busy {
		t.Fatalf("custom site should explain manual sync: %v", tt.Texts())
	}
	click(t, tt, "账号与授权设置")
	if !a.settingsOpen || a.settingsPage != settingsNetwork || a.settingsQuery != "TikTok 授权" || !tt.HasText("管理授权") ||
		!tt.HasText("本机登录") || !tt.HasText("同步本机登录") {
		t.Fatalf("custom site settings: %v", tt.Texts())
	}
}

func TestRemoteTikTokAccountRefreshUsesStatusOnly(t *testing.T) {
	a, tt := remoteTTAccountFixture(t, dy.User{Name: "Old", ID: "MS4w_verified"}, true)
	api := &mockVideoGateway{request: func(method string, u *url.URL, body any) (any, error) {
		if method != "GET" || u.Path != "/api/v1/auth/status" || body != nil {
			t.Errorf("unexpected profile request %s %v", method, u)
		}
		return map[string]any{"modes": map[string]core.AuthState{
			"tiktok": {SignedIn: true, Account: "New", AuthorID: "MS4w_verified", Handle: "alias"},
		}}, nil
	}}
	a.tt = &serverTT{serverVideoClient{api: api, mode: core.ModeTikTok}}
	a.ttSync.me.at = time.Time{}
	a.refreshMe()
	drain(t, a, func() bool { return !a.ttSync.me.busy })
	if a.me.Name != "New" || a.me.Handle != "alias" {
		t.Fatal("verified account was not refreshed")
	}
	// Keep the feed in grid mode so a narrow window doesn't switch video playback to theater mode.
	a.ttFeed.grid, a.ttFeed.list = true, nil
	tt.SetSize(800, 620)
	tt.Frame()
	click(t, tt, "New")
	if !a.ttAccountOpen || !tt.HasText("@alias") {
		t.Fatal("avatar-only account button failed")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.ttAccountOpen {
		t.Fatal("Escape did not dismiss the account dialog")
	}
}

func TestTikTokAccountIncompleteLocalProfile(t *testing.T) {
	p := stub("For You", 1)
	a := withRoots(&app{mode: modeTikTok, pages: []*page{p}, ttFeed: p, signedIn: true, me: dy.User{Name: "Local"}})
	tt := newTester(a)
	click(t, tt, "Local")
	if !a.settingsOpen || a.settingsPage != settingsModes || a.ttAccountOpen || !tt.HasText("TikTok 账号") || len(tt.OpenedURLs()) != 0 {
		t.Fatalf("incomplete local account should still open account management: %v", tt.Texts())
	}
}

type oldTikTokClient struct {
	desktopTikTok
	err error
}

func TestRemoteTikTokAccountPostsSingleRequest(t *testing.T) {
	const id = "MS4w_profile"
	var requests atomic.Int32
	api := &mockVideoGateway{request: func(method string, u *url.URL, body any) (any, error) {
		requests.Add(1)
		if method != "GET" || u.Path != "/api/v1/modes/tiktok/feed" || u.Query().Get("channel") != "author:"+id || body != nil {
			t.Errorf("unexpected request %s %v", method, u)
		}
		if u.Query().Get("cursor") == "second" {
			return core.FeedPage{Hero: &core.MediaCard{Title: "Ignore"}, Items: []core.MediaCard{{ID: "two"}}}, nil
		}
		return core.FeedPage{
			Hero:  &core.MediaCard{ID: "author:" + id, AuthorID: id, Title: "Profile", Extra: map[string]any{"handle": "owner", "signature": "about"}},
			Items: []core.MediaCard{{ID: "one", AuthorID: id}}, NextCursor: "second",
		}, nil
	}}
	tt := &serverTT{serverVideoClient{api: api, mode: core.ModeTikTok}}
	a := withRoots(&app{mode: modeTikTok, tt: tt, posted: make(chan func(), 8), pages: []*page{stub("For You", 1)}})
	a.openAuthorHandle(a.cur(), "Preview", id, "old")
	p := a.cur()
	drain(t, a, func() bool { return !p.fetching })
	if requests.Load() != 1 || len(p.list) != 1 || p.user == nil || p.user.ID != id || p.user.Name != "Profile" || p.user.Handle != "owner" || p.user.Signature != "about" {
		t.Fatalf("first page requests=%d profile=%+v posts=%d", requests.Load(), p.user, len(p.list))
	}
	a.more(p)
	drain(t, a, func() bool { return !p.fetching })
	if requests.Load() != 2 || len(p.list) != 2 || p.list[1].v.ID != "two" || p.user.Name != "Profile" {
		t.Fatalf("next page requests=%d profile=%+v posts=%d", requests.Load(), p.user, len(p.list))
	}
}

func (c *oldTikTokClient) HasSession() bool { return true }
func (c *oldTikTokClient) Self() (dy.User, error) {
	return dy.User{ID: "old", Name: "Old"}, c.err
}
func (c *oldTikTokClient) Profile(string) (dy.User, error) { return c.Self() }
func (c *oldTikTokClient) Following() dy.Pager[dy.User] {
	first := true
	return func() ([]dy.User, error) {
		if !first {
			return nil, nil
		}
		first = false
		return []dy.User{{ID: "old-follow"}}, nil
	}
}

func TestTikTokAccountDiscardsOldRouteResults(t *testing.T) {
	oldRemote := &serverTT{serverVideoClient{mode: core.ModeTikTok, api: &mockVideoGateway{
		request: func(string, *url.URL, any) (any, error) {
			return map[string]any{"modes": map[string]core.AuthState{
				"tiktok": {SignedIn: true, Account: "Old", AuthorID: "old"},
			}}, nil
		},
	}}}
	for _, tc := range []struct {
		client desktopTikTok
		posts  int
	}{
		{&oldTikTokClient{}, 2},
		{&oldTikTokClient{err: tiktok.ErrNeedLogin}, 1},
		{oldRemote, 1},
	} {
		a := &app{mode: modeTikTok, tt: tc.client, posted: make(chan func(), 2)}
		a.startTikTokLogin()
		// Route changes and a new grant replace the client before old replies arrive.
		a.tt, a.me, a.signedIn = &serverTT{}, dy.User{ID: "new", Name: "New"}, true
		a.ttFollows = []dy.User{{ID: "new-follow"}}
		for range tc.posts {
			select {
			case apply := <-a.posted:
				apply()
			case <-time.After(time.Second):
				t.Fatal("account request did not complete")
			}
		}
		if !a.signedIn || a.me.ID != "new" || a.mine != nil || len(a.ttFollows) != 1 || a.ttFollows[0].ID != "new-follow" {
			t.Fatal("old profile, sign-out or following list overwrote the new session")
		}
	}
}
