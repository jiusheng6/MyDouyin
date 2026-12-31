package app

import (
	"context"
	"errors"
	"log"
	"net/url"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	livepkg "douyin/internal/live"
	"douyin/internal/yt"
)

// The TV authorization controls subscriptions and interactions. Web playback
// is a separate, explicit choice, verified by the playback service itself.
type ytWebPlaybackService interface {
	EnableWebPlayback(context.Context) (yt.Account, error)
	DisableWebPlayback() error
	WebPlaybackEnabled() bool
}

type ytWebSessionChecker interface {
	CheckWebPlayback(context.Context) (yt.Account, yt.PlaybackIdentity, error)
}

type ytWebCheckIssue uint8

const (
	ytWebCheckOK ytWebCheckIssue = iota
	ytWebNoLocalSession
	ytWebCheckFailed
)

type ytWebAuth struct {
	tab           bool
	account       yt.Account // only the account reported by this run's web verification
	flow          *ytWebVerification
	identity      yt.PlaybackIdentity
	needsLogin    bool
	confirmLogout bool
	checkGen      uint64
	checking      bool
	issue         ytWebCheckIssue
}

type ytWebVerification struct {
	session   *mygo.Session
	review    bool
	cancel    context.CancelFunc
	errMsg    string
	loading   bool
	started   time.Time
	atYouTube bool
}

func (y *ytApp) webPlaybackEnabled() bool {
	svc, ok := y.svc.(ytWebPlaybackService)
	return ok && svc.WebPlaybackEnabled()
}

func (y *ytApp) accountName() string {
	if y.signedIn {
		return ytFirstNonEmpty(y.account.Name, y.account.Handle, "YouTube 账号")
	}
	return ytFirstNonEmpty(y.webAuth.account.Name, y.webAuth.account.Handle, "网页播放")
}

func (y *ytApp) setWebIdentity(id yt.PlaybackIdentity, expired bool) {
	y.webAuth.checkGen++
	y.webAuth.checking = false
	y.webAuth.issue = ytWebCheckOK
	y.webAuth.identity, y.webAuth.needsLogin = id, expired
	if expired || id == yt.PlaybackGuest {
		y.webAuth.account = yt.Account{}
	}
}

// A watch page can omit session details that the account page supplied.
// Keep the account result separate from this video's playback statistics.
func (y *ytApp) noteWebPlayback(ws *yt.WatchSession) {
	if ws.Identity == yt.PlaybackGuest || !y.webPlaybackEnabled() {
		return
	}
	if ws.Identity == yt.PlaybackWebUnknown {
		if y.webAuth.identity == yt.PlaybackGuest && !y.webAuth.checking {
			y.setWebIdentity(yt.PlaybackWebUnknown, false)
		}
		return
	}
	y.setWebIdentity(ws.Identity, false)
	if ws.WebChannelID != "" && y.webAuth.account.ChannelID != ws.WebChannelID {
		y.webAuth.account = yt.Account{ChannelID: ws.WebChannelID}
	}
}

// Only inspect an explicitly enabled session. A transient network failure
// must not sign anyone out or replace newer evidence from a playing video.
func (a *app) ytCheckSavedWebSession(y *ytApp) {
	svc, ok := y.svc.(ytWebSessionChecker)
	if !ok || y.webAuth.checking || y.logoutBusy || !y.webPlaybackEnabled() {
		return
	}
	y.webAuth.checking = true
	y.webAuth.checkGen++
	gen := y.webAuth.checkGen
	upstream := a.hostApp().overseas.upstream
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		acc, identity, err := svc.CheckWebPlayback(ctx)
		a.post(func() {
			if a.yt != y || gen != y.webAuth.checkGen {
				return
			}
			y.webAuth.checking = false
			if y.logoutBusy || !y.webPlaybackEnabled() || upstream != a.hostApp().overseas.upstream {
				return
			}
			switch {
			case errors.Is(err, context.Canceled):
				return
			case errors.Is(err, yt.ErrWebSessionUnavailable):
				y.setWebIdentity(yt.PlaybackWebUnknown, false)
				y.webAuth.issue = ytWebNoLocalSession
				log.Print("youtube: web check result=local-session-unavailable")
			case errors.Is(err, yt.ErrWebSignIn):
				y.setWebIdentity(yt.PlaybackWebUnknown, true)
				log.Print("youtube: web check result=verification-required")
			case err == nil:
				log.Printf("youtube: web check result=%s", identity)
				y.setWebIdentity(identity, false)
				y.webAuth.account = acc
			default:
				log.Print("youtube: web check result=request-failed")
				y.webAuth.issue = ytWebCheckFailed
				if y.accountOpen {
					a.toast = "暂时无法检查网页登录，已保留原设置"
				}
			}
		})
	}()
}

