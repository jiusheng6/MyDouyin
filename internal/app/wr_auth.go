package app

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/weread"
)

// wr_auth.go is MyWXRead's sign-in surface: cookie import from a desktop
// browser session (wr_vid/wr_skey), as internal/core's wereadMode documents.

func (a *app) wrModalOpen() bool {
	return a.mode == modeWeread && a.wr != nil && a.wr.authOpen
}

func (a *app) wrCloseLogin() {
	x := a.wr
	if x == nil {
		return
	}
	x.authOpen = false
	x.cookieInput = ""
}

// wrRefreshUser caches the account card for the session chip.
func (a *app) wrRefreshUser(x *wrApp) {
	if x == nil || x.client == nil || x.userBusy {
		return
	}
	x.userBusy = true
	x.userGen++
	gen := x.userGen
	cl := x.client
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		u, err := cl.User(ctx)
		cancel()
		a.post(func() {
			if a.wr != x || x.userGen != gen {
				return
			}
			x.userBusy = false
			if err == nil && u != nil {
				x.user = u
				x.userAt = time.Now()
			}
		})
	}()
}

var (
	wrCurlCookieHeaderRe = regexp.MustCompile(`(?i)(?:-H|--header)\s+['"]cookie:\s*([^'"]+)['"]`)
	wrCurlCookieFlagRe   = regexp.MustCompile(`(?i)(?:-b|--cookie)\s+['"]([^'"]+)['"]`)
)

// wrCookieFromInput accepts a raw "k=v; …" cookie header or a DevTools
// Copy as cURL command and returns just the cookie header value, mirroring
// internal/tiktok's parser without pulling its TikTok-specific validation.
func wrCookieFromInput(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "curl ") || strings.HasPrefix(low, "curl.exe ") {
		flat := strings.ReplaceAll(s, "\\\r\n", " ")
		flat = strings.ReplaceAll(flat, "\\\n", " ")
		if m := wrCurlCookieFlagRe.FindStringSubmatch(flat); len(m) > 1 {
			return strings.TrimSpace(m[1])
		}
		if m := wrCurlCookieHeaderRe.FindStringSubmatch(flat); len(m) > 1 {
			return strings.TrimSpace(m[1])
		}
		for _, line := range strings.Split(s, "\n") {
			l := strings.TrimSpace(line)
			if idx := strings.Index(strings.ToLower(l), "cookie:"); idx >= 0 {
				val := strings.TrimSpace(l[idx+len("cookie:"):])
				val = strings.TrimRight(val, `\"'^ `)
				val = strings.TrimLeft(val, `"' `)
				if val != "" {
					return val
				}
			}
		}
		return ""
	}
	return s
}

// wrSignedIn reports whether a web cookie session is present.
func wrSignedIn(cl *weread.Client) bool {
	if cl == nil {
		return false
	}
	_, web := cl.AuthState()
	return web
}

func (a *app) wrSubmitCookieImport() {
	x := a.wr
	if x == nil || x.client == nil || x.authBusy {
		return
	}
	raw := wrCookieFromInput(x.cookieInput)
	if raw == "" {
		x.authErr = "请先粘贴 Cookie 或 cURL 命令"
		return
	}
	if !strings.Contains(raw, "wr_vid") {
		x.authErr = "Cookie 里没有 wr_vid，请从已登录的 weread.qq.com 浏览器复制完整 Cookie"
		return
	}
	x.authBusy = true
	x.authErr = ""
	x.authGen++
	gen := x.authGen
	cl := x.client
	go func() {
		cl.ImportCookie(raw)
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		u, err := cl.User(ctx)
		cancel()
		if err != nil || u == nil || u.VID == 0 {
			cl.ImportCookie("")
		}
		a.post(func() {
			if a.wr != x || x.authGen != gen {
				return
			}
			x.authBusy = false
			if err != nil || u == nil || u.VID == 0 {
				x.authErr = "这份 Cookie 已失效或不含有效登录态，请重新从浏览器复制"
				return
			}
			x.user = u
			x.userAt = time.Now()
			x.authOpen = false
			x.cookieInput = ""
			a.toast = "已导入微信读书会话"
			x.shelf.loaded = false
			x.shelf.err = ""
			a.wrLoadShelf(x, false)
		})
	}()
}

func (a *app) wrLogout() {
	x := a.wr
	if x == nil || x.client == nil {
		return
	}
	cl := x.client
	cl.ImportCookie("")
	x.user = nil
	x.authOpen = false
	x.shelf.items = nil
	x.shelf.loaded = false
	x.shelf.err = ""
	a.toast = "已退出微信读书会话"
	a.wrLoadShelf(x, false)
}

