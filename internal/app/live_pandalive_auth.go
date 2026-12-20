package app

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	livepkg "douyin/internal/live"
	"douyin/internal/netproxy"
)

const (
	pandaLiveHome       = "https://www.pandalive.co.kr/"
	pandaLiveAccountURL = "https://api.pandalive.co.kr/v1/member/login_info"
)

// Use a new private browser store for each attempt. In particular, don't reuse
// the named overseas session (TikTok and YouTube), even when using its proxy.
func pandaLoginWebOptions(proxyURL string) (mygo.WebViewOptions, *webProxy, error) {
	var opts mygo.WebViewOptions
	var bridge *webProxy
	upstream, err := netproxy.Parse(proxyURL)
	if err != nil {
		return opts, nil, err
	}
	sessionOpts := mygo.SessionOptions{Ephemeral: true}
	if upstream != nil {
		bridge, err = newWebProxy(upstream)
		if err != nil {
			return opts, nil, err
		}
		sessionOpts.Proxy = &mygo.SessionProxyConfig{HTTPProxy: bridge.endpoint}
	}
	session, err := mygo.NewSessionWithOptions(sessionOpts)
	if err != nil {
		if bridge != nil {
			bridge.close()
		}
		return opts, nil, err
	}
	opts.URL = pandaLiveHome
	opts.Page = mygo.PageOptions{Session: session, Untrusted: true, ZoomControl: true}
	return opts, bridge, nil
}

func (a *app) liveStartPandaLogin() {
	l := a.ml
	if l.pandaLogin.restoring {
		return
	}
	l.pandaLogin.retry = false
	a.liveDestroyAuthWebView()
	l.auth.errMsg = "无法打开 PandaLive 官网，请检查网络或代理设置后重试"
	if a.win == nil || l.service() == nil {
		return
	}
	opts, bridge, err := pandaLoginWebOptions(a.proxyURL)
	if err != nil {
		return
	}
	view, err := a.win.NewWebView(opts)
	if err != nil {
		if bridge != nil {
			bridge.close()
		}
		return
	}
	view.Page().SetAudioMuted(true)
	l.auth.wv, l.auth.wvPlatform = view, livepkg.PlatformPandaLive
	l.auth.pandaSession, l.auth.pandaBridge = opts.Page.Session, bridge
	l.auth.showFullWeb, l.auth.errMsg = true, ""
	view.Page().OnDidFailLoad(func(e *mygo.LoadError) {
		if e == nil || e.Code == -999 || e.URL == "about:blank" {
			return
		}
		a.post(func() {
			if a.ml == l && l.auth.wv == view {
				l.auth.errMsg = "无法打开 PandaLive 官网，请检查网络或代理设置后重试"
			}
		})
	})
}

// The browser filters by the API's HTTPS URL, including path and secure
// attributes. Never widen a host-only www cookie to cover the API host.
func pandaAPICookies(list []mygo.Cookie, now time.Time) []*http.Cookie {
	var out []*http.Cookie
	for _, c := range list {
		switch strings.ToLower(c.Domain) {
		case ".pandalive.co.kr", "api.pandalive.co.kr":
		default:
			continue
		}
		if c.Value == "" || !c.Expires.IsZero() && !now.Before(c.Expires) {
			continue
		}
		ck := &http.Cookie{Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path, Expires: c.Expires, Secure: c.Secure, HttpOnly: c.HTTPOnly}
		if ck.Valid() == nil {
			out = append(out, ck)
		}
	}
	return out
}

// Read the private store only after the user clicks 已登录. Closing the
// dialog or switching platforms cancels both verification and its UI update.
func (a *app) liveVerifyPandaLogin(l *liveApp, read func(mygo.CookieFilter) ([]mygo.Cookie, error)) {
	svc := l.service()
	if svc == nil || !l.auth.open || l.auth.platform != livepkg.PlatformPandaLive || l.auth.pandaCancel != nil ||
		l.auth.pandaSession == nil || !l.auth.pandaSession.IsEphemeral() {
		return
	}
	gen := l.auth.pollGen
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	l.auth.pandaCancel, l.auth.errMsg = cancel, ""
	go func() {
		defer cancel()
		list, err := read(mygo.CookieFilter{URL: pandaLiveAccountURL, Domain: "pandalive.co.kr"})
		var account string
		var cookies []*http.Cookie
		if err == nil && ctx.Err() == nil {
			if cookies = pandaAPICookies(list, time.Now()); len(cookies) != 0 {
				account, err = svc.SignInPandaLive(ctx, cookies)
			}
		}
		a.post(func() {
			if a.ml != l || l.auth.pollGen != gen {
				return
			}
			l.auth.pandaCancel = nil
			if err != nil || account == "" {
				l.auth.errMsg = "尚未确认登录，请完成官网登录后重试"
				return
			}
			a.liveDestroyAuthWebView()
			a.toast = "PandaLive 已登录"
			a.liveRememberPandaLogin(l, cookies)
			a.liveRefreshPandaRooms()
			a.liveSignedIn(livepkg.PlatformPandaLive)
		})
	}()
}

