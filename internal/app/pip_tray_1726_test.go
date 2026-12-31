package app

import (
	"errors"
	"testing"

	"github.com/egoist/mygo"
)

// pipTrayApp plays the first of two videos in 小窗, with a tray to go to and
// every setting of it off.
func pipTrayApp(t *testing.T) (*app, *pipOpener) {
	t.Helper()
	a, o := newPipApp()
	a.newTray, _ = fakeTrayFactory()
	ready(t, a.feed.list[0])
	a.setPip(true)
	return a, o
}

func trayItem(t *testing.T, a *app, label string) *mygo.MenuItem {
	t.Helper()
	for _, it := range a.trayMenuItems() {
		if it.Label == label {
			return it
		}
	}
	t.Fatalf("no %s in the tray's menu", label)
	return nil
}

// #1726: with 小窗 open, closing the main window sends it to the tray, 小窗
// playing on, though 关闭窗口时缩到托盘 is off. The tray and 小窗's way back
// each show it again.
func TestCloseMainKeepsPip1726(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		back func(a *app)
		pip  bool // open after coming back
	}{
		"tray":                    {func(a *app) { trayItem(t, a, "打开海雀").Click(nil, nil) }, true},
		"回到主窗口":                   {(*app).leavePip, false},
		"小窗 closed by the system": {func(a *app) { a.pipWins[0].Close() }, false},
	} {
		t.Run(name, func(t *testing.T) {
			a, o := pipTrayApp(t)
			var e mygo.CloseEvent
			a.onMainClose(&e)
			if !e.DefaultPrevented() || !a.inTray || a.tray == nil || a.quitting {
				t.Fatalf("closed: prevented %v, in the tray %v, quitting %v", e.DefaultPrevented(), a.inTray, a.quitting)
			}
			if !a.pipOn || len(o.live()) != 1 || a.paused {
				t.Fatalf("closed: 小窗 %v, %d windows, paused %v", a.pipOn, len(o.live()), a.paused)
			}
			if a.pauseOnOpen()() {
				t.Fatal("the next video in 小窗 opens paused")
			}
			tc.back(a)
			if a.inTray || a.tray != nil || a.pipOn != tc.pip || a.paused {
				t.Fatalf("back: in the tray %v, 小窗 %v, paused %v", a.inTray, a.pipOn, a.paused)
			}
		})
	}
}

// #1726: 小窗 closed over a window in the tray leaves the tray, which shows
// the window or quits; what opens then waits, as nothing shows it.
func TestPipClosedOverTray1726(t *testing.T) {
	t.Parallel()
	a, o := pipTrayApp(t)
	a.onMainClose(&mygo.CloseEvent{})
	a.setPip(false) // its 关闭小窗
	if !a.inTray || a.tray == nil || len(o.live()) != 0 || !a.pauseOnOpen()() {
		t.Fatalf("小窗 closed: in the tray %v, %d windows", a.inTray, len(o.live()))
	}
	trayItem(t, a, "打开海雀").Click(nil, nil)
	if a.inTray {
		t.Fatal("the tray did not bring the window back")
	}
	var e mygo.CloseEvent
	a.onMainClose(&e) // no 小窗 now, and the setting off
	if e.DefaultPrevented() || !a.quitting {
		t.Fatalf("closed without 小窗: prevented %v, quitting %v", e.DefaultPrevented(), a.quitting)
	}
}

// #1726: quitting from the tray closes 小窗 and the tray with the app.
func TestQuitFromTrayClosesPip1726(t *testing.T) {
	t.Parallel()
	a, o := pipTrayApp(t)
	a.quit = func() { a.beforeQuit(&mygo.QuitEvent{}) }
	a.onMainClose(&mygo.CloseEvent{})
	trayItem(t, a, "退出").Click(nil, nil)
	if !a.shutdownDone || a.pipOn || len(o.live()) != 0 || a.tray != nil {
		t.Fatalf("quit: done %v, 小窗 %v, %d windows, tray %v", a.shutdownDone, a.pipOn, len(o.live()), a.tray)
	}
}

// #1726: 老板键 still hides 小窗 too, also over a window in the tray; and
// without a tray to come back from, closing the window quits.
func TestPipTrayLimits1726(t *testing.T) {
	t.Parallel()
	a, o := pipTrayApp(t)
	a.onMainClose(&mygo.CloseEvent{})
	a.bossKey()
	if a.pipOn || len(o.live()) != 0 || !a.paused || !a.inTray {
		t.Fatalf("老板键: 小窗 %v, paused %v, in the tray %v", a.pipOn, a.paused, a.inTray)
	}
	a.bossKey()
	if a.inTray || a.paused {
		t.Fatalf("老板键 again: in the tray %v, paused %v", a.inTray, a.paused)
	}

	a, _ = pipTrayApp(t)
	a.newTray = func() (trayHandle, error) { return nil, errors.New("no tray") }
	var e mygo.CloseEvent
	a.onMainClose(&e)
	if e.DefaultPrevented() || !a.quitting {
		t.Fatalf("no tray: prevented %v, quitting %v", e.DefaultPrevented(), a.quitting)
	}
}

// #1726: 隐身模式 goes on hiding 小窗 while the main window is in the tray.
func TestStealthPipOverTray1726(t *testing.T) {
	t.Parallel()
	a, _ := pipTrayApp(t)
	a.onMainClose(&mygo.CloseEvent{})
	if a.playerInTray() {
		t.Fatal("小窗 taken for hidden in the tray")
	}
	pip := &fakeStealthWin{bounds: mygo.Rectangle{X: 100, Y: 100, Width: 480, Height: 270}, opacity: 1}
	a.stealth.on = true
	now := a.clockNow()
	out, in := mygo.Point{}, mygo.Point{X: 200, Y: 200}
	a.stealthApply(pip, nil, out, false, now)
	a.stealthApply(pip, nil, out, false, now.Add(stealthDelay))
	if pip.opacity != 0 || !a.paused {
		t.Fatalf("pointer out: opacity %v, paused %v", pip.opacity, a.paused)
	}
	a.stealthApply(pip, nil, in, false, now.Add(2*stealthDelay))
	if pip.opacity == 0 || a.paused {
		t.Fatalf("pointer back: opacity %v, paused %v", pip.opacity, a.paused)
	}
}
