package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

// Keep the status with its title. On narrow windows wrap the actions as a
// single group, still against the trailing edge of the card.
func remoteAuthLine(c *ui.Context, title, status, note string, actions func()) {
	ink := pal.muted
	switch status {
	case "已保存登录", "服务器已授权":
		ink = tvOKColor
	case "正在授权", "待同步", "待确认":
		ink = pal.accent
	case "请检查":
		ink = onOff(pal.dark, ui.Hex("#ffca75"), ui.Hex("#935200"))
	}
	ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Basis(224).MinWidth(0).Gap(4).Children(func() {
			ui.Row(c).Wrap().Gap(7).AlignItems(ui.Center).Children(func() {
				networkLabel(c, title)
				ui.Row(c).Height(20).PaddingX(7).Gap(5).Radius(10).AlignItems(ui.Center).Background(ink.Alpha(.12)).Children(func() {
					ui.Box(c).Size(6, 6).Radius(3).Background(ink)
					ui.Text(c, tl(status)).SingleLine().FontSize(11).FontWeight(boldWeight(600)).TextColor(ink)
				})
			})
			networkHint(c, note)
		})
		ui.Row(c).Grow(1).Basis(282).Wrap().Gap(6).Justify(ui.End).AlignItems(ui.Center).Children(actions)
	})
}

func (a *app) remotePandaRow(s *settingsUI) {
	connected := a.ml != nil && a.ml.pandaRemote.enabled && a.ml.pandaRemote.name != "" && !a.ml.pandaRemote.failed
	a.remotePlatformRow(s, remotePanda, connected)
}

func (a *app) remoteTikTokRow(s *settingsUI) {
	tt, ok := a.tt.(*serverTT)
	a.remotePlatformRow(s, remoteTikTok, ok && tt.HasSession())
}

// Account management uses the existing isolated server page. It never
// implies permission to transfer a sign-in from this device.
func (a *app) remotePlatformRow(s *settingsUI, target remoteTarget, connected bool) {
	r, c := &a.remote, s.c
	panda := target == remotePanda
	title := onOff(panda, "PandaLive 授权", "TikTok 授权")
	key := onOff(panda, "remote-panda", "remote-tt")
	s.block(title, "本机登录 · 同步本机登录 · 管理授权 · 确认授权", func() {
		ui.Column(c.Key(key)).Gap(7).OnUnmount(func() {
			if r.confirm == target {
				r.confirm, r.confirmOrigin = "", ""
			}
		}).Children(func() {
			origin := r.appliedOrigin()
			blocked := r.busy || r.win != nil || origin == ""
			if !blocked && r.confirm == target && r.confirmOrigin == origin {
				networkLabel(c, title)
				networkHint(c, fmt.Sprintf(tl("将本机 %s 登录同步至以下服务器"), onOff(panda, "PandaLive", "TikTok")))
				ui.Text(c, rawStr(origin)).FontSize(14).FontWeight(boldWeight(600)).TextColor(pal.text)
				networkHint(c, "这将替换服务器上的该平台账号。所有能登录该站点的设备都能用此账号观看和发言。")
				networkHint(c, "本机会记住此地址，之后点击任一平台的「同步本机登录」将直接发送。可在「本机授权」撤回信任。")
				ui.Row(c.Key(key + "-consent")).Gap(8).Justify(ui.End).Children(func() {
					if ui.Button(c.Key(key+"-cancel"), tl("取消")).Clicked() {
						r.confirm, r.confirmOrigin = "", ""
					}
					if ui.Button(c.Key(key+"-agree"), tl("确认授权")).Clicked() {
						a.authorizeRemote(target, true)
					}
				})
				return
			}
			status, note := "待核实", onOff(panda, "查看服务器上的 PandaLive 账号或解除授权", "查看服务器上的 TikTok 账号或解除授权")
			account := remoteAccount{known: connected, signedIn: connected}
			if r.accounts != nil {
				// A player may still have a cached session after revocation.
				account = onOff(panda, r.accounts.panda, r.accounts.tt)
			}
			switch {
			case account.pending:
				status, note = "待确认", "服务器已保存登录，可在授权页核实账号"
			case account.signedIn:
				status, note = "服务器已授权", "服务器账号已连接，可在「管理授权」中解除授权"
				if account.summary != "" {
					note = fmt.Sprintf(tl("服务器账号 %s"), account.summary)
				}
			case account.known:
				status, note = "未授权", "可将本机已保存的登录同步至服务器"
			}
			if msg := onOff(panda, r.pandaStatus, r.ttStatus); msg != "" {
				note = msg
				switch msg {
				case remotePandaDone, ttGrantDone:
					status = "服务器已授权"
				case "正在授权 PandaLive…", "正在授权 TikTok…":
					status = "正在授权"
				case "本机已登录，请点击「同步本机登录」":
					status = "待同步"
				case ttGrantPending, remotePandaCheck, ttGrantUnconfirmed:
					status = "待确认"
				default:
					status = "请检查"
				}
			}
			if r.win != nil {
				note = onOff(panda, remotePandaClose, "请先关闭服务器登录窗口")
			}
			remoteAuthLine(c, title, status, note, func() {
				if !panda && ui.Button(c.Key("remote-tt-local"), tl("本机登录")).Disabled(blocked).Clicked() {
					r.confirm = ""
					a.openLocalTikTokForAuthorization()
				}
				if ui.Button(c.Key(key+"-review"), tl("同步本机登录")).Label(tl(onOff(panda, "PandaLive 同步本机登录", "TikTok 同步本机登录"))).Disabled(blocked).Clicked() {
					a.authorizeRemote(target, false)
				}
				if ui.Button(c.Key(key+"-account"), tl("管理授权")).Label(tl(onOff(panda, "PandaLive 管理授权", "TikTok 管理授权"))).Disabled(r.busy || origin == "").Clicked() {
					a.openRemotePlatformAccount(target)
				}
			})
		})
	})
}