func (a *app) ytWebAccountControls(c *ui.Context, y *ytApp) {
	on := y.webPlaybackEnabled()
	ui.Column(c.Key("yt-web-account")).FillWidth().Padding(13, 14).Radius(12).Gap(9).
		AlignItems(ui.Stretch).Background(pal.hover).Border(1, pal.hairline).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(7).Children(func() {
			ui.Icon(c, iconGlobe).Size(15, 15).TextColor(onOff(on, pal.accent, pal.muted))
			ui.Text(c, tl("网页播放")).FontSize(14).FontWeight(boldWeight(600)).TextColor(pal.strong).Grow(1)
			ui.Text(c, tl(onOff(on, "已启用", "未启用"))).FontSize(12).FontWeight(500).TextColor(onOff(on, pal.accent, pal.muted))
		})
		if on {
			if name := ytFirstNonEmpty(y.webAuth.account.Handle, y.webAuth.account.Name, y.webAuth.account.ChannelID); name != "" {
				ui.Text(c, rawStr(name)).FontSize(13).FontWeight(boldWeight(600)).TextColor(pal.text).SingleLine()
			}
		}
		ui.Text(c, tl("使用在 YouTube 官网确认的账号播放。推荐、订阅和互动由账号同步管理。")).
			FontSize(12.5).TextColor(pal.muted)
		if on {
			ui.Text(c, tl("切换会先停用网页播放。停用不会退出 Google 账号。")).FontSize(12).TextColor(pal.muted)
		}
		ui.Row(c).Gap(8).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			if !on && ui.Button(c.Key("yt-web-signout"), tl("退出网页登录")).Disabled(y.logoutBusy).Clicked() {
				a.ytCloseLogin()
				y.accountOpen, y.webAuth.confirmLogout = true, true
			}
			if on && ui.Button(c.Key("yt-web-off"), tl("停用网页播放")).Disabled(y.logoutBusy).Clicked() {
				if a.ytDisableWebPlayback(y) {
					a.toast = "已停用网页播放"
					a.ytReloadIdentity(y)
				}
			}
			if ui.Button(c.Key("yt-web-open"), tl(onOff(on, "切换网页账号", "打开 YouTube 官网"))).Disabled(y.logoutBusy).Clicked() {
				a.ytOpenVerify(nil)
			}
		})
	})
}

// Invalidate prefetched watch responses and reopen the current video at
// the same position. The last stream and its fallback may belong to the
// previous playback identity.
func (a *app) ytReloadIdentity(y *ytApp) {
	y.prefetch.close()
	// A prewarmed page can still hold the previous session's player state.
	if a.ytWeb.v != nil {
		a.ytWeb.destroy()
	}
	if yp := y.player; yp != nil && a.ytPlaying() {
		at := yp.at()
		yp.session, yp.stream = nil, extStream{}
		a.ytLoadWatchAndPlay(yp, at)
	}
}

func (a *app) ytDisableWebPlayback(y *ytApp) bool {
	y.setWebIdentity(yt.PlaybackGuest, false)
	y.webAuth.confirmLogout = false
	if svc, ok := y.svc.(ytWebPlaybackService); ok && svc.DisableWebPlayback() != nil {
		a.toast = "未能保存网页播放设置，请重试"
		return false
	}
	return true
}

func (a *app) ytTVIdentityChanged(y *ytApp, signedIn bool, account yt.Account) {
	a.ytCloseVerify()
	a.ytDisableWebPlayback(y)
	a.ytApplySyncAccount(y, signedIn, account)
}

