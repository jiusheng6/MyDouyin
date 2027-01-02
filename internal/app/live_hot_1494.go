package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
	livepkg "douyin/internal/live"
)

// liveHot is 热门, the sidebar's list of the most watched rooms on air of
// the platform chosen in the filter, or of all of them (#1494).
type liveHot struct {
	platform livepkg.Platform
	next     dy.Pager[livepkg.SearchRoom]
	rooms    []livepkg.SearchRoom
	at       time.Time // when the first page came
	busy     bool
	done     bool
	err      error
	gen      int
	list     ui.ListState
}

// Rooms go off air: a list opened again after this long is a new one.
const liveHotFresh = 5 * time.Minute

func (a *app) liveOpenHot() {
	l := a.ensureLive()
	l.sidebarCollapsed = false
	if l.platformFilter == livepkg.PlatformPandaLive { // its recommendations are its hot list
		a.livePandaBrowse(l.pandaAdultOnly)
		return
	}
	l.leaveDiscover()
	h := &l.hot
	l.shelf, l.confirmKey = liveDockHot, ""
	if h.platform != l.platformFilter || h.next == nil || !h.busy && a.clockNow().Sub(h.at) > liveHotFresh {
		a.liveReloadHot(l)
	}
}

func (a *app) liveReloadHot(l *liveApp) {
	h := &l.hot
	svc := l.service()
	if svc == nil {
		return
	}
	a.liveListRooms(h, l.platformFilter, svc.Hot(l.session, l.platformFilter, a.livePlatformsOff()...))
}

// liveListRooms starts h over with the rooms next pages through.
func (a *app) liveListRooms(h *liveHot, p livepkg.Platform, next dy.Pager[livepkg.SearchRoom]) {
	*h = liveHot{platform: p, gen: h.gen + 1, next: next}
	a.liveMoreHot(h)
}

func (a *app) liveMoreHot(h *liveHot) {
	if h.busy || h.done || h.next == nil {
		return
	}
	h.busy, h.err = true, nil
	gen, next := h.gen, h.next
	go func() {
		rooms, err := next()
		a.post(func() {
			if h.gen != gen {
				return
			}
			h.busy, h.err = false, err
			if len(h.rooms) == 0 {
				h.at = a.clockNow()
			}
			h.rooms = append(h.rooms, rooms...)
			h.done = err == nil && len(rooms) == 0
		})
	}()
}

func (a *app) liveDockState(l *liveApp) func(dockSpec) dockState {
	return func(sp dockSpec) dockState {
		if p, ok := strings.CutPrefix(sp.id, livePlatformDockID("")); ok {
			plat := livepkg.Platform(p)
			return dockState{on: l.platformFilter == plat, click: func() { a.liveFilterPlatform(plat) }}
		}
		if sp.root == liveDockHot {
			return dockState{on: l.shelf == liveDockHot, click: a.liveOpenHot}
		}
		return dockState{on: l.shelf == sp.root, click: func() { l.shelf, l.confirmKey = sp.root, "" }}
	}
}

// liveListTabs switch the sidebar between the subscriptions, 热门 and 历史.
func (a *app) liveListTabs(c *ui.Context, l *liveApp) {
	tabs := slices.DeleteFunc(a.shownDock(modeLive, modeDockCatalogs[modeLive], a.liveDockState(l)), func(it dockItem) bool { return !it.isPage })
	if len(tabs) == 1 && tabs[0].on {
		return // the other one hidden: nothing to switch to
	}
	ui.Row(c.Key("live-list-tabs")).Height(30).Padding(3).Gap(3).Radius(8).AlignItems(ui.Stretch).
		Background(pal.pillBg).Border(1, pal.pillBorder).Children(func() {
		tab := func(key, label string, on bool, pick func()) {
			b := ui.ButtonBase(c.Key(key)).Grow(1).Basis(0).Radius(6).Center().FocusRing(false).Label(tl(label)).Selected(on)
			switch {
			case on:
				b.Background(pal.accent.Alpha(0.2))
			case b.Hovered():
				b.Background(pal.hover)
			}
			b.Children(func() {
				ui.Text(c, tl(label)).FontSize(12).FontWeight(boldWeight(onOff(on, 700, 500))).
					TextColor(onOff(on, pal.accent, pal.text)).SingleLine()
			})
			if b.Clicked() {
				pick()
			}
		}
		for _, it := range tabs {
			tab("live-tab-"+it.id, it.label, it.on, it.click)
		}
	})
}

