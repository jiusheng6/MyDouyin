package app

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

// #1192: the knob of a bar's switch (全部弹幕, 清屏, 连播…) sits on the
// track's vertical middle, on and off, at whole and fractional scales, as
// 界面大小 makes them (2.2 is 110% on a Retina display), wherever the bar
// puts it: MyLive's top bar centers the 28-point chip in a 30-point row.
func TestToggleChipKnobCentered1192(t *testing.T) {
	const bgR, bgG, bgB = 0x16, 0x18, 0x23
	for _, top := range []float32{13, 13.25, 13.5} {
		for _, scale := range []float32{1, 1.1, 1.25, 1.5, 1.65, 1.75, 2, 2.2, 2.5, 2.75, 3} {
			for _, on := range []bool{false, true} {
				tt := ui.NewTester(func(c *ui.Context) {
					ui.Box(c).Size(200, 80).Background(ui.RGB(bgR, bgG, bgB)).Children(func() {
						ui.Row(c).Absolute().Top(top).Left(10).Height(30).AlignItems(ui.Center).Children(func() {
							toggleChip(c.Key("chip"), "全部弹幕", on)
						})
					})
				}, 200, 80)
				tt.SetScale(scale)
				tt.Frame()
				img := tt.Image()
				// The column through the knob's middle: the track starts 6
				// points into the chip and is 26 wide, the knob 11.
				mid := float32(10 + 6 + 2 + 5.5)
				if on {
					mid = 10 + 6 + 26 - 2 - 5.5
				}
				x := int(mid * scale)
				var track, knob, trackW, knobW float64
				for y := range img.Bounds().Dy() {
					px := img.RGBAAt(x, y)
					lit := max(math.Abs(float64(px.R)-bgR), math.Abs(float64(px.G)-bgG), math.Abs(float64(px.B)-bgB)) / 255
					white := max(0, (float64(min(px.R, px.G, px.B))-0x60)/(0xff-0x60))
					track += (float64(y) + 0.5) * lit
					trackW += lit
					knob += (float64(y) + 0.5) * white
					knobW += white
				}
				if trackW == 0 || knobW == 0 {
					t.Fatalf("top %v scale %v on %v: nothing drawn at column %d", top, scale, on, x)
				}
				if d := knob/knobW - track/trackW; math.Abs(d) > 0.05 {
					t.Errorf("top %v scale %v on %v: knob %+.2f px off the track's middle", top, scale, on, d)
				}
			}
		}
	}
}
