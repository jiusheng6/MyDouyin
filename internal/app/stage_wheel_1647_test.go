package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestStageWheel1647VerticalSplitAndAlt(t *testing.T) {
	for _, tc := range []struct {
		wheel                   stageWheel
		topVolume, bottomVolume bool
	}{
		{stageWheelTopVideo, false, true},
		{stageWheelTopVolume, true, false},
	} {
		t.Run(string(tc.wheel), func(t *testing.T) {
			e := newStageWheelEnv(t, tc.wheel)
			centerX := (e.left + e.right) / 2
			topY := e.a.pictureBounds.Y + e.a.pictureBounds.H*0.25
			bottomY := e.a.pictureBounds.Y + e.a.pictureBounds.H*0.75
			turn := func(y float32, mods ui.Modifiers) (stepped, changedVolume bool) {
				e.a.cur().idx = 1
				e.a.setVolume(0.5, false)
				e.a.lastNav = time.Time{}
				beforeIdx, beforeVolume := e.a.cur().idx, e.a.volume
				e.tt.HoldModifiers(mods)
				e.tt.Wheel(centerX, y, 0, onOff(y == topY, float32(-120), 120))
				e.tt.HoldModifiers(0)
				e.tt.Frame()
				return e.a.cur().idx != beforeIdx, e.a.volume != beforeVolume
			}
			want := func(where string, y float32, mods ui.Modifiers, step, volume bool) {
				t.Helper()
				stepped, changed := turn(y, mods)
				if stepped != step || changed != volume {
					t.Fatalf("%s: stepped %v, volume changed %v, want %v and %v", where, stepped, changed, step, volume)
				}
			}

			want("top", topY, 0, !tc.topVolume, tc.topVolume)
			want("bottom", bottomY, 0, !tc.bottomVolume, tc.bottomVolume)
			want("top with Alt", topY, ui.Alt, tc.topVolume, !tc.topVolume)
			want("bottom with Alt", bottomY, ui.Alt, tc.bottomVolume, !tc.bottomVolume)
		})
	}
}
