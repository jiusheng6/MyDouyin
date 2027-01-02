package app

import "github.com/egoist/mygo/ui"

// mixOrderButton says which way 连播 goes through the 合集, and turns it
// around: the 倒序 of the player's bar, where the episodes are listed (#2024).
// In a narrow panel it is its icon alone, to leave the series' name room.
func (a *app) mixOrderButton(c *ui.Context, compact bool) {
	label := onOff(a.reverseNext, "倒序播放", "顺序播放")
	b := ui.ButtonBase(c.Key("mix-order")).Row().Height(24).PaddingX(onOff[float32](compact, 6, 9)).Gap(4).Radius(6).
		AlignItems(ui.Center).FocusRing(false).Shrink(0).Label(tl(label)).
		Tooltip(tl(onOff(a.reverseNext, "连播从后往前播，点击改为顺序播放", "连播从前往后播，点击改为倒序播放")))
	bg, ink := pal.pillBg, pal.text
	switch {
	case a.reverseNext:
		bg, ink = pal.accent.Alpha(0.14), pal.accent
		b.Border(1, pal.accent.Alpha(0.38))
	case b.Hovered():
		bg, ink = pal.pillHoverBg, pal.strong
		b.Border(1, pal.pillBorder)
	default:
		b.Border(1, pal.pillBorder)
	}
	b.Background(bg).Children(func() {
		ui.Icon(c, fqIconSort).Size(12, 12).TextColor(ink).Shrink(0)
		if !compact {
			ui.Text(c, tl(label)).FontSize(12).FontWeight(boldWeight(onOff(a.reverseNext, 600, 500))).TextColor(ink).SingleLine()
		}
	})
	if b.Clicked() {
		a.reverseNext = !a.reverseNext
		if !a.autoNext {
			a.toast = onOff(a.reverseNext, "已改为倒序播放，打开「连播」后生效", "已改为顺序播放，打开「连播」后生效")
		}
	}
}
