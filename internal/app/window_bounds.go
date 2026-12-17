package app

import (
	"runtime"

	"github.com/egoist/mygo"
)

// windowOverhang is, in DIPs, how far past its display's work area a sane
// normal window on Windows may reach (#925). Its bounds take in the
// invisible resize borders, about 8 DIPs a side: snapped to an edge or
// stretched to the work area's height, a window overhangs the work area by
// one border below and one each side. A maximized or full-screen frame
// kept as the normal bounds overhangs the monitor itself by a border above
// and below, as window-state.json's 2582×1622 px did on a 2560×1600 one.
const windowOverhang = 12

// oversizedWindow reports whether normal bounds b are larger than a
// window on work can be, short of maximizing.
func oversizedWindow(b, work mygo.Rectangle) bool {
	if work.Width <= 0 || work.Height <= 0 {
		return false
	}
	return b.Height > work.Height+windowOverhang || b.Width > work.Width+2*windowOverhang
}

// healedWindowBounds is a normal window for work: the launch size, smaller
// on a small display, centered in it.
func healedWindowBounds(work mygo.Rectangle) mygo.Rectangle {
	w := min(launchWinW, max(minWinW, work.Width*9/10), work.Width)
	h := min(launchWinH, max(minWinH, work.Height*9/10), work.Height)
	return mygo.Rectangle{X: work.X + (work.Width-w)/2, Y: work.Y + (work.Height-h)/2, Width: w, Height: h}
}

// fitWindowBounds is where a normal window with bounds b on work goes,
// and whether it has to move: an oversized one comes back at the launch
// size. Only Windows restores and keeps such bounds.
func fitWindowBounds(goos string, b, work mygo.Rectangle) (mygo.Rectangle, bool) {
	if goos != "windows" || !oversizedWindow(b, work) {
		return b, false
	}
	return healedWindowBounds(work), true
}

// healWindowBounds gives the main window normal bounds that fit its
// display, if Windows left it larger (#925): window-state.json kept a
// maximized or full-screen frame as its normal bounds, which it restores
// at launch and which Restore and leaving full screen go back to. The
// fitted bounds are what window-state.json keeps from then on.
func (a *app) healWindowBounds(goos string) {
	w := a.win
	if w == nil || w.IsMaximized() || w.IsFullScreen() || w.IsMinimized() || !w.IsVisible() {
		return
	}
	b := w.Bounds()
	if r, ok := fitWindowBounds(goos, b, mygo.Screen.DisplayMatching(b).WorkArea); ok {
		w.SetBounds(r)
	}
}

// healWindowBoundsLater is healWindowBounds once the window settled, for
// Restore and leaving full screen, whose events come as Windows still
// resizes the window.
func (a *app) healWindowBoundsLater() {
	go mygo.RunOnMain(func() { a.healWindowBounds(runtime.GOOS) })
}
