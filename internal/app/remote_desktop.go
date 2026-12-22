package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/net/idna"

	livepkg "douyin/internal/live"
	"douyin/internal/plugin"
)

// The account window uses a dedicated WebView2 profile. Catalogs, live chat
// and media use the native transport and the existing desktop UI.
// A personal build may supply a default origin. It grants no consent.
var remoteJapan string

type remoteTarget string

const (
	remotePanda   remoteTarget = "PandaLive"
	remoteYouTube remoteTarget = "YouTube"
	remoteTikTok  remoteTarget = "TikTok"
	remoteHanime  remoteTarget = "HAnime1"
)

var remoteTargets = [...]remoteTarget{remotePanda, remoteYouTube, remoteTikTok}

// Machine-local only, including the single origin approved for explicit sync.
type remoteOptions struct {
	TrustedOrigin string `json:"trustedOrigin,omitempty"`
	Origin        string `json:"origin,omitempty"`
	InvalidOrigin bool   `json:"invalidOrigin,omitempty"`
	LocalPanda    bool   `json:"localPanda,omitempty"`
	LocalYouTube  bool   `json:"localYouTube,omitempty"`
	LocalTikTok   bool   `json:"localTikTok,omitempty"`
	HanimeOrigin  string `json:"hanimeOrigin,omitempty"`
	HanimeRemote  bool   `json:"hanimeRemote,omitempty"`
}

func (o *remoteOptions) local(t remoteTarget) *bool {
	switch t {
	case remotePanda:
		return &o.LocalPanda
	case remoteYouTube:
		return &o.LocalYouTube
	case remoteTikTok:
		return &o.LocalTikTok
	}
	return nil
}

func (o remoteOptions) origin() string {
	if o.InvalidOrigin {
		return ""
	}
	if o.Origin == "" {
		return remoteOrigin(remoteJapan)
	}
	return remoteOrigin(o.Origin)
}

func (o remoteOptions) unconfigured() bool {
	return !o.InvalidOrigin && o.Origin == "" && remoteJapan == ""
}

// Accept only the HTTPS origin. Never store embedded passwords, query tokens
// or links to arbitrary resources in settings or use them as navigation roots.
func remoteOrigin(raw string) string {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" ||
		strings.ContainsAny(raw, "?#%\\") || strings.HasSuffix(u.Host, ":") || u.Path != "" && u.Path != "/" {
		return ""
	}
	host := u.Hostname()
	if strings.HasPrefix(u.Host, "[") {
		ip, err := netip.ParseAddr(host)
		if err != nil || !ip.Is6() {
			return ""
		}
		host = "[" + ip.String() + "]"
	} else {
		host, err = idna.Lookup.ToASCII(host)
		if err != nil || host == "" || strings.HasPrefix(host, ".") || strings.Contains(host, "..") {
			return ""
		}
		host = strings.ToLower(host)
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 || strconv.Itoa(int(n)) != port {
			return ""
		}
		if n != 443 {
			host += ":" + port
		}
	}
	return "https://" + host
}

func remoteNavigationAllowed(origin, raw string) bool {
	u, err := url.Parse(raw)
	return origin != "" && err == nil && u.Scheme == "https" && u.User == nil && u.Opaque == "" &&
		remoteOrigin("https://"+u.Host) == origin
}

type remoteDesktop struct {
	confirmOrigin                        string
	accounts                             *remoteAccounts
	native                               nativeRemoteState
	pair                                 remotePairState
	options                              remoteOptions
	draft, status, pandaStatus, ttStatus string
	hanimeDraft, hanimeStatus            string
	win                                  *mygo.Window
	winOrigin                            string
	winTarget                            remoteTarget
	busy                                 bool
	confirm                              remoteTarget // only one platform can await consent
	cancel                               context.CancelFunc
	generation                           uint64
}

func (r *remoteDesktop) close() {
	r.generation++
	r.invalidateAccounts()
	r.pair = remotePairState{}
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
	r.busy, r.confirm = false, ""
	if w := r.win; w != nil {
		r.win, r.winOrigin, r.winTarget = nil, "", ""
		w.Destroy()
	}
}

