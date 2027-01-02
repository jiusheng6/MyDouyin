package app

import (
	"context"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/dy"
	livepkg "douyin/internal/live"
)

// liveHall is 直播大厅, a platform's rooms on air as cards where the rooms
// play, by area or by a search (#1680).
type liveHall struct {
	open     bool
	rooms    liveHot
	areas    map[livepkg.Platform][]livepkg.Area // an entry without areas is being asked for, or has none
	path     []livepkg.Area                      // the area listed, under those holding it; none is 推荐
	expanded bool                                // the deepest areas are all laid out
	query    string
	box      ui.Handle
	found    string // the words the rooms were searched by
}

const liveHallCard = 200 // a card is at least this wide

// liveHallPlatforms are the hall's tabs: 全部 last, as it waits on every
// platform and has no areas. PandaLive has a gallery of its own.
func (a *app) liveHallPlatforms() []livepkg.Platform {
	shown := slices.DeleteFunc(a.liveShownPlatforms(), func(p livepkg.Platform) bool { return p == livepkg.PlatformPandaLive })
	return append(shown, "")
}

func (a *app) liveToggleHall() {
	l := a.ensureLive()
	h := &l.hall
	h.open = !h.open
	switch {
	case !h.open:
	case h.rooms.next == nil:
		h.rooms.platform = l.platformFilter
		if h.rooms.platform == "" || h.rooms.platform == livepkg.PlatformPandaLive {
			h.rooms.platform = a.liveHallPlatforms()[0]
		}
		a.liveReloadHall(l)
	case !h.rooms.busy && a.clockNow().Sub(h.rooms.at) > liveHotFresh:
		a.liveReloadHall(l)
	}
}

// liveReloadHall lists the rooms of the platform, area or search chosen from
// the start.
func (a *app) liveReloadHall(l *liveApp) {
	h := &l.hall
	svc := l.service()
	if svc == nil {
		return
	}
	p, off := h.rooms.platform, a.livePlatformsOff()
	a.liveLoadAreas(l, svc, p)
	next := svc.Hot(l.session, p, off...)
	switch {
	case h.found != "":
		next = liveSearchPager(l.session, svc, h.found, p, off)
	case len(h.path) > 0:
		next = svc.AreaRooms(l.session, p, h.path[len(h.path)-1].ID)
	}
	a.liveListRooms(&h.rooms, p, next)
}

// liveSearchPager is a search as a list of one page.
func liveSearchPager(ctx context.Context, svc liveService, keyword string, p livepkg.Platform, off []livepkg.Platform) dy.Pager[livepkg.SearchRoom] {
	done := false
	return func() ([]livepkg.SearchRoom, error) {
		if done {
			return nil, nil
		}
		ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
		defer cancel()
		rooms, err := svc.Search(ctx, keyword, p, off...)
		if len(rooms) > 0 {
			err = nil // from the platforms that answered
		}
		done = err == nil
		return rooms, err
	}
}

// liveLoadAreas asks for p's areas once; a failed answer is asked for again
// with the next list.
func (a *app) liveLoadAreas(l *liveApp, svc liveService, p livepkg.Platform) {
	h := &l.hall
	if _, asked := h.areas[p]; asked || p == "" {
		return
	}
	if h.areas == nil {
		h.areas = map[livepkg.Platform][]livepkg.Area{}
	}
	h.areas[p] = nil
	go func() {
		ctx, cancel := context.WithTimeout(l.session, 12*time.Second)
		areas, err := svc.Areas(ctx, p)
		cancel()
		a.post(func() {
			if err != nil {
				log.Printf("mylive: %s areas: %v", p, err)
				delete(h.areas, p)
				return
			}
			h.areas[p] = areas
		})
	}()
}

func (a *app) livePickHallPlatform(l *liveApp, p livepkg.Platform) {
	l.hall.rooms.platform, l.hall.path, l.hall.expanded = p, nil, false
	a.liveReloadHall(l)
}

// livePickArea lists the area at the end of path. One that only holds others
// stands for its first.
func (a *app) livePickArea(l *liveApp, path []livepkg.Area) {
	if n := len(path); n > 0 && path[n-1].ID == "" {
		path = append(path, path[n-1].Children[0])
	}
	l.hall.path = path
	a.liveReloadHall(l)
}

// liveSearchHall searches the hall's platform, or opens the room a link typed
// in its box leads to.
func (a *app) liveSearchHall(l *liveApp) {
	h := &l.hall
	words := strings.TrimSpace(h.query)
	if livepkg.IsDirectLinkOrCommand(words) {
		h.query, l.rawInput = "", words
		a.liveSubmitInput()
		return
	}
	h.found = words
	a.liveReloadHall(l)
}

