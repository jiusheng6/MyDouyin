package app

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	livepkg "douyin/internal/live"
	"github.com/egoist/mygo/ui"
)

// The shared translation of 综合 is "All" on discovery pages, but here
// it names a real group next to the all-groups filter. Keep custom names
// verbatim, including names that happen to match an unrelated UI label.
func liveGroupTitle(name string) string {
	if uiEnglish.Load() && name == "综合" {
		return "General"
	}
	if slices.Contains(livepkg.DefaultGroups, name) {
		return tl(name)
	}
	return name
}

func liveGroupPicker(c *ui.Context, selected *string, groups []string) ui.Element {
	if !uiEnglish.Load() {
		return styledSelect(c, selected, groups)
	}
	labels := make([]string, len(groups))
	for i, g := range groups {
		title := liveGroupTitle(g)
		if title != g && slices.Contains(groups, title) {
			title = g
		}
		labels[i] = title
	}
	pick := ""
	if i := slices.Index(groups, *selected); i >= 0 {
		pick = labels[i]
	}
	e := styledSelect(c, &pick, labels)
	if i := slices.Index(labels, pick); i >= 0 {
		*selected = groups[i]
	}
	return e
}

func (l *liveApp) cancelGroupEdit() {
	l.addingGroup, l.focusGroup = false, false
	l.newGroupName, l.renamingGroup, l.renameGroupValue, l.deletingGroup = "", "", "", ""
}

func (a *app) liveAddCustomGroup(name string)   { a.liveChangeGroup("", name, false) }
func (a *app) liveRenameGroup(old, name string) { a.liveChangeGroup(old, name, false) }
func (a *app) liveDeleteGroup(old string)       { a.liveChangeGroup(old, "", true) }

func (a *app) liveChangeGroup(old, name string, remove bool) {
	l := a.ensureLive()
	old, name = strings.TrimSpace(old), strings.TrimSpace(name)
	if l.follows == nil || old == "全部" || remove && old == "" {
		return
	}
	if !remove && (name == "" || name == "全部" || utf8.RuneCountInString(name) > 12) {
		a.toast = "名称限 1 至 12 个字，不能使用「全部」"
		return
	}
	var err error
	switch {
	case remove:
		err = l.follows.DeleteGroup(old)
	case old == "":
		err = l.follows.AddGroup(name)
	default:
		err = l.follows.RenameGroup(old, name)
	}
	if err != nil {
		a.toast = "无法保存分组，请重试"
		if errors.Is(err, livepkg.ErrGroupExists) {
			a.toast = "分组名称已存在"
		}
		return
	}
	l.cancelGroupEdit()
	groups := l.follows.Groups()
	if old == "" || l.groupFilter == old {
		l.groupFilter = firstNonEmptyStr(name, "全部")
	}
	if old != "" {
		if l.inputGroup == old {
			l.inputGroup = firstNonEmptyStr(name, liveAutoGroupValue)
		}
		if l.editingChanGroup == old {
			l.editingChanGroup = firstNonEmptyStr(name, livepkg.FallbackGroup(groups))
		}
	}
	if l.account.synced && l.statuses != nil {
		l.account.update(l.account.results, groups, l.statuses)
	}
}

func liveRailAction(c *ui.Context, key, label string, primary, destructive, disabled bool) bool {
	ink, bg := pal.text, liveRailSurface()
	if primary {
		ink = white
		bg = ui.Hex("#00795b")
	}
	if destructive {
		bg = ui.Hex("#bd3242")
	}
	b := ui.ButtonBase(c.Key(key)).Height(26).PaddingX(9).Radius(7).Center().Shrink(0).Label(tl(label)).Disabled(disabled)
	if disabled {
		ink, bg = pal.faint, liveRailSurface()
	} else if b.Hovered() {
		bg = bg.Mix(ink, 0.12)
	}
	b.Background(bg).Children(func() { ui.Text(c, tl(label)).TextColor(ink).FontSize(11.5).FontWeight(600).SingleLine() })
	return b.Clicked()
}

