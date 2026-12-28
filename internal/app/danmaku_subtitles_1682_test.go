package app

import (
	"fmt"
	"testing"
	"time"

	"douyin/internal/bili"
)

// 防挡字幕 in B 站's 弹幕设置 keeps scrolling, top-pinned and bottom-pinned
// comments alike off the foot of the picture, where subtitles are, whatever
// the 显示区域 (#1682).
func TestDanmakuKeepsOffSubtitles(t *testing.T) {
	t.Parallel()
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	a.dmMergeOff = true
	bp := a.bili.player
	bp.dmLoading, bp.dmLoaded = false, true
	for i := range 300 {
		bp.danmaku = append(bp.danmaku, bili.Danmaku{ID: int64(i + 1), Text: fmt.Sprintf("弹幕%03d", i), Mode: []int{1, 4, 5}[i%3]})
	}
	const w, h = 1600, 900
	lowest := func(area float32) float32 {
		st := a.danmakuStyle()
		st.Area = area
		a.setDanmakuStyle(st)
		flying, _ := flyDanmakuBulletsByRate(a, &dmField{}, bp.danmaku, biliDanmakuToBullet, time.Second, w, h, a.dmVideoFlight(), 1, dmPointer{})
		var y float32
		for _, f := range flying {
			y = max(y, f.y+float32(a.dmLaneHeight()))
		}
		return y
	}
	if y := lowest(0.25); y < 0.95*h {
		t.Fatalf("before: comments end at %.0f, want the bottom-pinned ones at the foot of %d", y, h)
	}
	tt.SetSize(1600, 1000) // wide enough for the bar to show 弹幕设置
	tt.Frame()
	tt.Frame()
	for _, label := range []string{"弹幕设置", "弹幕防挡字幕"} {
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %s: %v (texts=%q)", label, err, tt.Texts())
		}
		tt.Frame()
	}
	for _, area := range []float32{0.25, 1} {
		if y := lowest(area); y > 0.8*h || y < 0.7*h {
			t.Fatalf("area %.2f: comments end at %.0f of %d, want just above the subtitles' fifth", area, y, h)
		}
	}
}
