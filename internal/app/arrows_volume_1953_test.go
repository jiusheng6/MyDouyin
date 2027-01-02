package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	livepkg "douyin/internal/live"
	"douyin/internal/plugin"
	"douyin/internal/tvbox"
)

// #1953: ↑ and ↓ turn the sound of the pane chosen with its volume panel never
// opened, and say the volume over its picture for a moment.
func TestArrowsTurnLiveGridVolume1953(t *testing.T) {
	t.Parallel()
	env := newMyLiveTestEnv(t)
	a, tt := env.a, env.tt
	a.switchMode(modeLive)
	a.liveSetLayout(liveLayout2x2)
	a.liveOpenRoomInSlot(0, livepkg.PlatformHuya, "660000", "", "左边的直播间", "主播甲", "")
	a.liveOpenRoomInSlot(1, livepkg.PlatformHuya, "660001", "", "右边的直播间", "主播乙", "")
	env.settle()
	cells := a.ml.cells
	for _, cell := range cells[:2] {
		cell.volume, cell.muted = 0.5, false
	}
	second, ok := tt.Find(cells[1].displayTitle())
	if !ok {
		t.Fatalf("no second room: %q", tt.Texts())
	}
	tt.ClickAt(second.X+60, second.Y+120)
	env.settle()

	tt.Key(0, ui.KeyUp)
	liveSays(t, env, "55%")
	saveLiveShot(t, tt, "1953-grid")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	liveSays(t, env, "45%")
	if cells[0].volume != 0.5 || cells[1].volume != 0.45 {
		t.Fatalf("volumes %g and %g, want the chosen second pane's alone to change", cells[0].volume, cells[1].volume)
	}
	env.advance(indicatorFade + 100*time.Millisecond)
	tt.Frame()
	if tt.HasText("45%") {
		t.Fatal("the volume still shows")
	}
}

// The long players do the same as their wheel, while W and S and a key the user
// chose stay.
func TestArrowsTurnLongVideoVolume1953(t *testing.T) {
	check := func(t *testing.T, a *app, tt *ui.Tester, shot string) {
		t.Helper()
		a.volume = 0.5
		tt.Key(0, ui.KeyUp)
		if says(t, tt, "音量", "55%"); a.volume != 0.55 {
			t.Fatalf("↑: volume %g, want 0.55", a.volume)
		}
		saveLiveShot(t, tt, shot)
		tt.Key(0, ui.KeyDown)
		if says(t, tt, "音量", "50%"); a.volume != 0.5 {
			t.Fatalf("↓: volume %g, want 0.5", a.volume)
		}
	}
	t.Run("bili", func(t *testing.T) {
		a, tt := newBiliPlayingApp(t, &stubBiliService{})
		check(t, a, tt, "1953-bili")
		a.bindKey(actPrev, 1, keyCombo{0, ui.KeyPageUp}) // in place of W: ↑ is 上一集's by choice
		tt.Frame()
		tt.Key(0, ui.KeyUp)
		tt.Frame()
		if a.volume != 0.5 {
			t.Fatalf("↑ kept for 上一个 in 快捷键 turned the volume to %g", a.volume)
		}
	})
	t.Run("bili live", func(t *testing.T) {
		a, tt := newBiliPlayingApp(t, &stubBiliService{})
		a.biliOpenLive(bili.LiveRoom{RoomID: 7, Title: "深夜电台", UName: "主播"})
		tt.Frame()
		check(t, a, tt, "1953-bili-live")
	})
	t.Run("youtube", func(t *testing.T) {
		a, tt, _ := ytPlayerHarness(t, filepath.Join(t.TempDir(), "settings.json"), nil, nil)
		ytOpenAndWait(t, a, tt, "first")
		check(t, a, tt, "1953-youtube")
	})
	t.Run("mytv", func(t *testing.T) {
		a, tt, _ := newTVTestApp(t, newFakeTVService())
		a.switchMode(modeTVBox)
		a.tvAddSubscription("", "http://nas/t4/tok")
		waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })
		a.tvOpenVod(tvbox.Vod{SiteKey: "alist", ID: "v1", Title: "漫长的季节"})
		waitTV(t, a, tt, "playing", func() bool { return a.tv.player != nil && a.tv.player.pl.vp != nil })
		check(t, a, tt, "1953-mytv")
	})
	t.Run("plugin", func(t *testing.T) {
		env := newPluginTestEnv(t)
		p := env.a.ensurePlugin("dongpian")
		env.a.switchMode(p.mode())
		env.a.pluginOpenWorkAt(p, plugin.CatalogCard{ID: "av_fanren_s1", Title: "凡人修仙传"}, "", 1, "", 0)
		env.wait(t, "a plugin's player", func() bool { return p.player != nil && len(p.player.episodes) > 0 && p.player.pl.vp != nil })
		ep := p.player.epIdx
		check(t, env.a, env.tt, "1953-plugin")
		if p.player.epIdx != ep {
			t.Fatal("an arrow changed the episode")
		}
	})
}
