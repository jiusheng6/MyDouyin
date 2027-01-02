package app

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hub"
	livepkg "douyin/internal/live"
)

// liveOnAirFor is how long a room that went live at start has been on air by
// now, "" where its platform does not say.
func liveOnAirFor(start, now time.Time) string {
	d := now.Sub(start)
	if start.IsZero() || d < -time.Minute {
		return ""
	}
	m := max(int(d/time.Minute), 1)
	switch h := m / 60; {
	case h >= 24:
		return fmt.Sprintf("%dd%dh", h/24, h%24)
	case h > 0:
		return fmt.Sprintf("%dh%02dm", h, m%60)
	}
	return fmt.Sprintf("%dm", m)
}

// liveWatched is a room of 历史记录. ids are its records in the hub's
// timeline: a YouTube channel has one for each broadcast watched.
type liveWatched struct {
	room liveChanDrag
	ids  []string
	at   time.Time
}

// liveHistory is the live rooms watched on p, on every platform when "", each
// once, the last watched first. The hub's timeline keeps them (recordItem).
func (a *app) liveHistory(p livepkg.Platform) []liveWatched {
	var out []liveWatched
	seen := map[string]int{}
	off := a.livePlatformsOff()
	for _, it := range a.hub.RecentOf(hub.Live) {
		room, ok := liveDecodeHubID(it.ID)
		if !ok || p != "" && room.Platform != p || slices.Contains(off, room.Platform) {
			continue
		}
		key := livepkg.ChannelDedupKey(livepkg.Channel{Platform: room.Platform, RoomID: room.RoomID})
		if i, dup := seen[key]; dup {
			out[i].ids = append(out[i].ids, it.ID)
			continue
		}
		seen[key] = len(out)
		room.VideoID = "" // the channel's stream now, not the one watched then
		room.Title, room.Name, room.Cover = it.Title, it.Author, it.Cover
		out = append(out, liveWatched{room: room, ids: []string{it.ID}, at: it.WatchedAt})
	}
	return out
}

func (a *app) liveForget(w liveWatched) {
	for _, id := range w.ids {
		a.forgetHubItem(hub.Item{Source: hub.Live, ID: id})
	}
}

func (a *app) liveHistoryBar(c *ui.Context, l *liveApp) {
	ui.Row(c.Key("live-history-bar")).Height(24).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl("最近看过的直播间，点击即看")).FontSize(11.5).TextColor(pal.muted).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		p := l.platformFilter
		if len(a.liveHistory(p)) == 0 {
			return
		}
		// The key names the platform: a click that asked about one never clears another.
		a.liveConfirmBtn(c, l, "live-history-clear:"+string(p), iconLiveTrash, 24, "清空历史记录", func() {
			if p == "" {
				a.clearHubHistory(hub.Live)
				return
			}
			for _, w := range a.liveHistory(p) {
				a.liveForget(w)
			}
		})
	})
}

func (a *app) liveHistoryShelf(c *ui.Context, l *liveApp) {
	rooms := a.liveHistory(l.platformFilter)
	if len(rooms) == 0 {
		title, hint := "还没有观看记录", "看过的直播间会出现在这里"
		switch {
		case a.incognitoFor(hub.Live):
			title, hint = "无痕模式已开启", "无痕模式下不记录，已有记录暂时隐藏"
		case l.platformFilter != "":
			hint = "这个平台还没有观看记录"
		}
		ui.Column(c.Key("live-history-none")).Grow(1).Center().Padding(20).Gap(8).Children(func() {
			ui.Text(c, tl(title)).FontSize(13.5).FontWeight(boldWeight(600)).TextColor(pal.muted)
			ui.Text(c, tl(hint)).FontSize(12).TextColor(pal.faint).TextAlign(ui.Center).MaxLines(3)
		})
		return
	}
	l.historyList.Key = func(row int) any { return rooms[row].ids[0] }
	l.historyList.KeepOffset = true // a room watched again goes above, in view at the top
	ui.List(c.Key("live-history-list"), &l.historyList, len(rooms), func(row int) {
		a.liveHistoryRow(c, l, rooms[row])
	}).Grow(1).Padding(6, 8)
}

func (a *app) liveHistoryRow(c *ui.Context, l *liveApp, w liveWatched) {
	room := w.room
	key := "seen:" + w.ids[0]
	name := firstNonEmptyStr(room.Name, room.Title, room.RoomID)
	playing := l.isChannelPlaying(livepkg.Channel{Platform: room.Platform, RoomID: room.RoomID})
	row := ui.Row(c.Key(key)).Height(54).Margin(2, 0).Padding(0, 8).Gap(6).Radius(9).AlignItems(ui.Center).
		Border(1, onOff(playing, pal.cardBorder, pal.hairline))
	hovered := row.Hovered()
	row.Background(onOff(hovered, pal.hover, pal.bg.Alpha(0.32))).Children(func() {
		openInTab := func(bg bool) { a.browserOpenLiveRoomTab(room, bg) }
		open := ui.ButtonBase(c.Key(key + ":open")).Row().Grow(1).MinWidth(0).Height(46).Gap(9).
			AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(rawStr(name)).
			Tooltip(tl("点击观看，或直接拖入右侧画面分区")).
			Drag(room).ContextMenu(a.liveRoomMenu(room, openInTab))
		a.browserCardInput(open, openInTab)
		open.Children(func() {
			liveRoomThumb(c, l, livepkg.SearchRoom{Platform: room.Platform, Cover: room.Cover})
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				rawText(c, name).FontSize(12.5).FontWeight(boldWeight(600)).TextColor(pal.strong).SingleLine()
				rawText(c, firstNonEmptyStr(room.Title, "#"+room.RoomID)).FontSize(11).TextColor(pal.muted).SingleLine()
			})
		})
		if open.Clicked() && !a.browserHandleCardClick(open, openInTab) {
			a.liveOpenVideoInSlot(l.targetPlaySlot(), room)
		}
		switch {
		case hovered:
			liveIconActionBtn(c, key+":forget", iconClose, "从历史记录移除", false, func() { a.liveForget(w) })
		case playing:
			ui.Text(c, tl("播放中")).FontSize(10.5).FontWeight(boldWeight(600)).TextColor(pal.accent).SingleLine().Shrink(0)
		default:
			ui.Text(c, tl(hubWhen(w.at, a.clockNow()))).FontSize(10.5).TextColor(pal.faint).SingleLine().Shrink(0)
		}
	})
}