func (a *app) liveHallButton(c *ui.Context, l *liveApp, label bool) {
	on := l.hall.open
	name := onOff(on, onOff(a.livePlaying(), "返回播放", "关闭大厅"), "直播大厅")
	b := ui.ButtonBase(c.Key("live-hall-toggle")).Row().Height(30).PaddingX(onOff(label, float32(10), 7)).Gap(5).Radius(8).
		AlignItems(ui.Center).FocusRing(false).Label(tl(name)).Tooltip(tl(name))
	b.Background(onOff(on, pal.accent.Alpha(0.18), onOff(b.Hovered(), pal.pillHoverBg, pal.pillBg))).
		Border(1, onOff(on, pal.accent.Alpha(0.5), pal.pillBorder)).Children(func() {
		ui.Icon(c, iconCompass).Size(14, 14).TextColor(onOff(on, pal.accent, pal.text))
		if label {
			ui.Text(c, tl(name)).FontSize(11.5).FontWeight(boldWeight(600)).TextColor(onOff(on, pal.accent, pal.text)).SingleLine()
		}
	})
	if b.Clicked() {
		a.liveToggleHall()
	}
}

func (a *app) liveHallView(c *ui.Context, l *liveApp) {
	h := &l.hall
	ui.Column(c.Key("live-hall")).Fill().Radius(10).Clip().Background(pal.raised).Children(func() {
		ui.Row(c.Key("live-hall-bar")).Height(52).PaddingX(14).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.ScrollHorizontal(c.Key("live-hall-platforms")).Grow(1).MinWidth(0).Height(34).Gap(4).AlignItems(ui.Center).Children(func() {
				for _, p := range a.liveHallPlatforms() {
					if a.liveHallTab(c, p, p == h.rooms.platform) {
						a.livePickHallPlatform(l, p)
					}
				}
			})
			focused := c.Focused(h.box)
			ui.Row(c.Key("live-hall-search")).Width(220).Shrink(1).MinWidth(120).Height(32).Padding(0, 4, 0, 10).Gap(6).Radius(16).AlignItems(ui.Center).
				Background(onOff(focused, pal.searchFocus, pal.searchTint)).Border(1, onOff(focused, pal.focusBorder, pal.searchBorder)).Children(func() {
				in := ui.TextInputBase(c.Key("live-hall-query"), &h.query).Bind(&h.box).Grow(1).MinWidth(0).FontSize(12).
					Placeholder(tl("搜索主播、房间或粘贴链接")).Label(tl("搜索直播大厅"))
				if h.query != "" && iconButton(c.Key("live-hall-clear"), iconClose, 10, pal.muted, "清空").Clicked() {
					h.query = ""
				}
				if iconButton(c.Key("live-hall-go"), iconSearch, 12, pal.muted, "搜索").Clicked() || in.Submitted() {
					a.liveSearchHall(l)
				}
			})
			if iconButton(c.Key("live-hall-refresh"), iconRefresh, 14, pal.muted, "刷新直播大厅").Clicked() {
				a.liveReloadHall(l)
			}
		})
		if h.found != "" {
			ui.Row(c.Key("live-hall-found")).Height(34).PaddingX(16).Gap(10).AlignItems(ui.Center).Children(func() {
				rawText(c, fmt.Sprintf(tl("「%s」的搜索结果"), h.found)).FontSize(13).FontWeight(boldWeight(600)).TextColor(pal.strong).SingleLine().Shrink(1).MinWidth(0)
				if a.biliPill(c, "live-hall-back", "返回大厅", false) {
					h.found, h.query = "", ""
					a.liveReloadHall(l)
				}
			})
		} else {
			a.liveHallAreas(c, l)
		}
		a.liveHallGrid(c, l)
	})
}

func (a *app) liveHallTab(c *ui.Context, p livepkg.Platform, on bool) bool {
	label := "全部"
	if p != "" {
		label = livePlatformLabel(p)
	}
	b := ui.ButtonBase(c.Key("live-hall-tab:" + string(p))).Row().Height(32).PaddingX(12).Gap(6).Radius(10).AlignItems(ui.Center).
		FocusRing(false).Label(tl(label)).Selected(on)
	switch {
	case on:
		b.Background(pal.accent)
	case b.Hovered():
		b.Background(pal.hover)
	}
	b.Children(func() {
		if p != "" {
			ui.Image(c, livePlatformLogo(p)).Size(15, 15).Fit(ui.Contain)
		}
		ui.Text(c, tl(label)).FontSize(13).FontWeight(boldWeight(onOff(on, 700, 500))).TextColor(onOff(on, white, pal.text)).SingleLine()
	})
	return b.Clicked()
}

