package app

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"
)

// A built-in mode may have a light or dark look and an accent of its own, as a
// plugin may have its look (#1326): effectiveThemeFor and paletteFor take them
// over the global theme, which they leave as it is (#2011).

// modeAccentPresets are the accents to choose from. White text reads on each,
// and each reads on the light ground and the black one.
var modeAccentPresets = []browserGroupColorPreset{
	{label: "蓝色", hex: "#3b82f6"},
	{label: "紫色", hex: "#8b5cf6"},
	{label: "粉色", hex: "#ec4899"},
	{label: "红色", hex: "#ef4444"},
	{label: "橙色", hex: "#ea580c"},
	{label: "绿色", hex: "#059669"},
}

// normalizeModeMap is in with each built-in mode's value as norm has it, less
// other keys and values norm makes "".
func normalizeModeMap(in map[string]string, norm func(string) string) map[string]string {
	var out map[string]string
	for _, m := range builtinModes {
		if v := norm(in[m.String()]); v != "" {
			if out == nil {
				out = map[string]string{}
			}
			out[m.String()] = v
		}
	}
	return out
}

func normalizeModeThemes(in map[string]string) map[string]string {
	return normalizeModeMap(in, normalizePluginTheme)
}

func normalizeModeAccents(in map[string]string) map[string]string {
	return normalizeModeMap(in, func(raw string) string {
		hex := normalizeHexColor(raw)
		if !slices.ContainsFunc(modeAccentPresets, func(p browserGroupColorPreset) bool { return p.hex == hex }) {
			return ""
		}
		return hex
	})
}

// ownTheme is mode's own "light" or "dark", "" when it follows the global one.
func (a *app) ownTheme(mode appMode) string {
	if mode.isPlugin() {
		return a.pluginTheme(a.resolvePluginID(mode))
	}
	return a.modeThemes[mode.String()]
}

// setModeTheme gives the built-in mode a look of its own, "" for the global.
func (a *app) setModeTheme(mode appMode, theme string) {
	a.modeThemes = withModeValue(a.modeThemes, mode, theme)
	a.syncThemeSource()
	a.redraw()
}

// setModeAccent gives the built-in mode the accent hex, "" for its usual one.
func (a *app) setModeAccent(mode appMode, hex string) {
	a.modeAccents = withModeValue(a.modeAccents, mode, hex)
	a.redraw()
}

func withModeValue(m map[string]string, mode appMode, v string) map[string]string {
	if v == "" {
		delete(m, mode.String())
		return m
	}
	if m == nil {
		m = map[string]string{}
	}
	m[mode.String()] = v
	return m
}

// modeLookRows is 设置 → 外观与窗口's list of the built-in modes, each with its
// look and accent. A plugin's look is among its own settings.
func (a *app) modeLookRows(s *settingsUI) {
	c := s.c
	own := 0
	for _, m := range builtinModes {
		if a.ownTheme(m) != "" || a.modeAccents[m.String()] != "" {
			own++
		}
	}
	pill := ""
	if own > 0 {
		pill = fmt.Sprintf("%d 个单独设置", own)
	}
	s.disclosure("mode-look", "按应用设置主题", "让某个应用固定用浅色或深色，或换一种主题色，切到它时自动生效，其余跟随上面的主题模式。插件的主题在它自己的设置里", pill, pill != "", &a.settingsModeLookOpen, func() {
		for _, m := range builtinModes {
			name := modeAboutOf(m).short
			s.row(name, "", func() {
				ui.Row(c.Key("mode-look-" + m.String())).Gap(12).AlignItems(ui.Center).Shrink(0).Children(func() {
					a.modeAccentSwatches(c, m, name)
					s.seg("modeTheme-"+m.String(), name+"主题选择", pluginThemeLabel(a.ownTheme(m)), []string{"跟随全局", "浅色", "深色"}, func(v string) {
						a.setModeTheme(m, pluginThemeFromLabel(v))
					})
				})
			})
		}
	})
}

// modeAccentSwatches are mode's usual accent, which puts it back, and the
// presets.
func (a *app) modeAccentSwatches(c *ui.Context, mode appMode, name string) {
	cur := a.modeAccents[mode.String()]
	ui.Row(c).Gap(2).AlignItems(ui.Center).Children(func() {
		swatch := func(hex, label string, color ui.Color) {
			b := ui.ButtonBase(c.Key("mode-accent-"+mode.String()+hex)).Size(22, 22).Radius(11).Center().FocusRing(false).
				AccessSelected(cur == hex).Label(tl(fmt.Sprintf("%s主题色：%s", name, label))).Tooltip(tl(label))
			if cur == hex {
				b.Border(2, color)
			} else if b.Hovered() || b.FocusVisible() {
				b.Background(pal.press)
			}
			b.Children(func() { ui.Box(c).Size(12, 12).Radius(6).Background(color) })
			if b.Clicked() {
				a.setModeAccent(mode, hex)
			}
		}
		swatch("", "默认", paletteFor(pal.dark, mode).accent)
		ui.Box(c).Size(1, 14).Margin(0, 3).Background(pal.hairline)
		for _, p := range modeAccentPresets {
			swatch(p.hex, p.label, ui.Hex(p.hex))
		}
	})
}
