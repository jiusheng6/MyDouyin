package app

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

const liveVolumeMaxPct = liveMaxVolume * 100

var liveBoostColor = ui.Hex("#ffca75")

// Display the pane's own setting, before the app-wide gain. Muting keeps
// the saved level in cell.volume for the next unmute.
func (a *app) liveVolumePercent(cell *liveCell) float64 {
	if _, muted := a.liveGainForCell(cell); muted {
		return 0
	}
	return math.Round(cell.volume * 100)
}

// Keep the feedback within the affected picture, even when several rooms
// are playing. Repeated nudges extend one readout without queuing messages.
func (a *app) liveVolumeIndicator(c *ui.Context, cell *liveCell, paneKey string, bounds ui.Rect) {
	if cell.volumeUntil.IsZero() {
		return
	}
	left := cell.volumeUntil.Sub(a.clockNow())
	if left <= 0 {
		cell.volumeUntil = time.Time{}
		return
	}
	const fade = 180 * time.Millisecond
	alpha := float32(1)
	if left > fade {
		c.After(left - fade)
	} else {
		c.AnimationFrame()
		alpha = float32(left) / float32(fade)
	}
	pct := a.liveVolumePercent(cell)
	value := fmt.Sprintf("%.0f%%", pct)
	bottom := min(float32(liveCellBarHeight+6), max(0, bounds.H-34))
	compact := bounds.W < 100
	ui.Row(c.Key(paneKey+"-volume-indicator")).Absolute().Bottom(bottom).Left(onOff(compact, float32(3), 8)).
		Height(32).PaddingX(onOff(compact, float32(5), 10)).Gap(7).
		AlignItems(ui.Center).Radius(16).Background(ui.RGBA(12, 14, 20, .82)).Border(1, white.Alpha(.16)).
		Opacity(alpha).PassThrough().Role(ui.RoleStatus).Label(tl(fmt.Sprintf("音量 %d%%", int(pct)))).Children(func() {
		if !compact {
			ui.Icon(c, onOff(pct == 0, iconMuted, iconVolume)).Size(16, 16).TextColor(white)
		}
		if bounds.W >= 180 {
			ui.Box(c).Size(68, 4).Radius(2).Background(white.Alpha(.24)).Draw(func(p *ui.Painter, r ui.Rect) {
				unit := r.W / liveVolumeMaxPct
				p.Fill(ui.Rect{X: r.X, Y: r.Y, W: unit * min(100, float32(pct)), H: r.H}, liveAccent, 2)
				if pct > 100 {
					p.Fill(ui.Rect{X: r.X + 100*unit, Y: r.Y, W: unit * float32(pct-100), H: r.H}, liveBoostColor, 2)
				}
				p.Fill(ui.Rect{X: r.X + 100*unit - 1, Y: r.Y - 2, W: 2, H: r.H + 4}, white.Alpha(.88), 1)
			})
		}
		ui.Text(c, tl(value)).Width(39).TextAlign(onOff(compact, ui.Center, ui.End)).SingleLine().FontSize(13).FontWeight(600).FontFeatures("tnum").
			TextColor(onOff(pct > 100, liveBoostColor, white))
	})
}

func (a *app) liveCellVolumeControl(c *ui.Context, l *liveApp, cell *liveCell, paneKey string) {
	silent := a.liveVolumePercent(cell) == 0
	b := iconButton(c.Key(paneKey+"-mute"), onOff(silent, iconMuted, iconVolume), 17, white, onOff(silent, "取消静音", "静音")).HandleInput(a.volumeWheel(func(d float64) { l.focusCell(cell); a.liveSetVolumeForCell(cell, cell.volume+d) }))
	if b.Clicked() {
		l.focusCell(cell)
		a.liveToggleMuteForCell(cell)
	}
	open := volumeHovered(b, cell.volumeRect, cell.volumeHeld)
	if open {
		cell.menuOpen = "volume"
		cell.volumeUntil = time.Time{} // the slider already shows the current value
	} else {
		cell.volumeRect, cell.volumeHeld = ui.Rect{}, false
	}
	barMenuRect(c, paneKey+"-vmenu", b, &open, 64, func() {
		head := ui.Row(c).Height(26).Center()
		pct := a.liveVolumePercent(cell)
		const knob = 14
		sl := ui.SliderBase(c.Key(paneKey+"-vslider"), &pct, 0, liveVolumeMaxPct).Vertical().Size(40, 122).
			PaddingY(knob / 2).Step(5).AlignSelf(ui.Center).Label(tl("画面音量"))
		_, cell.volumeHeld = sl.PressedButton()
		if sl.Changed() {
			l.focusCell(cell)
			a.liveSetVolumeForCell(cell, pct/100)
		}
		reset := ui.ButtonBase(c.Key(paneKey + "-vreset")).Row().Height(25).FillWidth().Center().Gap(3).Radius(6).
			Label(tl("重置为 100%")).Tooltip(tl("重置为 100%"))
		reset.Background(onOff(reset.Hovered() || reset.FocusVisible(), white.Alpha(.18), vid.hover))
		reset.Children(func() {
			ui.Icon(c, iconRefresh).Size(12, 12).TextColor(vid.text)
			ui.Text(c, tl("重置")).FontSize(11).TextColor(vid.text).SingleLine()
		})
		if reset.Clicked() {
			l.focusCell(cell)
			a.liveSetVolumeForCell(cell, 1)
		}
		// Read after handling the slider and reset, so the thumb and number
		// change on the very same frame.
		pct = a.liveVolumePercent(cell)
		value := fmt.Sprintf("%.0f%%", pct)
		head.Children(func() {
			ui.Text(c, tl(value)).SingleLine().FontSize(14).FontWeight(600).FontFeatures("tnum").TextColor(onOff(pct > 100, liveBoostColor, white))
		})
		sl.Value(value).Draw(func(p *ui.Painter, r ui.Rect) {
			top, bottom := r.Y+knob/2, r.Y+r.H-knob/2
			x := r.X + r.W/2
			unit := (bottom - top) / liveVolumeMaxPct
			normal, y := bottom-100*unit, bottom-float32(pct)*unit
			p.Fill(ui.Rect{X: x - 2, Y: top - 2, W: 4, H: bottom - top + 4}, white.Alpha(.22), 2)
			p.Fill(ui.Rect{X: x - 2, Y: max(normal, y), W: 4, H: bottom - max(normal, y) + 2}, liveAccent, 2)
			if pct > 100 {
				p.Fill(ui.Rect{X: x - 2, Y: y, W: 4, H: normal - y + 1}, liveBoostColor, 2)
			}
			p.Fill(ui.Rect{X: x - 7, Y: normal - 1, W: 14, H: 2}, white.Alpha(.82), 1)
			p.Fill(ui.Rect{X: x - knob/2, Y: y - knob/2, W: knob, H: knob}, white, knob/2)
		})
	}, &cell.volumeRect).HandleInput(a.volumeWheel(func(d float64) {
		l.focusCell(cell)
		a.liveSetVolumeForCell(cell, cell.volume+d)
	}))
	if !open && cell.menuOpen == "volume" {
		cell.menuOpen = ""
	}
}
