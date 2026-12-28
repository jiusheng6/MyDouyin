package app

import (
	"context"
	"image"
	"image/color"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
	"douyin/internal/hg"
)

// solidCover is a portrait cover all in c.
func solidCover(c color.RGBA) *picture {
	img := image.NewRGBA(image.Rect(0, 0, 90, 160))
	for i := range img.Pix {
		img.Pix[i] = []uint8{c.R, c.G, c.B, 255}[i%4]
	}
	return &picture{bmp: ui.NewBitmap(img)}
}

var (
	red  = color.RGBA{255, 0, 0, 255}
	blue = color.RGBA{0, 0, 255, 255}
)

func isRed(c color.RGBA) bool  { return c.R > 200 && c.B < 60 }
func isBlue(c color.RGBA) bool { return c.B > 200 && c.R < 60 }

// Stepping to the next video slides the last one's cover up and out as the
// next one's comes in from below; once in, the picture shows as it is.
func TestStepSlides(t *testing.T) {
	t.Parallel()
	im := newImages(func(string) ([]byte, error) { select {} }, func(func()) {})
	im.m["red"] = solidCover(red)
	im.m["blue"] = solidCover(blue)
	p := &page{title: "推荐", done: true, list: []*slot{
		{v: dy.Video{ID: "a", Poster: "red"}, loading: true},
		{v: dy.Video{ID: "b", Poster: "blue"}, loading: true},
	}}
	a := withRoots(&app{pages: []*page{p}, img: im})
	tt := newTester(a)
	tt.Frame()
	at := func(y float32) color.RGBA {
		return tt.Image().RGBAAt(600, int(y))
	}
	a.step(1)
	tt.Frame()
	tt.Advance(slideTime / 3)
	top, bottom := at(140), at(450)
	if !isRed(top) || !isBlue(bottom) {
		t.Fatalf("mid slide: top %v, bottom %v; want the red cover leaving above the blue one", top, bottom)
	}
	tt.Advance(slideTime)
	tt.Frame()
	if a.slide != nil {
		t.Fatal("the slide did not end")
	}
	if c := at(140); !isBlue(c) {
		t.Fatalf("after the slide the top shows %v, want the blue cover", c)
	}
}

// Hongguo's next episode slides in as the feed's next video does.
func TestHGStepEpisodeSlides(t *testing.T) {
	t.Parallel()
	svc := &playerStubHGService{resolveFn: func(_ context.Context, epID string) (hg.Playback, error) {
		return hg.Playback{EpisodeID: epID, Duration: time.Minute, ExpiresAt: time.Now().Add(time.Hour),
			Streams: []hg.Stream{{Definition: "720p", Codec: "h264", URL: "https://cdn.example/" + epID + ".mp4", Height: 720}}}, nil
	}}
	a, tt, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	a.switchMode(modeHongguo)
	tt.Frame()
	a.hg.img.m["red"] = solidCover(red)
	a.hg.img.m["blue"] = solidCover(blue)
	a.hgOpenPlayer(hg.Series{ID: "s", Title: "滑动剧", EpisodeCount: 2},
		[]hg.Episode{{ID: "e1", Index: 1, CoverURL: "red"}, {ID: "e2", Index: 2, CoverURL: "blue"}}, 0)
	tt.Frame()
	at := func(y int) color.RGBA { return tt.Image().RGBAAt(300, y) } // the stage's left, over the cover

	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Advance(slideTime / 3)
	if top, bottom := at(150), at(500); !isRed(top) || !isBlue(bottom) {
		t.Fatalf("mid slide: top %v, bottom %v; want episode 1's red cover leaving above episode 2's blue one", top, bottom)
	}
	if a.hg.player.epIdx != 1 {
		t.Fatalf("stepped to episode index %d, want 1", a.hg.player.epIdx)
	}
	tt.Advance(slideTime)
	tt.Frame()
	if a.slide != nil {
		t.Fatal("the slide did not end")
	}
}

