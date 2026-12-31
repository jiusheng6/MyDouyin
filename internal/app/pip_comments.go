package app

import (
	"math"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// pipComments is 抖音's comments beside 小窗's video (#1813): 小窗 widens for
// them, the video keeping its size. They are a.sheet, as in the main window,
// which leaves the panel to 小窗 meanwhile (mainSheet).
type pipComments struct {
	on       bool // asked for; a live room between two videos has none to show
	wide     bool // 小窗 is widened for them
	mainOpen bool // the main window had its panel open before
	// Where 小窗 was before it widened, and where that put it.
	before, widened mygo.Rectangle
}

const (
	pipCommentsW = 320
	pipCommentsH = 270 // the least 小窗's height beside them: their tabs, a comment or two and the field
)

// mainSheet is the panel the main window shows.
func (a *app) mainSheet() *sheet {
	if a.pipComments.on {
		return nil
	}
	return a.sheet
}

// setPipComments opens or closes the comments in 小窗. Closed, the main
// window's panel is as it was.
func (a *app) setPipComments(on bool) {
	pc := &a.pipComments
	if on == pc.on {
		return
	}
	pc.on = on
	if on {
		pc.mainOpen = a.sheet != nil
		if a.sheet != nil {
			a.showSheetTab(a.sheet, sheetTabComments)
		}
		a.threeColOn, a.threeColOpened = false, false // the main window's, which shows none now
	} else if !pc.mainOpen {
		a.sheet = nil
	}
	a.widenPip(on)
	a.redraw()
}

// syncPipComments readies the comments of s, the video 小窗 plays, and
// returns the width they take: 0 for none.
func (a *app) syncPipComments(s *slot) float32 {
	pc := &a.pipComments
	if a.mode != modeDouyin {
		a.setPipComments(false)
	}
	if !pc.on {
		return 0
	}
	if s != nil { // else the next videos are loading
		a.widenPip(pipCommentsFor(s))
	}
	if !pc.wide {
		return 0
	}
	if s != nil && (a.sheet == nil || a.sheet.v.ID != s.v.ID) {
		a.sheet = a.videoSheet(s)
		a.showSheetTab(a.sheet, sheetTabComments)
	}
	return pipCommentsW
}

func pipCommentsFor(s *slot) bool { return s.v.Live == nil && !isLocalVideo(s.v) }

// widenPip makes 小窗 room for the comments, or takes it back: to where it
// was, or, moved or resized since, less their width.
func (a *app) widenPip(wide bool) {
	pc := &a.pipComments
	if wide == pc.wide {
		return
	}
	pc.wide = wide
	if a.pip == nil {
		return
	}
	b := a.pip.ContentBounds()
	if wide {
		pc.before = b
		a.pip.SetAspectRatio(0)
		a.pip.SetMinimumSize(pipMinSide+pipCommentsW, pipCommentsH)
		b.Width, b.Height = pipWithComments(b.Width, b.Height)
		a.pip.SetContentBounds(insideWork(b, mygo.Screen.DisplayMatching(b).WorkArea))
		pc.widened = a.pip.ContentBounds()
		return
	}
	a.pip.SetMinimumSize(pipMinSide, pipMinSide)
	if b == pc.widened {
		b = pc.before
	} else {
		b.Width -= pipCommentsW
	}
	a.pip.SetContentBounds(b)
	a.pipRatio = 0 // fitPip gives back the shape, and keeps it as 小窗 is resized
}

// pipWithComments is 小窗's size for a video w×h with the comments beside it.
func pipWithComments(w, h int) (int, int) {
	if h < pipCommentsH {
		w, h = int(math.Round(float64(w)*pipCommentsH/float64(h))), pipCommentsH
	}
	return w + pipCommentsW, h
}

// insideWork moves r into work, a display's, as far as it fits.
func insideWork(r, work mygo.Rectangle) mygo.Rectangle {
	r.X = max(work.X, min(r.X, work.X+work.Width-r.Width))
	r.Y = max(work.Y, min(r.Y, work.Y+work.Height-r.Height))
	return r
}

// pipCommentsPanel is the comments at 小窗's right, w wide, dark as all of
// 小窗 is. What they open is the main window's to show: an author, a
// picture, the login or Douyin's verification.
func (a *app) pipCommentsPanel(c *ui.Context, w float32) {
	prev := pal
	defer func() { pal = prev }()
	pal = a.paletteFor(true, modeDouyin)
	sh := a.sheet
	ui.Column(c.Key("pip-comments")).Absolute().Top(0).Right(0).Bottom(0).Width(w).Background(pal.raised).Children(func() {
		if sh != nil {
			a.sheetContent(c, sh, w)
		}
	})
	if sh != nil && a.sheet == nil { // its close button
		a.sheet = sh
		a.setPipComments(false)
	}
	if !a.cur().plays() || a.loginOpen || a.picViewer.open || a.cmShare != nil {
		a.leavePip()
	}
}