// wrLoginDialog is the cookie import modal.
func (a *app) wrLoginDialog(c *ui.Context) {
	x := a.wr
	if x == nil || !x.authOpen {
		return
	}
	width, _, topPad := dialogSafeSize(c, 520, 400, 32, 48)
	ui.DialogBase(c.Key("wr-auth-dialog"), &x.authOpen, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.5))
		if topPad > 0 {
			back.Padding(topPad, 0, 16, 0)
		}
		panel.Width(width).Padding(20, 22).Gap(14).Radius(16).Background(pal.popover).
			Border(1, pal.popoverBd).Shadow(0, 24, 64, -12, pal.cardShadow).Label(tl("登录微信读书"))
		dlgTheme := *c.Theme()
		dlgTheme.Background = pal.popover
		ui.Themed(c, &dlgTheme).FillWidth().Background(ui.Transparent).Children(func() {
			ui.Column(c).Gap(12).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Children(func() {
					ui.Text(c, tl("登录微信读书")).FontSize(16).FontWeight(700).TextColor(pal.strong).Grow(1)
					if iconButton(c.Key("wr-auth-close"), iconClose, 15, pal.muted, "关闭").Clicked() {
						a.wrCloseLogin()
					}
				})

				ui.Column(c).Padding(12, 14).Gap(6).Radius(10).Background(pal.hover).Border(1, pal.hairline).Children(func() {
					status := "当前状态：未登录（书架与会员章节不可用）"
					if wrSignedIn(x.client) {
						status = "当前状态：已导入会话 Cookie"
					}
					ui.Text(c, tl(status)).FontSize(12.5).FontWeight(600).TextColor(pal.text)
					if x.user != nil && strings.TrimSpace(x.user.Name) != "" {
						rawText(c, x.user.Name).FontSize(12).TextColor(pal.muted)
					}
				})

				ui.Text(c, tl("步骤：1. 在浏览器打开 weread.qq.com 并微信扫码登录  →  2. F12 打开「网络」面板，右键任意 weread.qq.com 请求选「复制为 cURL」（或复制 Cookie 请求头，需含 wr_vid 与 wr_skey）  →  3. 粘贴到下面导入。")).
					FontSize(12).LineHeight(1.5).TextColor(pal.muted)

				ui.TextInput(c.Key("wr-cookie-input"), &x.cookieInput).Bind(&x.cookieBox).Height(34).
					Placeholder(tl("粘贴 Cookie 请求头或 Copy as cURL")).Label(tl("微信读书 Cookie 输入框"))

				if x.authErr != "" {
					ui.Text(c, tl(x.authErr)).FontSize(12).TextColor(pal.accent)
				}

				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if ui.Button(c.Key("wr-cookie-clip"), tl("从剪贴板导入")).Disabled(x.authBusy).Clicked() {
						if clip := pluginClipboardText(); strings.TrimSpace(clip) != "" {
							x.cookieInput = clip
						}
						a.wrSubmitCookieImport()
					}
					if ui.Button(c.Key("wr-cookie-save"), tl("确认导入")).Disabled(x.authBusy).Clicked() {
						a.wrSubmitCookieImport()
					}
					ui.Box(c).Grow(1)
					if wrSignedIn(x.client) {
						if ui.Button(c.Key("wr-auth-logout"), tl("退出会话")).Clicked() {
							a.wrLogout()
						}
					}
				})
			})
		})
	})
}

// wrAccountRow is MyWXRead's account row in 设置 → 各模式专属.
func (a *app) wrAccountRow(c *ui.Context, row func(string, string, func())) {
	who := "没登录"
	signedIn := false
	if a.wr != nil && wrSignedIn(a.wr.client) {
		signedIn = true
		who = "已导入会话"
		if a.wr.user != nil && strings.TrimSpace(a.wr.user.Name) != "" {
			who = a.wr.user.Name
		}
	}
	row("微信读书账号", who, func() {
		if !signedIn {
			if ui.Button(c.Key("wr-settings-login"), tl("导入 Cookie 登录")).Clicked() {
				a.settingsOpen = false
				a.switchMode(modeWeread)
				if x := a.ensureWR(); x != nil {
					x.authOpen = true
					x.authErr = ""
				}
			}
		} else if ui.Button(c.Key("wr-settings-logout"), tl("退出登录")).Clicked() {
			a.settingsOpen = false
			a.wrLogout()
		}
	})
}
