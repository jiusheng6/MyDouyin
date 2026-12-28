package app

import (
	"strings"
	"time"

	livepkg "douyin/internal/live"
	"github.com/egoist/mygo/ui"
)

// A menu belongs to one trigger, room and account. Dismissal discards any
// confirmation, even if the same room is opened again immediately.
type pandaSaveMenu struct {
	key, account string
	remote       bool
	confirm      string
	until        time.Time
}

func pandaSaveKey(surface, id string) string { return "panda-save:" + surface + ":" + id }

func (a *app) pandaPlayerSave(c *ui.Context, l *liveApp, cell *liveCell, key string) {
	ch, _ := l.isChannelSubscribed(cell.platform, cell.roomID)
	rm := livepkg.SearchRoom{
		Platform: cell.platform, RoomID: cell.roomID, Title: cell.title, Anchor: cell.anchor,
		Category: cell.category, Cover: cell.coverURL, Avatar: cell.plan.Avatar, State: cell.state,
		IsAdult: cell.plan.IsAdult, PandaReplay: cell.plan.PandaReplay,
	}
	// The playback plan omits room access flags. Preserve them when the
	// playing room also appears in the current catalog.
	for _, item := range l.discoverResults {
		if item.Platform == cell.platform && strings.EqualFold(item.RoomID, cell.roomID) {
			rm.PandaRoomType, rm.PasswordRequired = item.PandaRoomType, item.PasswordRequired
			rm.IsAdult = rm.IsAdult || item.IsAdult
			rm.PandaReplay = rm.PandaReplay || item.PandaReplay
			break
		}
	}
	a.pandaSaveButton(c, l, key, rm, ch.ID)
}

// All surfaces read the same local store. Keep an already playing room linked
// to the new channel for status updates without reopening the stream.
func (l *liveApp) linkPandaChannel(room, id string) {
	link := func(cell *liveCell) {
		if cell != nil && cell.platform == livepkg.PlatformPandaLive && strings.EqualFold(cell.roomID, room) {
			cell.channelID = id
		}
	}
	for _, cell := range l.cells {
		link(cell)
	}
	for _, win := range l.windows {
		link(win.cell)
	}
}

