package app

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
)

// #1970: the line of counts, publish time and partition under a video's title
// reads in both themes and both layouts: 4.5:1 on what it is drawn on.
func TestBiliWatchMetaLineContrast1970(t *testing.T) {
	t.Parallel()
	for _, theme := range []string{"light", "dark"} {
		for _, layout := range []string{"", "immersive"} {
			t.Run(theme+onOff(layout == "", "-classic", "-immersive"), func(t *testing.T) {
				a, tt := newBiliPlayingApp(t, &stubBiliService{})
				a.orbit.theme, a.biliWatchLayout = theme, layout
				bp := a.bili.player
				bp.video.Stat = bili.Stat{View: 8293, Danmaku: 19}
				bp.video.PubDate = time.Date(2026, 12, 20, 10, 47, 0, 0, time.Local)
				bp.video.TName = "UP动画剧场"
				bp.online = biliOnline{cid: bp.currentCID(), total: "1"}
				bp.drawerOpen, bp.drawerTab = layout != "", biliDrawerTabDetail
				tt.SetSize(1440, 900)
				tt.Frame()
				tt.Frame()
				img := tt.Image()
				texts := []string{"8293", "1 人正在看", "弹幕 19", "2026-12-20 10:47"}
				if layout == "" {
					texts = append(texts, "UP动画剧场")
				}
				for _, s := range texts {
					r, ok := tt.Find(s)
					if !ok {
						t.Fatalf("%q is not shown: %q", s, tt.Texts())
					}
					if got := textContrast(img, r); got < 4.5 {
						t.Errorf("%q has contrast %.2f, want at least 4.5", s, got)
					}
				}
			})
		}
	}
}

// textContrast is the WCAG contrast between the lightest and the darkest
// pixel of r: a text's ink and what it is on.
func textContrast(img *image.RGBA, r ui.Rect) float64 {
	lo, hi := 1.0, 0.0
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			p := img.RGBAAt(x, y)
			lin := func(v uint8) float64 { return math.Pow((float64(v)/255+0.055)/1.055, 2.4) }
			l := 0.2126*lin(p.R) + 0.7152*lin(p.G) + 0.0722*lin(p.B)
			lo, hi = min(lo, l), max(hi, l)
		}
	}
	return (hi + 0.05) / (lo + 0.05)
}
