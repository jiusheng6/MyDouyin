package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// Take the user to the existing consent flow. Opening settings must never
// submit a grant or skip a site's own sign-in and account checks.
func (a *app) openTikTokAuthorizationSettings() {
	a.ttAccountOpen = false
	a.remote.confirm = ""
	a.openSettings(settingsNetwork)
	if a.remote.pinned() {
		a.settingsQuery = "TikTok 授权"
	}
}

// A server account can have a display name without a verified author ID.
// Keep account management available even when the posts list isn't available.
func (a *app) tikTokAccountDialog(c *ui.Context) {
	if !a.ttAccountOpen {
		return
	}
	server, ok := a.tt.(*serverTT)
	if !ok || !a.isTikTok() || a.settingsOpen {
		a.ttAccountOpen = false
		return
	}
	w, _ := c.Size()
	ui.DialogBase(c.Key("tt-account"), &a.ttAccountOpen, func(back, card ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, .45))
		card.Width(min(440, w-32)).Padding(18, 20).Gap(14).Radius(16).Background(pal.popover).
			Border(1, pal.popoverBd).Label(tl("TikTok 账号"))
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("TikTok 账号")).FontSize(16).FontWeight(700).TextColor(pal.strong).Grow(1)
			ui.Text(c, tl("远程服务器")).FontSize(12).TextColor(pal.muted)
			if iconButton(c.Key("close"), iconClose, 16, pal.muted, "关闭").Clicked() {
				a.ttAccountOpen = false
			}
		})
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			name := firstNonEmptyStr(a.me.Name, "TikTok")
			a.avatar(c, pal, a.me.Avatar, name, 44)
			ui.Column(c).Gap(4).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, tl(name)).FontSize(15).FontWeight(600).SingleLine().TextColor(pal.text)
				if handle := strings.TrimPrefix(a.me.Handle, "@"); handle != "" {
					ui.Text(c, tl("@"+handle)).FontSize(12).TextColor(pal.muted).SingleLine()
				}
			})
		})
		authorID := strings.TrimSpace(a.me.ID)
		if !a.signedIn {
			if server.HasSession() {
				networkHint(c, ttGrantPending)
			} else {
				networkHint(c, "请先授权 TikTok 账号")
			}
		} else {
			if authorID == "" {
				networkHint(c, "服务器暂未提供作者 ID，无法查看我的作品。请在「管理授权」中核实账号。")
			}
			ui.Row(c).Wrap().Gap(8).Children(func() {
				if authorID != "" && ui.Button(c.Key("posts"), tl("我的作品")).Clicked() {
					a.ttAccountOpen = false
					a.openAuthorHandle(a.cur(), a.me.Name, authorID, a.me.Handle)
				}
				if a.ttFollow != nil && ui.Button(c.Key("following"), tl("我的关注")).Clicked() {
					a.ttAccountOpen = false
					a.root(a.ttFollow)
				}
			})
		}
		ui.Box(c).Height(1).Background(pal.hairline)
		if a.remote.pinned() {
			networkHint(c, "重新授权时，在设置中点「本机登录」，登录后点「授权一次」并确认。")
		} else if origin := a.remote.options.origin(); origin != "" && remoteOrigin(a.remote.draft) == origin {
			networkHint(c, "在「管理授权」中查看或解除服务器账号授权")
		} else {
			networkHint(c, "请先应用服务器地址")
		}
		if ui.Button(c.Key("manage"), tl("账号与授权设置")).Clicked() {
			a.openTikTokAuthorizationSettings()
		}
	})
}
