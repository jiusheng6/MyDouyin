package app

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

func TestDouyinDMVideoOnly(t *testing.T) {
	a := &app{mode: modeDouyin}
	s := &slot{v: dy.Video{W: 1080, H: 1920}}
	stage := ui.Rect{X: 14, Y: 23, W: 1280, H: 720}
	v := a.dyDanmakuView(s, false)
	if p := v.picture(stage); p != (ui.Rect{X: 451.5, Y: 23, W: 405, H: 720}) {
		t.Fatalf("portrait: %+v", p)
	}
	a.dyScale = dyScaleCover
	if p := a.dyDanmakuView(s, false).picture(stage); p != stage {
		t.Fatalf("cover: %+v", p)
	}
	if p := a.dyDanmakuView(s, true).picture(stage); p.W != 405 {
		t.Fatalf("pip: %+v", p)
	}
	a.dyScale = dyScale200
	a.dyZoom().panX = 32
	if p := a.dyDanmakuView(s, false).picture(stage); p.X != 281 || p.W != 810 || p.H != 720 {
		t.Fatalf("zoom: %+v", p)
	}
	a.mode = modeTikTok
	if a.dyDanmakuView(s, false).active {
		t.Fatal("affected TikTok")
	}
	a.mode = modeDouyin
	s.v.Live = &dy.Live{}
	if a.dyDanmakuView(s, false).active || s.dm.dyVideo {
		t.Fatal("affected live chat")
	}
}

func TestDouyinDMClipsBars(t *testing.T) {
	a := &app{mode: modeDouyin}
	s := &slot{v: dy.Video{W: 360, H: 640}}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(ui.RGB(0, 0, 0)).Children(func() {
			a.danmakuLayerIn(c, "clip-video", false, a.dyDanmakuView(s, false), func(w, h float32, _ time.Duration, _ dmPointer) ([]dmFlying, time.Duration) {
				return []dmFlying{{d: dy.Danmaku{Text: "左侧裁剪测试"}, x: -30, y: 16, n: 1}, {d: dy.Danmaku{Text: "右侧裁剪测试"}, x: w - 30, y: 16, n: 1}}, -1
			})
		})
	}, 960, 640)
	tt.Frame()
	im := tt.Image()
	visible := false
	for y := 0; y < im.Bounds().Dy()/4; y++ {
		for x := 0; x < im.Bounds().Dx(); x++ {
			if im.RGBAAt(x, y).R < 100 {
				continue
			}
			if x < im.Bounds().Dx()*300/960 || x >= im.Bounds().Dx()*660/960 {
				t.Fatalf("painted in side bar at %d,%d", x, y)
			}
			visible = true
		}
	}
	if !visible {
		t.Fatal("no visible text")
	}
}

func TestDouyinDMVolume(t *testing.T) {
	a := &app{mode: modeDouyin}
	list := make([]dy.Danmaku, 0, 800)
	for i := range 800 {
		list = append(list, dy.Danmaku{At: time.Duration(i) * 10 * time.Millisecond, Text: fmt.Sprintf("测试%d", i)})
	}
	for _, tc := range []struct {
		w, h  float32
		lanes int
	}{{1280, 720, 2}, {405, 720, 1}} {
		s := &slot{}
		a.dyDanmakuView(s, false)
		fly := func(at time.Duration) []dmFlying {
			out, _ := flyDanmakuArea(a, &s.dm, list, func(d dy.Danmaku) dy.Danmaku { return d }, at, tc.w, tc.h, dmPointer{})
			return out
		}
		if out := fly(8 * time.Second); len(out) == 0 || len(out) > 2*tc.lanes || s.dm.lanes != tc.lanes {
			t.Fatalf("%v visible=%d lanes=%d", tc, len(out), s.dm.lanes)
		}
		if full, _ := dyDMLanes(danmakuStyle{Size: 18, Area: 1}, tc.w, tc.h); full <= s.dm.lanes {
			t.Fatal("cannot increase density")
		}
	}
	if a.dmLaneCount(720) <= 2 {
		t.Fatal("shared defaults changed")
	}
}

func TestDouyinDMOptimisticSend(t *testing.T) {
	for _, edit := range []string{"", "下一条"} {
		p := stub("推荐", 1)
		s := p.list[0]
		s.v = dy.Video{ID: "demo", Duration: time.Minute}
		s.resume = time.Second
		a := &app{mode: modeDouyin, pages: []*page{p}, posted: make(chan func(), 1), dmText: "测试"}
		a.sendDanmaku = func(id, uid string, at time.Duration, text string) error {
			if at != time.Second || text != "测试" || id != "demo" {
				t.Errorf("unexpected timing or content")
			}
			return errors.New("offline")
		}
		a.sendBullet(s)
		if a.toast != "发送中…" || len(s.danmaku) != 1 || s.danmaku[0].At != time.Second || a.dmText != "" {
			t.Fatalf("no immediate state: %+v", s.danmaku)
		}
		a.dmText = edit
		select {
		case fn := <-a.posted:
			fn()
		case <-time.After(time.Second):
			t.Fatal("no callback")
		}
		want := edit
		if want == "" {
			want = "测试"
		}
		if a.dmText != want || len(s.danmaku) > 0 || s.dm.own.Text != "" {
			t.Fatalf("draft=%q want=%q", a.dmText, want)
		}
	}
}
