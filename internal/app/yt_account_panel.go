package app

import (
	"github.com/egoist/mygo/ui"

	"douyin/internal/yt"
)

func (a *app) ytAccountPanel(c *ui.Context, y *ytApp) {
	ui.Row(c).Gap(9).AlignItems(ui.Center).Children(func() {
		if youtubeLogo != nil {
			ui.Image(c, youtubeLogo).Size(24, 24).Radius(6).Fit(ui.Cover)
		}
		ui.Text(c, tl("YouTube 账号")).FontSize(16).FontWeight(boldWeight(700)).TextColor(pal.strong).Grow(1)
		if iconButton(c.Key("yt-acc-close"), iconClose, 16, pal.muted, "关闭").Clicked() {
			y.accountOpen = false
		}
	})
	if y.webAuth.confirmLogout {
		ui.Text(c, tl("退出网页登录？")).FontSize(15).FontWeight(boldWeight(600)).TextColor(pal.strong)
		ui.Text(c, tl("将停用网页播放并清除本应用内的 YouTube 网页登录。账号同步和其他 Google 网站的登录不受影响。")).FontSize(13).TextColor(pal.text)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c.Key("yt-acc-cancel"), tl("取消")).Clicked() {
				y.webAuth.confirmLogout = false
			}
			if ui.Button(c.Key("yt-acc-confirm"), tl("确认退出网页登录")).Disabled(y.logoutBusy).Clicked() {
				y.webAuth.confirmLogout = false
				a.ytLogoutWeb()
			}
		})
		return
	}

	ui.Column(c.Key("yt-acc-sync")).Padding(14).Gap(9).Radius(12).
		AlignItems(ui.Stretch).Background(pal.hover).Border(1, pal.hairline).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconUser).Size(16, 16).TextColor(pal.muted)
			ui.Text(c, tl("账号同步")).FontSize(14).FontWeight(boldWeight(600)).TextColor(pal.strong).Grow(1)
			ui.Text(c, tl(onOff(y.signedIn, "已登录", "未登录"))).FontSize(12).TextColor(pal.muted)
		})
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			if y.signedIn {
				a.ytPanelAccount(c, y, y.account)
				if ui.Button(c.Key("yt-acc-logout"), tl(onOff(y.logoutBusy, "退出中…", "退出账号同步"))).Disabled(y.logoutBusy).Clicked() {
					a.ytLogout()
				}
			} else {
				ui.Text(c, tl("同步订阅、观看历史和互动")).FontSize(12.5).TextColor(pal.muted).Grow(1).Shrink(1)
				if ui.Button(c.Key("yt-acc-add"), tl("添加账号同步")).Disabled(y.logoutBusy).Clicked() {
					a.ytOpenSyncLogin()
				}
			}
		})
	})

	a.ytPanelPlayback(c, y)
	ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
		if ui.Button(c.Key("yt-acc-proxy"), tl("海外代理设置")).Clicked() {
			y.accountOpen = false
			a.openSettings(settingsNetwork)
		}
		if ui.Button(c.Key("yt-acc-web-logout"), tl("退出网页登录")).Disabled(y.logoutBusy).Clicked() {
			y.webAuth.confirmLogout = true
		}
	})
}

func (a *app) ytPanelAccount(c *ui.Context, y *ytApp, acc yt.Account) {
	name := ytFirstNonEmpty(acc.Name, acc.Handle, acc.ChannelID)
	ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(9).AlignItems(ui.Center).Children(func() {
		if name == "" {
			return
		}
		a.ytAvatar(c, y, acc.Avatar, name, 34)
		ui.Column(c).Gap(2).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(c, rawStr(name)).FontSize(13).FontWeight(boldWeight(600)).TextColor(pal.strong).SingleLine()
			if acc.Handle != "" && acc.Handle != name {
				ui.Text(c, rawStr(acc.Handle)).FontSize(12).TextColor(pal.muted).SingleLine()
			}
		})
	})
}

