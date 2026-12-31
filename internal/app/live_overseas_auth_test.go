package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	livepkg "douyin/internal/live"
	"douyin/internal/yt"
	"github.com/egoist/mygo"
)

func newLiveAccountEnv(t *testing.T, svc *stubYTService) *myLiveTestEnv {
	t.Helper()
	env := newMyLiveTestEnv(t)
	env.a.newYTService = func(yt.Config) yt.Service { return svc }
	env.a.switchMode(modeLive)
	env.settle()
	t.Cleanup(env.a.ytClose)
	return env
}

func TestMyLiveNarrowToolbarAccounts(t *testing.T) {
	defer setUILang(langChinese)
	for _, signedIn := range []bool{false, true} {
		env := newLiveAccountEnv(t, &stubYTService{hasSession: signedIn})
		env.tt.SetSize(minWinW, minWinH)
		env.a.liveSetLayout(liveLayout1x2)
		env.a.ml.setSplitRatios(0.6, 0.5)
		env.a.ml.soloSlot = 1
		for _, lang := range []string{langEnglish, langChinese} {
			setUILang(lang)
			env.settle()
			pop, ok := env.tt.Find(tl("弹出副窗"))
			side, found := env.tt.Find(tl("收起订阅栏"))
			if !ok || !found || pop.X+pop.W > side.X || !env.tt.HasText(onOff(signedIn, "1/8", "0/8")) {
				t.Fatalf("%s signedIn=%v popout=%v sidebar=%v texts=%q", lang, signedIn, pop, side, env.tt.Texts())
			}
		}
	}
}

func TestMyLiveYouTubeAccountRailAndFocusedEntry(t *testing.T) {
	t.Parallel()
	env := newLiveAccountEnv(t, &stubYTService{})
	a, l := env.a, env.a.ml
	a.liveOpenVideoInSlot(0, liveChanDrag{Platform: livepkg.PlatformYouTube, RoomID: "UC1234567890123456789012", VideoID: "live0000001"})
	env.settle()
	if got := a.liveAuthTarget(l); got != livepkg.PlatformYouTube {
		t.Fatalf("focused YouTube account target = %s", got)
	}
	a.liveOpenAuthDialog(a.liveAuthTarget(l))
	env.settle()
	if l.auth.platform != livepkg.PlatformYouTube || !l.auth.open || l.auth.huya.loading || l.auth.huya.cancel != nil {
		t.Fatal("YouTube account entry fell back to Huya QR authentication")
	}
	for _, platform := range liveAccountPlatforms {
		if _, ok := env.tt.Find(tl(livePlatformLabel(platform))); !ok {
			t.Fatalf("account rail is missing %s", platform)
		}
	}
	if !env.tt.HasText(tl("已登录 0/8 平台")) || !env.tt.HasText(tl("YouTube 账号")) || !env.tt.HasText(tl("与 YouTube 模式共用登录状态")) {
		t.Fatalf("YouTube account pane/count not rendered: %q", env.tt.Texts())
	}
}

func TestMyLiveOverseasLogin1771(t *testing.T) {
	env := newLiveAccountEnv(t, &stubYTService{})
	a, l := env.a, env.a.ml
	a.liveOpenAuthDialog(livepkg.PlatformTwitch)
	env.settle()
	if !env.tt.HasText(tl("粘贴 Twitch Cookie")) || !env.tt.HasText(tl("网页登录")) {
		t.Fatal("missing web sign-in or paste fallback")
	}
	shotTo(t, env.tt, "1771-paste")
	a.liveImportCookieText(livepkg.PlatformTwitch, `[{"name":"auth-token","value":"old","expires":1}]`)
	a.liveImportCookieText(livepkg.PlatformSOOP, "UserTicket=guest")
	if a.liveLoggedInCount(l) != 0 {
		t.Fatal("expired token or guest cookie counted as signed in")
	}
	a.liveImportCookieText(livepkg.PlatformTwitch, `curl https://www.twitch.tv/ -b 'auth-token=test; other=ignore'`)
	a.liveOpenAuthDialog(livepkg.PlatformSOOP)
	a.liveImportCookieText(livepkg.PlatformSOOP, `Cookie: AuthTicket=login; UserTicket=user; other=ignore`)
	a.liveOpenAuthDialog(livepkg.PlatformSOOP)
	env.settle()
	if !env.tt.HasText(tl("已登录 2/8 平台")) || !env.tt.HasText(tl("退出登录")) || !strings.Contains(a.liveAccountsSummary(), "2 / 8") {
		t.Fatal("account panel and settings must reflect both sign-ins")
	}
	shotTo(t, env.tt, "1771-signed-in")

	// Reopen the profile and inspect what the real clients send, including after logout.
	reopened := newMyLiveTestEnv(t)
	a = reopened.a
	a.settingsFile = env.a.settingsFile
	l = a.ensureLive()
	for _, tc := range []struct {
		p            livepkg.Platform
		auth, cookie string
	}{
		{livepkg.PlatformTwitch, "OAuth test", ""},
		{livepkg.PlatformSOOP, "", "AuthTicket=login; UserTicket=user"},
	} {
		l.overseasClient.Transport = startupTransport(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("Authorization") != tc.auth || r.Header.Get("Cookie") != tc.cookie {
				t.Errorf("%s sent incorrect credentials", tc.p)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":{"user":{"login":"tester"},"bjId":"tester"}}`))}, nil
		})
		if _, err := l.hub.CheckStatus(t.Context(), tc.p, "tester"); err != nil {
			t.Fatal(err)
		}
		a.liveLogoutPlatform(tc.p)
		tc.auth, tc.cookie = "", ""
		if _, err := l.hub.CheckStatus(t.Context(), tc.p, "tester"); err != nil {
			t.Fatal(err)
		}
		if localFileExists(a.liveCookiePath(tc.p)) || a.livePlatformLoggedIn(l, tc.p) {
			t.Fatalf("%s still signed in after logout", tc.p)
		}
	}
}

