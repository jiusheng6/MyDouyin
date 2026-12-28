package app

import (
	livepkg "douyin/internal/live"
	"douyin/internal/live/pandalive"
	"github.com/egoist/mygo/ui"
)

var (
	pandaLockIcon   = strokeIcon(`<rect x="5" y="10" width="14" height="11" rx="2.5"/><path d="M8 10V7a4 4 0 0 1 8 0v3M12 14v3"/>`)
	pandaTicketIcon = strokeIcon(`<path d="M3 5h18v5a2 2 0 0 0 0 4v5H3v-5a2 2 0 0 0 0-4zM15 5v2m0 4v2m0 4v2"/>`)
)

func pandaReplayBadge(c *ui.Context, title string, recorded bool) {
	if !recorded && pandalive.ReplayHint(title) == "" {
		return
	}
	pandaReplayPill(c, recorded)
}

func pandaReplayPill(c *ui.Context, recorded bool) {
	ui.Box(c).Height(18).PaddingX(5).Radius(5).Center().Background(ui.Hex("#573610")).Shrink(0).Children(func() {
		ui.Text(c, tl(onOff(recorded, "录播", "疑似录播"))).FontSize(10.5).FontWeight(boldWeight(600)).TextColor(ui.Hex("#ffdd9e")).SingleLine()
	})
}

func pandaRoomBadge(c *ui.Context, kind livepkg.PandaRoomType, pw, overlay bool) {
	text := ""
	icon := pandaLockIcon
	switch kind {
	case livepkg.PandaCharge:
		icon = pandaTicketIcon
		text = onOff(pw, "付费房 · 密码", "付费房")
	case livepkg.PandaFan:
		icon = iconStar
		text = onOff(pw, "粉丝房 · 密码", "粉丝房")
	default:
		if !pw {
			return
		}
		text = "密码房"
	}
	bg, fg := pal.well, pal.strong
	if kind == livepkg.PandaCharge {
		bg, fg = ui.RGBA(242, 162, 38, 0.18), pal.strong
	} else if kind == livepkg.PandaFan {
		bg, fg = ui.RGBA(152, 115, 238, 0.17), pal.strong
	}
	if overlay {
		bg, fg = ui.RGBA(8, 12, 24, 0.82), white
	}
	ui.Row(c).AlignItems(ui.Center).Gap(3).Height(18).PaddingX(5).Radius(5).Background(bg).Shrink(0).Children(func() {
		ui.Icon(c, icon).Size(12, 12).TextColor(fg)
		ui.Text(c, tl(text)).FontSize(10.5).FontWeight(boldWeight(600)).TextColor(fg).SingleLine()
	})
}

// Signed-in viewers may already have access. Only the watch response knows.
func (a *app) livePandaGate(l *liveApp, kind livepkg.PandaRoomType, pw bool) bool {
	if kind == "" && !pw || l.pandaAccount() != "" {
		return false
	}
	a.liveOpenAuthDialog(livepkg.PlatformPandaLive)
	return true
}

// The player owns both the edit buffer and the submitted password. Neither
// follows a subscription, account change or remote-server switch.
func (a *app) livePandaPasswordForm(c *ui.Context, l *liveApp, cell *liveCell, key string) {
	ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(10).Padding(12).Children(func() {
		ui.Text(c, tl("PandaLive 密码房")).FontSize(15).FontWeight(boldWeight(650)).TextColor(white)
		ui.Text(c, tl(cell.errMsg)).FontSize(12).TextColor(ui.RGBA(255, 255, 255, 0.82)).TextAlign(ui.Center).MaxLines(2)
		in := ui.TextInput(c.Key(key+"-room-key"), &cell.pandaDraft).Bind(&cell.pandaKeyBox).Password().Label(tl("房间密码")).Placeholder(tl("房间密码")).Width(224).Height(34)
		ui.Text(c, tl(onOff(l.pandaRemote.enabled, "通过已配置的远程服务器验证", "仅用于本次观看"))).FontSize(11).TextColor(ui.RGBA(255, 255, 255, 0.72))
		ui.Row(c).Center().Gap(8).Children(func() {
			if ui.Button(c.Key(key+"-cancel-key"), tl("取消")).Clicked() {
				a.liveCancelPandaEntry(cell)
				return
			}
			submit := ui.Button(c.Key(key+"-enter-room"), tl("进入直播间")).Disabled(cell.pandaDraft == "")
			if (in.Submitted() || submit.Clicked()) && cell.pandaDraft != "" && !cell.loading {
				l.focusCell(cell)
				cell.pandaKey, cell.pandaDraft, cell.pandaPrompt = cell.pandaDraft, "", false
				a.liveLoadStreamForCell(cell, true)
			}
		})
	})
}