func liveHotError(p livepkg.Platform, err error) string {
	switch {
	case errors.Is(err, livepkg.ErrAdultLogin):
		return "平台只向已登录并完成成人认证的账号列出 19+ 直播，请在「账号」里登录后刷新"
	case errors.Is(err, dy.ErrNeedLogin):
		return "登录抖音账号后可查看抖音热门直播"
	case errors.Is(err, dy.ErrVerify):
		return "抖音需要安全验证，请先在抖音模式打开一次直播"
	case livepkg.Overseas(p) || p == livepkg.PlatformYouTube:
		return "连不上该平台，请检查设置里的海外代理"
	case errors.Is(err, context.DeadlineExceeded):
		return "请求超时，请重试"
	}
	return "请检查网络后重试"
}

func (a *app) liveHotRetry(c *ui.Context, h *liveHot, key string) {
	ui.Row(c).Gap(8).Children(func() {
		if ui.Button(c.Key(key), tl("重试")).Clicked() {
			a.liveMoreHot(h)
		}
		if errors.Is(h.err, dy.ErrNeedLogin) && !a.liveAnonymous && ui.Button(c.Key(key+"-login"), tl("扫码登录")).Clicked() {
			a.liveOpenAuthDialog(livepkg.PlatformDouyin)
		}
	})
}

// liveHotState stands in for h's rooms while there are none.
func (a *app) liveHotState(c *ui.Context, h *liveHot, key, none string, reload func()) {
	ui.Column(c.Key(key + "-state")).Grow(1).Center().Padding(20).Gap(8).Children(func() {
		switch {
		case h.err != nil:
			ui.Text(c, tl("热门直播加载失败")).FontSize(13.5).FontWeight(boldWeight(600)).TextColor(pal.muted)
			ui.Text(c, tl(liveHotError(h.platform, h.err))).FontSize(12).TextColor(pal.faint).TextAlign(ui.Center).MaxLines(3)
			a.liveHotRetry(c, h, key+"-retry")
		case h.done:
			ui.Text(c, tl(none)).FontSize(13.5).FontWeight(boldWeight(600)).TextColor(pal.muted)
			if ui.Button(c.Key(key+"-reload"), tl("刷新")).Clicked() {
				reload()
			}
		default:
			ui.Spinner(c).Size(22, 22).TextColor(pal.accent).Label(tl("正在加载热门直播"))
			ui.Text(c, tl("正在加载热门直播…")).FontSize(12).TextColor(pal.muted)
		}
	})
}

// liveHotFoot ends h's list, bringing the next page once it is in sight.
func (a *app) liveHotFoot(c *ui.Context, h *liveHot, key string) {
	if h.err == nil {
		a.liveMoreHot(h)
	}
	ui.Column(c.Key(key + "-foot")).Height(60).Center().Gap(4).Children(func() {
		switch {
		case h.err != nil:
			ui.Text(c, tl(liveHotError(h.platform, h.err))).FontSize(11.5).TextColor(pal.muted).SingleLine()
			a.liveHotRetry(c, h, key+"-more-retry")
		case h.done:
			ui.Text(c, tl("没有更多了")).FontSize(11.5).TextColor(pal.faint)
		default:
			ui.Spinner(c).Size(16, 16).TextColor(pal.accent).Label(tl("正在加载热门直播"))
		}
	})
}

func (a *app) liveHotShelf(c *ui.Context, l *liveApp) {
	h := &l.hot
	if len(h.rooms) == 0 {
		a.liveHotState(c, h, "live-hot", "暂时没有热门直播", func() { a.liveReloadHot(l) })
		return
	}
	rooms := h.rooms
	h.list.KeepOffset = true
	h.list.Key = func(row int) any {
		if row < len(rooms) {
			return liveSearchKey(rooms[row])
		}
		return "live-hot-foot"
	}
	ui.List(c.Key("live-hot-list"), &h.list, len(rooms)+1, func(row int) {
		if row < len(rooms) {
			a.liveDiscoverRow(c, l, rooms[row])
			return
		}
		a.liveHotFoot(c, h, "live-hot")
	}).Grow(1).Padding(6, 8)
}

// liveRoomThumb is a room's cover in the sidebar, its platform in the corner.
func liveRoomThumb(c *ui.Context, l *liveApp, rm livepkg.SearchRoom) {
	ui.Box(c).Size(74, 42).Shrink(0).Radius(6).Clip().Background(pal.pillBg).Children(func() {
		if l.img != nil && rm.Cover != "" {
			if bmp := l.img.getSized(rm.Cover, avatarEdge); bmp != nil {
				ui.Image(c, bmp).Size(74, 42).Fit(ui.Cover)
			}
		}
		livePlatformBadge(c, rm.Platform, 14).Absolute().Left(3).Top(3)
	})
}
