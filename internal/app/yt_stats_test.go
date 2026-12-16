package app

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/media"
	"douyin/internal/yt"
)

func TestYTStatsTrackAndResume(t *testing.T) {
	a, tt, opened := ytPlayerHarness(t, filepath.Join(t.TempDir(), "settings.json"), nil, func(media.StreamOptions) {
		time.Sleep(5 * time.Millisecond)
	})
	const resume = 27 * time.Second
	a.ytOpenVideoAt(yt.Video{ID: "sample", Title: "Test video"}, resume)
	waitYTPost(t, a, tt, func() bool { return a.yt.player.pl.vp != nil })
	yp := a.yt.player
	if opened.at(0).opts.ResumeAt != resume || yp.stream.opts.ResumeAt != 0 {
		t.Fatal("only the internal SABR stream should receive the resume hint")
	}
	if yp.stats.open || yp.stats.openedIn <= 0 || !yp.stats.next.IsZero() {
		t.Fatalf("unexpected stats before opening the panel: %+v", yp.stats)
	}
	if err := tt.Click("详细统计信息"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !yp.stats.open || !tt.HasText("1920 × 1080") || !tt.HasText("H.264") || !tt.HasText("—") || tt.HasText("0 B/s") {
		t.Fatalf("expected selected SABR track with unknown telemetry: %q", tt.Texts())
	}
	yp.stats.sample = media.PlaybackStats{Engine: "libmpv", DropsKnown: true, SpeedKnown: true, BufferKnown: true}
	tt.Frame()
	if !tt.HasText("0 B/s") || !tt.HasText("0.0 s") || !tt.HasText("0") {
		t.Fatalf("zero is a valid measurement: %q", tt.Texts())
	}
	tt.Advance(time.Second)
	tt.Frame()
	if tt.HasText("0 B/s") || tt.HasText("libmpv") {
		t.Fatal("stats did not refresh while the panel was open")
	}
	a.ytSetQuality(720)
	if !yp.stats.open || yp.stats.openedIn != 0 || !yp.stats.next.IsZero() {
		t.Fatal("changing quality should clear stale stats and keep the panel open")
	}
	waitYTPost(t, a, tt, func() bool { return yp.pl.vp != nil && !yp.loading })
	tt.Frame()
	if !tt.HasText("1280 × 720") || yp.stats.openedIn <= 0 {
		t.Fatal("panel did not reflect the newly opened track")
	}
	if err := tt.Click("详细统计信息"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if yp.stats.open || tt.HasText("掉帧") {
		t.Fatal("control bar did not toggle the overlay off")
	}
}

func TestYTStatsPanel(t *testing.T) {
	defer setUILang(langChinese)
	a, tt, opened := ytPlayerHarness(t, filepath.Join(t.TempDir(), "settings.json"), nil, nil)
	yp := ytOpenAndWait(t, a, tt, "sample")
	yp.session.Identity = yt.PlaybackWeb
	opened.at(0).setPos(107 * time.Second)
	yp.curFPS = 60
	for _, lang := range []string{langChinese, langEnglish} {
		setUILang(lang)
		yp.detail.Title = onOff(lang == langChinese, "YouTube 播放示例 · 1080p", "YouTube playback example · 1080p")
		a.yt.top().title = yp.detail.Title
		for _, size := range [][2]int{{1100, 760}, {960, 620}, {680, 360}, {460, 280}} {
			a.theater = size[0] < 900
			yp.drawerInit = true
			yp.drawerOpen = !a.theater
			yp.hud = hgStageHUD{}
			tt.SetSize(size[0], size[1])
			tt.Frame()
			tt.Frame()
			if err := tt.Click(tl("详细统计信息")); err != nil {
				t.Fatalf("stats button %s %v: %v", lang, size, err)
			}
			tt.Frame()
			yp.stats.sample = media.PlaybackStats{
				Engine: "libmpv", Codec: "avc1.64002A", Decoder: "d3d11va-copy", Width: 1920, Height: 1080,
				BytesPerSec: 5320000, SpeedKnown: true, Buffered: 25600 * time.Millisecond, BufferKnown: true,
				Dropped: 3, DropsKnown: true,
			}
			yp.stats.openedIn = 721 * time.Millisecond
			tt.Frame()
			shot(t, tt, fmt.Sprintf("youtube-stats-%s-%d.png", lang, size[0]))
			want := []string{tl("详细统计信息"), tl("下载速度 · 近 4 秒"), tl("缓存剩余"), tl("播放身份"), tl("网页已登录 · 会员未确认"), "libmpv", "1920 × 1080 · 60 fps", "H.264", "5.32 MB/s", "25.6 s"}
			want = append(want, tl("视频解码"), decoderLabel("d3d11va-copy"))
			if size[1] == 280 {
				want = append(want, tl("掉帧")+"  3", tl("起播耗时")+"  721 ms")
			} else {
				want = append(want, tl("分辨率"), tl("视频编码"), tl("掉帧"), tl("起播耗时"), "3", "721 ms")
			}
			for _, text := range want {
				if !tt.HasText(text) {
					t.Fatalf("missing %q at %s %v: %q", text, lang, size, tt.Texts())
				}
			}
			last, found := tt.Find(onOff(size[1] == 280, tl("起播耗时")+"  721 ms", "721 ms"))
			toggle, ok := tt.Find(tl("详细统计信息"))
			if !found || !ok || last.Y+last.H > toggle.Y {
				t.Fatalf("stats overlap controls at %s %v: last row %+v, toggle %+v", lang, size, last, toggle)
			}
			progress, found := tt.Find(tl("进度"))
			full, ok := tt.Find(tl("全屏"))
			if !found || !ok || full.X+full.W > progress.X+progress.W+1 {
				t.Fatalf("fullscreen outside control bar at %s %v: bar %+v, button %+v", lang, size, progress, full)
			}
			if err := tt.Click(tl("关闭统计信息")); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if yp.stats.open || yp.paused || tt.HasText(tl("掉帧")) {
				t.Fatal("closing the panel must leave playback running")
			}
		}
	}
}
