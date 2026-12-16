package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	livepkg "douyin/internal/live"
)

func TestDecoderLabel(t *testing.T) {
	defer setUILang(langChinese)
	for _, tc := range []struct{ lang, cpu, gpu string }{
		{langChinese, "CPU 软解", "GPU 硬解 · d3d11va-copy"},
		{langEnglish, "CPU decoding", "GPU decoding · d3d11va-copy"},
	} {
		setUILang(tc.lang)
		for decoder, want := range map[string]string{"": "—", "no": tc.cpu, "d3d11va-copy": tc.gpu} {
			if got := decoderLabel(decoder); got != want {
				t.Errorf("%s %q: got %q, want %q", tc.lang, decoder, got, want)
			}
		}
	}
}

type decoderProbe struct {
	fakeLiveVideoPlayer
	active string
}

func (d *decoderProbe) Decoder() string               { return d.active }
func (d *decoderProbe) Ready() bool                   { return true }
func (d *decoderProbe) Ended() bool                   { return false }
func (d *decoderProbe) Muted() bool                   { return true }
func (d *decoderProbe) Buffering() bool               { return false }
func (d *decoderProbe) PictureCount() uint64          { return 1 }
func (d *decoderProbe) Draw(c *ui.Context) ui.Element { return ui.Box(c) }

func TestDecoderLiveBadge(t *testing.T) {
	a := newMyLiveTestEnv(t).a
	a.switchMode(modeLive)
	cell := a.ml.cells[0]
	cell.platform, cell.roomID, cell.state = livepkg.PlatformHuya, "666", livepkg.StateLive
	engine := &decoderProbe{active: "d3d11va-copy"}
	cell.pl.vp = &streamPlayer{engine: engine}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { a.liveCellStage(c, a.ml, cell, "stage") })
	}, 640, 360)
	tt.Frame()
	tt.Move(320, 180)
	tt.Advance(250 * time.Millisecond)
	if !tt.HasText("GPU 硬解 · d3d11va-copy") {
		t.Fatalf("missing active decoder on live HUD: %q", tt.Texts())
	}
	engine.active = "no"
	tt.Frame()
	if tt.HasText("GPU 硬解 · d3d11va-copy") || !tt.HasText("CPU 软解") {
		t.Fatalf("stale decoder after fallback: %q", tt.Texts())
	}
	tt.Advance(controlsHideAfter + time.Second)
	tt.Advance(250 * time.Millisecond)
	if tt.HasText("CPU 软解") {
		t.Fatal("live decoder badge was left on screen after the controls hid")
	}
}

func TestDecoderTooltipTracksActiveEngine(t *testing.T) {
	engine := &decoderProbe{active: "d3d11va-copy"}
	vp := &streamPlayer{engine: engine}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Center().Children(func() {
			playbackButton(c.Key("play"), iconPause, 16, white, "暂停", vp)
		})
	}, 480, 200)
	tt.Frame()
	btn, ok := tt.Find("暂停")
	if !ok || btn.W != 32 || btn.H != 32 {
		t.Fatalf("play button changed: %+v", btn)
	}
	tt.Move(btn.X+btn.W/2, btn.Y+btn.H/2)
	check := func(want string) {
		t.Helper()
		tt.Frame()
		tt.Advance(time.Second)
		if !tt.HasText(want) || (want == "暂停" && tt.HasText("暂停 · ")) {
			t.Fatalf("want tooltip %q, got %q", want, tt.Texts())
		}
	}
	check("暂停 · GPU 硬解 · d3d11va-copy")
	engine.active = "no"
	check("暂停 · CPU 软解")
	engine.active = ""
	check("暂停")
	engine.active = "d3d11va-copy"
	vp.closed = true
	check("暂停")
}
