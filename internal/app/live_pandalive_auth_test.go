package app

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"douyin/internal/bili"
	livepkg "douyin/internal/live"
	"douyin/internal/yt"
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

func TestPandaOfficialPageStatus(t *testing.T) {
	var auth liveAuthUI
	for _, e := range []mygo.LoadError{
		{URL: "about:blank"}, {URL: pandaLiveHome + "asset.js"}, {URL: "https://ads.example/"},
		{URL: pandaLiveHome, Code: -999}, {URL: pandaLiveHome, Code: 14},
	} {
		auth.pandaPageState(pandaLiveHome, false, &e)
		if auth.errMsg != "" {
			t.Errorf("unrelated failure shown for %v", e)
		}
	}
	failure := &mygo.LoadError{URL: pandaLiveHome, Code: 7}
	auth.pandaPageState(pandaLiveHome, false, failure)
	if auth.errMsg != pandaLoadError {
		t.Fatal("missed failed main navigation")
	}
	auth.pandaPageState("https://www.pandalive.co.kr.example.org/", true, nil)
	if auth.errMsg == "" {
		t.Fatal("foreign page cleared error")
	}
	auth.pandaPageState(pandaLiveHome, true, nil)
	auth.pandaPageState(pandaLiveHome, false, failure)
	if auth.errMsg != "" {
		t.Fatal("healthy page left a stale error")
	}
}

func openPandaLoginAtFivePlatforms(t *testing.T) *myLiveTestEnv {
	t.Helper()
	env := newMyLiveTestEnv(t)
	a := env.a
	a.newYTService = func(yt.Config) yt.Service { return &stubYTService{hasSession: true} }
	a.newBiliService = func(bili.Config) bili.Service { return &stubBiliService{loggedIn: true} }
	a.switchMode(modeLive)
	a.ensureYT()
	a.ensureBili()
	l := a.ml
	l.huyaLoggedIn, l.douyuLoggedIn, a.signedIn = true, true, true
	a.liveOpenAuthDialog("")
	if l.auth.direct || l.auth.platform != livepkg.PlatformPandaLive || a.liveLoggedInCount(l) != 5 {
		t.Fatalf("expected general dialog at 5/6, got %d on %s", a.liveLoggedInCount(l), l.auth.platform)
	}
	l.auth.errMsg = ""
	l.auth.pandaSession = mygo.NewEphemeralSession()
	l.pandaLogin.remember = false
	return env
}

func TestMyLivePandaFirstCheckAndAccountReopen(t *testing.T) {
	env := openPandaLoginAtFivePlatforms(t)
	a, l := env.a, env.a.ml
	// A member response can arrive on the first poll, before DOMReady.
	a.liveCheckPandaLogin(l, func(mygo.CookieFilter) ([]mygo.Cookie, error) {
		return []mygo.Cookie{{Name: "sessKey", Value: "mock", Domain: ".pandalive.co.kr", Path: "/"}}, nil
	}, false)
	env.settle()
	if l.auth.open || !l.pandaSignedIn || a.liveLoggedInCount(l) != 6 {
		t.Fatal("first successful check did not close the login dialog at 6/6")
	}

	// At 6/6 both entry points should allow viewing the account without
	// starting a fresh private login or closing the dialog again.
	for _, entry := range []livepkg.Platform{"", livepkg.PlatformPandaLive} {
		a.liveOpenAuthDialog(entry)
		if entry == "" {
			a.liveSelectAuthPlatform(livepkg.PlatformPandaLive)
		}
		env.settle()
		if !l.auth.open || !env.tt.HasText("Test Panda") || !env.tt.HasText("退出登录") ||
			l.auth.pandaSession != nil || l.auth.pandaPoll != nil || l.auth.pandaCancel != nil {
			t.Fatalf("entry %q did not keep the signed-in account available", entry)
		}
		a.liveCloseAuthDialog()
	}
}

func TestMyLivePandaAutomaticSignInAcrossPlatforms(t *testing.T) {
	env := openPandaLoginAtFivePlatforms(t)
	a, l := env.a, env.a.ml
	a.liveCheckPandaLogin(l, func(mygo.CookieFilter) ([]mygo.Cookie, error) {
		return nil, errors.New("temporary browser error")
	}, false)
	env.settle()
	if l.auth.errMsg == "" {
		t.Fatal("missing retry hint on temporary failure")
	}
	l.auth.pandaPageState(pandaLiveHome, true, nil)
	a.liveCheckPandaLogin(l, func(mygo.CookieFilter) ([]mygo.Cookie, error) {
		return []mygo.Cookie{{Name: "sessKey", Value: "guest", Domain: "pandalive.co.kr", Path: "/"}}, nil
	}, false)
	env.settle()
	if !l.auth.open || l.auth.errMsg != "" || a.liveLoggedInCount(l) != 5 {
		t.Fatalf("guest response did not clear retry hint: %q", l.auth.errMsg)
	}
	a.liveCheckPandaLogin(l, func(mygo.CookieFilter) ([]mygo.Cookie, error) { return nil, nil }, false)
	env.settle()
	if !l.auth.open || l.auth.errMsg != "" || a.liveLoggedInCount(l) != 5 {
		t.Fatal("automatic guest check changed sign-in state")
	}
	a.liveCheckPandaLogin(l, func(mygo.CookieFilter) ([]mygo.Cookie, error) {
		return []mygo.Cookie{{Name: "sessKey", Value: "mock", Domain: "pandalive.co.kr", Path: "/", HTTPOnly: true, Secure: true}}, nil
	}, false)
	env.settle()
	if l.auth.open || !l.pandaSignedIn || l.auth.pandaSession != nil || l.pandaLogin.saved || a.liveLoggedInCount(l) != 6 {
		t.Fatalf("automatic login did not close dialog at 6/6, got %d", a.liveLoggedInCount(l))
	}
}
