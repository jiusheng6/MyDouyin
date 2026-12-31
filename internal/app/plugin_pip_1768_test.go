package app

import (
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

// #1768: a plugin's video plays in 小窗 from its bar's button, or as the app is
// left with 自动小窗播放, plays and pauses there, comes back, and 小窗 closes as
// the video is left.
func TestPluginVideoInPip1768(t *testing.T) {
	env := newPluginTestEnv(t)
	a := env.a
	o := &pipOpener{}
	a.newPip = o.open
	m := plugin.Manifest{
		ID: "site", Name: "Site", Label: "站点", Version: "1.0.0", APIVersion: 2,
		Capabilities: []string{plugin.CapHome, plugin.CapDetail},
		Channels:     []plugin.ChannelSpec{{ID: "home", Title: "推荐", Kind: "shelves"}},
	}
	a.ensurePluginRegistry().RegisterCustom(m, func(m plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		return &verticalSitePlugin{plugin.BaseInstance{M: m, Hist: hist}}, nil
	})
	internPluginManifest(m)
	env.tt.SetSize(1600, 1000)
	a.switchMode(pluginMode("site"))
	p := a.ensurePlugin("site")
	click := func(tt *ui.Tester, what string) {
		t.Helper()
		if err := tt.Click(what); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	play := func() {
		t.Helper()
		env.wait(t, "home cards", func() bool { return env.tt.HasText("视频甲") })
		click(env.tt, "视频甲")
		env.wait(t, "the video", func() bool { return p.player != nil && p.player.pl.vp != nil && p.player.detailLoaded })
	}
	play()
	vp := p.player.pl.vp

	env.tt.Move(500, 400)
	env.tt.Frame()
	click(env.tt, "小窗")
	if !a.pipOn || !env.tt.HasText("小窗播放中") {
		t.Fatalf("小窗 %v: %q", a.pipOn, env.tt.Texts())
	}
	pt := ui.NewTester(a.pipView, 480, 270)
	pt.Move(100, 80)
	pt.Frame()
	if out := os.Getenv("PIP_PNG"); out != "" {
		pt.Advance(time.Second)
		f, _ := os.Create(out)
		defer f.Close()
		png.Encode(f, pt.Image())
	}
	if !pt.HasText("视频a") {
		t.Fatalf("小窗 names no video: %q", pt.Texts())
	}
	click(pt, "暂停")
	if !p.player.paused {
		t.Fatal("小窗's button did not pause")
	}
	click(pt, "播放")
	click(pt, "回到主窗口")
	env.tt.Frame()
	if a.pipOn || p.player.paused || p.player.pl.vp != vp || env.tt.HasText("小窗播放中") {
		t.Fatalf("back in the main window: 小窗 %v, paused %v", a.pipOn, p.player.paused)
	}

	a.blurAction = blurPip
	a.leftApp()
	if !a.pipOn {
		t.Fatal("left the app, 小窗 did not open")
	}
	a.pluginPop()
	if a.pipOn || len(o.live()) != 0 {
		t.Fatal("小窗 stays open with nothing to play")
	}
	play()
	a.setPip(true)
	a.switchMode(modeDouyin)
	if a.pipOn {
		t.Fatal("小窗 stays open in another mode")
	}
}
