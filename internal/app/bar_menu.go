package app

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
)

// barMenus is what the menus rising from the players' bars in a window share
// (#1296): one shows at a time, the one opened last; Escape and a press on
// the picture close it before anything else; and a picker (清晰度, 倍速,
// 字幕, 音轨, 音量) opens as the pointer comes onto its button and closes
// once it has left the button and the menu. Each window has its own: the
// main window's is app.menus, and its root view hands it to the menus it
// builds with beginMenus.
type barMenus struct {
	// owner is the menu opened last: those shown before it close.
	owner string
	// shown is the menus the window showed in its last frame, showing those
	// it shows so far in the one it builds.
	shown, showing []string
	// nested counts the menus whose items are being built: one opened from
	// another's items, as from 更多, leaves that one open.
	nested int
	// closing closes every menu: Escape or a press on the picture asked
	// for it. It holds until a frame shows none.
	closing bool
	// swallow is set by a press on the picture that closed a menu: its
	// release neither plays nor pauses.
	swallow bool

	// hover is the picker the pointer opened. It closes hoverGrace after
	// the pointer left its button and its panel, at left.
	hover string
	left  time.Time
	// panel is hover's panel as laid out last: the pointer on it, or in the
	// gap between it and the button, keeps it open.
	panel ui.Rect
	// held is a slider in hover's panel being dragged: it stays open while
	// the drag strays.
	held bool
	// shut is hover closed with the pointer still on its button, by a
	// choice or Escape: it opens again once the pointer has left the button.
	shut bool
}

// hoverGrace is how long a picker stays open after the pointer left it, so
// that the way from its button to its items, or a hand that shook, does not
// close it.
const hoverGrace = 200 * time.Millisecond

// beginMenus begins a frame of the window whose menus m are: the menus
// built till the next window's frame are its.
func (a *app) beginMenus(m *barMenus) {
	a.winMenus = m
	if len(m.showing) == 0 {
		m.closing = false
	}
	m.shown, m.showing = m.showing, m.shown[:0]
}

// bar is the menus of the window being built.
func (a *app) bar() *barMenus {
	if a.winMenus == nil { // a test building a part of a window
		return &a.menus
	}
	return a.winMenus
}

// dismiss closes the menus shown, and reports whether there were any. It
// is for input, which comes between frames: showing is then the frame
// built last, whole.
func (m *barMenus) dismiss() bool {
	if len(m.showing) == 0 {
		return false
	}
	m.closing = true
	return true
}

// pictureInput has a press on the picture close the menus shown, and only
// that: it neither plays nor pauses (#1296). It reports whether it took ev.
func (m *barMenus) pictureInput(ev ui.InputEvent) bool {
	switch {
	case ev.Kind == ui.InputPointerDown && ev.Button == 0 && m.dismiss():
		m.swallow = true
		return true
	case ev.Kind == ui.InputPointerUp && ev.Button == 0 && m.swallow:
		m.swallow = false
		return true
	}
	return false
}

// barPopover builds the menu key, open while *open, with build, which
// returns its panel: it takes over from the menus shown before it opened,
// as the one opened last, and closes when another does.
func (a *app) barPopover(c *ui.Context, key string, open *bool, build func() ui.Element) ui.Element {
	m := a.bar()
	if *open && m.closing {
		*open = false
	}
	if *open && m.nested == 0 {
		switch {
		case !slices.Contains(m.shown, key): // opened since the last frame
			if m.owner != key && slices.Contains(m.shown, m.owner) {
				c.Invalidate() // the frame after closes the one it took over from
			}
			m.owner = key
		case m.owner != key: // another opened since
			*open = false
		}
	}
	m.nested++
	panel := build()
	m.nested--
	if *open && !slices.Contains(m.showing, key) {
		m.showing = append(m.showing, key)
	}
	return panel
}

// barMenu is a menu that rises from a chip of the bar.
func (a *app) barMenu(c *ui.Context, key string, anchor ui.Element, open *bool, width float32, items func()) ui.Element {
	return a.barMenuRect(c, key, anchor, open, width, items, nil)
}