func (a *app) ytApplySyncAccount(y *ytApp, signedIn bool, account yt.Account) {
	y.accountGen++
	y.signedIn, y.account = signedIn, account
	y.webAuth.confirmLogout = false
	y.subs.reset()
	y.subsFilter = ytSubsFilter{}
	if y.homeLive != nil {
		y.homeLive.reset()
	}
	y.homeLiveTried = false
	y.homeFillPages, y.homeLiveFillPages = 0, 0
	y.playlists = ytPlaylistsState{gen: y.playlists.gen + 1}
	y.mineTab = 0
	for _, list := range y.mineLists {
		list.reset()
	}
	a.liveReloadPlatformCells(livepkg.PlatformYouTube)
	a.ytReloadIdentity(y)
}

// Only the explicit website sign-out clears the local YouTube site data.
// Google on other sites and the independent subscription login stay intact.
func (a *app) ytLogoutWeb() {
	y := a.yt
	if y == nil || y.logoutBusy || y.verify != nil {
		return
	}
	y.logoutBusy = true
	y.webAuth.confirmLogout = false
	y.prefetch.close()
	disabled := a.ytDisableWebPlayback(y)
	proxy := a.hostApp().overseas.session
	forgot := a.forgetYTWebSession()
	go func() {
		var proxyErr error
		if proxy != nil {
			proxyErr = clearWebCookies(proxy, "youtube.com")
		}
		defaultErr := clearWebCookies(mygo.DefaultSession(), "youtube.com")
		a.post(func() {
			if a.yt != y {
				return
			}
			y.logoutBusy = false
			if !disabled || errors.Join(forgot, defaultErr, proxyErr) != nil {
				a.toast = "本机 YouTube 网页登录未完全清除，请重试"
			} else {
				a.toast = "已清除本机 YouTube 网页登录"
				y.accountOpen = y.signedIn
			}
			a.ytReloadIdentity(y)
		})
	}()
}

const ytAccountPage = "https://www.youtube.com/account"

func ytLoginURL() string {
	return "https://accounts.google.com/ServiceLogin?service=youtube&hl=" + onOff(uiEnglish.Load(), "en", "zh-CN") + "&continue=" + url.QueryEscape(ytAccountPage)
}

func ytVerifyOptions(page mygo.PageOptions) mygo.WebViewOptions {
	page.Untrusted, page.ZoomControl = true, true
	// An empty URL defers the first navigation until the handlers are ready.
	return mygo.WebViewOptions{Page: page}
}

// Only the login flow may cross origins. Keep MyGo's untrusted-page
// isolation and never accept account confirmation on an intermediate host.
func ytLoginHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" {
		return ""
	}
	host := strings.ToLower(u.Host)
	switch host {
	case "accounts.google.com", "accounts.youtube.com", "consent.google.com", "consent.youtube.com",
		"myaccount.google.com", "youtube.com", "www.youtube.com":
		return host
	}
	return ""
}

const ytLoginTimeout = 20 * time.Second

func (f *ytWebVerification) beginLoad() {
	if !f.loading {
		f.started = time.Time{}
	}
	f.loading, f.atYouTube, f.errMsg = true, false, ""
}

func (f *ytWebVerification) loadFailed(msg string) {
	f.loading, f.atYouTube, f.errMsg = false, false, msg
}

func (f *ytWebVerification) loadFinished(at string) {
	host := ytLoginHost(at)
	if host == "" {
		return
	}
	f.loading, f.atYouTube, f.errMsg = false, host == "www.youtube.com", ""
}

// A cancelled redirect and a failed WebView2 startup can both be silent.
// Stop the loading indicator, but allow a late successful load to recover.
func (f *ytWebVerification) remaining(now time.Time) time.Duration {
	if !f.loading {
		return 0
	}
	if f.started.IsZero() {
		f.started = now
	}
	left := ytLoginTimeout - now.Sub(f.started)
	if left <= 0 {
		f.loadFailed("登录页加载超时，请重新加载或检查海外代理设置")
		log.Print("youtube: sign-in page load timed out")
		return 0
	}
	return left
}

