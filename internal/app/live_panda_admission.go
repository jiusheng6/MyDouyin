package app

import (
	"fmt"
	"strconv"

	livepkg "douyin/internal/live"
	"github.com/egoist/mygo/ui"
)

func (a *app) liveCancelPandaEntry(cell *liveCell) {
	cell.clearPandaAccess()
	if cell.owner != nil {
		cell.owner.close()
	} else {
		a.liveCloseCell(cell.idx)
	}
}

func (a *app) livePandaAdmissionForm(c *ui.Context, l *liveApp, cell *liveCell, key string) {
	q := cell.pandaAdmission
	muted := ui.Hex("#bac1ce")
	amount := func(label string, n int64, ink ui.Color) {
		ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
			ui.Text(c, tl(label)).FontSize(12.5).TextColor(muted).Grow(1)
			rawText(c, strconv.FormatInt(n, 10)).FontFeatures("tnum").FontWeight(boldWeight(650)).FontSize(15).TextColor(ink)
		})
	}
	ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Padding(8).Children(func() {
		ui.Column(c.Key(key+"-admission")).Width(324).Padding(15, 18).Radius(14).Gap(7).Background(ui.Hex("#1d2029")).Children(func() {
			ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
				pandaRoomBadge(c, q.Kind, false, true)
				rawText(c, firstNonEmptyStr(cell.anchor, q.Room)+" · #"+q.Room).FontSize(13).FontWeight(boldWeight(650)).TextColor(white).SingleLine().Grow(1).MinWidth(0)
			})
			ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconUser).Size(13, 13).TextColor(muted)
				rawText(c, q.Account).FontSize(12).TextColor(muted).SingleLine().Grow(1).MinWidth(0)
			})
			ui.Box(c).Height(1).Background(ui.Hex("#353945"))
			if q.ReplayHint != "" {
				ui.Column(c).Gap(3).Padding(8, 10).Radius(7).Background(ui.Hex("#493118")).Children(func() {
					if q.ReplayHint == "rec" {
						ui.Text(c, tl("录播")).FontSize(13).FontWeight(boldWeight(650)).TextColor(ui.Hex("#ffcc7e"))
						ui.Text(c, tl("平台已标记为录播，赞助后观看录制内容")).FontSize(12).TextColor(ui.Hex("#ffe1b8"))
						return
					}
					ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
						ui.Text(c, tl("疑似录播")).FontSize(13).FontWeight(boldWeight(650)).TextColor(ui.Hex("#ffcc7e"))
						rawText(c, "["+q.ReplayHint+"]").FontSize(12).TextColor(ui.Hex("#ffcc7e")).SingleLine().Shrink(1)
					})
					ui.Text(c, tl("标题含录播标记，主播可能不在场")).FontSize(12).TextColor(ui.Hex("#ffe1b8"))
				})
			}
			if q.Kind == livepkg.PandaFan {
				ui.Text(c, tl(pandaFanTerms(q.FanRule))).FontSize(12).TextColor(muted)
			}
			if q.Updated {
				ui.Text(c, tl("价格或余额已变动，请重新确认")).FontSize(12).TextColor(ui.Hex("#ffca7c"))
			}
			amount("入场所需爱心", q.Hearts, ui.Hex("#ff92ac"))
			if q.Balance != nil {
				amount(onOff(l.pandaRemote.enabled, "远程爱心余额", "本机爱心余额"), *q.Balance, white)
				if *q.Balance < q.Hearts {
					amount("还差爱心", q.Hearts-*q.Balance, ui.Hex("#ffca7c"))
				} else if q.Token != "" {
					amount("赞助后余额", *q.Balance-q.Hearts, white)
				} else {
					ui.Text(c, tl("当前无法确认入场，请重新检查")).TextColor(muted).FontSize(12)
				}
			} else {
				ui.Text(c, tl("余额暂不可用")).FontSize(12).TextColor(muted)
			}
			ui.Row(c).Center().Gap(8).Padding(4, 0, 0, 0).Children(func() {
				if ui.Button(c.Key(key+"-cancel-admission"), tl("取消")).Clicked() {
					a.liveCancelPandaEntry(cell)
					return
				}
				if q.Token == "" {
					if ui.Button(c.Key(key+"-recheck"), tl("重新检查")).Clicked() {
						a.liveLoadStreamForCell(cell, true)
					}
					return
				}
				label := fmt.Sprintf("确认赞助 %d 爱心并进入", q.Hearts)
				if ui.Button(c.Key(key+"-sponsor"), tl(label)).Disabled(cell.loading).Clicked() && !cell.loading && cell.pandaAdmission == q && q.ValidFor(cell.roomID) && l.service() != nil {
					l.focusCell(cell)
					l.pandaBalance.reset()
					a.liveStartStream(cell, nil, q.Token)
				}
			})
		})
	})
}