func (r *remoteDesktop) configure(opts remoteOptions) {
	raw := opts.Origin
	if !opts.unconfigured() && opts.origin() == "" {
		// Don't re-save a malformed URL (it could contain credentials) or
		// silently reroute a custom installation to the default server.
		opts.Origin, opts.InvalidOrigin = "", true
	} else if opts.Origin != "" {
		opts.Origin = opts.origin()
	}
	opts.TrustedOrigin = remoteOrigin(opts.TrustedOrigin)
	if opts.TrustedOrigin != opts.origin() {
		opts.TrustedOrigin = ""
	}
	if opts.origin() != r.options.origin() {
		r.close()
		r.status, r.pandaStatus, r.ttStatus = "", "", ""
	}
	opts.HanimeOrigin = remoteOrigin(opts.HanimeOrigin)
	if opts.HanimeOrigin != r.options.HanimeOrigin && r.win != nil {
		r.close()
	}
	r.options = opts
	r.hanimeDraft = opts.HanimeOrigin
	r.draft = opts.origin()
	if opts.InvalidOrigin {
		r.status = remoteAddressHint(raw)
	}
	r.confirm = ""
}

func (a *app) remoteEnabled(t remoteTarget) bool {
	if t == remoteHanime {
		return a.remote.options.HanimeRemote && a.remote.options.hanimeServer() != ""
	}
	local := a.remote.options.local(t)
	return runtime.GOOS == "windows" && a.win != nil && local != nil && !*local && !a.remote.options.unconfigured()
}

// Menus, shortcuts, split panes and history all enter the same native modes.
func (a *app) openPlatform(target remoteTarget) {
	switch target {
	case remotePanda:
		a.switchMode(modeLive)
		if a.mode == modeLive && a.ml != nil {
			a.liveFilterPlatform(livepkg.PlatformPandaLive)
		}
	case remoteYouTube:
		a.switchMode(modeYouTube)
	case remoteTikTok:
		a.switchMode(modeTikTok)
	}
}

// Only explicit sign-in or account management can open a server window.
func (a *app) openRemoteAccounts() {
	a.openRemotePlatformAccount("")
}

func (a *app) openRemotePlatformAccount(target remoteTarget) {
	origin := a.remote.options.origin()
	if origin == "" || a.win == nil || a.remote.busy {
		return
	}
	a.post(func() {
		if !a.quitting && !a.remote.busy && a.remote.options.origin() == origin {
			a.remote.confirm = ""
			a.remote.invalidateAccounts()
			a.remote.pair = remotePairState{}
			a.showRemoteAccounts(origin, target)
		}
	})
}

// Keep local accounts and playback intact when another platform changes.
func (a *app) refreshRemotePlatforms(old remoteOptions, loginChanged bool) {
	a.configureNativeRemote()
	current := a.remote.options
	if old.HanimeOrigin != current.HanimeOrigin || old.HanimeRemote != current.HanimeRemote {
		a.reloadHanime()
	}
	changed := loginChanged || current.origin() != old.origin()
	if l := a.ml; l != nil && (old.LocalPanda != current.LocalPanda || changed && !current.LocalPanda) {
		a.applyPandaRoute(l, true)
	}
	a.applyRemoteVideoSettings(old.LocalYouTube != current.LocalYouTube || changed && !current.LocalYouTube,
		old.LocalTikTok != current.LocalTikTok || changed && !current.LocalTikTok)
}

func remoteSession(origin string) *mygo.Session {
	id := sha256.Sum256([]byte(origin))
	return mygo.NewSession(fmt.Sprintf("remote-%x", id[:16]))
}

