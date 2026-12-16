package app

import (
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/yt"
)

func TestYTAccountPanel(t *testing.T) {
	defer setUILang(langChinese)
	dir := t.TempDir()
	a, tt, _ := ytPlayerHarness(t, filepath.Join(dir, "settings.json"), nil, nil)
	y := a.yt
	svc := &ytTestWebPlayback{stubYTService: y.svc.(*stubYTService)}
	checker := &ytTestSavedPlayback{ytTestWebPlayback: svc, check: func() (yt.Account, yt.PlaybackIdentity, error) {
		return yt.Account{ChannelID: "UCweb"}, yt.PlaybackWeb, nil
	}}
	y.svc = checker
	y.authPollInterval = time.Hour
	tt.SetSize(960, 620)
	draw := func() {
		tt.Frame()
		tt.Frame()
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(tl(label)); err != nil {
			t.Fatal(err)
		}
		draw()
	}
	const remembered = "已在本机记住网页播放选择。登录有效期由 Google 决定。"
	const different = "同步和播放使用的 YouTube 频道不同。"
	for _, lang := range []string{langChinese, langEnglish} {
		setUILang(lang)
		svc.on.Store(true)
		y.accountOpen, y.signedIn, y.account = true, false, yt.Account{}
		y.webAuth = ytWebAuth{}
		y.cfg.ProfileDir = dir
		draw()
		shot(t, tt, "youtube-panel-web-"+lang+".png")
		if !tt.HasText(tl("已启用")) || !tt.HasText(tl("待验证")) || !tt.HasText(tl(remembered)) || tt.HasText(tl("已登录")) || tt.HasText("Premium") {
			t.Fatalf("remembering a choice does not verify a session: %q", tt.Texts())
		}
		click("重新检查")
		waitYTPost(t, a, tt, func() bool { return !y.webAuth.checking })
		if y.webAuth.identity != yt.PlaybackWeb || y.webAuth.account.ChannelID != "UCweb" || y.loginOpen || y.authCancel != nil {
			t.Fatal("checking an existing session must not start a login")
		}
		click("添加账号同步")
		if !y.loginOpen || y.accountOpen || y.webAuth.tab || !svc.WebPlaybackEnabled() {
			t.Fatal("adding sync must open the sync login and retain the web account")
		}
		a.ytCloseLogin()
		y.accountOpen, y.signedIn = true, true
		y.account = yt.Account{Name: "Music Library", Handle: "@sync", ChannelID: "UCsync"}
		y.webAuth.account = yt.Account{Name: "Travel Journal", Handle: "@web", ChannelID: "UCweb"}
		y.webAuth.identity = yt.PlaybackPremium
		draw()
		if tt.HasText(tl(different)) {
			t.Fatal("channel mismatch requires a verified sync channel")
		}
		y.account.ChannelVerified = true
		y.webAuth.account.ChannelID = y.account.ChannelID
		draw()
		if tt.HasText(tl(different)) {
			t.Fatal("different names and handles do not establish a channel mismatch")
		}
		y.webAuth.account.ChannelID = "UCweb"
		draw()
		shot(t, tt, "youtube-panel-premium-"+lang+".png")
		if !tt.HasText("Premium") || !tt.HasText("@sync") || !tt.HasText("@web") || !tt.HasText(tl(different)) {
			t.Fatalf("verified accounts must appear separately: %q", tt.Texts())
		}
		for _, label := range []string{"退出账号同步", "停用网页播放", "切换网页账号", "退出网页登录", "海外代理设置"} {
			rect, found := tt.Find(tl(label))
			if !found || rect.X < 0 || rect.X+rect.W > 960 || rect.Y < 0 || rect.Y+rect.H > 620 {
				t.Fatalf("%s: control %q clipped or missing: %+v", lang, label, rect)
			}
		}
		click("退出网页登录")
		shot(t, tt, "youtube-panel-confirm-"+lang+".png")
		if !y.webAuth.confirmLogout || !tt.HasText(tl("确认退出网页登录")) || !svc.WebPlaybackEnabled() {
			t.Fatal("web sign-out must ask before proceeding")
		}
		click("取消")
		if y.webAuth.confirmLogout || !y.accountOpen || !y.signedIn || !svc.WebPlaybackEnabled() {
			t.Fatal("cancelling sign-out changed an account")
		}

		y.webAuth.needsLogin = true
		draw()
		if !tt.HasText(tl("需重新验证")) || tt.HasText("Premium") || tt.HasText("@web") || tt.HasText(tl(different)) {
			t.Fatalf("expired sign-in should override old evidence: %q", tt.Texts())
		}
		y.webAuth.needsLogin = false
		y.cfg.ProfileDir = ""
		y.webAuth.identity = yt.PlaybackWeb
		y.webAuth.account = yt.Account{ChannelID: "UCtest"}
		draw()
		if !tt.HasText(tl("未确认")) || !tt.HasText("UCtest") || tt.HasText("Premium") || tt.HasText(tl(remembered)) {
			t.Fatalf("web sign-in alone cannot establish membership or persistence: %q", tt.Texts())
		}
		y.webAuth.identity = yt.PlaybackWebUnknown
		draw()
		if tt.HasText("UCtest") || tt.HasText("Premium") {
			t.Fatal("unconfirmed web identity must not retain stale details")
		}
		if !tt.HasText(tl("官网未确认")) || !tt.HasText(tl("去官网确认")) {
			t.Fatal("missing website evidence must be distinguished from a local session error")
		}
		y.webAuth.issue = ytWebNoLocalSession
		draw()
		shot(t, tt, "youtube-panel-unavailable-"+lang+".png")
		if !tt.HasText(tl("未读到会话")) || !tt.HasText(tl("待核实")) || tt.HasText("Premium") {
			t.Fatal("missing local session must not be labeled as signed out or premium")
		}
		y.webAuth.issue = ytWebCheckFailed
		draw()
		if !tt.HasText(tl("检查失败")) || tt.HasText(tl("需重新验证")) {
			t.Fatal("a failed network check must not require another login")
		}
		click("停用网页播放")
		if svc.WebPlaybackEnabled() || !y.signedIn || !tt.HasText(tl("退出网页登录")) || !tt.HasText(tl("打开 YouTube 官网")) {
			t.Fatalf("turning off playback must leave sync and web sign-out available: %q", tt.Texts())
		}
		y.accountOpen = false
		draw()
	}
}

func TestYTAccountPanelSignOutOfSyncOnly(t *testing.T) {
	a, tt, _ := ytPlayerHarness(t, filepath.Join(t.TempDir(), "settings.json"), nil, nil)
	y := a.yt
	svc := &ytTestWebPlayback{stubYTService: y.svc.(*stubYTService)}
	y.svc = svc
	svc.on.Store(true)
	y.webAuth.identity = yt.PlaybackPremium
	y.webAuth.account = yt.Account{Handle: "@web"}
	y.signedIn, y.account = true, yt.Account{Handle: "@sync"}
	svc.mu.Lock()
	svc.hasSession, svc.account = true, y.account
	svc.mu.Unlock()
	a.ytOpenLogin()
	tt.Frame()
	tt.Frame()
	if err := tt.Click(tl("退出账号同步")); err != nil {
		t.Fatal(err)
	}
	waitYTPost(t, a, tt, func() bool { return !y.logoutBusy && !y.signedIn })
	tt.Frame()
	if !y.accountOpen || !svc.WebPlaybackEnabled() || !tt.HasText("Premium") || !tt.HasText("@web") || tt.HasText("@sync") {
		t.Fatalf("signing out of sync should retain the independent web login: %q", tt.Texts())
	}
}