// barMenuRect is barMenu reporting the panel's box, as laid out last, in
// *rect when rect is not nil, as hoverOpen asks for it.
func (a *app) barMenuRect(c *ui.Context, key string, anchor ui.Element, open *bool, width float32, items func(), rect *ui.Rect) ui.Element {
	return a.barPopover(c, key, open, func() ui.Element {
		return ui.PopoverBase(c.Key(key), anchor, open, func(panel ui.Element) {
			panel.AttachTo(anchor, ui.AnchorTop, ui.AnchorBottom).Margin(0, 0, 8, 0).Padding(5).Gap(1).Width(width).
				Radius(10).Background(ui.Hex("#2b2b2e")).Border(0.5, ui.RGBA(255, 255, 255, 0.14)).Shadow(0, 8, 24, -4, ui.RGBA(0, 0, 0, 0.4)).
				Role(ui.RoleMenu).FocusGroup(ui.Vertical).
				Transition(ui.ElementTransition{Animation: &ui.Snappy, Enter: &ui.Motion{Scale: 0.96, Y: 4}, Exit: &ui.Motion{Scale: 0.98}})
			if rect != nil && panel.Bounds().W > 0 {
				*rect = panel.Bounds()
			}
			panel.Children(items)
		})
	})
}

// pickerMenu is barMenu for a picker: it opens as the pointer comes onto
// anchor, or as anchor is clicked, and closes as hoverOpen says.
func (a *app) pickerMenu(c *ui.Context, key string, anchor ui.Element, open *bool, width float32, items func()) ui.Element {
	return a.barMenuRect(c, key, anchor, open, width, items, a.hoverOpen(c, key, anchor, open))
}

// volumeMenu is a speaker's slider panel, a picker opening as the pointer
// comes onto the speaker, over which the wheel turns the sound as over the
// speaker (#1000). Its slider holds it open while dragged: volumeControl
// with &a.bar().held.
func (a *app) volumeMenu(c *ui.Context, key string, anchor ui.Element, open *bool, nudge func(float64), items func()) ui.Element {
	return a.barMenuRect(c, key, anchor, open, 48, items, a.hoverOpen(c, key, anchor, open)).HandleInput(a.volumePanelWheel(nudge))
}

// hoverOpen opens the picker key from anchor while the pointer is on anchor,
// on the panel or in the gap between, as B 站's and YouTube's pickers do
// (#1296), and closes it once the pointer has been off them for hoverGrace.
// A click on anchor, or Enter, opens it too, for touch and the keyboard: it
// then stays till a choice, Escape or a press elsewhere. It returns where the
// menu reports its panel, for the next frame's pointer.
func (a *app) hoverOpen(c *ui.Context, key string, anchor ui.Element, open *bool) *ui.Rect {
	m := a.bar()
	mine := m.hover == key
	if mine && !*open && !m.shut { // closed since: a choice, Escape, a press elsewhere, another menu
		m.shut, m.held = true, false
	}
	on := anchor.Hovered()
	switch {
	case anchor.Clicked():
		*open = true
		if mine {
			m.shut = false
		}
	case mine && m.shut:
		if !on {
			m.hover = ""
		}
	case on || mine && (m.held || m.onPanel(anchor)):
		if !mine {
			m.hover, m.panel, m.held, m.shut = key, ui.Rect{}, false, false
		}
		m.left = time.Time{}
		*open = true
	case mine && *open:
		now := c.Now()
		if m.left.IsZero() {
			m.left = now
		}
		if wait := hoverGrace - now.Sub(m.left); wait > 0 {
			c.After(wait)
		} else {
			*open, m.hover = false, ""
		}
	}
	if m.hover != key {
		return nil
	}
	return &m.panel
}

// onPanel reports whether the pointer is on the hovered picker's panel or
// in the gap between it and anchor.
func (m *barMenus) onPanel(anchor ui.Element) bool {
	b := anchor.Bounds()
	if b.W == 0 || m.panel.W == 0 {
		return false
	}
	px, py, _ := anchor.PointerPosition()
	return nearby(m.panel, b.X+px, b.Y+py, 12)
}
