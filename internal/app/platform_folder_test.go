package app

import (
	"slices"
	"strconv"
	"testing"

	"douyin/internal/plugin"
	"github.com/egoist/mygo/ui"
)

func addTestPlatforms(a *app, n int) {
	r := a.ensurePluginRegistry()
	for i := 1; i <= n; i++ {
		m := novaVODTestManifest()
		m.ID = "sample" + strconv.Itoa(i)
		m.Label = "平台" + strconv.Itoa(i)
		m.Name = "SampleMedia" + strconv.Itoa(i)
		m.Aliases = nil
		r.RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
			return &fakeNovaPlugin{BaseInstance: plugin.BaseInstance{M: man, Hist: hist}}, nil
		})
		internPluginManifest(m)
	}
}

func TestBrandMenuLargeFolder(t *testing.T) {
	a, tt := allModesApp(t)
	tt.SetSize(1080, 780)
	a.brandMenuOpen = true
	tt.Frame()
	tt.Frame()
	q, ok := tt.Find("退出海雀")
	if !ok {
		t.Fatal("no quit control")
	}
	addTestPlatforms(a, 24)
	tt.Frame()
	tt.Frame()
	if after, ok := tt.Find("退出海雀"); !ok || after.Y != q.Y {
		t.Fatalf("plugins changed menu height %v -> %v", q, after)
	}
	if tt.HasText("平台17") {
		t.Fatal("middle item in shortcut strip")
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
	}
	click("更多 · 影视剧集")
	click("搜索平台")
	tt.Type("sAMPLE17")
	tt.Frame()
	tt.Frame()
	if !tt.HasText("平台17") || slices.Contains(tt.Texts(), "平台1") {
		t.Fatal("search by plugin ID did not narrow results")
	}
	click("切换到 SampleMedia17")
	chosen := pluginMode("sample17")
	if a.mode != chosen || a.brandMenuOpen {
		t.Fatalf("expected selected plugin: %v", a.mode)
	}
	click("切换模式")
	if !tt.HasText("平台17") {
		t.Fatal("current selection not promoted")
	}
	click("更多 · 影视剧集")
	if !slices.Contains(tt.Texts(), "平台1") {
		t.Fatal("stale filter")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !a.brandMenuOpen || a.brandFolder != nil {
		t.Fatal("Escape did not return to group list")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	a.switchMode(modeDouyin)
	tt.Frame()
	click("切换模式")
	if !tt.HasText("平台17") {
		t.Fatal("last used platform not retained")
	}
	a.modes.hide(chosen, true)
	tt.Frame()
	tt.Frame()
	click("更多 · 影视剧集")
	if tt.HasText("平台17") {
		t.Fatal("hidden plugin still in group")
	}
	click("返回")
	if a.brandFolder != nil || !a.brandMenuOpen {
		t.Fatal("back did not return to menu")
	}
}
