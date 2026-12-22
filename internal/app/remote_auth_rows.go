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
					ui.Text(c, tl(status)).SingleLine().FontSize(11).FontWeight(600).TextColor(ink)
				})
			})
			networkHint(c, note)
		})
		ui.Row(c).Grow(1).Basis(180).Wrap().Gap(6).Justify(ui.End).AlignItems(ui.Center).Children(actions)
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
	search := "管理授权"
	if r.pinned() {
		search = onOff(panda, "授权一次 · 确认授权 · 将本机已保存的 PandaLive 账号授权给服务器", "TikTok 授权 · 本机登录 · 授权一次 · 管理授权")
	}
	s.block(title, search, func() {
		ui.Column(c.Key(key)).Gap(7).OnUnmount(func() {
			if r.confirm == target {
				r.confirm = ""
			}
		}).Children(func() {
			pinned := r.pinned()
			blocked := r.busy || r.win != nil || !pinned
			if r.confirm == target && pinned {
				networkLabel(c, title)
				consent := onOff(panda, remotePandaConsent, "将本机的 TikTok 登录发送至 %s，替换服务器上的账号。所有登录本站的设备均可用此账号关注、点赞和发表评论。仅本次发送。")
				networkHint(c, fmt.Sprintf(tl(consent), remoteJapan))
				ui.Row(c.Key(key + "-consent")).Gap(8).Justify(ui.End).Children(func() {
					if ui.Button(c.Key(key+"-cancel"), tl("取消")).Clicked() {
						r.confirm = ""
					}
					if ui.Button(c.Key(key+"-agree"), tl("确认授权")).Disabled(blocked).Clicked() {
						if panda {
							a.authorizeRemotePanda()
						} else {
							a.authorizeRemoteTikTok()
						}
					}
				})
				return
			}
			status, note := "待核实", onOff(panda, "查看服务器上的 PandaLive 账号或解除授权", "查看服务器上的 TikTok 账号或解除授权")
			if pinned {
				note = onOff(panda, "将本机已保存的 PandaLive 账号授权给服务器", "使用本机 TikTok 登录，手机网页与远程模式共用账号")
			}
			if connected {
				status, note = "服务器已授权", "服务器账号已连接，可在「管理授权」中解除授权"
			}
			if msg := onOff(panda, r.pandaStatus, r.ttStatus); msg != "" {
				note = msg
				switch msg {
				case remotePandaDone, ttGrantDone:
					status = "服务器已授权"
				case "正在授权 PandaLive…", "正在授权 TikTok…":
					status = "正在授权"
				case "本机已登录，请点击「授权一次」":
					status = "待同步"
				case ttGrantPending, remotePandaCheck, ttGrantUnconfirmed:
					status = "待确认"
				default:
					status = "请检查"
				}
			}
			if r.win != nil && pinned {
				note = onOff(panda, remotePandaClose, "请先关闭服务器登录窗口")
			}
			remoteAuthLine(c, title, status, note, func() {
				if pinned && !panda && ui.Button(c.Key("remote-tt-local"), tl("本机登录")).Disabled(blocked).Clicked() {
					r.confirm = ""
					a.openLocalTikTokForAuthorization()
				}
				if pinned && ui.Button(c.Key(key+"-review"), tl("授权一次")).Label(tl(onOff(panda, "授权一次", "TikTok 授权一次"))).Disabled(blocked).Clicked() {
					r.confirm = target
				}
				if ui.Button(c.Key(key+"-account"), tl("管理授权")).Label(tl(onOff(panda, "PandaLive 管理授权", "TikTok 管理授权"))).Disabled(r.busy).Clicked() {
					a.openRemotePlatformAccount(target)
				}
			})
		})
	})
}