func (a *app) showRemoteAccounts(origin string, target remoteTarget) {
	r := &a.remote
	w := r.win
	// Each window owns its session, navigation policy and close callback.
	if w != nil && !w.IsDestroyed() && (r.winOrigin != origin || (r.winTarget == remoteHanime) != (target == remoteHanime)) {
		r.close()
		w = nil
	}
	if w == nil || w.IsDestroyed() {
		work := mygo.Screen.DisplayMatching(a.win.Bounds()).WorkArea
		width, height := min(1280, work.Width), min(800, work.Height)
		w = mygo.NewWindow(mygo.WindowOptions{
			Title:    rawStr(tl("海雀") + " · " + origin),
			Position: &mygo.Point{X: work.X + (work.Width-width)/2, Y: work.Y + (work.Height-height)/2},
			Width:    width, Height: height, MinWidth: 480, MinHeight: 320,
			BackgroundColor: pal.bgHex,
			Page: mygo.PageOptions{
				Session: remoteSession(origin), Untrusted: true,
				ZoomControl: true, SwipeNavigation: true,
			},
		})
		r.win, r.winOrigin, r.winTarget = w, origin, target
		w.OnClosed(func() {
			if r.win == w {
				r.win, r.winOrigin, r.winTarget = nil, "", ""
				a.post(func() {
					if !a.quitting && target == remoteHanime && r.options.hanimeServer() == origin {
						if client := a.nativeTransport(remoteHanime); client != nil {
							client.Forget()
							a.reloadHanime()
						}
					} else if !a.quitting && r.options.origin() == origin {
						r.pair = remotePairState{}
						r.pandaStatus, r.ttStatus = "", ""
						a.refreshRemotePlatforms(r.options, true)
					}
				})
			}
		})
		p := w.Page()
		p.OnPageTitleUpdated(func(e *mygo.TitleEvent) { e.PreventDefault() })
		p.OnWillNavigate(func(e *mygo.NavigateEvent) {
			if !remoteNavigationAllowed(origin, e.URL) {
				e.PreventDefault()
			}
		})
		p.OnDidFailLoad(func(e *mygo.LoadError) {
			if e == nil || e.Code == 14 || e.Code == -999 {
				return
			}
			a.post(func() {
				if r.win == w {
					a.toast = "远程网页未加载，请在网络与互联中测试连接"
				}
			})
		})
	}
	page := origin + "/#accounts"
	if target == remoteHanime {
		page = origin + "/#settings"
	}
	switch target {
	case remoteTikTok:
		page += "?mode=tiktok"
	case remotePanda:
		page += "?mode=live"
	}
	if err := w.Page().LoadURL(page); err != nil {
		a.toast = "远程网页未加载，请在网络与互联中测试连接"
		return
	}
	if w.IsMinimized() {
		w.Restore()
	}
	w.Show()
	w.Focus()
}

// A server test checks the login gateway's health, not platform playback.
// Use neither proxy settings nor credentials and do not follow redirects.
func remoteClient(transport http.RoundTripper) *http.Client {
	if transport == nil {
		transport = &http.Transport{ForceAttemptHTTP2: true}
	}
	return &http.Client{Transport: transport, Timeout: 20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// Older gateways return plain "ok". Newer ones also report their version.
func remoteServerHealthy(resp *http.Response) bool {
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	const limit = 4096
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(b) > limit {
		return false
	}
	if strings.TrimSpace(string(b)) == "ok" {
		return true
	}
	var health struct {
		OK bool `json:"ok"`
	}
	return json.Unmarshal(b, &health) == nil && health.OK
}

func (a *app) checkRemoteServer() {
	r := &a.remote
	origin := remoteOrigin(r.draft)
	if origin == "" {
		r.status = remoteAddressHint(r.draft)
		return
	}
	if r.busy {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	r.cancel, r.busy, r.confirm = cancel, true, ""
	r.status = "正在检查服务器…"
	gen := r.generation
	go func() {
		defer cancel()
		client := remoteClient(nil)
		defer client.CloseIdleConnections()
		started := time.Now()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/healthz", nil)
		msg := "无法连接服务器，请检查地址和 HTTPS 证书"
		if err == nil {
			if resp, err := client.Do(req); err == nil && remoteServerHealthy(resp) {
				msg = fmt.Sprintf("服务器响应 %d ms", time.Since(started).Milliseconds())
			}
		}
		a.post(func() {
			if r.generation != gen {
				return
			}
			r.cancel, r.busy = nil, false
			r.status = onOff(remoteOrigin(r.draft) == origin, msg, "")
		})
	}()
}

func remoteAddressHint(raw string) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(raw)), "http://") {
		return "当前为非加密 HTTP 连接，请改用 HTTPS 地址后再同步本机登录"
	}
	return "请输入 HTTPS 站点根地址，不含账号、路径、参数或片段"
}