func (a *app) ytPanelPlayback(c *ui.Context, y *ytApp) {
	on := y.webPlaybackEnabled()
	web := &y.webAuth
	ui.Column(c.Key("yt-acc-web")).Padding(14).Gap(10).Radius(12).
		AlignItems(ui.Stretch).Background(pal.hover).Border(1, pal.hairline).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconGlobe).Size(16, 16).TextColor(pal.muted)
			ui.Text(c, tl("网页播放")).FontSize(14).FontWeight(boldWeight(600)).TextColor(pal.strong).Grow(1)
			ui.Text(c, tl(onOff(on, "已启用", "未启用"))).FontSize(12).TextColor(pal.muted)
			if _, ok := y.svc.(ytWebSessionChecker); on && ok {
				if ui.Button(c.Key("yt-web-check"), tl(onOff(web.checking, "检查中…", "重新检查"))).Disabled(web.checking || y.logoutBusy).Clicked() {
					a.ytCheckSavedWebSession(y)
				}
			}
		})
		if on {
			// A remembered playback choice is not proof of an active session.
			verified := !web.needsLogin && (web.identity == yt.PlaybackWeb || web.identity == yt.PlaybackPremium)
			status := "待验证"
			hint := ""
			switch {
			case web.checking:
				status = "检查中…"
			case web.needsLogin:
				status = "需重新验证"
			case web.issue == ytWebNoLocalSession:
				status = "未读到会话"
				hint = "未读到本机网页会话。请先重新检查，仍无结果再去官网确认。"
			case web.issue == ytWebCheckFailed && !verified:
				status = "检查失败"
				hint = "暂时无法检查网页登录，已保留原设置"
			case verified:
				status = "已登录"
			case web.identity == yt.PlaybackWebUnknown:
				status = "官网未确认"
				hint = "官网没有返回明确的登录状态。可重新检查或去官网确认。"
			}
			if verified && ytFirstNonEmpty(web.account.Name, web.account.Handle, web.account.ChannelID) != "" {
				a.ytPanelAccount(c, y, web.account)
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl("网页登录")).FontSize(12.5).TextColor(pal.muted)
				ui.Text(c, tl(status)).FontSize(12.5).FontWeight(boldWeight(600)).TextColor(onOff(web.needsLogin, pal.accent, pal.strong))
				ui.Box(c).Grow(1)
				ui.Text(c, tl("会员状态")).FontSize(12.5).TextColor(pal.muted)
				premium := verified && web.identity == yt.PlaybackPremium
				membership := onOff(verified, "未确认", "待核实")
				ui.Text(c, tl(onOff(premium, "Premium", membership))).FontSize(12.5).FontWeight(boldWeight(600)).TextColor(onOff(premium, pal.accent, pal.strong))
			})
			if verified && y.signedIn && y.account.ChannelVerified && y.account.ChannelID != "" &&
				web.account.ChannelID != "" && y.account.ChannelID != web.account.ChannelID {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, iconInfo).Size(14, 14).TextColor(pal.muted)
					ui.Text(c, tl("同步和播放使用的 YouTube 频道不同。")).FontSize(12.5).TextColor(pal.text)
				})
			}
			ui.Box(c).Height(1).Background(pal.hairline)
			if hint != "" {
				ui.Text(c, tl(hint)).FontSize(12).TextColor(pal.text)
			} else if y.cfg.ProfileDir != "" {
				ui.Text(c, tl("已在本机记住网页播放选择。登录有效期由 Google 决定。")).FontSize(12).TextColor(pal.muted)
			}
			ui.Text(c, tl("停用网页播放会保留本机网页登录。")).FontSize(12).TextColor(pal.muted)
		} else {
			ui.Text(c, tl("在 YouTube 官网确认播放账号和会员资格，账号同步不受影响。")).FontSize(12.5).TextColor(pal.muted)
		}
		ui.Row(c).Gap(8).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			if on && ui.Button(c.Key("yt-web-off"), tl("停用网页播放")).Disabled(y.logoutBusy).Clicked() {
				if a.ytDisableWebPlayback(y) {
					a.toast = "已停用网页播放"
					a.ytReloadIdentity(y)
				}
			}
			label := onOff(on, "切换网页账号", "打开 YouTube 官网")
			if on && web.needsLogin {
				label = "重新验证"
			} else if on && (web.identity == yt.PlaybackWebUnknown || web.issue != ytWebCheckOK) {
				label = "去官网确认"
			}
			if ui.Button(c.Key("yt-web-open"), tl(label)).Disabled(y.logoutBusy || web.checking).Clicked() {
				a.ytOpenVerify(nil)
			}
		})
	})
}