// With the system asking for less motion a step cuts straight over, unless
// 系统关闭动画时保留上下滑动 is on: then 抖音's wheel and arrow keys slide as
// they do with motion on, and nothing else does (#1555).
func TestReducedMotionStepSlides1555(t *testing.T) {
	t.Parallel()
	key := func(k ui.Key) func(*app, *ui.Tester) { return func(_ *app, tt *ui.Tester) { tt.Key(0, k) } }
	wheel := func(dy float32) func(*app, *ui.Tester) {
		return func(_ *app, tt *ui.Tester) { tt.Scroll(600, 300, 0, dy) }
	}
	autoNext := func(a *app, _ *ui.Tester) {
		a.advanceAfterFrame(a.cur(), a.shownVideo())
		(<-a.posted)()
	}
	for _, tc := range []struct {
		name  string
		on    bool
		tt    bool // TikTok rather than 抖音
		up    bool
		act   func(*app, *ui.Tester)
		slide bool
	}{
		{name: "off, key", act: key(ui.KeyDown)},
		{name: "off, wheel", act: wheel(6)},
		{name: "on, down key", on: true, act: key(ui.KeyDown), slide: true},
		{name: "on, up key", on: true, up: true, act: key(ui.KeyUp), slide: true},
		{name: "on, wheel down", on: true, act: wheel(6), slide: true},
		{name: "on, wheel up", on: true, up: true, act: wheel(-6), slide: true},
		{name: "on, 连播", on: true, act: autoNext},
		{name: "on, TikTok", on: true, tt: true, act: key(ui.KeyDown)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			im := newImages(func(string) ([]byte, error) { select {} }, func(func()) {})
			im.m["red"], im.m["blue"] = solidCover(red), solidCover(blue)
			p := &page{title: "推荐", done: true, list: []*slot{
				{v: dy.Video{ID: "a", Poster: "red"}, loading: true},
				{v: dy.Video{ID: "b", Poster: "blue"}, loading: true},
			}}
			if tc.up { // from the second, red, back to the first, blue
				p.list[0].v.Poster, p.list[1].v.Poster, p.idx = "blue", "red", 1
			}
			a := withRoots(&app{pages: []*page{p}, img: im, slideAlways: tc.on, autoNext: true, posted: make(chan func(), 8)})
			if tc.tt {
				a.mode = modeTikTok
			}
			tt := ui.NewTesterWith(func(c *ui.Context) {
				unlock := lockTestView(a)
				defer unlock()
				a.view(c)
			}, 1100, 760, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			tt.Frame()
			from := p.idx
			tc.act(a, tt)
			tt.Frame()
			tt.Advance(slideTime / 3)
			if p.idx == from {
				t.Fatal("the step did not move to the other video")
			}
			at := func(y int) color.RGBA { return tt.Image().RGBAAt(600, y) }
			// By now the cover left fills only the end it leaves by: the top
			// going down, the bottom going up.
			leaving, coming := at(140), at(450)
			if tc.up {
				leaving, coming = at(570), at(300)
			}
			if tc.slide && (!isRed(leaving) || !isBlue(coming)) {
				t.Fatalf("mid slide: leaving %v, coming %v; want red going as blue comes", leaving, coming)
			}
			if !tc.slide && (!isBlue(leaving) || !isBlue(coming)) {
				t.Fatalf("after a cut: %v and %v; want the blue cover at once", leaving, coming)
			}
			tt.Advance(slideTime)
			tt.Frame()
			if !isBlue(at(140)) || !isBlue(at(450)) {
				t.Fatalf("after the step: %v and %v, want the blue cover", at(140), at(450))
			}
		})
	}
}

func TestSlideAlwaysSetting1555(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if a.slideAlways {
		t.Fatal("on by default; it should follow the system")
	}
	tt := newTester(a)
	a.openSettings(settingsWatch)
	tt.Frame()
	clickScrolled(t, tt, "系统关闭动画时保留上下滑动开关")
	tt.Frame()
	flushTestSettings(t, a)
	next := &app{}
	next.loadSettings(file)
	if !next.slideAlways {
		t.Fatal("the switch was not kept")
	}
}
