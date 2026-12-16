package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo"

	livepkg "douyin/internal/live"
)

func TestMyLivePandaLivePrivateSession(t *testing.T) {
	opts, bridge, err := pandaLoginWebOptions("")
	if err != nil || bridge != nil || opts.URL != "https://www.pandalive.co.kr/" {
		t.Fatalf("PandaLive login configuration error: %v", err)
	}
	page := opts.Page
	if !page.Untrusted || page.Session == nil || !page.Session.IsEphemeral() || page.PreloadScript != "" {
		t.Fatal("PandaLive login must use a private, untrusted browser without injected scripts")
	}
	next, _, err := pandaLoginWebOptions("")
	if err != nil || next.Page.Session == page.Session {
		t.Fatal("login attempts must not share browser storage")
	}
	now := time.Now()
	wantExpiry := now.Add(time.Hour)
	got := pandaAPICookies([]mygo.Cookie{
		{Name: "sessKey", Value: "mock", Domain: ".pandalive.co.kr", Path: "/", Secure: true, HTTPOnly: true, Expires: wantExpiry},
		{Name: "api", Value: "api", Domain: "api.pandalive.co.kr", Path: "/v1"},
		{Name: "hostOnly", Value: "www", Domain: "www.pandalive.co.kr"},
		{Name: "foreign", Value: "foreign", Domain: ".pandalive.co.kr.example.org"},
		{Name: "invalid", Value: "missing-domain"},
		{Name: "expired", Value: "old", Domain: "api.pandalive.co.kr", Expires: now.Add(-time.Minute)},
	}, now)
	if len(got) != 2 || got[0].Domain != ".pandalive.co.kr" || !got[0].Secure || !got[0].HttpOnly ||
		got[0].Expires != wantExpiry || got[1].Domain != "api.pandalive.co.kr" || got[1].Path != "/v1" {
		t.Fatal("PandaLive session scope or cookie attributes were lost")
	}
}

func TestMyLivePandaLiveSignInAndLogout(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a := env.a
	a.switchMode(modeLive)
	l := a.ml
	p := livepkg.PlatformPandaLive
	a.liveFilterPlatform(p)
	a.liveOpenRoomInSlot(0, p, "stage01", "", "", "", "")
	env.settle()
	if err := env.tt.Click("直播账号"); err != nil {
		t.Fatal(err)
	}
	env.settle()
	if !l.auth.open || l.auth.platform != p || l.auth.pasteOpen || !env.tt.HasText("打开 PandaLive 官网") {
		t.Fatal("expected the official login option, without QR or pasted credentials")
	}
	// The tester has no native web view. Supply its private cookie reader.
	l.auth.pandaSession = mygo.NewEphemeralSession()
	verify := func(value string) {
		a.liveVerifyPandaLogin(l, func(f mygo.CookieFilter) ([]mygo.Cookie, error) {
			if f.URL != "https://api.pandalive.co.kr/v1/member/login_info" || f.Domain != "pandalive.co.kr" {
				t.Error("cookie lookup was not scoped to the account endpoint")
			}
			return []mygo.Cookie{{Name: "sessKey", Value: value, Domain: ".pandalive.co.kr", Path: "/"}}, nil
		})
		env.settle()
	}
	verify("guest")
	if !l.auth.open || l.auth.errMsg == "" || a.livePlatformLoggedIn(l, p) {
		t.Fatal("a guest cookie must not count as a signed-in account")
	}
	verify("mock")
	if !l.pandaAdultOnly || !l.discoverOpen || l.discoverPandaPage != 1 || !l.pandaSessionVerified {
		t.Fatal("a verified sign-in should open the first page of 19+ streams")
	}
	if l.auth.open || l.auth.pandaSession != nil || a.liveLoggedInCount(l) != 1 ||
		env.backend.resolveCount(p, "stage01") != 2 || a.liveCookiePath(p) != "" {
		t.Fatal("sign-in should close the private store, refresh playback and stay in memory")
	}
	a.liveToggleCellPlay(0)
	a.liveOpenAuthDialog(p)
	env.settle()
	if !env.tt.HasText("Test Panda") || !env.tt.HasText("已通过官网年龄验证") {
		t.Fatal("missing account name or age verification status")
	}
	if err := env.tt.Click("退出登录"); err != nil {
		t.Fatal(err)
	}
	env.settle()
	cell := l.cells[0]
	if l.pandaAdultOnly || l.pandaSignedIn || l.pandaSessionVerified || l.discoverPandaPage != 1 {
		t.Fatal("sign-out did not reset the adult filter and session")
	}
	if a.livePlatformLoggedIn(l, p) || !cell.paused || cell.hasPlan || cell.pl.vp != nil || cell.activeURL != "" {
		t.Fatal("logging out kept stale session data or a signed stream")
	}
}

func TestMyLivePandaLiveCancelLogin(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a := env.a
	a.switchMode(modeLive)
	l := a.ml
	a.liveOpenAuthDialog(livepkg.PlatformPandaLive)
	l.auth.pandaSession = mygo.NewEphemeralSession()
	release := make(chan struct{})
	a.liveVerifyPandaLogin(l, func(mygo.CookieFilter) ([]mygo.Cookie, error) {
		<-release
		return []mygo.Cookie{{Name: "sessKey", Value: "mock", Domain: ".pandalive.co.kr"}}, nil
	})
	a.liveCloseAuthDialog()
	close(release)
	env.settle()
	if l.auth.pandaCancel != nil || l.auth.pandaSession != nil || a.liveLoggedInCount(l) != 0 {
		t.Fatal("closing a pending login left a session behind")
	}
}