func (a *app) ytLoadVerifyPage(y *ytApp, view *mygo.WebView, flow *ytWebVerification) {
	p := view.Page()
	post := func(fn func()) {
		a.post(func() {
			if a.yt == y && y.verify == view && y.webAuth.flow == flow && flow.cancel == nil {
				fn()
			}
		})
	}
	// The first Google response redirects before an origin is committed.
	// Without this callback MyGo cancels that redirect on Windows.
	p.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if ytLoginHost(e.URL) == "" {
			e.PreventDefault()
			post(func() {
				log.Print("youtube: blocked sign-in navigation outside allowed origins")
				flow.loadFailed("已拦截非登录页面，请重新加载 YouTube 官网")
			})
			return
		}
		post(flow.beginLoad)
	})
	p.OnDidFinishLoad(func() {
		post(func() {
			if !p.IsLoading() {
				flow.loadFinished(p.URL())
			}
		})
	})
	p.OnDidFailLoad(func(e *mygo.LoadError) {
		if e == nil || e.Code == -999 || e.Code == 14 {
			return
		}
		code := e.Code
		post(func() {
			log.Printf("youtube: sign-in page load failed, code=%d", code)
			flow.loadFailed("无法加载登录页，请检查网络或海外代理设置")
		})
	})
	p.OnRenderProcessGone(func(string) {
		post(func() {
			log.Print("youtube: sign-in page renderer stopped")
			flow.loadFailed("网页进程已停止，请重新加载")
		})
	})
	flow.beginLoad()
	if err := p.LoadURL(flow.startURL()); err != nil {
		flow.loadFailed("无法加载登录页，请检查网络或海外代理设置")
	}
}

func (f *ytWebVerification) startURL() string {
	if f.review {
		return ytAccountPage
	}
	return ytLoginURL()
}

// ytOpenVerify serves the account manager as well as a refused watch page.
// Opening the site never grants playback access, even if Google remembers a login.
func (a *app) ytOpenVerify(yp *ytPlayer) {
	if a.nativeTransport(remoteYouTube) != nil {
		a.openSettings(settingsNetwork)
		return
	}
	y := a.yt
	if y == nil || y.logoutBusy || y.verify != nil || a.win == nil || yp != nil && y.player != nil && y.player != yp {
		return
	}
	a.ytCreateVerifyView(y)
}

func (a *app) ytCreateVerifyView(y *ytApp) {
	page, err := a.ytLoginPageOptions()
	if err != nil {
		a.toast = "无法打开 YouTube 官网，请检查网络或代理后重试"
		return
	}
	view, err := newWebView(a.win, ytVerifyOptions(ytVerifyPageOptions(page, runtime.GOOS)))
	if err != nil {
		a.toast = "无法打开 YouTube 官网，请检查网络或代理后重试"
		return
	}
	review := y.webAuth.flow != nil && y.webAuth.flow.review
	if y.webPlaybackEnabled() {
		review = true
		if !a.ytDisableWebPlayback(y) {
			view.Destroy()
			return
		}
		a.ytReloadIdentity(y)
	}
	view.Page().SetAudioMuted(true)
	y.cancelDeviceLogin()
	y.loginOpen, y.accountOpen = true, false // Escape closes this page before popping the underlying video.
	previous := y.verify
	y.webAuth.flow = &ytWebVerification{session: page.Session, review: review}
	y.verify = view
	if previous != nil {
		previous.Destroy()
	}
	a.ytLoadVerifyPage(y, view, y.webAuth.flow)
}

func (a *app) ytCloseVerify() {
	y := a.yt
	if y == nil || y.verify == nil && y.webAuth.flow == nil {
		return
	}
	if flow := y.webAuth.flow; flow != nil && flow.cancel != nil {
		flow.cancel()
		// Cancellation can race the service having committed just before
		// the UI receives its result. Revoke that grant too.
		a.ytDisableWebPlayback(y)
	}
	y.webAuth.flow = nil
	if y.verify != nil {
		y.verify.Destroy()
		y.verify = nil
	}
	y.loginOpen = false
}

