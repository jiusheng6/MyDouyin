package app

import (
	"context"
	"net/url"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"douyin/internal/yt"
)

type ytTestWebPlayback struct {
	*stubYTService
	on      atomic.Bool
	confirm func(context.Context) (yt.Account, error)
}

func (s *ytTestWebPlayback) EnableWebPlayback(ctx context.Context) (yt.Account, error) {
	acc, err := s.confirm(ctx)
	if err == nil && ctx.Err() == nil {
		s.on.Store(true)
	}
	return acc, err
}

func (s *ytTestWebPlayback) WebPlaybackEnabled() bool { return s.on.Load() }

func (s *ytTestWebPlayback) DisableWebPlayback() error {
	s.on.Store(false)
	return nil
}

type ytTestSavedPlayback struct {
	*ytTestWebPlayback
	check func() (yt.Account, yt.PlaybackIdentity, error)
}

func (s *ytTestSavedPlayback) CheckWebPlayback(context.Context) (yt.Account, yt.PlaybackIdentity, error) {
	return s.check()
}

func TestYTSessionCookieScope(t *testing.T) {
	now := time.Now()
	other := []mygo.Cookie{
		{Name: "SID", Value: "other", Domain: "accounts.youtube.com", Path: "/"},
		{Name: "SID", Value: "old", Domain: ".youtube.com", Path: "/", Expires: now.Add(-time.Minute)},
		{Name: "SID", Value: "private", Domain: "www.youtube.com", Path: "/other"},
		{Name: "SESSION", Value: "other", Domain: ".google.com", Path: "/"},
		{Name: "PREF", Value: "local", Domain: "www.youtube.com", Path: "/"},
	}
	if ytWebsiteSession(other, now) != "" {
		t.Fatal("unrelated or expired sessions cannot identify the viewer")
	}
	for _, name := range []string{"__Secure-1PSID", "SAPISID", "__Secure-3PSID"} {
		approved := mygo.Cookie{Name: name, Value: "test", Domain: ".youtube.com", Path: "/"}
		if ytWebsiteSession(append(other, approved), now) != "PREF=local; "+name+"=test" {
			t.Fatal("a first-party website session must reach only its approved origin")
		}
	}
	if (&ytWebVerification{review: true}).startURL() != ytAccountPage {
		t.Fatal("recovering an approved session must open YouTube before asking Google to sign in")
	}
}

func TestYTSavedSessionCheck(t *testing.T) {
	svc := &ytTestSavedPlayback{ytTestWebPlayback: &ytTestWebPlayback{stubYTService: &stubYTService{}}}
	svc.on.Store(true)
	y := &ytApp{svc: svc}
	a := &app{yt: y, posted: make(chan func(), 1), settingsFile: filepath.Join(t.TempDir(), "settings.json")}
	a.overseas.upstream, _ = url.Parse("http://127.0.0.1:7890")
	a.overseas.active = true
	run := func(id yt.PlaybackIdentity, err error) func() {
		t.Helper()
		svc.check = func() (yt.Account, yt.PlaybackIdentity, error) {
			return yt.Account{ChannelID: "UCsaved"}, id, err
		}
		a.ytCheckSavedWebSession(y)
		select {
		case callback := <-a.posted:
			return callback
		case <-time.After(2 * time.Second):
			t.Fatal("saved website check not delivered")
			return nil
		}
	}
	run(yt.PlaybackWebUnknown, context.DeadlineExceeded)()
	if y.webAuth.needsLogin || !svc.WebPlaybackEnabled() || a.ytUsesProxySession() || y.webAuth.issue != ytWebCheckFailed {
		t.Fatal("a network timeout must leave the saved choice pending")
	}
	run(yt.PlaybackWebUnknown, yt.ErrWebSessionUnavailable)()
	if y.webAuth.needsLogin || !svc.WebPlaybackEnabled() || y.webAuth.issue != ytWebNoLocalSession {
		t.Fatal("missing web session must be distinct from an expired login")
	}
	late := run(yt.PlaybackWebUnknown, yt.ErrWebSignIn)
	y.setWebIdentity(yt.PlaybackPremium, false)
	late()
	if y.webAuth.identity != yt.PlaybackPremium || y.webAuth.needsLogin {
		t.Fatal("a delayed startup check replaced evidence from playback")
	}
	run(yt.PlaybackWebUnknown, yt.ErrWebSignIn)()
	if !y.webAuth.needsLogin || y.webAuth.account.ChannelID != "" || !svc.WebPlaybackEnabled() {
		t.Fatal("a signed-out response must hide previous account details and retain consent")
	}
	run(yt.PlaybackWeb, nil)()
	if y.webAuth.needsLogin || y.webAuth.account.ChannelID != "UCsaved" || a.ytUsesProxySession() || y.loginOpen || y.authCancel != nil {
		t.Fatal("checking the saved default profile cannot authorize the proxy browser")
	}
	y.noteWebPlayback(&yt.WatchSession{Identity: yt.PlaybackWebUnknown})
	if y.webAuth.identity != yt.PlaybackWeb || y.webAuth.account.ChannelID != "UCsaved" || y.webAuth.issue != ytWebCheckOK {
		t.Fatal("an inconclusive watch page must not replace a confirmed account")
	}
}

