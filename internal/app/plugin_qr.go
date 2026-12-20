package app

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
	qrcode "github.com/skip2/go-qrcode"

	"douyin/internal/plugin"
)

// plugin_qr.go is the desktop's 扫码登录 for plugins that declare qr_login
// (MyWXRead, MyXHS): a native QR code in the sign-in dialog, polled in the
// background through the plugin's qrStart/qrPoll. One that also declares
// cookie_auth (MyXHS, #1153) offers 导入 Cookie beside it, for those who
// would rather not scan with a phone.

// The qrPoll statuses of the plugin contract (plugin.QRSessionPoll).
const (
	qrWaiting   = "waiting"
	qrConfirmed = "confirmed"
	qrExpired   = "expired"
	qrFailed    = "failed"
)

// pluginQRLogin is one QR sign-in attempt on a plugin's dialog.
type pluginQRLogin struct {
	gen     int
	cancel  context.CancelFunc
	loading bool
	bmp     *ui.Bitmap
	hint    string
	status  string // a qrPoll status; "" while the code loads
	msg     string
}

// pluginQRCapable: the plugin signs in by QR, so its dialog shows one.
func pluginQRCapable(p *pluginApp) bool {
	if p == nil || p.inst == nil || !p.hasCap(plugin.CapQRLogin) {
		return false
	}
	_, ok := p.inst.(plugin.QRAuthenticator)
	return ok
}

func (a *app) pluginStopQR(p *pluginApp) {
	if p.qr.cancel != nil {
		p.qr.cancel()
	}
	p.qr = pluginQRLogin{gen: p.qr.gen + 1}
}

// pluginStartQR fetches a fresh code and polls it until it is confirmed,
// expires or fails, or the dialog closes.
func (a *app) pluginStartQR(p *pluginApp) {
	qa, ok := p.inst.(plugin.QRAuthenticator)
	if !ok {
		return
	}
	a.pluginStopQR(p)
	ctx, cancel := context.WithCancel(context.Background())
	p.qr.cancel = cancel
	p.qr.loading = true
	p.qr.msg = "正在生成登录二维码…"
	gen := p.qr.gen
	live := func() bool { return a.pluginAlive(p) && p.qr.gen == gen && p.authOpen }

	go func() {
		sctx, scancel := context.WithTimeout(ctx, 20*time.Second)
		start, err := qa.QRSessionStart(sctx)
		scancel()
		var bmp *ui.Bitmap
		if err == nil {
			png, perr := qrcode.Encode(start.QRURL, qrcode.Medium, 256)
			bmp = decodeQRBitmap(png, perr)
		}
		a.post(func() {
			if !live() {
				return
			}
			p.qr.loading = false
			if err != nil || bmp == nil {
				p.qr.status = qrFailed
				p.qr.msg = "获取二维码失败，请刷新重试"
				if err != nil {
					p.qr.msg = fmt.Sprintf("获取二维码失败（%s），请刷新重试", err)
				}
				return
			}
			p.qr.bmp = bmp
			p.qr.hint = start.Hint
			p.qr.status = qrWaiting
			p.qr.msg = "等待扫码…"
		})
		if err != nil || bmp == nil {
			return
		}

		var deadline time.Time
		if start.ExpiresInSec > 0 {
			deadline = time.Now().Add(time.Duration(start.ExpiresInSec) * time.Second)
		}
		// A long-polling plugin (MyWXRead) holds each call itself; a quick one
		// (MyXHS) is paced here.
		interval := time.Duration(max(1, start.PollIntervalSec)) * time.Second
		if start.PollIntervalSec <= 0 {
			interval = 2 * time.Second
		}
		failures := 0
		for {
			if !deadline.IsZero() && time.Now().After(deadline) {
				a.post(func() {
					if live() {
						p.qr.status, p.qr.msg = qrExpired, "二维码已失效，请刷新"
					}
				})
				return
			}
			pctx, pcancel := context.WithTimeout(ctx, 30*time.Second)
			began := time.Now()
			res, perr := qa.QRSessionPoll(pctx, start.SessionID)
			pcancel()
			if ctx.Err() != nil {
				return
			}
			if perr != nil {
				if failures++; failures < 3 {
					time.Sleep(interval)
					continue
				}
				res = plugin.QRSessionPoll{Status: qrFailed, Message: "扫码登录失败：" + perr.Error()}
			}
			failures = 0
			done := res.Status == qrConfirmed || res.Status == qrExpired || res.Status == qrFailed
			a.post(func() {
				if !live() {
					return
				}
				p.qr.status = res.Status
				if res.Message != "" {
					p.qr.msg = res.Message
				}
				if res.Status == qrConfirmed {
					a.pluginSignedIn(p, res.Account)
				}
			})
			if done {
				return
			}
			if wait := interval - time.Since(began); wait > 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(wait):
				}
			}
		}
	}()
}

// pluginSignedIn closes the sign-in dialog of a QR plugin on its account,
// scanned in or imported, and reloads what the account changes.
func (a *app) pluginSignedIn(p *pluginApp, account string) {
	a.pluginStopQR(p)
	p.authOpen = false
	label := p.displayLabel()
	if account != "" {
		a.toast = "已登录" + label + "：" + account
	} else {
		a.toast = "已登录" + label
	}
	p.authLoading = false
	a.pluginRefreshAuthFor(p)
	a.pluginLoadHomeFor(p, false)
	a.pluginReopenFailedBook(p)
}