func isolateLiveLogoutCookies(t *testing.T) {
	t.Helper()
	read := overseasCookies
	overseasCookies = func(*mygo.Session, string) ([]mygo.Cookie, error) { return nil, nil }
	t.Cleanup(func() { overseasCookies = read })
}

func TestMyLiveYouTubeSharedAccountNameCountAndLogout(t *testing.T) {
	isolateLiveLogoutCookies(t)
	svc := &stubYTService{hasSession: true, account: yt.Account{Name: "Shared YouTube Account", Handle: "@shared"}}
	env := newLiveAccountEnv(t, svc)
	a, l := env.a, env.a.ml
	if !a.livePlatformLoggedIn(l, livepkg.PlatformYouTube) || a.liveLoggedInCount(l) != 1 {
		t.Fatal("MyLive did not count the existing YouTube service session")
	}
	a.liveOpenAuthDialog(livepkg.PlatformYouTube)
	env.settle()
	if !env.tt.HasText("Shared YouTube Account") || !env.tt.HasText(tl("已登录 1/8 平台")) {
		t.Fatal("shared YouTube account identity or eight-platform count missing")
	}
	a.liveLogoutPlatform(livepkg.PlatformYouTube)
	waitYTPost(t, a, env.tt, func() bool {
		return !a.yt.logoutBusy && !svc.HasSession() && !a.livePlatformLoggedIn(l, livepkg.PlatformYouTube)
	})
	if a.mode != modeLive || a.liveLoggedInCount(l) != 0 {
		t.Fatal("YouTube logout did not update MyLive shared state")
	}
}

func TestMyLiveYouTubeLogoutReflectsService(t *testing.T) {
	isolateLiveLogoutCookies(t)
	for _, tc := range []struct {
		name, remaining, toast string
		failed                 bool
	}{
		{"switch", "A", "已切换到其他已保存的 YouTube 账号", false},
		{"failure", "B", "YouTube 退出失败，请检查账号状态", true},
		{"save failure", "", "YouTube 退出失败，请检查账号状态", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &stubYTService{hasSession: true, account: yt.Account{Name: "B"}}
			svc.logoutFn = func() error {
				svc.mu.Lock()
				svc.hasSession, svc.account = tc.remaining != "", yt.Account{Name: tc.remaining}
				svc.mu.Unlock()
				if tc.failed {
					return errors.New("save failed")
				}
				return nil
			}
			env := newLiveAccountEnv(t, svc)
			a := env.a
			a.yt.signedIn, a.yt.account = true, svc.CurrentAccount()
			a.liveLogoutPlatform(livepkg.PlatformYouTube)
			deadline := time.After(2 * time.Second)
			for a.yt.logoutBusy {
				select {
				case fn := <-a.posted:
					fn()
				case <-deadline:
					t.Fatal("logout did not finish")
				}
			}
			if a.toast != tc.toast || a.yt.account.Name != tc.remaining || a.yt.signedIn != svc.HasSession() || a.livePlatformLoggedIn(a.ml, livepkg.PlatformYouTube) != a.yt.signedIn {
				t.Fatalf("logout: %q, signed in=%v, account=%q", a.toast, a.yt.signedIn, a.yt.account.Name)
			}
		})
	}
}

