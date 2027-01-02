package app

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
)

// landscape1981 is a 16:9 picture with a sun in its top right corner.
type landscape1981 struct{}

func (landscape1981) Rewind() error { return nil }
func (landscape1981) Next() (ui.VideoFrame, error) {
	const w, h = 640, 360
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{uint8(60 + y/4), uint8(110 + y/4), uint8(200 - y/4), 255}
			if ridge := 230 + int(40*math.Sin(float64(x)/60)); y > ridge {
				c = color.RGBA{40, uint8(90 + (y-ridge)/3), 60, 255}
			}
			if dx, dy := x-540, y-80; dx*dx+dy*dy < 45*45 {
				c = color.RGBA{255, 214, 90, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return ui.VideoFrame{Image: img}, nil
}

func biliPip1981(t *testing.T) (*app, *ui.Tester, *biliPlayer) {
	t.Helper()
	a, tt := biliPipApp(t)
	svc := a.bili.svc.(*stubBiliService)
	svc.playURLFn = func(_ context.Context, bvid string, cid int64, qn int) (bili.Playback, error) {
		pb := bili.Playback{BVID: bvid, CID: cid, Quality: qn, QualityLabel: bili.QualityLabel(qn), URL: "https://cdn.example/video.mp4", Duration: 3 * time.Minute}
		for _, q := range []int{127, 120, 116, 112, 80, 64, 32, 16} {
			pb.AcceptQualities = append(pb.AcceptQualities, bili.QualityOption{QN: q, Label: bili.QualityLabel(q), NeedVIP: q > 80, NeedLogin: q == 80})
		}
		return pb, nil
	}
	bp := a.bili.player
	a.biliSetQualityFor(bp, 64, "720P")
	waitUntil(t, a, tt, "720P streams", func() bool { return bp.pl.vp != nil && !bp.loading && bp.pb.Quality == 64 })
	biliAt(bp, 10*time.Second)
	a.setPip(true)
	tt.Frame()
	return a, tt, bp
}

// #1981: B 站's 小窗 changes the definition, going on from where it is, and
// turns the picture, 小窗 taking the turned picture's shape.
func TestBiliPipQualityAndRotation1981(t *testing.T) {
	t.Parallel()
	a, tt, bp := biliPip1981(t)
	pt := newPipTester(a, 480, 270)
	pt.Move(240, 100)
	pt.Frame()
	click(t, pt, "清晰度：720P")
	r, _ := pt.Find("4K · 大会员")
	for range 8 { // to the list's end and on
		pt.Wheel(r.X+r.W/2, r.Y+r.H/2, 0, 120)
		pt.Advance(500 * time.Millisecond)
		pt.Frame()
	}
	if !pt.HasText("360P") || bp.partIdx != 0 {
		t.Fatalf("the wheel over the menu: part %d, %q", bp.partIdx, pt.Texts())
	}
	for range 8 {
		pt.Wheel(r.X+r.W/2, r.Y+r.H/2, 0, -120)
		pt.Frame()
	}
	if bp.qualityOpen {
		t.Error("the main window's menu opens too")
	}
	click(t, pt, "4K · 大会员")
	if bp.pb.Quality != 64 || bp.loading || !pt.HasText("该清晰度需 B 站大会员账号") {
		t.Fatalf("4K without 大会员: %d, loading %v, %q", bp.pb.Quality, bp.loading, pt.Texts())
	}

	click(t, pt, "旋转画面")
	if got := a.videoRotation.of(bp.pl.vp).turns; got != 1 || a.pipVideo.orientationOf(bp.pl.vp).turns != 1 {
		t.Fatalf("turned %d quarters", got)
	}
	if want := 1280.0 / 720; math.Abs(a.pipRatio-want) > 0.01 { // the stub's picture is 720×1280
		t.Errorf("小窗's shape %.3f, want the turned picture's %.3f", a.pipRatio, want)
	}

	biliAt(bp, 42*time.Second)
	click(t, pt, "清晰度：720P")
	click(t, pt, "480P")
	tt.Frame() // the main window, where it shows under 小窗
	waitUntil(t, a, tt, "480P streams", func() bool { return bp.pl.vp != nil && !bp.loading })
	if at := bp.currentPos(); bp.pb.Quality != 32 || at != 42*time.Second || !a.pipOn {
		t.Fatalf("480P: quality %d at %v, 小窗 %v", bp.pb.Quality, at, a.pipOn)
	}
	pt.Frame()
	if got := a.pipVideo.orientationOf(bp.pl.vp).turns; got != 1 {
		t.Errorf("480P plays turned %d quarters", got)
	}
	pt.Key(0, ui.KeyR)
	if got := a.videoRotation.of(bp.pl.vp).turns; got != 2 {
		t.Errorf("R in 小窗: %d quarters", got)
	}
}

// Every control stays inside 小窗 and off the others at its least sizes, and
// the menu of definitions within it.
func TestBiliPipBarFits1981(t *testing.T) {
	defer uiEnglish.Store(uiEnglish.Load())
	for _, en := range []bool{false, true} {
		for _, size := range [][2]int{{480, 270}, {240, 135}, {270, 480}, {135, 240}} {
			uiEnglish.Store(false)
			a, _, bp := biliPip1981(t)
			uiEnglish.Store(en)
			bp.pb.Quality, bp.pb.QualityLabel = 116, "1080P60" // the longest
			vp, err := ui.NewVideoPlayer(landscape1981{})
			if err != nil {
				t.Fatal(err)
			}
			bp.pl.vp = vp
			w, h := float32(size[0]), float32(size[1])
			portrait := h > w
			pt := newPipTester(a, size[0], size[1])
			a.videoRotation.show(bp.rotationTarget(), vp)
			if portrait {
				a.videoRotation.turns = 1
			}
			pt.Move(w/2, 10)
			for range 3 {
				pt.Advance(50 * time.Millisecond)
				pt.Frame()
			}
			name := fmt.Sprintf("1981-pip-%dx%d-%s", size[0], size[1], onOff(en, "en", "zh"))
			keepShot(t, pt, name)
			var seen []ui.Rect
			for _, label := range []string{"上一集", "暂停", "下一集", "倍速：1.0x", "清晰度：1080P60", "旋转画面", "小窗方向：自动", "取消置顶", "隐身模式", "回到主窗口", "关闭小窗"} {
				el, ok := pt.Access(tl(label))
				r := el.Bounds
				if !ok || r.X < 0 || r.Y < 0 || r.X+r.W > w || r.Y+r.H > h {
					t.Errorf("%s: %s at %+v, found %v", name, label, r, ok)
				}
				for _, o := range seen {
					if r.X < o.X+o.W-0.5 && o.X < r.X+r.W-0.5 && r.Y < o.Y+o.H-0.5 && o.Y < r.Y+r.H-0.5 {
						t.Errorf("%s: %s %+v over another %+v", name, label, r, o)
					}
				}
				seen = append(seen, r)
			}
			click(t, pt, tl("清晰度：1080P60"))
			for range 3 {
				pt.Advance(200 * time.Millisecond)
				pt.Frame()
			}
			keepShot(t, pt, name+"-quality")
			if r, ok := pt.Find("8K · " + tl("大会员")); !ok || r.X < 0 || r.Y < 0 || r.X+r.W > w {
				t.Errorf("%s: the first definition at %+v, found %v: %q", name, r, ok, pt.Texts())
			}
		}
	}
}