// The sidebar anchors below the entire row to keep its badges visible.
// Other surfaces anchor directly to the control, including in modal dialogs.
func (a *app) pandaSaveButton(c *ui.Context, l *liveApp, surface string, rm livepkg.SearchRoom, localID string, rail ...ui.Element) {
	if !livepkg.ValidPandaLiveID(rm.RoomID) {
		return
	}
	b := &l.bookmarks
	key := pandaSaveKey(surface, rm.RoomID)
	followed, local := b.ids[strings.ToLower(rm.RoomID)], localID != ""
	pending := strings.EqualFold(b.pending, rm.RoomID)
	open := b.menu != nil && b.menu.key == key
	hint := "管理关注与订阅"
	switch {
	case followed && local:
		hint = "已关注并已订阅，点击管理"
	case followed:
		hint = "已关注官网，点击管理"
	case local:
		hint = "已订阅到本地，点击管理"
	}
	btn := ui.ButtonBase(c.Key(key)).Size(26, 26).Shrink(0).Radius(13).Center().
		FocusRing(false).Label(tl("管理关注与订阅")).Tooltip(tl(hint))
	icon, color, bg := iconPlus, pal.text, liveRailSurface()
	if len(rail) == 0 {
		bg = pal.muted.Alpha(0.12)
	}
	if followed || local {
		icon, color, bg = iconLiveCheck, liveRailInk(), pal.accent.Alpha(0.16)
	}
	if pending {
		icon = iconMore
	}
	if open || btn.Hovered() {
		bg = pal.muted.Alpha(0.20)
	}
	btn.Background(bg).Children(func() { ui.Icon(c, icon).Size(14, 14).TextColor(color) })
	if btn.Clicked() {
		if open {
			b.menu = nil
			return
		}
		b.menu = &pandaSaveMenu{key: key, account: l.pandaAccount(), remote: l.pandaRemote.enabled}
		open = true
	}
	if !open {
		return
	}
	m := b.menu
	if m.remote != l.pandaRemote.enabled || m.account != l.pandaAccount() {
		b.menu = nil
		return
	}
	now := a.clockNow()
	if !now.Before(m.until) {
		m.confirm = ""
	}
	ui.PopoverBase(c.Key(key+":menu"), btn, &open, func(panel ui.Element) {
		anchor := btn
		if len(rail) > 0 {
			anchor = rail[0]
		}
		_, height := c.Size()
		bounds := anchor.Bounds()
		if bounds.Y+bounds.H+104 > height {
			panel.AttachTo(anchor, ui.AnchorTopRight, ui.AnchorBottomRight).Margin(0, 0, 4, 0)
		} else {
			panel.AttachTo(anchor, ui.AnchorBottomRight, ui.AnchorTopRight).Margin(4, 0, 0, 0)
		}
		panel.Width(onOff(uiEnglish.Load(), float32(260), 224)).Padding(6).Gap(2).Radius(12).
			Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 26, -6, pal.cardShadow).
			Role(ui.RoleMenu).FocusGroup(ui.Vertical).Label(tl("管理关注与订阅"))
		panel.Children(func() {
			siteHint, siteState := "关注到 PandaLive 官网", "关注"
			siteIcon := pandaFollowAdd
			login := m.account == "" || rm.Locked
			switch {
			case pending:
				siteHint, siteState, siteIcon = "处理中…", "处理中…", iconMore
			case login:
				siteHint, siteState = "去登录", "去登录"
				if rm.Locked {
					siteHint, siteState = "需要年龄验证", "需要年龄验证"
				}
			case followed:
				siteHint, siteState, siteIcon = "取消 PandaLive 官网关注", "已关注", iconFollow
			}
			if m.option(c, now, "site", siteIcon, "PandaLive 官网", siteHint, siteState, followed && !login, b.pending != "", "再次点击取消官网关注", "确认取关") {
				open = false
				if login {
					l.closePandaProfile()
					a.liveOpenAuthDialog(livepkg.PlatformPandaLive)
				} else {
					a.liveSetPandaBookmark(l, rm.RoomID, !followed)
				}
			}
			ui.Box(c).Height(1).Margin(0, 8).Background(pal.hairline)
			localHint, localState := "加入本地订阅", "添加"
			if local {
				localHint, localState = "移除本地订阅", "已订阅"
			}
			if m.option(c, now, "local:"+localID, iconFolder, "本地订阅", localHint, localState, local, l.follows == nil, "再次点击移除本地订阅", "确认移除") {
				open = false
				if !local {
					a.liveSubscribeSearchRoom(rm)
				} else if removed, err := l.follows.Remove(localID); err != nil || !removed {
					a.toast = tl("未能移除本地订阅")
				} else {
					l.linkPandaChannel(rm.RoomID, "")
					a.toast = tl("已移除本地订阅")
				}
			}
		})
	})
	if !open && b.menu == m {
		b.menu = nil
	}
}

func (m *pandaSaveMenu) option(c *ui.Context, now time.Time, id string, icon *ui.SVG, title, hint, state string, saved, disabled bool, confirmHint, confirmState string) bool {
	armed := saved && !disabled && m.confirm == id
	ink := liveRailInk()
	if armed {
		hint, state, ink = confirmHint, confirmState, douyinAccent
		c.After(m.until.Sub(now))
	}
	item := ui.ButtonBase(c.Key(m.key + ":" + id)).Row().Height(38).PaddingX(9).Gap(8).Radius(7).
		AlignItems(ui.Center).Label(tl(hint)).Tooltip(tl(hint)).Disabled(disabled)
	if armed {
		item.Background(ink.Alpha(0.10))
	} else if item.Hovered() {
		item.Background(pal.popoverHover)
	}
	item.Children(func() {
		ui.Icon(c, icon).Size(16, 16).TextColor(onOff(saved, ink, pal.muted))
		ui.Text(c, tl(title)).Grow(1).MinWidth(0).FontSize(12.5).FontWeight(550).SingleLine().TextColor(pal.strong)
		if saved && !armed {
			ui.Icon(c, iconLiveCheck).Size(12, 12).TextColor(ink)
		}
		ui.Text(c, tl(state)).FontSize(11.5).FontWeight(boldWeight(600)).SingleLine().TextColor(ink)
	})
	if !item.Clicked() || disabled {
		return false
	}
	if saved && !armed {
		m.confirm, m.until = id, now.Add(liveConfirmFor)
		return false
	}
	return true
}