func (a *app) remoteServerCard(s *settingsUI) {
	r, c := &a.remote, s.c
	s.group("远程服务器", func() {
		s.block("服务器地址", "连接检查 · 测试连接 · 服务器登录与授权", func() {
			ui.Row(c).AlignItems(ui.Center).Wrap().Gap(6).Children(func() {
				networkLabel(c, "服务器地址")
				ui.Box(c).Grow(1)
				ready := r.options.origin() != "" && remoteOrigin(r.draft) == r.options.origin()
				if ui.Button(c.Key("remote-login"), tl("服务器登录与授权")).Height(28).Disabled(r.busy || !ready).Clicked() {
					a.openRemoteAccounts()
				}
			})
			ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
				before := r.draft
				in := networkField(c.Key("remote-origin"), &r.draft, "服务器地址输入框", "https://media.example.com").Basis(268).Disabled(r.busy)
				if before != r.draft {
					r.invalidateAccounts()
					r.pair = remotePairState{}
					r.confirm = ""
					r.status = ""
				}
				apply := in.Submitted()
				ui.Row(c).Gap(8).Children(func() {
					if ui.Button(c.Key("remote-test"), tl("测试连接")).Height(34).Tooltip(tl("测试当前输入的地址，不会更改配置")).Disabled(r.busy).Clicked() {
						a.checkRemoteServer()
					}
					if ui.Button(c.Key("remote-apply"), tl("应用")).Height(34).Disabled(r.busy).Clicked() {
						apply = true
					}
				})
				if apply && !r.busy {
					origin := remoteOrigin(r.draft)
					if origin == "" {
						r.status = remoteAddressHint(r.draft)
						return
					}
					cfg := r.options
					if cfg.unconfigured() {
						// Entering the first server address must not silently
						// move existing local playback to a different backend.
						cfg.LocalPanda, cfg.LocalYouTube, cfg.LocalTikTok = true, true, true
					}
					cfg.InvalidOrigin = false
					cfg.Origin = onOff(origin == remoteJapan, "", origin)
					old := r.options
					r.configure(cfg)
					if old != r.options {
						a.refreshRemotePlatforms(old, false)
						a.saveSettings()
					}
					r.status = "已保存服务器地址"
				}
			})
			hint := r.status
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(r.draft)), "http://") {
				hint = remoteAddressHint(r.draft)
			}
			networkHint(c, firstNonEmptyStr(hint, "在客户端直接观看，远程模式与手机网页共用服务器账号"))
		})
		a.remotePairRow(s)
		if r.appliedOrigin() != "" {
			a.remotePandaRow(s)
			a.remoteTikTokRow(s)
		}
	})
}

func (a *app) remoteSettingsBody(s *settingsUI) {
	if runtime.GOOS != "windows" {
		return
	}
	a.remoteServerCard(s)
	r, c := &a.remote, s.c
	s.group("平台播放线路", func() {
		for _, target := range remoteTargets {
			local := r.options.local(target)
			s.block(string(target), "远程服务器 · 本地 · 远程", func() {
				ui.Row(c).AlignItems(ui.Center).Gap(9).Wrap().Children(func() {
					ui.Row(c).AlignItems(ui.Center).Grow(1).Gap(9).Children(func() {
						var logo *ui.Bitmap
						switch target {
						case remotePanda:
							logo = livePlatformLogo(livepkg.PlatformPandaLive)
						case remoteYouTube:
							logo = modeLogo(modeYouTube)
						case remoteTikTok:
							logo = modeLogo(modeTikTok)
						}
						if logo != nil {
							ui.Image(c, logo).Size(20, 20).Fit(ui.Contain)
						}
						networkLabel(c, string(target))
					})
					s.seg("remote-"+string(target), string(target), onOff(*local || r.options.unconfigured(), "本地", "远程"), []string{"本地", "远程"}, func(choice string) {
						if choice == "远程" && r.options.origin() == "" {
							r.status = "请先应用服务器地址"
							a.toast = r.status
							return
						}
						old := r.options
						r.confirm = ""
						*local = choice == "本地"
						a.refreshRemotePlatforms(old, false)
						a.saveSettings()
					})
				})
			})
		}
		if _, ok := a.lookupPluginManifest(plugin.HanimeID); ok {
			a.hanimeRouteSettings(s)
		}
	})
}
