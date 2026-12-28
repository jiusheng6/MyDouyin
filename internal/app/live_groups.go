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
	l.addingGroup = false
	l.newGroupName, l.renamingGroup, l.renameGroupValue = "", "", ""
}

func (a *app) liveAddCustomGroup(name string)   { a.liveChangeGroup("", name, false) }
func (a *app) liveRenameGroup(old, name string) { a.liveChangeGroup(old, name, false) }
func (a *app) liveDeleteGroup(old string)       { a.liveChangeGroup(old, "", true) }

func (a *app) liveRestoreDefaultGroups() {
	l := a.ensureLive()
	if l.follows == nil {
		return
	}
	if err := l.follows.RestoreDefaultGroups(); err != nil {
		a.toast = "无法保存分组，请重试"
		return
	}
	a.toast = "已恢复默认分组"
}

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
	b.Background(bg).Children(func() { ui.Text(c, tl(label)).TextColor(ink).FontSize(11.5).FontWeight(boldWeight(600)).SingleLine() })
	return b.Clicked()
}