// pluginSetAuthByCookie switches the sign-in dialog between its QR code
// and 导入 Cookie: the code stops polling while the paste shows, and a
// fresh one comes with the QR tab again.
func (a *app) pluginSetAuthByCookie(p *pluginApp, byCookie bool) {
	p.authByCookie = byCookie
	p.authErr = ""
	if byCookie {
		a.pluginStopQR(p)
	} else {
		a.pluginStartQR(p)
	}
}

// pluginQRDialog is the sign-in dialog of a QR plugin: the code, or the
// signed-in account with 退出登录. A plugin that takes a Cookie too has
// 扫码登录 and 导入 Cookie tabs, the code first.
func (a *app) pluginQRDialog(c *ui.Context, p *pluginApp) {
	prefix := "pl-" + p.id
	canCookie := p.hasCap(plugin.CapCookieAuth)
	title := "扫码登录" + p.displayLabel()
	if canCookie {
		title = "登录" + p.displayLabel()
	}
	panelW, _, topPad := dialogSafeSize(c, 380, 460, 32, 48)
	ui.DialogBase(c.Key(prefix+"-qr-dialog"), &p.authOpen, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.5))
		if topPad > 0 {
			back.Padding(topPad, 0, 16, 0)
		}
		panel.Width(panelW).Padding(20, 22, 24, 22).Gap(14).Radius(16).Background(pal.popover).
			Border(1, pal.popoverBd).Shadow(0, 24, 64, -12, pal.cardShadow).Label(tl(title))
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl(title)).FontSize(16).FontWeight(700).TextColor(pal.strong).Grow(1)
			if iconButton(c.Key(prefix+"-qr-close"), iconClose, 15, pal.muted, "关闭").Clicked() {
				p.authOpen = false
			}
		})
		if p.authInfo.SignedIn {
			ui.Column(c).Gap(12).AlignItems(ui.Center).Padding(12, 0).Children(func() {
				name := pluginFirstNonEmpty(p.authInfo.Nickname, p.authInfo.UserID)
				ui.Text(c, tl("已登录")).FontSize(13).TextColor(pal.muted)
				rawText(c, name).FontSize(16).FontWeight(700).TextColor(pal.strong)
				if ui.Button(c.Key(prefix+"-qr-logout"), tl("退出登录")).Disabled(p.logoutBusy).Clicked() {
					a.pluginLogoutFor(p)
				}
			})
			return
		}
		if canCookie {
			ui.Row(c).Justify(ui.Center).Children(func() {
				segmented(c, prefix+"-auth-way", "登录方式", onOff(p.authByCookie, "导入 Cookie", "扫码登录"), []string{"扫码登录", "导入 Cookie"}, func(v string) {
					a.pluginSetAuthByCookie(p, v == "导入 Cookie")
				})
			})
		}
		if canCookie && p.authByCookie {
			dlgTheme := *c.Theme()
			dlgTheme.Background = pal.popover
			ui.Themed(c, &dlgTheme).FillWidth().Background(ui.Transparent).Children(func() {
				ui.Column(c).Gap(12).Children(func() {
					ui.Text(c, tl("在电脑浏览器登录"+p.displayLabel()+"网页版，按 F12 打开开发者工具「网络」，右键任一请求选「复制为 cURL」，或复制请求头里的 Cookie，粘贴到下面：")).
						FontSize(12).LineHeight(1.45).TextColor(pal.muted)
					a.pluginCookieFields(c, p, prefix, nil)
				})
			})
			return
		}
		ui.Column(c).Gap(12).AlignItems(ui.Center).Children(func() {
			dead := p.qr.status == qrExpired || p.qr.status == qrFailed
			ui.Box(c.Key(prefix + "-qr-code")).Width(220).Height(220).Radius(12).Clip().Background(white).
				Padding(10).Center().Children(func() {
				if p.qr.bmp != nil {
					ui.Image(c, p.qr.bmp).Width(200).Height(200).Fit(ui.Contain)
				}
				if dead || p.qr.loading {
					ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(10).
						Background(ui.RGBA(255, 255, 255, onOff(p.qr.bmp != nil, float32(0.9), 1))).Children(func() {
						if p.qr.loading {
							ui.Text(c, tl("正在生成…")).FontSize(13).TextColor(ui.Hex("#555555"))
							return
						}
						ui.Text(c, tl(onOff(p.qr.status == qrExpired, "二维码已失效", "获取失败"))).
							FontSize(13.5).FontWeight(600).TextColor(ui.Hex("#333333"))
						if ui.Button(c.Key(prefix+"-qr-refresh"), tl("刷新")).Clicked() {
							a.pluginStartQR(p)
						}
					})
				}
			})
			hint := pluginFirstNonEmpty(p.qr.hint, "打开"+p.displayLabel()+" App 扫码登录")
			ui.Text(c, tl(hint)).FontSize(13).FontWeight(600).TextColor(pal.text).MaxLines(2)
			if p.qr.msg != "" && !dead {
				ui.Text(c, tl(p.qr.msg)).FontSize(12).TextColor(pal.muted).MaxLines(2)
			} else if dead && p.qr.msg != "" && p.qr.status == qrFailed {
				ui.Text(c, tl(p.qr.msg)).FontSize(12).TextColor(pal.accent).MaxLines(3)
			}
		})
	})
}
