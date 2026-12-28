package app

import (
	"context"
	"math"
	"testing"

	"douyin/internal/plugin"
)

type fakeAspectPlugin struct {
	emptyPluginInstance
}

func (f *fakeAspectPlugin) HomeFeed(context.Context, string) (plugin.HomeFeed, error) {
	return plugin.HomeFeed{
		Sections: []plugin.FeedSection{
			{
				ID:         "wide-sec",
				Title:      "横版精选",
				CardAspect: "16:9",
				Cards: []plugin.CatalogCard{
					{ID: "h-wide", Title: "横屏封面"},
					{ID: "h-card-tall", Title: "卡片竖屏覆写", CoverAspect: "3:4"},
				},
			},
		},
	}, nil
}

func (f *fakeAspectPlugin) BrowseCatalog(_ context.Context, q plugin.BrowseQuery) (plugin.BrowsePage, error) {
	switch q.Kind {
	case "wide":
		return plugin.BrowsePage{
			Page: 1,
			Cards: []plugin.CatalogCard{
				{ID: "w1", Title: "分类横版卡"},
				{ID: "w2", Title: "像素竖版卡", Width: 600, Height: 900},
			},
		}, nil
	case "page43":
		return plugin.BrowsePage{
			Page:   1,
			Aspect: "4:3",
			Cards: []plugin.CatalogCard{
				{ID: "p1", Title: "页级4比3卡"},
				{ID: "p2", Title: "方图覆写卡", Aspect: "1:1"},
			},
		}, nil
	default:
		return plugin.BrowsePage{
			Page: 1,
			Cards: []plugin.CatalogCard{
				{ID: "d1", Title: "默认比例卡"},
			},
		}, nil
	}
}

func TestPluginPosterHeightDefaultsAndOverrides(t *testing.T) {
	t.Parallel()
	const w float32 = 200

	// Unspecified standard plugin keeps legacy 1.42x poster height.
	plain := &pluginApp{id: "plain", manifest: plugin.Manifest{ID: "plain"}}
	if got := pluginPosterHeight(plain, plugin.CatalogCard{ID: "1"}, w); math.Abs(float64(got-284)) > 0.01 {
		t.Fatalf("default poster height = %v, want 284", got)
	}

	// Unspecified radio plugin keeps legacy 1:1 square height.
	radio := &pluginApp{id: "radio", manifest: plugin.Manifest{ID: "radio", Group: plugin.GroupReadListen}}
	if got := pluginPosterHeight(radio, plugin.CatalogCard{ID: "1"}, w); math.Abs(float64(got-200)) > 0.01 {
		t.Fatalf("radio default height = %v, want 200", got)
	}

	// Manifest -> Channel/Page -> Card precedence.
	custom := &pluginApp{id: "custom", manifest: plugin.Manifest{ID: "custom", CardAspect: "4:3"}}
	if got := pluginPosterHeight(custom, plugin.CatalogCard{ID: "1"}, w); math.Abs(float64(got-150)) > 0.1 {
		t.Fatalf("manifest 4:3 height = %v, want 150", got)
	}
	if got := pluginPosterHeight(custom, plugin.CatalogCard{ID: "1"}, w, "16:9"); math.Abs(float64(got-112.5)) > 0.1 {
		t.Fatalf("scope 16:9 height = %v, want 112.5", got)
	}
	if got := pluginPosterHeight(custom, plugin.CatalogCard{ID: "1", CoverAspect: "3:4"}, w, "16:9"); math.Abs(float64(got-266.67)) > 0.2 {
		t.Fatalf("card 3:4 height = %v, want 266.67", got)
	}
}

func TestPluginCardAspectRenderedGeometry(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	m := plugin.Manifest{
		ID:           "aspect_ui",
		Name:         "AspectUI",
		Label:        "比例测试",
		Capabilities: []string{plugin.CapHome, plugin.CapCatalog},
		CatalogFilters: []plugin.FilterGroup{{
			Key:   "kind",
			Label: "分类",
			Options: []plugin.FilterOption{
				{Value: "wide", Label: "横版", CardAspect: "16:9"},
				{Value: "page43", Label: "四比三"},
				{Value: "default", Label: "默认"},
			},
		}},
	}
	fake := &fakeAspectPlugin{}
	reg := env.a.ensurePluginRegistry()
	reg.RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)

	env.tt.SetSize(1280, 900)
	env.a.switchMode(pluginMode("aspect_ui"))
	env.wait(t, "home cards", func() bool { return env.tt.HasText("横屏封面") && env.tt.HasText("卡片竖屏覆写") })

	// On home: section 16:9 vs card 3:4 override.
	wideHome, ok1 := env.tt.Find("横屏封面")
	tallHome, ok2 := env.tt.Find("卡片竖屏覆写")
	if !ok1 || !ok2 {
		t.Fatalf("missing home cards: ok1=%v ok2=%v", ok1, ok2)
	}
	if math.Abs(float64(wideHome.W-tallHome.W)) > 1 {
		t.Fatalf("expected equal card width, got wide=%v tall=%v", wideHome, tallHome)
	}
	// Card height difference equals poster height difference: w/(3/4) - w/(16/9) = w * (4/3 - 9/16) = 0.7708*w.
	wantDiff := float64(wideHome.W) * (4.0/3.0 - 9.0/16.0)
	gotDiff := float64(tallHome.H - wideHome.H)
	if math.Abs(gotDiff-wantDiff) > 4 {
		t.Fatalf("home card height diff = %.2f, want ~%.2f (wide=%v tall=%v)", gotDiff, wantDiff, wideHome, tallHome)
	}

	// Switch to Catalog: FilterOption CardAspect ("16:9") vs card Width/Height (600x900 -> 2:3).
	env.a.pluginSelectRoot(pluginRootCatalog)
	env.wait(t, "catalog wide", func() bool { return env.tt.HasText("分类横版卡") && env.tt.HasText("像素竖版卡") })
	catWide, ok1 := env.tt.Find("分类横版卡")
	catDim, ok2 := env.tt.Find("像素竖版卡")
	if !ok1 || !ok2 {
		t.Fatalf("missing catalog wide cards: ok1=%v ok2=%v", ok1, ok2)
	}
	wantCatDiff := float64(catWide.W) * (1.5 - 9.0/16.0)
	if got := float64(catDim.H - catWide.H); math.Abs(got-wantCatDiff) > 4 {
		t.Fatalf("catalog filter vs card dims diff = %.2f, want ~%.2f (wide=%v dim=%v)", got, wantCatDiff, catWide, catDim)
	}

	// Switch category pill to page-level "4:3" vs card "1:1" override.
	if err := env.tt.Click("四比三"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "catalog page43", func() bool { return env.tt.HasText("页级4比3卡") && env.tt.HasText("方图覆写卡") })
	page43, ok1 := env.tt.Find("页级4比3卡")
	sqCard, ok2 := env.tt.Find("方图覆写卡")
	if !ok1 || !ok2 {
		t.Fatalf("missing page43 cards: ok1=%v ok2=%v", ok1, ok2)
	}
	wantSqDiff := float64(page43.W) * (1.0 - 0.75)
	if got := float64(sqCard.H - page43.H); math.Abs(got-wantSqDiff) > 4 {
		t.Fatalf("catalog page 4:3 vs card 1:1 diff = %.2f, want ~%.2f (page43=%v sq=%v)", got, wantSqDiff, page43, sqCard)
	}
}
