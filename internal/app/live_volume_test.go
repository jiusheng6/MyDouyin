package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	livepkg "douyin/internal/live"
)

func TestMyLiveVolumeFeedbackPerPane(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a, tt := env.a, env.tt
	a.switchMode(modeLive)
	a.liveSetLayout(liveLayout1x2)
	a.liveOpenRoomInSlot(0, livepkg.PlatformHuya, "661", "", "", "", "")
	a.liveOpenRoomInSlot(1, livepkg.PlatformHuya, "662", "", "", "", "")
	env.settle()
	a.ml.focusedSlot = 1
	// Newly opened secondary panes start muted. Exercise boost from the
	// saved 100% level, separately from the first nudge after mute.
	if a.ml.cells[1].muted {
		a.liveToggleMuteForCell(a.ml.cells[1])
	}
	tt.Key(ui.Shift, ui.KeyEqual)
	tt.Frame()
	right, ok := tt.Access("音量 105%")
	if !ok || right.Role != ui.RoleStatus || a.ml.cells[1].volume != 1.05 {
		t.Fatalf("focused pane volume feedback missing: %+v", right)
	}
	env.advance(600 * time.Millisecond)
	tt.Wheel(550, 400, 0, 120)
	tt.Frame()
	left, ok := tt.Access("音量 95%")
	if !ok || left.Bounds.X+left.Bounds.W >= right.Bounds.X || a.ml.cells[0].volume != .95 {
		t.Fatalf("wheel feedback outside the left pane: left=%+v right=%+v", left, right)
	}
	shot(t, tt, "live-volume-grid.png")
	env.advance(500 * time.Millisecond)
	if _, ok := tt.Access("音量 105%"); ok || !tt.HasText("95%") {
		t.Fatal("the two panes must dismiss their readouts independently")
	}
	tt.Key(0, ui.KeyM)
	tt.Frame()
	if _, ok := tt.Access("音量 0%"); !ok || a.ml.cells[1].volume != 1.05 {
		t.Fatal("mute should show silence while retaining the boosted level")
	}
	tt.Key(0, ui.KeyM)
	tt.Frame()
	_, muted := tt.Access("音量 0%")
	if _, ok := tt.Access("音量 105%"); !ok || muted {
		t.Fatal("unmute should replace the muted readout")
	}
	env.advance(indicatorFade)
	if _, ok := tt.Access("音量 105%"); ok || tt.HasText("#2 音量 105%") {
		t.Fatal("stale pane feedback after timeout")
	}
}

func TestMyLiveVolumePopupWheel(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a, tt := env.a, env.tt
	a.switchMode(modeLive)
	a.liveOpenRoomInSlot(0, livepkg.PlatformHuya, "663", "", "", "", "")
	env.settle()
	speaker, ok := tt.Find("静音")
	if !ok {
		t.Fatal("speaker missing")
	}
	tt.Wheel(550, 400, 0, -120)
	tt.Move(speaker.X+speaker.W/2, speaker.Y+speaker.H/2)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	slider, ok := tt.Access("画面音量")
	if !ok || slider.Value != "105%" {
		t.Fatalf("slider readout: %+v", slider)
	}
	if _, ok := tt.Access("音量 105%"); ok {
		t.Fatal("hovering the speaker left a duplicate volume readout")
	}
	x, y := slider.Bounds.X+slider.Bounds.W/2, slider.Bounds.Y+slider.Bounds.H/2
	tt.Move(x, y)
	tt.Wheel(x, y, 0, -120)
	tt.Frame()
	if slider, _ := tt.Access("画面音量"); slider.Value != "110%" || !tt.HasText("110%") || tt.HasText("105%") {
		t.Fatalf("wheel over slider should update once, got %q", slider.Value)
	}
}

func TestMyLiveVolumeNarrowFeedback(t *testing.T) {
	a := &app{now: func() time.Time { return time.Time{} }}
	cell := newLiveCell(-1)
	cell.owner = &liveWindow{app: a, cell: cell}
	a.liveNudgeVolumeForCell(cell, 2)
	for _, width := range []int{64, 108, 180} {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Children(func() {
				a.liveVolumeIndicator(c, cell, "narrow", ui.Rect{W: float32(width), H: 80})
			})
		}, width, 80)
		tt.Frame()
		r, ok := tt.Find("300%")
		if !ok || r.X < 0 || r.X+r.W > float32(width) || r.Y < 0 || r.Y+r.H > 80 {
			t.Fatalf("volume label %v outside %d × 80 pane", r, width)
		}
	}
}