// liveHallAreas has the headings as tabs, and a line of pills for each level
// under the one chosen.
func (a *app) liveHallAreas(c *ui.Context, l *liveApp) {
	h := &l.hall
	nodes := h.areas[h.rooms.platform]
	if len(nodes) == 0 {
		return
	}
	is := func(level int, area livepkg.Area) bool {
		return level < len(h.path) && h.path[level].ID == area.ID && h.path[level].Name == area.Name
	}
	ui.ScrollHorizontal(c.Key("live-hall-groups")).Height(38+barGutter).Shrink(0).Padding(0, 16, barGutter, 16).Gap(16).Children(func() {
		if a.biliUnderlineTab(c, "live-hall-rec", "推荐", len(h.path) == 0) {
			a.livePickArea(l, nil)
		}
		for _, area := range nodes {
			if a.biliUnderlineTab(c, "live-hall-group:"+area.Name, area.Name, is(0, area)) {
				h.expanded = false
				a.livePickArea(l, []livepkg.Area{area})
			}
		}
	})
	for level, chosen := range h.path {
		if len(chosen.Children) == 0 {
			return
		}
		above := h.path[: level+1 : level+1]
		deepest := level == len(h.path)-1 || len(h.path[level+1].Children) == 0
		pills := func() {
			if chosen.ID != "" && a.biliPill(c, fmt.Sprintf("live-hall-all-%d", level), "全部", len(h.path) == level+1) {
				a.livePickArea(l, above)
			}
			for _, area := range chosen.Children {
				if a.biliPill(c, fmt.Sprintf("live-hall-area-%d:%s", level, area.ID), area.Name, is(level+1, area)) {
					a.livePickArea(l, append(above, area))
				}
			}
		}
		ui.Row(c.Key(fmt.Sprintf("live-hall-areas-%d", level))).Shrink(0).Padding(0, 16, 2, 16).Gap(10).AlignItems(ui.Start).Children(func() {
			if h.expanded && deepest {
				ui.Scroll(c.Key("live-hall-areas-laid")).Grow(1).MinWidth(0).MaxHeight(180).Children(func() {
					ui.Row(c).Wrap().Gap(8).Padding(0, barGutter, 8, 0).Children(pills)
				})
			} else {
				ui.ScrollHorizontal(c.Key("live-hall-areas-strip")).Grow(1).MinWidth(0).Height(30 + barGutter).PaddingBottom(barGutter).Gap(8).AlignItems(ui.Center).Children(pills)
			}
			if deepest && len(chosen.Children) > 8 && a.biliPill(c, "live-hall-areas-more", onOff(h.expanded, "收起 ▴", "更多 ▾"), h.expanded) {
				h.expanded = !h.expanded
			}
		})
	}
}

func (a *app) liveHallGrid(c *ui.Context, l *liveApp) {
	h := &l.hall.rooms
	if l.allPlatformsOff() {
		a.liveAllPlatformsOff(c, "live-hall")
		return
	}
	if len(h.rooms) == 0 {
		a.liveHotState(c, h, "live-hall", onOff(l.hall.found != "", "未找到相关直播间", "这里暂时没有直播"), func() { a.liveReloadHall(l) })
		return
	}
	const gap, inset = 16, 16
	winW, _ := a.roomSize(c)
	width := winW - 2*inset - barGutter - onOff(l.sidebarCollapsed, float32(12), 301) - onOff(l.chatOpen, float32(314), 0)
	cols := max(2, int((width+gap)/(liveHallCard+gap)))
	rooms := h.rooms
	rows := (len(rooms) + cols - 1) / cols
	h.list.KeepOffset = true
	h.list.Key = func(row int) any {
		if row < rows {
			return liveSearchKey(rooms[row*cols])
		}
		return "live-hall-foot"
	}
	ui.List(c.Key("live-hall-list"), &h.list, rows+1, func(row int) {
		if row == rows {
			a.liveHotFoot(c, h, "live-hall")
			return
		}
		ui.Row(c).Padding(0, inset+barGutter, 18, inset).Gap(gap).AlignItems(ui.Start).Children(func() {
			for i := row * cols; i < (row+1)*cols; i++ {
				if i < len(rooms) {
					a.liveHallRoom(c, l, rooms[i])
				} else {
					ui.Box(c).Grow(1).Basis(0).MinWidth(0)
				}
			}
		})
	}).Grow(1).Padding(4, 0, 0, 0)
}

