package app

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	livepkg "douyin/internal/live"
)

// The account window uses a dedicated WebView2 profile. Catalogs, live chat
// and media use the native transport and the existing desktop UI.
// A personal Windows build can pin a trusted HTTPS origin at build time.
// An address entered in settings can route traffic but cannot receive a
// copy of the desktop's saved PandaLive sign-in.
var remoteJapan string

type remoteTarget string

const (
	remotePanda   remoteTarget = "PandaLive"
	remoteYouTube remoteTarget = "YouTube"
	remoteTikTok  remoteTarget = "TikTok"
)

var remoteTargets = [...]remoteTarget{remotePanda, remoteYouTube, remoteTikTok}

// Only routing preferences are serialised. Unconfigured builds start locally.
type remoteOptions struct {
	Origin        string `json:"origin,omitempty"`
	InvalidOrigin bool   `json:"invalidOrigin,omitempty"`
	LocalPanda    bool   `json:"localPanda,omitempty"`
	LocalYouTube  bool   `json:"localYouTube,omitempty"`
	LocalTikTok   bool   `json:"localTikTok,omitempty"`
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
		return remoteJapan
	}
	return remoteOrigin(o.Origin)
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
	host := strings.ToLower(u.Host)
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 || strconv.Itoa(int(n)) != port {
			return ""
		}
		if n == 443 {
			host = strings.TrimSuffix(host, ":443")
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
	native                     nativeRemoteState
	pair                       remotePairState
	options                    remoteOptions
	draft, status, pandaStatus string
	win                        *mygo.Window
	busy, confirm              bool
	cancel                     context.CancelFunc
	generation                 uint64
}

func (r *remoteDesktop) close() {
	r.generation++
	r.pair = remotePairState{}
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
	r.busy, r.confirm = false, false
	if w := r.win; w != nil {
		r.win = nil
		w.Destroy()
	}
}

func (r *remoteDesktop) configure(opts remoteOptions) {
	if opts.Origin == "" && !opts.InvalidOrigin && remoteJapan == "" {
		opts.LocalPanda, opts.LocalYouTube, opts.LocalTikTok = true, true, true
	} else if opts.origin() == "" {
		// Don't re-save a malformed URL (it could contain credentials) or
		// silently reroute a custom installation to the default server.
		opts.Origin, opts.InvalidOrigin = "", true
	} else if opts.Origin != "" {
		opts.Origin = opts.origin()
	}
	if opts.origin() != r.options.origin() {
		r.close()
		r.status, r.pandaStatus = "", ""
	}
	r.options = opts
	r.draft = opts.origin()
	if opts.InvalidOrigin {
		r.status = "请输入 HTTPS 站点根地址，不含账号、路径、参数或片段"
	}
	r.confirm = false
}

func (a *app) remoteEnabled(t remoteTarget) bool {
	local := a.remote.options.local(t)
	return runtime.GOOS == "windows" && a.win != nil && local != nil && !*local &&
		(a.remote.options.InvalidOrigin || a.remote.options.Origin != "" || remoteJapan != "")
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
	origin := a.remote.options.origin()
	if origin == "" || a.win == nil || a.remote.busy {
		return
	}
	a.post(func() {
		if !a.quitting && !a.remote.busy && a.remote.options.origin() == origin {
			a.remote.pair = remotePairState{}
			a.showRemoteAccounts(origin)
		}
	})
}

