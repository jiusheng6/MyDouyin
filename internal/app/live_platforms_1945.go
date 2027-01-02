package app

import (
	"slices"

	"github.com/egoist/mygo/ui"

	livepkg "douyin/internal/live"
)

// 平台开关 (#1945): a platform switched off leaves the filter, 热门, 直播大厅,
// 全网搜索, the subscriptions and 历史记录, and is not asked for anything. They
// are the entries 设置 → 侧栏条目 hides, so either place shows the other's.
// What was subscribed to and watched there is kept.

const livePlatformOffNote = "关闭后不再搜索和推荐这个平台，它的订阅和历史也会收起"

// livePlatformsOff are the platforms switched off, in the filter's order.
func (a *app) livePlatformsOff() []livepkg.Platform {
	hidden := a.modeDockLayout(modeLive, modeDockCatalogs[modeLive])
	var off []livepkg.Platform
	for _, p := range liveFilterPlatforms {
		if hidden.isHidden(livePlatformDockID(p), nil) {
			off = append(off, p)
		}
	}
	return off
}

func (l *liveApp) platformOff(p livepkg.Platform) bool { return slices.Contains(l.off, p) }

func (l *liveApp) allPlatformsOff() bool { return len(l.off) == len(liveFilterPlatforms) }

// followsOff is how many subscriptions are on platforms switched off.
func (l *liveApp) followsOff() int {
	n := 0
	for _, ch := range l.follows.List() {
		if l.platformOff(ch.Platform) {
			n++
		}
	}
	return n
}

// liveSyncPlatforms brings l in line with the switches, wherever they were
// thrown: rooms of a platform switched off go at once, and the lists load
// again once the switches are put away, so throwing several asks only once.
func (a *app) liveSyncPlatforms(l *liveApp) {
	l.off = a.livePlatformsOff()
	h := &l.hall
	if len(l.off) > 0 {
		gone := func(r livepkg.SearchRoom) bool { return l.platformOff(r.Platform) }
		l.discoverResults = slices.DeleteFunc(l.discoverResults, gone)
		l.hot.rooms = slices.DeleteFunc(l.hot.rooms, gone)
		h.rooms.rooms = slices.DeleteFunc(h.rooms.rooms, gone)
		if l.platformOff(livepkg.PlatformDouyin) {
			l.discoverNeedVerify, l.discoverNeedLogin = false, false
		}
	}
	if l.platformOff(l.platformFilter) {
		a.liveFilterPlatform("")
	}
	if l.platformOff(h.rooms.platform) {
		h.path, h.expanded = nil, false
		h.rooms = liveHot{platform: a.liveHallPlatforms()[0], gen: h.rooms.gen + 1}
		if h.open {
			a.liveReloadHall(l)
		}
	}
	if l.platformMenu || a.settingsOpen || slices.Equal(l.off, l.listedOff) {
		return
	}
	back := slices.ContainsFunc(l.listedOff, func(p livepkg.Platform) bool { return !l.platformOff(p) })
	l.listedOff = l.off
	if l.hot.next != nil && l.hot.platform == "" {
		l.hot = liveHot{gen: l.hot.gen + 1}
		if l.shelf == liveDockHot {
			a.liveReloadHot(l)
		}
	}
	if h.rooms.next != nil && h.rooms.platform == "" {
		h.rooms = liveHot{gen: h.rooms.gen + 1}
		if h.open {
			a.liveReloadHall(l)
		}
	}
	if !back {
		return
	}
	if l.discoverOpen && l.platformFilter == "" {
		a.liveRunSearch(l.discoverKeyword)
	}
	if l.initialLoaded && a.liveWantsStatusPoll(l) {
		a.liveResyncAccounts()
	}
}

func (a *app) liveSwitchPlatform(p livepkg.Platform, on bool) {
	a.hideDockEntry(modeLive, modeDockCatalogs[modeLive], livePlatformDockID(p), !on)
}

func (a *app) liveAllPlatformsOn() {
	for _, p := range liveFilterPlatforms {
		a.liveSwitchPlatform(p, true)
	}
}