func (a *app) liveGroupBar(c *ui.Context, l *liveApp) {
	if l.follows == nil {
		return
	}
	groups := l.follows.Groups()
	if !slices.Contains(groups, l.groupFilter) {
		l.groupFilter = "全部"
		l.cancelGroupEdit()
	}
	group := l.groupFilter
	ui.Row(c.Key("group-heading")).Height(22).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl("订阅分组")).FontSize(11.5).FontWeight(600).TextColor(pal.muted)
		ui.Spacer(c)
		if l.addingGroup || l.renamingGroup != "" || l.deletingGroup != "" {
			return
		}
		if len(l.follows.HiddenDefaultGroups()) > 0 {
			liveIconActionBtn(c, "grp-restore", iconRefresh, "恢复默认分组", false, func() {
				if err := l.follows.RestoreDefaultGroups(); err != nil {
					a.toast = "无法保存分组，请重试"
					return
				}
				a.toast = "已恢复默认分组"
			})
		}
		if group != "全部" {
			liveIconActionBtn(c, "grp-edit", iconLiveEdit, "重命名分组", false, func() {
				l.renamingGroup, l.renameGroupValue, l.focusGroup = group, group, true
			})
			liveIconActionBtn(c, "grp-delete", iconTrash, "删除分组", false, func() { l.deletingGroup = group })
		}
		add := ui.ButtonBase(c.Key("grp-add")).Row().Gap(3).AlignItems(ui.Center).PaddingX(6).Height(22).Radius(6).Label(tl("新建分组")).Tooltip(tl("新建自定义分组"))
		if add.Hovered() {
			add.Background(liveSelectedSurface())
		}
		add.Children(func() {
			ui.Icon(c, iconPlus).Size(12, 12).TextColor(liveRailInk())
			ui.Text(c, tl("新建")).FontSize(11).FontWeight(550).TextColor(liveRailInk())
		})
		if add.Clicked() {
			l.addingGroup, l.focusGroup = true, true
		}
	})
	if l.deletingGroup != "" {
		ui.Column(c.Key("group-delete")).Gap(6).Children(func() {
			ui.Text(c, tl("仅删除分组，保留订阅")).FontSize(11.5).TextColor(pal.text)
			ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
				rawText(c, liveGroupTitle(l.deletingGroup)).Grow(1).MinWidth(0).SingleLine().FontSize(12).FontWeight(600).TextColor(pal.strong)
				if liveRailAction(c, "group-no", "取消", false, false, false) {
					l.cancelGroupEdit()
					return
				}
				if liveRailAction(c, "group-yes", "确认删除", true, true, false) {
					a.liveDeleteGroup(l.deletingGroup)
				}
			})
		})
		return
	}
	if l.addingGroup || l.renamingGroup != "" {
		name, handle, label, action := &l.newGroupName, &l.newGroupBox, "新建分组名称", "添加"
		if !l.addingGroup {
			name, handle, label, action = &l.renameGroupValue, &l.renameGroupBox, "重命名分组", "保存"
		}
		ui.Row(c.Key("group-editor")).Height(28).Gap(5).AlignItems(ui.Center).Children(func() {
			submit := false
			ui.Row(c).Grow(1).MinWidth(0).Height(28).PaddingX(7).Radius(7).Background(pal.searchFocus).Border(1, pal.focusBorder).AlignItems(ui.Center).Children(func() {
				in := ui.TextInputBase(c.Key(label), name).Bind(handle).Grow(1).MinWidth(0).FontSize(12).Placeholder(tl("新分组")).Label(tl(label))
				if l.focusGroup {
					in.Focus()
					l.focusGroup = false
				}
				submit = in.Submitted()
			})
			if liveRailAction(c, "group-cancel", "取消", false, false, false) {
				l.cancelGroupEdit()
				return
			}
			if liveRailAction(c, "group-save", action, true, false, strings.TrimSpace(*name) == "") || submit {
				if l.addingGroup {
					a.liveAddCustomGroup(*name)
				} else {
					a.liveRenameGroup(l.renamingGroup, *name)
				}
			}
		})
		return
	}
	// Keep large libraries from pushing the room list below the window.
	if len(groups) > 8 {
		liveGroupPicker(c.Key("group-picker"), &l.groupFilter, groups).Height(28).FontSize(12)
		return
	}
	ui.Row(c.Key("live-group-pills")).Gap(4).Wrap().AlignItems(ui.Center).Children(func() {
		for _, g := range groups {
			liveFilterChip(c, "grp-sel:"+g, "", g, group == g, liveRailInk(), func() { l.groupFilter = g })
		}
	})
}