func (l *liveApp) pandaVerificationHint() string {
	if l.pandaRemote.enabled {
		return tl("请在 PandaLive 官网完成年龄验证，并在服务器重新授权")
	}
	if !l.pandaSignedIn {
		return tl("请从右上角「直播账号」登录 PandaLive，并在官网完成年龄验证")
	}
	return tl("请在 PandaLive 官网完成年龄验证，再从右上角账号菜单重新登录")
}

func (a *app) liveRefreshPandaRooms() {
	l := a.ml
	// Suspended and recently closed tabs can be restored after a route
	// switch. Discard the old account's access before any tab can resume.
	for _, tabs := range [][]*browserTab{a.browser.tabs, a.browser.closed} {
		for _, tab := range tabs {
			if tab == nil || tab.ml == nil || tab.ml == l || tab.ml.pandaSession != l.pandaSession {
				continue
			}
			other := tab.ml
			other.invalidatePandaAccount()
			other.closePandaProfile()
			if other.platformFilter == livepkg.PlatformPandaLive || other.platformFilter == "" && other.discoverOpen {
				other.leaveDiscover()
			}
			for _, cell := range other.cells {
				if cell != nil && cell.platform == livepkg.PlatformPandaLive {
					cell.clearRoom()
				}
			}
			other.initialLoaded = false
		}
	}
	l.invalidatePandaAccount()
	l.pandaSignedIn = a.livePlatformLoggedIn(l, livepkg.PlatformPandaLive)
	l.pandaSessionVerified = l.pandaVerified()
	l.pandaAdultOnly = l.pandaSessionVerified
	a.liveReloadPlatformCells(livepkg.PlatformPandaLive)
	a.liveRefreshStatuses()
	if a.livePandaAccountChanged(l) {
		return
	}
	if l.platformFilter == livepkg.PlatformPandaLive && (l.discoverOpen || l.pandaAdultOnly) {
		a.liveLoadDiscover("", 1)
	} else if l.discoverOpen && l.platformFilter == "" {
		a.liveRunSearch(l.discoverKeyword)
	}
}

func (l *liveApp) invalidatePandaAccount() {
	l.bookmarks.reset()
	l.pandaBalance.reset()
	l.confirmKey = ""
	l.pandaSignedIn, l.pandaSessionVerified, l.pandaAdultOnly = false, false, false
	if l.checkCancel != nil {
		l.checkCancel()
		l.checkCancel = nil
	}
	l.checkGen++
	l.checking = false
	l.account.channels = slices.DeleteFunc(l.account.channels, func(ch livepkg.Channel) bool { return ch.Platform == livepkg.PlatformPandaLive })
	l.account.results = slices.DeleteFunc(l.account.results, func(f livepkg.AccountFollows) bool { return f.Platform == livepkg.PlatformPandaLive })
	for key, st := range l.statuses {
		if st.Platform == livepkg.PlatformPandaLive {
			delete(l.statuses, key)
		}
	}
}

func (a *app) livePandaLoginPane(c *ui.Context, l *liveApp) {
	if l.pandaLogin.restoring || l.pandaLogin.retry {
		a.livePandaRestorePane(c, l)
		return
	}
	s := l.auth.pandaSession
	if s == nil || !s.IsEphemeral() || l.auth.wv == nil {
		ui.Column(c).Fill().Center().Gap(12).Padding(20).Children(func() {
			livePlatformBadge(c, livepkg.PlatformPandaLive, 48)
			if l.auth.errMsg != "" {
				ui.Text(c, tl(l.auth.errMsg)).FontSize(12).TextColor(pal.muted).TextAlign(ui.Center)
			}
			if ui.Button(c.Key("panda-open-login"), tl("打开 PandaLive 官网")).Clicked() {
				a.liveStartPandaLogin()
			}
		})
		return
	}
	busy := l.auth.pandaCancel != nil
	ui.Row(c.Key("panda-web-bar")).Padding(8, 12).Gap(8).AlignItems(ui.Center).Background(pal.raised).Children(func() {
		msg := firstNonEmptyStr(l.auth.errMsg, "请在官网点击「로그인」登录，完成后点右侧「已登录」")
		ui.Text(c, tl(msg)).FontSize(12).TextColor(onOff(l.auth.errMsg == "", pal.muted, pal.accent)).Grow(1).Shrink(1).MinWidth(0).MaxLines(2)
		if l.pandaLogin.path != "" {
			ui.Checkbox(c.Key("panda-remember"), &l.pandaLogin.remember, tl("在本机记住登录")).Disabled(busy)
		}
		if iconButton(c.Key("panda-reload-login"), iconRefresh, 13, pal.muted, "刷新网页").Disabled(busy).Clicked() {
			l.auth.errMsg = ""
			_ = l.auth.wv.Page().LoadURL(pandaLiveHome)
		}
		if ui.Button(c.Key("panda-confirm-login"), tl(onOff(busy, "正在验证…", "已登录"))).Disabled(busy).Clicked() {
			a.liveVerifyPandaLogin(l, s.Cookies.List)
		}
	})
	ui.WebView(c.Key("panda-login-web"), l.auth.wv).Grow(1)
}
