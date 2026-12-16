package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	livepkg "douyin/internal/live"
)

// Match the provider's descending rendition list, with the adaptive URL last.
func pandaQualityPlan(active string) livepkg.StreamPlan {
	return livepkg.StreamPlan{
		Platform: livepkg.PlatformPandaLive, RoomID: "stage", State: livepkg.StateLive,
		HlsURL: "https://fixture.live-video.net/" + active + ".m3u8",
		Qualities: []livepkg.Quality{
			{ID: "1080", Label: "1080p", Active: active == "1080"},
			{ID: "720", Label: "720p", Active: active == "720"},
			{ID: "auto", Label: "自动", Active: active == "auto"},
		},
	}
}

func TestMyLivePandaLiveQualitySwitch(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a, b := env.a, env.backend
	a.switchMode(modeLive)
	setPlan := func(id string) {
		b.mu.Lock()
		defer b.mu.Unlock()
		p := pandaQualityPlan(id)
		p.IsAdult = true
		b.plans["pandalive:stage"] = p
	}
	setPlan("1080")
	a.liveOpenRoomInSlot(0, livepkg.PlatformPandaLive, "stage", "", "", "", "")
	env.settle()
	cell := a.ml.cells[0]
	if !b.lastRequest.AutoHighest || b.lastRequest.QualityID != "" || !env.tt.HasText("1080p") ||
		!env.tt.HasText("画质") || !env.tt.HasText("19+") {
		t.Fatalf("expected highest quality and room badge: %+v, %v", b.lastRequest, env.tt.Texts())
	}

	selectQuality := func(tt *ui.Tester, id, label string) {
		t.Helper()
		setPlan(id)
		tt.Frame()
		tt.Frame()
		if err := tt.Click("切换画质"); err != nil {
			t.Fatalf("quality button missing: %v, %v", err, tt.Texts())
		}
		tt.Frame()
		if !tt.HasText("最高") || !tt.HasText("自动") {
			t.Fatalf("missing highest or automatic option: %v", tt.Texts())
		}
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		env.settle()
		tt.Frame()
		if b.lastRequest.QualityID != id || b.lastRequest.AutoHighest || cell.qualityShown() != label ||
			cell.menuOpen != "" || cell.activeURL != pandaQualityPlan(id).HlsURL {
			t.Fatalf("switch to %q: request=%+v label=%q menu=%q URL=%q", label, b.lastRequest, cell.qualityShown(), cell.menuOpen, cell.activeURL)
		}
	}
	selectQuality(env.tt, "720", "720p")
	lw := a.livePopOutCell(0)
	if lw == nil || lw.cell != cell {
		t.Fatal("pop-out lost playing room")
	}
	child := ui.NewTester(lw.view, liveMinWidth, liveMinHeight)
	selectQuality(child, "auto", "自动")
	if !child.HasText("19+") {
		t.Fatal("room badge missing in detached title")
	}
	lw.toggleFullScreen()
	selectQuality(child, "1080", "1080p")
	if b.resolveCount(livepkg.PlatformPandaLive, "stage") != 4 {
		t.Fatal("unexpected stream reload")
	}
}

func TestMyLivePandaLiveQualityFallback(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a, b := env.a, env.backend
	a.switchMode(modeLive)
	p := pandaQualityPlan("auto")
	p.Qualities = nil
	b.plans["pandalive:stage"] = p
	a.liveOpenRoomInSlot(0, livepkg.PlatformPandaLive, "stage", "", "", "", "")
	env.settle()
	cell := a.ml.cells[0]
	if cell.qualityShown() != "自动" || !cell.showQuality(true, false, 320) || cell.showQuality(false, false, 320) {
		t.Fatal("unknown HLS renditions should retain an automatic quality button on narrow tiles")
	}
	click := func(label string) {
		t.Helper()
		if err := env.tt.Click(label); err != nil {
			t.Fatalf("%s: %v; %v", label, err, env.tt.Texts())
		}
		env.settle()
	}
	click("切换画质")
	if !env.tt.HasText("未获取到清晰度列表") {
		t.Fatalf("missing quality probe hint: %v", env.tt.Texts())
	}
	p = pandaQualityPlan("1080")
	p.Qualities = []livepkg.Quality{p.Qualities[0], p.Qualities[2]}
	b.mu.Lock()
	b.plans["pandalive:stage"] = p
	b.mu.Unlock()
	click("重新检测")
	if cell.qualityShown() != "1080p" || !b.lastRequest.AutoHighest {
		t.Fatal("retry did not select the highest rendition")
	}
	click("切换画质")
	if !env.tt.HasText("仅有一种画质") {
		t.Fatalf("missing single quality hint: %v", env.tt.Texts())
	}
}

func TestMyLivePandaLiveQualityResponsive(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a := env.a
	a.switchMode(modeLive)
	a.liveSetLayout(liveLayout2x2)
	env.backend.plans["pandalive:stage"] = pandaQualityPlan("1080")
	a.liveOpenRoomInSlot(1, livepkg.PlatformPandaLive, "stage", "", "", "", "")
	env.settle()
	tt := ui.NewTester(func(c *ui.Context) { a.liveCellPane(c, a.ml, 1) }, 320, 240)
	// In this grid the border takes a few pixels from the pane's outer width.
	for _, width := range []int{240, 320, 470, 480, 490, 520} {
		tt.SetSize(width, 240)
		tt.Frame()
		tt.Frame()
		count := 0
		for _, n := range tt.AccessAll() {
			if n.Name != "切换画质" {
				continue
			}
			count++
			r := n.Bounds
			if r.W < 45 || r.X < 0 || r.X+r.W > float32(width) || (width <= 480) != (r.Y > 120) {
				t.Errorf("width %d: misplaced quality button %+v", width, r)
			}
		}
		if count != 1 {
			t.Errorf("width %d: got %d quality buttons", width, count)
		}
	}
}

func TestMyLivePandaLiveAccountButtonPrefersFilter(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a := env.a
	a.switchMode(modeLive)
	a.liveOpenRoomInSlot(0, livepkg.PlatformHuya, "1234", "", "", "", "")
	env.settle()
	l := a.ml
	if a.liveAuthTarget(l) != livepkg.PlatformHuya {
		t.Fatal("without a filter the focused room should remain the login target")
	}
	l.platformFilter = livepkg.PlatformPandaLive
	env.tt.Frame()
	if err := env.tt.Click("直播账号"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if !l.auth.open || l.auth.platform != livepkg.PlatformPandaLive || !l.auth.direct {
		t.Fatal("PandaLive filter should open PandaLive account management directly")
	}
}
