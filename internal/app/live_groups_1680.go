package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	livepkg "douyin/internal/live"
)

var (
	iconLiveFolderPlus = strokeIcon(`<path d="M3 7.5A2.5 2.5 0 0 1 5.5 5H9l2 2.5h7.5A2.5 2.5 0 0 1 21 10v7.5a2.5 2.5 0 0 1-2.5 2.5h-13A2.5 2.5 0 0 1 3 17.5z"/><path d="M12 11v5M9.5 13.5h5"/>`)
	iconLiveFoldAll    = strokeIcon(`<path d="m7 20 5-5 5 5M7 4l5 5 5-5"/>`)
	iconLiveUnfoldAll  = strokeIcon(`<path d="m7 15 5 5 5-5M7 9l5-5 5 5"/>`)
)

// liveGroup is a group of the subscriptions as the sidebar lists it (#1680).
type liveGroup struct {
	name     string // "" is the channels without a group
	channels []livepkg.Channel
	onAir    int
	folded   bool
	up, down string // the groups listed next to it that it can trade places with, "" for none
}

// liveGroupDrag carries a group by its heading onto the one whose place it takes.
type liveGroupDrag struct{ name string }

func (g liveGroup) title() string {
	if g.name == "" {
		return tl("未分组")
	}
	return liveGroupTitle(g.name)
}

// groupedChannels sorts the channels listed into their groups. The filters
// leave out the groups they empty, and a search opens those it finds in.
func (l *liveApp) groupedChannels() []liveGroup {
	keyword := l.filterKeyword()
	narrowed := keyword != "" || l.onlyLive || l.platformFilter != ""
	folded := l.follows.CollapsedGroups()
	var groups []liveGroup
	at := map[string]int{}
	for _, name := range append(l.follows.Groups(), "") {
		if name != "全部" {
			at[name] = len(groups)
			groups = append(groups, liveGroup{name: name, folded: keyword == "" && slices.Contains(folded, name)})
		}
	}
	for _, ch := range l.filteredChannels() {
		i, ok := at[ch.Group]
		if !ok {
			i = at[""]
		}
		g := &groups[i]
		g.channels = append(g.channels, ch)
		if st, _ := l.roomStatus(ch); st.State == livepkg.StateLive || st.State == livepkg.StateReplay {
			g.onAir++
		}
	}
	groups = slices.DeleteFunc(groups, func(g liveGroup) bool {
		return len(g.channels) == 0 && (narrowed || g.name == "")
	})
	for i := 1; i < len(groups) && groups[i].name != ""; i++ { // 未分组 stays last
		groups[i-1].down, groups[i].up = groups[i].name, groups[i-1].name
	}
	return groups
}

func (l *liveApp) foldGroup(name string, fold bool) {
	folded := slices.DeleteFunc(l.follows.CollapsedGroups(), func(g string) bool { return g == name })
	if fold {
		folded = append(folded, name)
	}
	_ = l.follows.SetCollapsedGroups(folded)
}

// liveGroupBar is the line over the subscriptions that adds and folds groups.
func (a *app) liveGroupBar(c *ui.Context, l *liveApp) {
	ui.Row(c.Key("live-group-bar")).Height(24).Gap(4).AlignItems(ui.Center).Children(func() {
		if l.addingGroup {
			ui.Row(c.Key("grp-add-box")).Grow(1).MinWidth(0).Height(24).PaddingX(8).Radius(6).AlignItems(ui.Center).
				Background(pal.searchFocus).Border(1, pal.accent).Children(func() {
				in := ui.TextInputBase(c.Key("grp-add-in"), &l.newGroupName).Bind(&l.newGroupBox).
					Grow(1).MinWidth(0).Placeholder(tl("新分组")).FontSize(11.5).Label(tl("新建分组名称"))
				if in.Submitted() {
					a.liveAddCustomGroup(l.newGroupName)
				}
			})
		} else {
			ui.Text(c, tl("订阅分组")).FontSize(11.5).FontWeight(boldWeight(600)).TextColor(pal.muted).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		}
		if len(l.follows.HiddenDefaultGroups()) > 0 {
			b := ui.ButtonBase(c.Key("grp-restore-btn")).Height(22).PaddingX(7).Radius(6).Center().FocusRing(false).
				Background(pal.pillBg).Border(1, pal.pillBorder).Label(tl("恢复默认分组")).Tooltip(tl("恢复已删除的默认分组"))
			b.Children(func() {
				ui.Text(c, tl("恢复默认分组")).FontSize(10.5).TextColor(pal.muted).SingleLine()
			})
			if b.Clicked() {
				a.liveRestoreDefaultGroups()
			}
		}
		var names []string
		for _, g := range append(l.follows.Groups(), "") {
			if g != "全部" {
				names = append(names, g)
			}
		}
		folded := l.follows.CollapsedGroups()
		allFolded := !slices.ContainsFunc(names, func(g string) bool { return !slices.Contains(folded, g) })
		liveIconActionBtn(c, "grp-fold-all", onOff(allFolded, iconLiveUnfoldAll, iconLiveFoldAll), onOff(allFolded, "展开全部分组", "收起全部分组"), false, func() {
			_ = l.follows.SetCollapsedGroups(onOff(allFolded, nil, names))
		})
		liveIconActionBtn(c, "grp-add-btn", iconLiveFolderPlus, "新建分组", l.addingGroup, func() {
			adding := !l.addingGroup
			l.cancelGroupEdit()
			l.addingGroup = adding
			l.newGroupBox.RequestFocus(c)
		})
	})
}

