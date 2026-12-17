package app

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"douyin/internal/plugin"
	"github.com/egoist/mygo/ui"
)

type testHanimeCatalog struct{ fakeNovaPlugin }

func (*testHanimeCatalog) MediaClient() *http.Client { return &http.Client{} }

func newHanimeDockTest(t *testing.T) (*app, *ui.Tester, *pluginApp) {
	t.Helper()
	a, tt := allModesApp(t)
	b, ok := plugin.BuiltinBundle(plugin.HanimeID)
	if !ok {
		t.Fatal("missing HAnime1")
	}
	var m plugin.Manifest
	if err := json.Unmarshal(b.ManifestJSON, &m); err != nil {
		t.Fatal(err)
	}
	a.ensurePluginRegistry().RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, h *plugin.HistoryStore) (plugin.Instance, error) {
		return &testHanimeCatalog{fakeNovaPlugin{BaseInstance: plugin.BaseInstance{M: man, Hist: h}}}, nil
	})
	internPluginManifest(m)
	p := a.ensurePlugin(m.ID)
	p.authChecked, p.homeLoaded, p.catalog.loaded = true, true, true
	p.hist, _ = plugin.NewHistoryStore("")
	p.hist.Put(plugin.HistoryEntry{VariantID: "444", Title: "测试续看记录", PositionSec: 65})
	p.homeSections = []plugin.FeedSection{{ID: "home", Title: "首页推荐", Cards: []plugin.CatalogCard{{ID: "8", Title: "推荐样本"}}}}
	a.switchMode(pluginMode(m.ID))
	tt.Frame()
	tt.Frame()
	return a, tt, p
}

func TestHanimeCategoryDock(t *testing.T) {
	a, tt, p := newHanimeDockTest(t)
	if tt.HasText("继续观看") || tt.HasText("测试续看记录") || !tt.HasText("推荐样本") {
		t.Fatal("unexpected home feed", tt.Texts())
	}
	if _, ok := tt.Find("历史"); !ok {
		t.Fatal("missing history")
	}
	home, ok := tt.Find("首页")
	cat, found := tt.Find("分类")
	rank, shown := tt.Find("榜单")
	if !ok || !found || !shown || cat.Y <= home.Y || rank.Y <= cat.Y {
		t.Fatal("expected categories below home on left dock", tt.Texts())
	}
	tt.Move(cat.X+cat.W/2, cat.Y+cat.H/2)
	tt.Frame()
	tt.Advance(350 * time.Millisecond)
	if err := tt.Click("分类"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	if p.root != pluginRootCatalog || !tt.HasText("MMD") || !tt.HasText("本周排行") {
		t.Fatal("category options missing", tt.Texts())
	}
	for _, label := range []string{"MMD", "本周排行"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if p.catFilters["genre"] != "MMD" || p.catFilters["sort"] != "本週排行" {
		t.Fatal("wrong filter state", p.catFilters)
	}
	waitPluginCond(t, a, tt, "catalog", func() bool { return p.catalog.loaded })
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("榜单")
	waitPluginCond(t, a, tt, "daily chart", func() bool { return p.ranking.loaded })
	tt.Advance(300 * time.Millisecond)
	if p.root != pluginRootRanking || !tt.HasText("#1") || !tt.HasText("日榜") || tt.HasText("MMD") {
		t.Fatal("missing ranking view", tt.Texts())
	}
	checkSort := func(sort string) {
		t.Helper()
		inst := p.inst.(*testHanimeCatalog)
		inst.mu.Lock()
		defer inst.mu.Unlock()
		q := inst.browseCalls[len(inst.browseCalls)-1]
		if q.Sort != sort || q.Genre != "" || q.Page != 1 {
			t.Fatalf("wrong chart request: %+v", q)
		}
	}
	checkSort("本日排行")
	click("周榜")
	waitPluginCond(t, a, tt, "weekly chart", func() bool { return p.ranking.loaded })
	checkSort("本週排行")
	click("月榜")
	waitPluginCond(t, a, tt, "monthly chart", func() bool { return p.ranking.loaded })
	checkSort("本月排行")
	click("分类")
	if p.root != pluginRootCatalog || p.catFilters["genre"] != "MMD" || p.catFilters["sort"] != "本週排行" || !p.catalog.loaded {
		t.Fatal("lost catalog state")
	}
	click("榜单")
	if p.rankFilters["sort"] != "本月排行" || !p.ranking.loaded {
		t.Fatal("lost chart state")
	}
	click("首页")
	if entry, ok := p.hist.Get("444"); !ok || entry.PositionSec != 65 || tt.HasText("继续观看") || tt.HasText("测试续看记录") {
		t.Fatal("home rail or lost watch history")
	}
}