// liveAdultBadge marks a 19+ room before its name, as the platforms do (#2005).
func liveAdultBadge(c *ui.Context) {
	ui.Row(c).Height(15).PaddingX(4).Radius(4).Shrink(0).AlignItems(ui.Center).Background(ui.Hex("#c2413b").Alpha(0.14)).
		Border(1, ui.Hex("#c2413b").Alpha(0.38)).Children(func() {
		rawText(c, "19+").FontSize(9.5).FontWeight(boldWeight(700)).TextColor(onOff(pal.dark, ui.Hex("#f0918b"), ui.Hex("#b3362f"))).SingleLine()
	})
}

// liveHallRoom is a room's card: its picture with the viewers in the corner,
// then who is on air and with what.
func (a *app) liveHallRoom(c *ui.Context, l *liveApp, rm livepkg.SearchRoom) {
	key := "hall:" + liveSearchKey(rm)
	ch, subbed := l.isChannelSubscribed(rm.Platform, rm.RoomID)
	playing := l.isChannelPlaying(livepkg.Channel{Platform: rm.Platform, RoomID: rm.RoomID})
	room := liveChanDrag{
		Platform: rm.Platform, RoomID: rm.RoomID, VideoID: rm.VideoID,
		Name: firstNonEmptyStr(rm.Anchor, rm.Title), Title: rm.Title, Cover: rm.Cover, ChanID: ch.ID,
	}
	onAir := rm.State == livepkg.StateLive || rm.State == livepkg.StateReplay
	card := ui.Column(c.Key(key)).Grow(1).Basis(0).MinWidth(0).Gap(8)
	hovered := card.Hovered()
	card.Children(func() {
		openInTab := func(bg bool) { a.browserOpenLiveRoomTab(room, bg) }
		open := func(b ui.Element) {
			if b.Clicked() && !a.browserHandleCardClick(b, openInTab) {
				a.liveOpenVideoInSlot(l.targetPlaySlot(), room)
			}
		}
		cover := ui.ButtonBase(c.Key("cover")).AspectRatio(16.0/9.0).Radius(10).Clip().FocusRing(false).Background(pal.well).
			Border(onOff(playing, float32(2), 1), onOff(playing, pal.accent, onOff(hovered, pal.cardHoverBd, pal.cardBorder))).
			Label(rawStr(room.Name)).Drag(room).ContextMenu(a.liveRoomMenu(room, openInTab))
		a.browserCardInput(cover, openInTab)
		cover.Children(func() {
			url := rm.Cover
			if rm.Platform == livepkg.PlatformBili {
				url = bili.ResizeImageURL(url, 640, 360)
			}
			if l.img != nil && url != "" {
				if bmp := l.img.getSized(url, coverEdge); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
				}
			}
			badge := func(draw func()) ui.Element {
				return ui.Row(c).Absolute().Height(20).PaddingX(7).Gap(4).Radius(10).AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.58)).Children(draw)
			}
			text := func(s string) { rawText(c, s).FontSize(11).FontWeight(boldWeight(600)).TextColor(white).SingleLine() }
			if heat := formatLiveViewerCount(rm.Online, rm.OnlineText); heat != "" || !onAir {
				badge(func() {
					if onAir {
						ui.Icon(c, iconUser).Size(10, 10).TextColor(white)
						text(heat)
					} else {
						text(tl("未开播"))
					}
				}).Top(7).Right(7)
			}
			if rm.Category != "" {
				badge(func() { text(rm.Category) }).Bottom(7).Left(7)
			}
		})
		open(cover)
		ui.Row(c).Gap(9).AlignItems(ui.Center).Children(func() {
			info := ui.ButtonBase(c.Key("info")).Row().Grow(1).MinWidth(0).Gap(9).AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).
				Label(rawStr(firstNonEmptyStr(rm.Title, rm.Anchor))).ContextMenu(a.liveRoomMenu(room, openInTab))
			a.browserCardGesture(info, openInTab)
			info.Children(func() {
				liveAnchorFace(c, l, rm.Platform, rm.Avatar, 34, true, false)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
						if rm.IsAdult {
							liveAdultBadge(c)
						}
						rawText(c, firstNonEmptyStr(rm.Title, rm.Anchor)).FontSize(13).FontWeight(boldWeight(700)).
							TextColor(onOff(hovered, pal.accent, pal.strong)).SingleLine().Shrink(1).MinWidth(0)
					})
					rawText(c, rm.Anchor).FontSize(11.5).TextColor(pal.muted).SingleLine()
				})
			})
			open(info)
			if hovered || subbed {
				a.liveSubscribeButton(c, key, rm, subbed)
			}
		})
	})
}
