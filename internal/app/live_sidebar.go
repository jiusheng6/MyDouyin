package app

import (
	"fmt"
	"strings"

	livepkg "douyin/internal/live"
	"github.com/egoist/mygo/ui"
)

func init() {
	enText["切回正在观看的直播间"] = "Focus the open stream"
	enText["独立窗"] = "Pop-out"
	enText["画面 %d"] = "Pane %d"
}

func liveRailSurface() ui.Color {
	return onOff(pal.dark, ui.Hex("#262830"), pal.bg)
}

func liveRailInk() ui.Color {
	return onOff(pal.dark, ui.Hex("#69e6bc"), ui.Hex("#00664e"))
}

// The open stream is distinct from a hover, even under the pointer. Preserve
// the same hit area and row height when actions or state labels appear.
func (l *liveApp) liveRailRow(c *ui.Context, key string, p livepkg.Platform, id string) (ui.Element, *liveCell) {
	room := l.findOpenRoom(p, id)
	if room != nil && room.needsRoomRetry() {
		room = nil
	}
	row := ui.Row(c.Key(key)).Height(54).Margin(1, 0).Padding(0, 8, 0, 10).Gap(6).Radius(9).AlignItems(ui.Center)
	switch {
	case room != nil:
		bg := onOff(pal.dark, ui.Hex("#103c34"), ui.Hex("#daf6eb"))
		if room.owner == nil && room.idx != l.focusedPlaySlot() {
			bg = pal.raised.Mix(bg, 0.55)
		}
		row.Background(bg)
	case row.Hovered():
		row.Background(pal.hover)
	}
	return row, room
}

func liveRailEdge(c *ui.Context, room *liveCell) {
	if room != nil {
		ui.Box(c).Absolute().Left(0).Top(8).Bottom(8).Width(3.5).Radius(2).
			Background(onOff(pal.dark, ui.Hex("#35d59f"), ui.Hex("#008764"))).PassThrough()
	}
}

func (l *liveApp) liveRailStatus(c *ui.Context, room *liveCell) {
	if room == nil {
		return
	}
	label := "播放中"
	switch {
	case room.paused:
		label = "已暂停"
	case room.loading:
		label = "加载中…"
	case room.owner != nil:
		label = "独立窗"
	case l.layout.visibleCount() > 1:
		label = fmt.Sprintf("画面 %d", room.idx+1)
	}
	ui.Row(c).Height(17).PaddingX(5).Radius(5).AlignItems(ui.Center).Gap(3).Shrink(0).
		Background(onOff(pal.dark, ui.Hex("#087759"), ui.Hex("#00775a"))).Children(func() {
		icon := iconPlay
		if room.paused {
			icon = iconPause
		} else if room.owner != nil {
			icon = iconExternalWindow
		}
		ui.Icon(c, icon).Size(9, 9).TextColor(white)
		ui.Text(c, tl(label)).SingleLine().FontSize(10.5).FontWeight(650).TextColor(white)
	})
}

func liveRailMeta(rm livepkg.SearchRoom) string {
	title, category := strings.TrimSpace(rm.Title), strings.TrimSpace(rm.Category)
	// PandaLive exposes short machine codes here. Don't spend the first
	// part of every title line on them. Keep the original room name intact.
	if rm.Platform == livepkg.PlatformPandaLive {
		return firstNonEmptyStr(title, "#"+rm.RoomID)
	}
	if category != "" && title != "" && title != category {
		return category + " · " + title
	}
	return firstNonEmptyStr(title, category, "#"+rm.RoomID)
}

func liveRailAge(c *ui.Context) {
	ui.Box(c).Height(16).PaddingX(4).Radius(4).Shrink(0).Center().
		Background(onOff(pal.dark, ui.Hex("#542336"), ui.Hex("#ffe6ed"))).Children(func() {
		ui.Text(c, "19+").FontSize(10.5).FontWeight(700).TextColor(onOff(pal.dark, ui.Hex("#ffacc3"), ui.Hex("#b51443"))).SingleLine()
	})
}

func livePandaTab(c *ui.Context, key, label string, active bool, selectTab func()) {
	t := ui.ButtonBase(c.Key(key)).Height(26).Grow(1).Basis(0).MinWidth(0).Center().FocusRing(false).
		Radius(6).Label(tl(label)).Role(ui.RoleTab).AccessSelected(active)
	if active {
		t.Background(pal.raised).Border(1, pal.cardBorder)
	} else if t.Hovered() {
		t.Background(pal.hover)
	}
	t.Children(func() {
		ui.Text(c, tl(label)).FontSize(12).FontWeight(onOff(active, 700, 500)).
			TextColor(onOff(active, liveRailInk(), pal.muted)).SingleLine()
	})
	if t.Clicked() && !active {
		selectTab()
	}
}