func TestMyLiveYouTubeSessionExpired(t *testing.T) {
	t.Parallel()
	env := newMyLiveTestEnv(t)
	a := env.a
	var expire func()
	a.newYTService = func(cfg yt.Config) yt.Service {
		expire = cfg.OnSessionExpired
		return &stubYTService{}
	}
	a.switchMode(modeLive)
	env.settle()
	t.Cleanup(a.ytClose)
	a.yt.signedIn, a.yt.account = true, yt.Account{Name: "A"}
	l := a.ml
	l.account.update([]livepkg.AccountFollows{{Platform: livepkg.PlatformYouTube, Rooms: []livepkg.RoomStatus{{Platform: livepkg.PlatformYouTube, RoomID: "old"}}}}, nil, l.statuses)
	l.resolving, l.rawInput = true, "https://youtu.be/live0000001"
	ctx, cancel := context.WithCancel(t.Context())
	l.resolveCancel = cancel
	expire()
	env.settle()
	if a.yt.signedIn || a.yt.account.Name != "" || len(l.account.channels) != 0 || ctx.Err() == nil || l.resolving {
		t.Fatal("revoked session retained old account data or pending input")
	}
}

func TestMyLiveYouTubeLoginStaysInLiveMode(t *testing.T) {
	t.Parallel()
	svc := &stubYTService{}
	allow := make(chan struct{})
	svc.pollLoginFn = func(context.Context, string) (yt.DeviceAuthPollResult, error) {
		select {
		case <-allow:
			acc := yt.Account{Name: "New Shared YouTube", Handle: "@newshared"}
			svc.mu.Lock()
			svc.hasSession, svc.account = true, acc
			svc.mu.Unlock()
			return yt.DeviceAuthPollResult{Status: yt.DeviceAuthSuccess, Account: acc}, nil
		default:
			return yt.DeviceAuthPollResult{Status: yt.DeviceAuthWaiting}, nil
		}
	}
	env := newLiveAccountEnv(t, svc)
	a := env.a
	a.yt.authPollInterval = 10 * time.Millisecond
	a.liveOpenAuthDialog(livepkg.PlatformYouTube)
	env.settle()
	if err := env.tt.Click(tl("登录 YouTube")); err != nil {
		t.Fatal(err)
	}
	waitYTPost(t, a, env.tt, func() bool { return a.yt.loginOpen && a.yt.authUserCode != "" })
	if a.mode != modeLive || a.ml.auth.open || !env.tt.HasText(tl("一键前往浏览器登录")) {
		t.Fatal("YouTube device login modal is not visible over MyLive or parent modal remained open")
	}
	if !a.liveModalOpen() {
		t.Fatal("YouTube device login did not block MyLive shortcuts as a modal")
	}
	close(allow)
	waitYTPost(t, a, env.tt, func() bool { return !a.yt.loginOpen && a.livePlatformLoggedIn(a.ml, livepkg.PlatformYouTube) })
	if a.liveModalOpen() {
		t.Fatal("completed YouTube device login retained a MyLive modal")
	}
	if a.mode != modeLive || a.liveLoggedInCount(a.ml) != 1 {
		t.Fatal("YouTube login success left MyLive or did not update its shared account")
	}
	a.liveOpenAuthDialog(livepkg.PlatformYouTube)
	env.settle()
	if !env.tt.HasText("New Shared YouTube") {
		t.Fatal("MyLive did not display the newly authorized YouTube identity")
	}
}

func TestMyLiveYouTubeAccountChangeInvalidatesPausedPlan(t *testing.T) {
	t.Parallel()
	env := newLiveAccountEnv(t, &stubYTService{})
	a, l := env.a, env.a.ml
	cell := l.cells[0]
	cell.platform, cell.roomID = livepkg.PlatformYouTube, "UC1234567890123456789012"
	cell.paused, cell.hasPlan = true, true
	cell.plan = livepkg.StreamPlan{HlsURL: "https://test.googlevideo.com/old-account.m3u8"}
	cell.activeURL = cell.plan.HlsURL
	oldPlayer := &fakeLiveVideoPlayer{}
	cell.pl.vp = oldPlayer
	a.liveReloadPlatformCells(livepkg.PlatformYouTube)
	if !cell.paused || cell.hasPlan || cell.plan.HlsURL != "" || cell.activeURL != "" || cell.pl.vp != nil || !oldPlayer.isClosed() || cell.loading {
		t.Fatal("account change retained the paused cell's old signed player/plan or resumed playback")
	}
}