// livePlatformSwitches ends the platform filter with the button that opens
// the switches.
func (a *app) livePlatformSwitches(c *ui.Context, l *liveApp) {
	b := ui.ButtonBase(c.Key("live-plat-switches")).Row().Height(22).PaddingX(6).Gap(3.5).Radius(11).AlignItems(ui.Center).FocusRing(false).
		Label(tl("平台开关")).Tooltip(tl("选择显示哪些直播平台"))
	b.Background(onOff(l.platformMenu || b.Hovered(), pal.pillHoverBg, ui.Color{})).Border(1, pal.pillBorder).Children(func() {
		ui.Icon(c, iconSliders).Size(11, 11).TextColor(pal.muted)
		ui.Text(c, tl("平台")).FontSize(11).FontWeight(500).TextColor(pal.muted).SingleLine()
	})
	if b.Clicked() {
		l.platformMenu = !l.platformMenu
	}
	a.barPopover(c, "live-plat-menu", &l.platformMenu, func() ui.Element {
		return ui.PopoverBase(c.Key("live-plat-menu"), b, &l.platformMenu, func(panel ui.Element) {
			panel.AttachTo(b, ui.AnchorTopLeft, ui.AnchorBottomLeft).Margin(6, 0, 0, 0).Padding(10, 6, 6, 6).Width(232).
				Radius(12).Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 24, -6, pal.cardShadow)
			panel.Children(func() { a.livePlatformMenu(c, l) })
		})
	})
}

func (a *app) livePlatformMenu(c *ui.Context, l *liveApp) {
	off := a.livePlatformsOff() // thrown this frame too
	ui.Column(c).PaddingX(8).PaddingBottom(6).Gap(3).Children(func() {
		ui.Row(c).Height(20).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("直播平台")).FontSize(13).FontWeight(boldWeight(700)).TextColor(pal.strong).SingleLine().Grow(1)
			if len(off) > 0 {
				all := ui.ButtonBase(c.Key("live-plat-all")).Height(20).PaddingX(6).Radius(5).Center().FocusRing(false).Label(tl("全部开启"))
				if all.Hovered() {
					all.Background(pal.popoverHover)
				}
				if all.Children(func() {
					ui.Text(c, tl("全部开启")).FontSize(11).FontWeight(boldWeight(600)).TextColor(pal.accent).SingleLine()
				}).Clicked() {
					a.liveAllPlatformsOn()
				}
			}
		})
		ui.Text(c, tl("关闭的平台不再搜索和推荐，订阅和历史会保留")).FontSize(11).TextColor(pal.muted).MaxLines(2)
	})
	for _, p := range liveFilterPlatforms {
		on := !slices.Contains(off, p)
		row := ui.Row(c.Key("live-plat-row:" + string(p))).Height(30).PaddingX(8).Gap(8).Radius(7).AlignItems(ui.Center)
		if row.Hovered() {
			row.Background(pal.popoverHover)
		}
		row.Children(func() {
			livePlatformBadge(c, p, 16).Opacity(onOff(on, float32(1), 0.45))
			ui.Text(c, tl(livePlatformLabel(p))).FontSize(12.5).TextColor(onOff(on, pal.text, pal.faint)).SingleLine().Grow(1)
			if ui.Switch(c.Key("live-plat-on:"+string(p)), &on).Label(tl("显示 " + livePlatformLabel(p))).Changed() {
				a.liveSwitchPlatform(p, on)
			}
		})
	}
}

// liveAllPlatformsOff stands in for a list while every platform is off.
func (a *app) liveAllPlatformsOff(c *ui.Context, key string) {
	ui.Column(c.Key(key + "-all-off")).Grow(1).Center().Padding(20).Gap(8).Children(func() {
		ui.Text(c, tl("直播平台已全部关闭")).FontSize(13.5).FontWeight(boldWeight(600)).TextColor(pal.muted)
		ui.Text(c, tl("订阅和观看记录都还在，开启平台后重新显示")).FontSize(12).TextColor(pal.faint).TextAlign(ui.Center).MaxLines(3)
		if ui.Button(c.Key(key+"-all-on"), tl("开启全部平台")).Clicked() {
			a.liveAllPlatformsOn()
		}
	})
}
