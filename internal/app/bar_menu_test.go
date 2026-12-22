package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func barTarget(t *testing.T, tt *ui.Tester, label string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("no %q: %q", label, tt.Texts())
	}
	return r
}

func hoverOver(tt *ui.Tester, r ui.Rect) {
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	tt.Frame()
}

// #1296: a picker opens as the pointer comes onto its chip, stays while the
// pointer crosses to its items, and closes a moment after the pointer left
// both; the neighbouring chip's takes over at once.
func TestBarPickerFollowsThePointer(t *testing.T) {
	t.Parallel()
	a, tt := wheelFeedApp(t)
	hoverOver(tt, barTarget(t, tt, "清晰度：智能"))
	if !a.qualityOpen {
		t.Fatal("hovering 清晰度 did not open its menu")
	}
	panel := a.menus.panel
	if panel.W == 0 {
		t.Fatal("the open menu did not report its panel")
	}
	tt.Move(panel.X+panel.W/2, panel.Y+panel.H/2)
	tt.Advance(time.Second)
	tt.Frame()
	if !a.qualityOpen {
		t.Fatal("the menu closed under the pointer")
	}

	tt.Move(640, 300) // the picture
	tt.Frame()
	tt.Advance(hoverGrace / 2)
	tt.Frame()
	if !a.qualityOpen {
		t.Fatal("the menu closed before the grace ran out")
	}
	tt.Advance(hoverGrace)
	tt.Frame()
	if a.qualityOpen {
		t.Fatal("the menu stayed open after the pointer left it")
	}

	hoverOver(tt, barTarget(t, tt, "清晰度：智能"))
	hoverOver(tt, barTarget(t, tt, "倍速：倍速"))
	if a.qualityOpen || !a.speedOpen {
		t.Fatalf("moving to 倍速: quality %v, speed %v; want only speed open", a.qualityOpen, a.speedOpen)
	}
}

// #1296: with a menu open, a click on the picture closes it and does not
// play or pause; the next click does.
func TestBarMenuPictureClickOnlyCloses(t *testing.T) {
	t.Parallel()
	a, tt := wheelFeedApp(t)
	if err := tt.Click("倍速：倍速"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.speedOpen {
		t.Fatal("clicking 倍速 did not open its menu")
	}
	paused := a.paused
	click := func() { // and wait out a double click's, which a click's play or pause waits for
		tt.ClickAt(640, 300)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
	}
	click()
	if a.speedOpen || a.paused != paused {
		t.Fatalf("click on the picture: menu open %v, paused %v; want closed and paused %v", a.speedOpen, a.paused, paused)
	}
	click()
	if a.paused == paused {
		t.Fatal("the next click on the picture did not play or pause")
	}
}

// #1296: Escape closes the open menu before it leaves full screen.
func TestBarMenuEscapeBeforeFullScreen(t *testing.T) {
	t.Parallel()
	a, tt := wheelFeedApp(t)
	a.toggleFullScreen()
	tt.Frame()
	hoverOver(tt, barTarget(t, tt, "倍速：倍速"))
	if !a.speedOpen {
		t.Fatal("hovering 倍速 did not open its menu")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.speedOpen || !a.fullScreen() {
		t.Fatalf("first Escape: menu open %v, full screen %v; want the menu closed, full screen kept", a.speedOpen, a.fullScreen())
	}
	tt.Frame()
	if a.speedOpen {
		t.Fatal("the menu opened again under the pointer after Escape")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.fullScreen() {
		t.Fatal("second Escape did not leave full screen")
	}
}

// #1296: YouTube's menus rise from their own button at any window size, and
// a click on 剧场 closes the one open as it turns the theater on.
func TestYouTubeMenusFollowTheirButtons(t *testing.T) {
	t.Parallel()
	a, tt, _ := ytPlayerHarness(t, filepath.Join(t.TempDir(), "settings.json"), nil, nil)
	yp := ytOpenAndWait(t, a, tt, "first")
	for _, size := range [][2]int{{1280, 820}, {900, 640}} {
		tt.SetSize(size[0], size[1])
		tt.Move(400, 300)
		tt.Frame()
		for _, pill := range []struct {
			label string
			open  *bool
		}{{"倍速", &yp.speedOpen}, {"字幕", &yp.subtitleOpen}, {"音量", &yp.volumeOpen}} {
			b := barTarget(t, tt, pill.label)
			hoverOver(tt, b)
			p := a.menus.panel
			if !*pill.open || p.W == 0 {
				t.Fatalf("%dx%d: hovering %s did not open its menu", size[0], size[1], pill.label)
			}
			if mid, at := p.X+p.W/2, b.X+b.W/2; mid < at-1 || mid > at+1 || p.Y+p.H > b.Y {
				t.Fatalf("%dx%d: %s's menu %+v is not above its button %+v", size[0], size[1], pill.label, p, b)
			}
		}
	}
	theater := a.theater
	if err := tt.Click(onOff(theater, "退出剧场", "剧场")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if yp.speedOpen || yp.subtitleOpen || yp.volumeOpen || a.theater == theater {
		t.Fatalf("click on 剧场: menus open %v %v %v, theater %v; want all closed, theater %v", yp.speedOpen, yp.subtitleOpen, yp.volumeOpen, a.theater, !theater)
	}
}
