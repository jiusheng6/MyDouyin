package app

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// plainVideo is a wide video of one colour.
type plainVideo struct{ color.Color }

func (f plainVideo) Next() (ui.VideoFrame, error) {
	img := image.NewRGBA(image.Rect(0, 0, 192, 108))
	draw.Draw(img, img.Bounds(), image.NewUniform(f.Color), image.Point{}, draw.Src)
	return ui.VideoFrame{Image: img}, nil
}
func (plainVideo) Rewind() error { return nil }

// #1672: over a white picture the rail's white icons stand out by 3:1, what
// WCAG asks of an icon, and the middle of the picture stays white.
func TestRailReadsOverWhiteVideo1672(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]color.Color{"white": color.White, "mid": color.RGBA{116, 142, 168, 255}, "dark": color.RGBA{24, 26, 34, 255}} {
		p := stub("推荐", 1)
		s := p.list[0]
		vp, err := ui.NewVideoPlayer(plainVideo{c})
		if err != nil {
			t.Fatal(err)
		}
		defer vp.Close()
		s.loading, s.vp = false, vp
		s.v.W, s.v.H, s.v.Likes, s.v.Comments, s.v.Collects, s.v.Shares = 1920, 1080, 25, 3, 12, 111
		a := withRoots(&app{pages: []*page{p}, paused: true, theater: true})
		tt := newTesterSized(a, 1280, 720)
		for range 3 {
			tt.Frame()
			tt.Advance(300 * time.Millisecond)
		}
		shot(t, tt, "1672-"+name+".png")
		if name != "white" {
			continue
		}
		img := tt.Image()
		at := func(x, y float32) color.RGBA {
			scale := float32(img.Bounds().Dx()) / 1280
			return img.RGBAAt(int(x*scale), int(y*scale))
		}
		if px := at(640, 360); px.R != 255 {
			t.Errorf("the middle of the picture is %v, want white", px)
		}
		for _, label := range []string{"点赞", "评论", "收藏", "分享"} {
			r, ok := tt.Find(label)
			if !ok {
				t.Fatalf("no %s", label)
			}
			px := at(r.X+8, r.Y+1) // over the icon's left edge, where the shade is thinnest
			if got := 1.05 / (math.Pow((float64(px.R)/255+0.055)/1.055, 2.4) + 0.05); got < 3 {
				t.Errorf("%s stands out %.2f:1 over %v, want 3:1", label, got, px)
			}
		}
	}
}
