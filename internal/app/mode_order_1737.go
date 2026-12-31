package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

const modeGroupNameMax = 12 // in runes, as MyLive's groups

func cleanModeGroupName(raw string) string {
	r := []rune(strings.TrimSpace(raw))
	return strings.TrimSpace(string(r[:min(len(r), modeGroupNameMax)]))
}

const (
	modeAloneLabel    = "单独显示"
	modeNewGroupLabel = "新建分组…"
)

// modeSettings is 设置 → 频道与账号's list of the modes and plugins as the brand
// menu and the edge dock have them: the groups with their modes under them, and
// between those the modes by themselves (#197, #1737).
func (a *app) modeSettings(s *settingsUI) {
	c := s.c
	a.ensurePluginRegistry()
	s.group("频道顺序与显示", func() {
		entries := a.modes.entries()
		lastShown := len(a.modes.shown()) == 1
		var own []string
		for _, g := range entries {
			if g.own {
				own = append(own, g.name)
			}
		}
		for i, g := range entries {
			if len(g.modes) == 1 && !g.own {
				a.modeOrderRow(s, g, 0, own, i == 0, i == len(entries)-1, lastShown)
				continue
			}
			s.row(g.name, fmt.Sprintf("分组，%d 个频道", len(g.modes)), func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
					if a.groupNaming == g.key {
						a.modeGroupNameField(c, func(name string) { a.modes.renameGroup(g.name, name) })
						return
					}
					if g.own && orderButton(c, "group-rename:"+g.key, iconPencil, "重命名分组「"+g.name+"」", false) {
						a.nameModeGroup(c, g.key, g.name)
					}
					if orderButton(c, "group-up:"+g.key, iconChevronUp, "分组「"+g.name+"」上移", i == 0) {
						a.modes.moveGroup(g.key, -1)
					}
					if orderButton(c, "group-down:"+g.key, iconChevronDown, "分组「"+g.name+"」下移", i == len(entries)-1) {
						a.modes.moveGroup(g.key, 1)
					}
				})
			})
			members := func() {
				for j := range g.modes {
					a.modeOrderRow(s, g, j, own, len(g.modes) == 1 && i == 0, len(g.modes) == 1 && i == len(entries)-1, lastShown)
				}
			}
			if s.searching() { // the rows found are listed flat
				members()
				continue
			}
			ui.Column(c.Key("mode-members:"+g.key)).Margin(0, 0, 0, 16).Children(members)
		}
		s.row("恢复默认", "顺序、分组和显示同时用于左上角的模式菜单、左边缘浮窗和「循环切换模式」快捷键，至少留一个。切换分组的数字快捷键也按这个先后", func() {
			if ui.Button(c.Key("modes-reset"), tl("恢复默认")).Disabled(a.modes.equal(modeLayout{reg: a.modes.reg})).Clicked() {
				a.modes.reset()
			}
		})
	})
}

// modeOrderRow is the j-th mode of g: which group it is in, a step up or down,
// and whether it shows.
func (a *app) modeOrderRow(s *settingsUI, g modeGroup, j int, own []string, first, last, lastShown bool) {
	c, m := s.c, g.modes[j]
	title, id := a.modeTitle(m), m.String()
	s.row(title, a.modeAboutOf(m).sub, func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			if a.groupNaming == "mode:"+id {
				a.modeGroupNameField(c, func(name string) { a.modes.regroup(m, &name) })
				return
			}
			a.modeGroupSelect(c, m, title, own)
			up, down := title+" 上移", title+" 下移"
			if len(g.modes) > 1 && j == 0 {
				up = title + " 移出分组，排到前面"
			}
			if len(g.modes) > 1 && j == len(g.modes)-1 {
				down = title + " 移出分组，排到后面"
			}
			if orderButton(c, "mode-up:"+id, iconChevronUp, up, first) {
				a.modes.move(m, -1)
			}
			if orderButton(c, "mode-down:"+id, iconChevronDown, down, last) {
				a.modes.move(m, 1)
			}
			shown := !a.modes.isHidden(m)
			sw := ui.Switch(c.Key("mode-shown:"+id), &shown).Label(tl("显示 " + title)).Disabled(shown && lastShown)
			if sw.Changed() {
				a.modes.hide(m, !shown)
			}
		})
	})
}

func (a *app) modeGroupSelect(c *ui.Context, m appMode, title string, own []string) {
	usual := "默认分组"
	options := append([]string{usual, modeAloneLabel}, own...)
	options = append(options, modeNewGroupLabel)
	choice := usual
	if g := a.modes.groupOf(m); g.own {
		choice = g.name
	} else if g.name == "" {
		choice = modeAloneLabel
	}
	if !trSelect(c.Key("mode-group-of:"+m.String()), &choice, options).Width(112).MinWidth(0).Label(tl(title + " 的分组")).Changed() {
		return
	}
	switch i := slices.Index(options, choice); i {
	case 0:
		a.modes.regroup(m, nil)
	case 1:
		a.modes.regroup(m, new(string))
	case len(options) - 1:
		a.nameModeGroup(c, "mode:"+m.String(), "")
	default:
		a.modes.regroup(m, &choice)
	}
}

func (a *app) nameModeGroup(c *ui.Context, key, name string) {
	a.groupNaming, a.groupDraft = key, name
	a.groupBox.RequestFocus(c)
}

// modeGroupNameField takes a group's name in place of a row's controls. An
// empty one changes nothing.
func (a *app) modeGroupNameField(c *ui.Context, done func(name string)) {
	in := ui.TextInput(c.Key("mode-group-name"), &a.groupDraft).Bind(&a.groupBox).Width(132).Height(28).
		MaxLength(modeGroupNameMax).Placeholder(tl("分组名称")).Label(tl("分组名称"))
	name := cleanModeGroupName(a.groupDraft)
	ok := ui.Button(c.Key("mode-group-name-ok"), tl("确定")).Disabled(name == "").Clicked()
	if ui.Button(c.Key("mode-group-name-cancel"), tl("取消")).Clicked() {
		a.groupNaming = ""
	} else if (ok || in.Submitted()) && name != "" {
		a.groupNaming = ""
		done(name)
	}
}

func orderButton(c *ui.Context, key string, icon *ui.SVG, label string, disabled bool) bool {
	b := ui.ButtonBase(c.Key(key)).Size(26, 26).Radius(6).Center().FocusRing(false).
		Disabled(disabled).Label(tl(label)).Tooltip(tl(label)).Border(1, pal.hairline)
	if disabled {
		b.Opacity(0.32)
	} else if b.Hovered() || b.FocusVisible() {
		b.Background(pal.press)
	} else {
		b.Background(pal.pillBg)
	}
	b.Children(func() {
		ui.Icon(c, icon).Size(13, 13).TextColor(onOff(b.Hovered() && !disabled, pal.strong, pal.muted))
	})
	return !disabled && b.Clicked()
}