func TestYTSyncRefreshPreservesWebLogin(t *testing.T) {
	svc := &ytTestWebPlayback{stubYTService: &stubYTService{hasSession: true}}
	svc.on.Store(true)
	y := &ytApp{svc: svc, signedIn: true, account: yt.Account{ChannelID: "UClegacy"}}
	a := &app{yt: y, posted: make(chan func(), 1)}
	for _, err := range []error{yt.ErrNeedLogin, nil} {
		svc.accountFn = func(context.Context) (yt.Account, error) {
			return yt.Account{ChannelID: "UCcurrent", ChannelVerified: true}, err
		}
		a.ytRefreshAccount()
		select {
		case fn := <-a.posted:
			fn()
		case <-time.After(2 * time.Second):
			t.Fatal("profile check not delivered")
		}
		if !y.signedIn || !y.webPlaybackEnabled() {
			t.Fatal("a transient profile error or unverified legacy channel should not sign out")
		}
	}
	if !y.account.ChannelVerified || y.account.ChannelID != "UCcurrent" {
		t.Fatal("expected verified profile to replace the old local channel")
	}
}

func TestYTWebAccountWithoutVideo(t *testing.T) {
	defer setUILang(langChinese)
	a, tt, _ := ytPlayerHarness(t, filepath.Join(t.TempDir(), "settings.json"), nil, nil)
	y := a.yt
	svc := &ytTestWebPlayback{stubYTService: y.svc.(*stubYTService)}
	y.svc = svc
	y.authPollInterval = time.Hour
	tt.SetSize(minWinW, minWinH)
	if !y.cfg.RequireWebConsent {
		t.Fatal("desktop web playback must require explicit authorization")
	}
	for _, lang := range []string{langChinese, langEnglish} {
		setUILang(lang)
		y.signedIn, y.account = false, yt.Account{}
		a.ytOpenLogin()
		tt.Frame()
		tt.Frame()
		if !y.webAuth.tab || y.authCancel != nil || !tt.HasText(tl("打开 YouTube 官网")) {
			t.Fatal("opening a login must not request a new device code")
		}
		if err := tt.Click(tl("账号同步")); err != nil {
			t.Fatal(err)
		}
		waitYTPost(t, a, tt, func() bool { return y.authQRBmp != nil })
		shot(t, tt, "youtube-tv-login-"+lang+".png")
		if err := tt.Click(tl("网页登录")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !y.webAuth.tab || y.authCancel != nil || !tt.HasText(tl("打开 YouTube 官网")) || svc.on.Load() {
			t.Fatalf("web sign-in tab must stop TV polling without granting access: %q", tt.Texts())
		}
		shot(t, tt, "youtube-web-login-"+lang+".png")
		if err := tt.Click(tl("退出网页登录")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if y.loginOpen || !y.accountOpen || !y.webAuth.confirmLogout || y.logoutBusy {
			t.Fatal("clearing a retained sign-in must require confirmation")
		}
		y.accountOpen = false

		// A saved preference is not proof of a current login or Premium.
		svc.on.Store(true)
		a.ytOpenLogin()
		tt.Frame()
		if !y.accountOpen || y.loginOpen || y.authCancel != nil || !tt.HasText(tl("已启用")) || tt.HasText(tl("已登录")) {
			t.Fatalf("restored web preference should open its own manager: %q", tt.Texts())
		}
		y.accountOpen = false
		if !svc.WebPlaybackEnabled() {
			t.Fatal("closing account management revoked saved web playback")
		}

		y.signedIn, y.account, y.accountOpen = true, yt.Account{Name: "Travel Journal", Handle: "@travel-journal"}, true
		y.svc = &ytTestSavedPlayback{ytTestWebPlayback: svc}
		y.webAuth.account = yt.Account{Handle: "@travel-journal"}
		y.webAuth.identity = yt.PlaybackWeb
		tt.Frame()
		tt.Frame()
		shot(t, tt, "youtube-web-manage-"+lang+".png")
		if !tt.HasText("@travel-journal") || !tt.HasText(tl("重新检查")) || !tt.HasText(tl("账号同步")) {
			t.Fatalf("TV and web accounts must remain distinct: %q", tt.Texts())
		}
		if err := tt.Click(tl("停用网页播放")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if svc.WebPlaybackEnabled() || y.webAuth.account.Handle != "" || y.account.Handle != "@travel-journal" || !y.signedIn {
			t.Fatal("turning off web playback should leave TV authorization intact")
		}
		y.accountOpen = false
		tt.Frame()
	}
}

func TestYTWebAccountConfirmAndReload(t *testing.T) {
	a, tt, opened := ytPlayerHarness(t, filepath.Join(t.TempDir(), "settings.json"), nil, nil)
	y := a.yt
	var calls atomic.Int32
	svc := &ytTestWebPlayback{stubYTService: y.svc.(*stubYTService), confirm: func(context.Context) (yt.Account, error) {
		if calls.Add(1) == 1 {
			return yt.Account{}, yt.ErrNeedLogin
		}
		return yt.Account{Handle: "@web"}, nil
	}}
	y.svc = svc
	yp := ytOpenAndWait(t, a, tt, "sample")
	const pos = 39 * time.Second
	opened.at(0).setPos(pos)
	y.prefetch.putInFlight("cached")
	guestClosed := false
	a.ytWeb.v = &ytSigningView{Destroy: func() { guestClosed = true }}
	s := mygo.NewEphemeralSession()
	opts := ytVerifyOptions(mygo.PageOptions{Session: s})
	start, err := url.Parse(ytLoginURL())
	if err != nil || opts.URL != "" || start.Scheme != "https" || start.Host != "accounts.google.com" || start.Query().Get("continue") != ytAccountPage || !opts.Page.Untrusted || opts.Page.Session != s {
		t.Fatal("expected an isolated official sign-in in the selected overseas session")
	}
	y.webAuth.flow = &ytWebVerification{}
	for _, page := range []string{"https://accounts.google.com/", "https://www.youtube.com.example/", "https://other@www.youtube.com/", "http://www.youtube.com/"} {
		a.ytConfirmWebPlayback(y, page)
		if y.webAuth.flow.errMsg == "" || y.webAuth.flow.cancel != nil {
			t.Fatalf("unexpected account confirmation on %q", page)
		}
	}
	a.ytConfirmWebPlayback(y, ytAccountPage)
	waitYTPost(t, a, tt, func() bool { return y.webAuth.flow != nil && y.webAuth.flow.cancel == nil })
	if svc.on.Load() || y.webAuth.flow.errMsg == "" || opened.len() != 1 {
		t.Fatal("an unverified web sign-in cannot authorize or reload a video")
	}
	a.ytConfirmWebPlayback(y, ytAccountPage)
	waitYTPost(t, a, tt, func() bool { return opened.len() == 2 && !yp.loading })
	if !svc.on.Load() || y.webAuth.flow != nil || y.webAuth.account.Handle != "@web" || y.signedIn || yp.resume != pos || y.prefetch.hasFresh("cached", time.Now()) || !guestClosed {
		t.Fatal("confirmation should clear old watch sessions, preserve position and never sign in to TV")
	}
	a.ytTVIdentityChanged(y, true, yt.Account{Handle: "@other"})
	waitYTPost(t, a, tt, func() bool { return opened.len() == 3 && !yp.loading })
	if svc.on.Load() || y.webAuth.account.Handle != "" || y.account.Handle != "@other" {
		t.Fatal("a new TV account reused the previous web authorization")
	}
}

func TestYTWebLoginRedirectPolicy(t *testing.T) {
	for _, raw := range []string{
		ytLoginURL(), "https://accounts.google.com/v3/signin/identifier", "https://accounts.youtube.com/accounts/SetSID",
		"https://consent.google.com/", "https://consent.youtube.com/", "https://WWW.YouTube.com/", ytAccountPage,
	} {
		if ytLoginHost(raw) == "" {
			t.Errorf("login redirect blocked: %s", raw)
		}
	}
	for _, raw := range []string{
		"http://accounts.google.com/", "https://a.accounts.google.com/", "https://accounts.google.com.example.org/",
		"https://accounts.google.com:1234/", "https://accounts.google.com@other.example/", "https://name@www.youtube.com/",
		"file:///tmp/login.html", "https://www.youtube.com./", "https://other.example/?continue=https://www.youtube.com/",
		"javascript:alert(1)", "data:text/html,blank", "about:blank", "",
	} {
		if ytLoginHost(raw) != "" {
			t.Errorf("unrelated navigation allowed: %s", raw)
		}
	}
}

func TestYTWebLoginLoadingAndRecovery(t *testing.T) {
	var f ytWebVerification
	now := time.Unix(100, 0)
	f.beginLoad()
	if f.remaining(now) != ytLoginTimeout || f.atYouTube {
		t.Fatal("login should start pending")
	}
	f.beginLoad() // the first redirect arrives before the origin is committed
	f.loadFinished("about:blank")
	if f.remaining(now.Add(ytLoginTimeout)) != 0 || f.loading || f.errMsg == "" || f.atYouTube {
		t.Fatal("silent cancellation should be recoverable")
	}
	f.beginLoad()
	if f.remaining(now.Add(time.Minute)) != ytLoginTimeout || f.errMsg != "" {
		t.Fatal("reload needs a fresh timeout")
	}
	f.loadFinished(ytLoginURL())
	if f.atYouTube || f.loading || f.remaining(now.Add(time.Hour)) != 0 || f.errMsg != "" {
		t.Fatal("never time out the user while they sign in on Google")
	}
	f.beginLoad()
	f.loadFinished(ytAccountPage)
	if !f.atYouTube || f.loading || f.errMsg != "" {
		t.Fatal("return to YouTube must allow confirmation")
	}
	f.beginLoad()
	if f.atYouTube {
		t.Fatal("a new navigation must disable confirmation")
	}
	f.loadFailed("timeout")
	f.loadFinished(ytAccountPage)
	if !f.atYouTube || f.errMsg != "" {
		t.Fatal("late load must clear the warning")
	}
}

func TestYTWebLoginStatusInDialog(t *testing.T) {
	defer setUILang(langChinese)
	a, tt, _ := ytPlayerHarness(t, filepath.Join(t.TempDir(), "settings.json"), nil, nil)
	tt.SetSize(minWinW, minWinH)
	y := a.yt
	y.verify = &mygo.WebView{}
	defer func() { y.verify = nil; y.webAuth.flow = nil }()
	for _, lang := range []string{langChinese, langEnglish} {
		setUILang(lang)
		flow := &ytWebVerification{}
		y.webAuth.flow = flow
		flow.beginLoad()
		tt.Frame()
		if !tt.HasText(tl("正在加载登录页…")) || !tt.HasText(tl("重新加载")) {
			t.Fatalf("missing loading or retry controls: %q", tt.Texts())
		}
		tt.Advance(ytLoginTimeout + time.Second)
		tt.Frame()
		if !tt.HasText(tl("登录页加载超时，请重新加载或检查海外代理设置")) || !tt.HasText(tl("海外代理设置")) {
			t.Fatalf("no way out after a silent redirect: %q", tt.Texts())
		}
		shot(t, tt, "youtube-signin-timeout-"+lang+".png")
		flow.loadFinished(ytLoginURL())
		tt.Frame()
		if !tt.HasText(tl("请在 Google 官网登录，返回 YouTube 后再确认账号。")) || tt.HasText(tl("海外代理设置")) {
			t.Fatalf("login did not recover: %q", tt.Texts())
		}
	}
}

func TestYTWebAccountCancelVerification(t *testing.T) {
	y := &ytApp{}
	a := &app{yt: y, posted: make(chan func(), 1)}
	started, done := make(chan struct{}), make(chan struct{})
	svc := &ytTestWebPlayback{stubYTService: &stubYTService{}, confirm: func(ctx context.Context) (yt.Account, error) {
		close(started)
		<-ctx.Done()
		close(done)
		return yt.Account{Handle: "@old"}, nil
	}}
	y.svc = svc
	y.webAuth.flow = &ytWebVerification{}
	a.ytConfirmWebPlayback(y, ytAccountPage)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("web confirmation did not start")
	}
	a.ytCloseVerify()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("closing the page did not cancel confirmation")
	}
	fresh := &ytWebVerification{}
	y.webAuth.flow = fresh
	select {
	case late := <-a.posted:
		late()
	case <-time.After(time.Second):
		t.Fatal("verification did not deliver its final result")
	}
	if svc.on.Load() || y.webAuth.flow != fresh || y.webAuth.account.Handle != "" {
		t.Fatal("an old result replaced current web authorization")
	}
}

func TestYTWebAccountLogoutWithAnotherTVProfile(t *testing.T) {
	read := overseasCookies
	defer func() { overseasCookies = read }()
	overseasCookies = func(_ *mygo.Session, _ string) ([]mygo.Cookie, error) { return nil, nil }
	a, tt, _ := ytPlayerHarness(t, filepath.Join(t.TempDir(), "settings.json"), nil, nil)
	y := a.yt
	svc := &ytTestWebPlayback{stubYTService: y.svc.(*stubYTService)}
	y.svc = svc
	svc.on.Store(true)
	y.webAuth.account = yt.Account{Handle: "@web"}
	y.signedIn, y.account = true, yt.Account{Handle: "@first"}
	y.subs.items = []yt.Video{{ID: "old-sub"}}
	y.mineFeed(0).items = []yt.Video{{ID: "old-watch"}}
	svc.logoutFn = func() error {
		svc.mu.Lock()
		defer svc.mu.Unlock()
		svc.hasSession, svc.account = true, yt.Account{Handle: "@second"}
		return nil
	}
	a.ytLogout()
	waitYTPost(t, a, tt, func() bool { return !y.logoutBusy })
	if svc.on.Load() || y.webAuth.account.Handle != "" || !y.accountOpen || !y.signedIn || y.account.Handle != "@second" || len(y.subs.items) > 0 || len(y.mineFeed(0).items) > 0 {
		t.Fatal("logging out must identify the next saved TV profile and clear the old web authorization and feeds")
	}
}
