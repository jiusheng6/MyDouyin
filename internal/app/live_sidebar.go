package app

import (
	"fmt"
	"slices"
	"strings"

	livepkg "douyin/internal/live"
	"douyin/internal/live/pandalive"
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

// The open stream is distinct from a hover, even under the pointer.
func (l *liveApp) liveRailRow(c *ui.Context, key string, p livepkg.Platform, id string) (ui.Element, *liveCell) {
	return l.liveRailBroadcastRow(c, key, liveChanDrag{Platform: p, RoomID: id})
}

func (l *liveApp) liveRailBroadcastRow(c *ui.Context, key string, target liveChanDrag) (ui.Element, *liveCell) {
	room := l.findOpenBroadcast(target)
	if room != nil && room.needsRoomRetry() {
		room = nil
	}
	row := ui.Column(c.Key(key)).Margin(1, 0).Padding(0, 8, 0, 10).Radius(9).AlignItems(ui.Stretch)
	switch {
	case room != nil:
		bg := liveSelectedSurface()
		if room.owner == nil && room.idx != l.focusedPlaySlot() {
			bg = pal.raised.Mix(bg, 0.55)
		}
		row.Background(bg)
	case row.Hovered():
		row.Background(pal.hover)
	}
	return row, room
}

// Keep the full title line available even when a room has all three badges.
// The extra line depends on the broadcast, not on hover or bookmark state.
type pandaRailTags struct {
	kind               livepkg.PandaRoomType
	password, recorded bool
	possible           bool
}

func railTags(room *liveCell, kind livepkg.PandaRoomType, password, active, recorded bool, title string) pandaRailTags {
	t := pandaRailTags{kind: kind, password: password}
	if active {
		if room != nil && room.plan.PandaReplay {
			recorded = true
		}
		t.recorded, t.possible = recorded, !recorded && pandalive.ReplayHint(title) != ""
	}
	return t
}

func (t pandaRailTags) visible() bool {
	return t.kind != "" || t.password || t.recorded || t.possible
}

func (l *liveApp) liveRailContent(c *ui.Context, row ui.Element, room *liveCell, tags pandaRailTags, open func(), contents func()) {
	extra := tags.visible()
	row.Height(onOff(extra, float32(74), 54)).Children(func() {
		liveRailEdge(c, room)
		ui.Row(c).Height(onOff(extra, float32(48), 54)).AlignItems(ui.Center).Gap(6).Children(contents)
		if !extra {
			return
		}
		// Align under the name; long English labels can also use the avatar gutter.
		inset := float32(42)
		wide := uiEnglish.Load() && room != nil && (tags.recorded || tags.possible) && (tags.kind != "" || tags.password)
		if wide {
			inset = 0
		}
		line := ui.ButtonBase(c.Key("room-tags")).Row().Height(20).PaddingStart(inset).Gap(4).
			AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(tl("进入直播间"))
		line.Children(func() {
			l.liveRailStatus(c, room, wide && tags.password && tags.kind != "")
			if tags.recorded || tags.possible {
				pandaReplayPill(c, tags.recorded)
			}
			pandaRoomBadge(c, tags.kind, tags.password, false)
		})
		if line.Clicked() {
			open()
		}
	})
}

func liveRailEdge(c *ui.Context, room *liveCell) {
	if room != nil {
		ui.Box(c).Absolute().Left(0).Top(8).Bottom(8).Width(3.5).Radius(2).
			Background(onOff(pal.dark, ui.Hex("#35d59f"), ui.Hex("#008764"))).PassThrough()
	}
}

func (l *liveApp) liveRailStatus(c *ui.Context, room *liveCell, iconOnly bool) {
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
	pill := ui.Row(c).Height(18).PaddingX(5).Radius(5).AlignItems(ui.Center).Gap(3).Shrink(0).
		Background(onOff(pal.dark, ui.Hex("#087759"), ui.Hex("#00775a")))
	if iconOnly {
		pill.Label(tl(label)).Tooltip(tl(label))
	}
	pill.Children(func() {
		icon := iconPlay
		if room.paused {
			icon = iconPause
		} else if room.owner != nil {
			icon = iconExternalWindow
		} else if room.loading {
			icon = iconMore
		}
		ui.Icon(c, icon).Size(9, 9).TextColor(white)
		if !iconOnly {
			ui.Text(c, tl(label)).SingleLine().FontSize(10.5).FontWeight(boldWeight(650)).TextColor(white)
		}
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
		ui.Text(c, "19+").FontSize(10.5).FontWeight(boldWeight(700)).TextColor(onOff(pal.dark, ui.Hex("#ffacc3"), ui.Hex("#b51443"))).SingleLine()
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
		ui.Text(c, tl(label)).FontSize(12).FontWeight(boldWeight(onOff(active, 700, 500))).
			TextColor(onOff(active, liveRailInk(), pal.muted)).SingleLine()
	})
	if t.Clicked() && !active {
		selectTab()
	}
}

// Balance the last row as platforms are added. It should never wrap one
// platform onto a row by itself or truncate PandaLive in a compact window.
func (a *app) livePlatformTabs(c *ui.Context, l *liveApp) {
	platforms := append([]livepkg.Platform{""}, a.liveShownPlatforms()...)
	total := len(platforms) + 1 // the switches end the last row
	rows := (total + 3) / 4
	for row, first := 0, 0; row < rows; row++ {
		count := (total - first + rows - row - 1) / (rows - row)
		ui.Row(c.Key(fmt.Sprintf("live-platforms-%d", row))).Gap(4).Children(func() {
			for _, p := range platforms[first:min(first+count, len(platforms))] {
				key, label := "pf:"+string(p), livePlatformLabel(p)
				if p == "" {
					key, label = "pf:all", "全平台"
				}
				liveFilterChip(c, key, p, label, l.platformFilter == p, liveRailInk(), func() {
					if p == "" || l.platformFilter != p {
						a.liveFilterPlatform(p)
					}
				})
			}
			if row == rows-1 {
				a.livePlatformSwitches(c, l)
			}
		})
		first += count
	}
}

// liveShownPlatforms are the platforms not hidden in the mode's dock settings.
func (a *app) liveShownPlatforms() []livepkg.Platform {
	off := a.livePlatformsOff()
	return slices.DeleteFunc(slices.Clone(liveFilterPlatforms), func(p livepkg.Platform) bool { return slices.Contains(off, p) })
}

func (a *app) liveListControls(c *ui.Context, l *liveApp) {
	n, total := l.liveCounts()
	ui.Row(c.Key("live-status-toolbar")).Height(28).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl(fmt.Sprintf("开播 %d/%d", n, total))).FontSize(12).FontWeight(boldWeight(650)).TextColor(pal.strong).SingleLine()
		if l.checking {
			ui.Spinner(c).Size(11, 11).TextColor(liveRailInk())
		}
		ui.Spacer(c)
		filter := ui.ButtonBase(c.Key("live-only-toggle")).Row().Height(24).Radius(6).Gap(4).PaddingX(6).AlignItems(ui.Center).Role(ui.RoleSwitch).Checked(l.onlyLive).Label(tl("仅看开播"))
		if l.onlyLive {
			filter.Background(liveSelectedSurface())
		} else if filter.Hovered() {
			filter.Background(pal.hover)
		}
		filter.Children(func() {
			ui.Box(c).Size(12, 12).Radius(4).Center().Border(1, onOff(l.onlyLive, liveRailInk(), pal.faint)).Background(onOff(l.onlyLive, liveRailInk(), pal.raised)).Children(func() {
				if l.onlyLive {
					ui.Icon(c, iconLiveCheck).Size(10, 10).TextColor(pal.raised)
				}
			})
			ui.Text(c, tl("仅看开播")).FontSize(11).FontWeight(500).TextColor(onOff(l.onlyLive, liveRailInk(), pal.muted)).SingleLine()
		})
		if filter.Clicked() {
			l.onlyLive = !l.onlyLive
		}
		label := onOff(l.sortCustom, "自定义", "开播序")
		sort := ui.ButtonBase(c.Key("live-sort-toggle")).Row().Height(24).PaddingX(6).Radius(6).Gap(3).AlignItems(ui.Center).
			Label(tl(label)).Tooltip(tl("切换开播优先排序或自定义固定排序"))
		if sort.Hovered() {
			sort.Background(pal.hover)
		}
		sort.Children(func() {
			ui.Icon(c, liveSortIcon).Size(12, 12).TextColor(pal.muted)
			ui.Text(c, tl(label)).FontSize(11).FontWeight(500).TextColor(pal.muted).SingleLine()
		})
		if sort.Clicked() {
			l.sortCustom = !l.sortCustom
		}
	})
}

var liveSortIcon = strokeIcon(`<path d="M4 5h11M4 10h8M4 15h5M17 10v10m-4-4 4 4 4-4"/>`)

func liveFooterButton(c *ui.Context, key, label string) bool {
	b := ui.ButtonBase(c.Key(key)).Height(26).Grow(1).Basis(0).Radius(6).Center().Label(tl(label))
	if b.Hovered() {
		b.Background(pal.hover)
	}
	b.Children(func() { ui.Text(c, tl(label)).FontSize(11.5).FontWeight(500).TextColor(pal.muted).SingleLine() })
	return b.Clicked()
}

func liveSelectedSurface() ui.Color { return onOff(pal.dark, ui.Hex("#103c34"), ui.Hex("#daf6eb")) }