// liveGroupedChannels lists the subscriptions under their groups.
func (a *app) liveGroupedChannels(c *ui.Context, l *liveApp) {
	type listRow struct {
		group *liveGroup // a group's heading, or nil
		ch    livepkg.Channel
	}
	groups := l.groupedChannels()
	var rows []listRow
	found := 0
	for i := range groups {
		g := &groups[i]
		found += len(g.channels)
		rows = append(rows, listRow{group: g})
		if !g.folded {
			for _, ch := range g.channels {
				rows = append(rows, listRow{ch: ch})
			}
		}
	}
	n := len(rows)
	if found == 0 {
		n++ // why there are none
	}
	l.channelList.KeepOffset = true
	l.channelList.Key = func(row int) any {
		switch {
		case row >= len(rows):
			return "live-chan-empty"
		case rows[row].group != nil:
			return "group:" + rows[row].group.name
		}
		return rows[row].ch.ID
	}
	ui.List(c.Key("live-chan-list"), &l.channelList, n, func(row int) {
		switch {
		case row >= len(rows):
			a.liveNoChannels(c, l)
		case rows[row].group != nil:
			a.liveGroupHeading(c, l, *rows[row].group)
		default:
			a.liveChannelRow(c, l, rows[row].ch)
		}
	}).Grow(1).Padding(6, 8)
}