func (a *app) ytConfirmWebPlayback(y *ytApp, at string) {
	flow := y.webAuth.flow
	if a.yt != y || y.logoutBusy || flow == nil || flow.cancel != nil {
		return
	}
	if ytLoginHost(at) != "www.youtube.com" {
		flow.errMsg = "请在 Google 登录后返回 YouTube 官网，再确认网页账号"
		return
	}
	svc, ok := y.svc.(ytWebPlaybackService)
	if !ok {
		flow.errMsg = "当前服务不支持网页播放"
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	flow.cancel, flow.errMsg = cancel, ""
	go func() {
		defer cancel()
		account, err := svc.EnableWebPlayback(ctx)
		a.post(func() {
			if a.yt != y || y.webAuth.flow != flow || y.logoutBusy {
				return
			}
			flow.cancel = nil
			if err != nil || !svc.WebPlaybackEnabled() {
				switch {
				case errors.Is(err, yt.ErrNeedLogin):
					flow.errMsg = "请先在 YouTube 官网完成登录，再确认账号"
				case errors.Is(err, context.DeadlineExceeded):
					flow.errMsg = "验证超时，请检查网络后重试"
				case errors.Is(err, yt.ErrWebSignIn):
					flow.errMsg = yt.ErrWebSignIn.Error()
				default:
					flow.errMsg = "无法确认 YouTube 网页账号，请检查登录状态和网络后重试"
				}
				return
			}
			// Preserve the existing local WebView handoff when the overseas
			// proxy is on, only after the user approves the verified account.
			a.toast = "已启用网页播放"
			if a.rememberYTWebSession(flow.session) != nil {
				a.toast = "已启用网页播放，下次启动可能需要重新验证"
			}
			y.setWebIdentity(yt.PlaybackWeb, false)
			y.webAuth.account = account
			a.ytCloseVerify()
			a.ytReloadIdentity(y)
		})
	}()
}

func (a *app) ytVerifyDialog(c *ui.Context) {
	y := a.yt
	if (a.mode != modeYouTube && a.mode != modeLive) || y == nil || y.verify == nil || y.webAuth.flow == nil {
		return
	}
	flow := y.webAuth.flow
	if wait := flow.remaining(c.Now()); wait > 0 {
		c.After(wait)
	}
	open := true
	var reload, proxy bool
	ui.DialogBase(c.Key("yt-verify-dlg"), &open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.55))
		w, h := c.Size()
		panel.Width(min(920, w-48)).Height(min(760, h-48)).Radius(16).Clip().AlignItems(ui.Stretch).
			Background(pal.popover).Border(1, pal.popoverBd).
			Shadow(0, 10, 30, -6, pal.cardShadow).Label(tl("登录 YouTube 完成验证"))
		ui.Row(c).Padding(12, 16).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, tl("确认 YouTube 网页账号")).FontSize(14).FontWeight(boldWeight(600)).TextColor(pal.strong)
				switch {
				case flow.errMsg != "":
					ui.Text(c, tl(flow.errMsg)).FontSize(12).TextColor(pal.accent).MaxLines(3)
				case flow.loading:
					ui.Text(c, tl("正在加载登录页…")).FontSize(12).TextColor(pal.muted)
				case !flow.atYouTube:
					ui.Text(c, tl("请在 Google 官网登录，返回 YouTube 后再确认账号。")).FontSize(12).TextColor(pal.muted)
				default:
					ui.Text(c, tl("请在官网核对账号和会员资格。确认后会记住播放选择，账号同步保持不变。")).FontSize(12).TextColor(pal.muted)
				}
			})
			if flow.errMsg != "" && !flow.atYouTube {
				proxy = ui.Button(c.Key("yt-web-network"), tl("海外代理设置")).Clicked()
			}
			reload = ui.Button(c.Key("yt-web-reload"), tl("重新加载")).Disabled(flow.cancel != nil).Clicked()
			if ui.Button(c.Key("yt-web-confirm"), tl(onOff(flow.cancel != nil, "正在验证…", "使用此网页账号"))).Disabled(flow.cancel != nil || !flow.atYouTube).Clicked() {
				a.ytConfirmWebPlayback(y, y.verify.Page().URL())
			}
			if ui.Button(c.Key("yt-verify-close"), tl("取消")).Clicked() {
				open = false
			}
		})
		if flow.cancel == nil {
			ui.WebView(c.Key("yt-web-login-view"), y.verify).FillWidth().Grow(1)
		} else {
			ui.Column(c).Grow(1).Center().Children(func() {
				ui.Text(c, tl("正在验证…")).FontSize(13).TextColor(pal.muted)
			})
		}
	})
	if !open || proxy {
		a.ytCloseVerify()
		if proxy {
			a.openSettings(settingsNetwork)
		}
	} else if reload && flow.cancel == nil {
		// Recreate a failed renderer after this frame has released the view.
		a.post(func() {
			if a.yt == y && y.webAuth.flow == flow && flow.cancel == nil {
				a.ytCreateVerifyView(y)
			}
		})
	}
}