// Keep local accounts and playback intact when another platform changes.
func (a *app) refreshRemotePlatforms(old remoteOptions, loginChanged bool) {
	a.configureNativeRemote()
	current := a.remote.options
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

func (a *app) showRemoteAccounts(origin string) {
	r := &a.remote
	w := r.win
	if w == nil || w.IsDestroyed() {
		work := mygo.Screen.DisplayMatching(a.win.Bounds()).WorkArea
		width, height := min(1280, work.Width), min(800, work.Height)
		w = mygo.NewWindow(mygo.WindowOptions{
			Title:    rawStr("MyDouyin · " + origin),
			Position: &mygo.Point{X: work.X + (work.Width-width)/2, Y: work.Y + (work.Height-height)/2},
			Width:    width, Height: height, MinWidth: 480, MinHeight: 320,
			BackgroundColor: pal.bgHex,
			Page: mygo.PageOptions{
				Session: remoteSession(origin), Untrusted: true,
				ZoomControl: true, SwipeNavigation: true,
			},
		})
		r.win = w
		w.OnClosed(func() {
			if r.win == w {
				r.win = nil
				a.post(func() {
					if !a.quitting && r.options.origin() == origin {
						r.pair = remotePairState{}
						r.pandaStatus = ""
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
	if err := w.Page().LoadURL(origin + "/#accounts"); err != nil {
		a.toast = "远程网页未加载，请在网络与互联中测试连接"
		return
	}
	if w.IsMinimized() {
		w.Restore()
	}
	w.Show()
	w.Focus()
}

func (a *app) remoteShortcuts(c *ui.Context) {
	if runtime.GOOS != "windows" {
		return
	}
	ui.Box(c).Height(1).Margin(2, 6).Background(pal.hairline)
	ui.Row(c.Key("remote-links")).AlignItems(ui.Center).Gap(4).PaddingX(4).Children(func() {
		if iconButton(c.Key("remote-settings"), iconGlobe, 15, pal.muted, "远程服务器").Clicked() {
			a.brandMenuOpen = false
			a.openSettings(settingsNetwork)
		}
		for _, t := range remoteTargets {
			b := ui.ButtonBase(c.Key("remote-" + string(t))).Row().Height(28).Grow(1).Gap(3).PaddingX(4).Radius(7).
				AlignItems(ui.Center).Justify(ui.Center).Label(tl("切换到 " + string(t))).Tooltip(tl("切换到 " + string(t))).
				Background(pal.pillBg)
			if b.Hovered() {
				b.Background(pal.pillHoverBg)
			}
			b.Children(func() {
				ui.Text(c, rawStr(string(t))).FontSize(12).FontWeight(600).TextColor(pal.text).SingleLine()
				if a.remoteEnabled(t) {
					ui.Icon(c, iconGlobe).Size(10, 10).TextColor(pal.accent)
				}
			})
			if b.Clicked() {
				a.openPlatform(t)
			}
		}
	})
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

func (a *app) checkRemoteServer() {
	r := &a.remote
	origin := remoteOrigin(r.draft)
	if origin == "" {
		r.status = "请输入 HTTPS 站点根地址，不含账号、路径、参数或片段"
		return
	}
	if r.busy {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	r.cancel, r.busy, r.confirm = cancel, true, false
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
			if resp, err := client.Do(req); err == nil {
				b, err := io.ReadAll(io.LimitReader(resp.Body, 32))
				resp.Body.Close()
				if err == nil && resp.StatusCode == http.StatusOK && strings.TrimSpace(string(b)) == "ok" {
					msg = fmt.Sprintf("服务器响应 %d ms", time.Since(started).Milliseconds())
				}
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

func (a *app) remoteSettingsBody(s *settingsUI) {
	if runtime.GOOS != "windows" {
		return
	}
	r, c := &a.remote, s.c
	s.group("远程服务器", func() {
		s.row("服务器地址", "在客户端直接观看，远程模式与手机网页共用服务器账号", func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				before := r.draft
				ui.TextInput(c.Key("remote-origin"), &r.draft).Width(206).Height(28).Placeholder(rawStr(remoteJapan)).Label(tl("服务器地址")).Disabled(r.busy)
				if before != r.draft {
					r.pair = remotePairState{}
					r.confirm = false
					r.status = ""
				}
				if ui.Button(c.Key("remote-apply"), tl("应用")).Disabled(r.busy).Clicked() {
					origin := remoteOrigin(r.draft)
					if origin == "" {
						r.status = "请输入 HTTPS 站点根地址，不含账号、路径、参数或片段"
						return
					}
					cfg := r.options
					cfg.InvalidOrigin = false
					cfg.Origin = onOff(origin == remoteJapan, "", origin)
					old := r.options
					r.configure(cfg)
					a.refreshRemotePlatforms(old, false)
					r.status = "已保存服务器地址"
					a.saveSettings()
				}
			})
		})
		s.row("连接检查", firstNonEmptyStr(r.status, "测试当前输入的地址，不会更改配置"), func() {
			ui.Row(c).Gap(6).Children(func() {
				if ui.Button(c.Key("remote-test"), tl("测试连接")).Disabled(r.busy).Clicked() {
					a.checkRemoteServer()
				}
				if ui.Button(c.Key("remote-login"), tl("服务器登录与授权")).Disabled(r.busy || r.options.InvalidOrigin || remoteOrigin(r.draft) != r.options.origin()).Clicked() {
					a.openRemoteAccounts()
				}
			})
		})
		a.remotePairRow(s)
		for _, target := range remoteTargets {
			local := r.options.local(target)
			note := "从平台切换菜单进入"
			if target == remotePanda {
				note = "从聚合直播的 PandaLive 标签进入"
			}
			s.row(string(target), note, func() {
				s.seg("remote-"+string(target), string(target), onOff(*local, "本地", "远程"), []string{"本地", "远程"}, func(choice string) {
					old := r.options
					*local = choice == "本地"
					a.refreshRemotePlatforms(old, false)
					a.saveSettings()
				})
			})
		}
		if remotePandaHost() != "" && r.options.origin() == remoteJapan && remoteOrigin(r.draft) == remoteJapan {
			a.remotePandaRow(s)
		}
	})
}