func (a *app) liveGroupHeading(c *ui.Context, l *liveApp, g liveGroup) {
	if g.name != "" && l.renamingGroup == g.name {
		ui.Row(c.Key("grp-ren:"+g.name)).Height(36).Margin(3, 0).PaddingX(10).Radius(9).AlignItems(ui.Center).
			Background(pal.searchFocus).Border(1, pal.focusBorder).Children(func() {
			in := ui.TextInputBase(c.Key("grp-ren-in:"+g.name), &l.renameGroupValue).Bind(&l.renameGroupBox).
				Grow(1).MinWidth(0).FontSize(12.5).Label(tl("重命名分组"))
			if in.Submitted() {
				if strings.TrimSpace(l.renameGroupValue) == g.name {
					l.cancelGroupEdit()
				} else {
					a.liveRenameGroup(g.name, l.renameGroupValue)
				}
			}
		})
		return
	}
	rename := func() {
		l.cancelGroupEdit()
		l.renamingGroup, l.renameGroupValue = g.name, g.name
		l.renameGroupBox.RequestFocus(c)
	}
	wrap := ui.Row(c.Key("grp:"+g.name)).Height(36).Margin(3, 0).PaddingRight(4).Gap(2).Radius(9).AlignItems(ui.Center).Border(1, pal.pillBorder)
	hovered := wrap.Hovered()
	if g.name != "" {
		if d, over := ui.DragOver[liveGroupDrag](wrap); over && d.name != g.name {
			wrap.Border(1, pal.accent)
		}
		if d, ok := ui.Drop[liveGroupDrag](wrap); ok {
			_ = l.follows.MoveGroup(d.name, g.name)
		}
	}
	wrap.Background(onOff(hovered, pal.pillHoverBg, pal.pillBg)).Children(func() {
		open := ui.ButtonBase(c.Key("grp-open:"+g.name)).Row().Grow(1).MinWidth(0).Height(34).Padding(0, 4, 0, 10).Gap(8).
			AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(rawStr(g.title())).Expanded(!g.folded)
		if g.name != "" {
			open.Drag(liveGroupDrag{g.name}).Tooltip(tl("拖动调整分组顺序，右键有更多操作")).ContextMenu(func(m *ui.Menu) {
				if m.Item(tl("上移")).Disabled(g.up == "").Chosen() {
					_ = l.follows.MoveGroup(g.name, g.up)
				}
				if m.Item(tl("下移")).Disabled(g.down == "").Chosen() {
					_ = l.follows.MoveGroup(g.name, g.down)
				}
				if m.Item(tl("重命名分组")).Chosen() {
					rename()
				}
				if m.Item(tl("删除分组")).Chosen() {
					a.liveDeleteGroup(g.name)
				}
			})
		}
		open.Children(func() {
			ui.Icon(c, iconFolder).Size(14, 14).TextColor(onOff(g.folded, pal.muted, pal.accent))
			rawText(c, g.title()).FontSize(12.5).FontWeight(boldWeight(700)).
				TextColor(onOff(len(g.channels) == 0, pal.muted, pal.strong)).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		})
		if hovered && g.name != "" {
			liveIconActionBtn(c, "grp-edit:"+g.name, iconLiveEdit, "重命名分组", false, rename)
			a.liveConfirmBtn(c, l, "grp-del:"+g.name, iconLiveTrash, 24, "删除分组", func() { a.liveDeleteGroup(g.name) })
		}
		fold := ui.ButtonBase(c.Key("grp-fold:" + g.name)).Row().Height(34).PaddingX(4).Gap(6).AlignItems(ui.Center).
			FocusRing(false).Label(tl(onOff(g.folded, "展开分组", "收起分组")))
		fold.Children(func() {
			ui.Row(c).Height(20).PaddingX(7).Radius(10).AlignItems(ui.Center).
				Background(onOff(g.onAir > 0, ui.Hex("#10b981").Alpha(0.14), pal.press)).Children(func() {
				ui.Text(c, fmt.Sprintf("%d/%d", g.onAir, len(g.channels))).FontSize(10.5).FontWeight(boldWeight(600)).
					TextColor(onOff(g.onAir > 0, ui.Hex("#10b981"), pal.faint)).SingleLine()
			})
			ui.Icon(c, onOff(g.folded, iconChevronDown, iconChevronUp)).Size(12, 12).TextColor(pal.muted)
		})
		if open.Clicked() || fold.Clicked() {
			l.foldGroup(g.name, !g.folded)
		}
	})
}

// liveNoChannels says why no channel is listed.
func (a *app) liveNoChannels(c *ui.Context, l *liveApp) {
	keyword := l.filterKeyword()
	ui.Column(c.Key("live-chan-empty")).Center().Padding(32, 20).Gap(8).Children(func() {
		title, sub := a.liveEmptyFollowsText(l)
		if n := l.followsOff(); n > 0 {
			title, sub = "订阅的主播都在已关闭的平台", fmt.Sprintf("已收起 %d 个订阅，点上方「平台」重新开启后显示", n)
		}
		if l.platformFilter == livepkg.PlatformPandaLive {
			title, sub = "还没有 PandaLive 本地订阅", "点击推荐列表中的「+」即可添加本地订阅"
			if keyword != "" {
				title, sub = "本地订阅中没有这位主播", "输入主播名或游戏名，按回车搜索直播间"
			}
		} else if t, s, ok := a.liveYouTubeEmptyFollowsText(l, keyword); ok {
			title, sub = t, s
		} else if l.onlyLive {
			title, sub = "暂无正在开播的主播", "点击上方「仅看开播」可查看全部已关注主播"
		} else if keyword != "" || l.platformFilter != "" {
			title, sub = "没有匹配的订阅直播间", "按回车搜索直播，或粘贴频道链接"
		}
		ui.Text(c, tl(title)).FontSize(13.5).FontWeight(boldWeight(600)).TextColor(pal.muted).TextAlign(ui.Center)
		ui.Text(c, tl(sub)).FontSize(12).TextColor(pal.faint).TextAlign(ui.Center).MaxLines(3)
		if keyword != "" && ui.Button(c.Key("live-empty-search-all"), tl(onOff(l.platformFilter == "", "搜索全网直播", "搜索直播间"))).Clicked() {
			a.liveRunSearch(keyword)
		}
	})
}
