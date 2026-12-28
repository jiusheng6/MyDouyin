package app

import (
	"context"
	"fmt"
	"testing"

	"douyin/internal/plugin"
)

type fakeStickyCatalogPlugin struct {
	emptyPluginInstance
}

func (f *fakeStickyCatalogPlugin) BrowseCatalog(_ context.Context, q plugin.BrowseQuery) (plugin.BrowsePage, error) {
	prefix := "全部"
	if q.Kind == "series" {
		prefix = "剧集"
	}
	cards := make([]plugin.CatalogCard, 0, 36)
	for i := range 36 {
		cards = append(cards, plugin.CatalogCard{
			ID:    fmt.Sprintf("%s-%d", q.Kind, i),
			Title: fmt.Sprintf("%s作品%02d", prefix, i),
		})
	}
	return plugin.BrowsePage{Cards: cards, Page: 1, HasMore: false}, nil
}

func TestPluginStickyBarScrollStateMachine(t *testing.T) {
	t.Parallel()
	var bar pluginStickyBar
	bar.headerH = 80

	// Top of list: always in-flow, no overlay.
	if ov, hide := bar.update(0); ov || hide {
		t.Fatalf("at top Y=0: got (%v,%v), want (false,false)", ov, hide)
	}
	if ov, hide := bar.update(5); ov || hide {
		t.Fatalf("near top Y=5: got (%v,%v), want (false,false)", ov, hide)
	}

	// Scrolling down through header height: still in-flow, no premature jump.
	if ov, hide := bar.update(50); ov || hide {
		t.Fatalf("mid-header Y=50: got (%v,%v), want (false,false)", ov, hide)
	}

	// Scrolling down past header hides bar for maximum vertical space.
	if ov, hide := bar.update(200); ov || !hide {
		t.Fatalf("scrolled down Y=200: got (%v,%v), want (false,true)", ov, hide)
	}
	if ov, hide := bar.update(320); ov || !hide {
		t.Fatalf("continued scroll down Y=320: got (%v,%v), want (false,true)", ov, hide)
	}

	// Tiny upward jitter (<12px) does not flicker overlay on.
	if ov, hide := bar.update(315); ov || !hide {
		t.Fatalf("tiny up jitter Y=315: got (%v,%v), want (false,true)", ov, hide)
	}

	// Deliberate scroll up reveals the floating sticky bar.
	if ov, hide := bar.update(280); !ov || !hide {
		t.Fatalf("scroll up reveal Y=280: got (%v,%v), want (true,true)", ov, hide)
	}

	// Tiny downward jitter (<12px) keeps overlay stable without flicker.
	if ov, hide := bar.update(286); !ov || !hide {
		t.Fatalf("tiny down jitter Y=286: got (%v,%v), want (true,true)", ov, hide)
	}

	// Deliberate scroll down hides overlay again.
	if ov, hide := bar.update(340); ov || !hide {
		t.Fatalf("scroll down hide Y=340: got (%v,%v), want (false,true)", ov, hide)
	}

	// Scroll up again and all the way back to top snaps cleanly back to in-flow.
	if ov, hide := bar.update(260); !ov || !hide {
		t.Fatalf("scroll up again Y=260: got (%v,%v), want (true,true)", ov, hide)
	}
	if ov, hide := bar.update(0); ov || hide {
		t.Fatalf("back to top Y=0: got (%v,%v), want (false,false)", ov, hide)
	}
}

func TestPluginCatalogStickyBarRevealAndSwitch(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	m := plugin.Manifest{
		ID:           "sticky_vid",
		Name:         "StickyVid",
		Label:        "吸顶影视",
		Capabilities: []string{plugin.CapCatalog},
		CatalogFilters: []plugin.FilterGroup{{
			Key:   "kind",
			Label: "分类",
			Options: []plugin.FilterOption{
				{Value: "", Label: "全部"},
				{Value: "series", Label: "剧集"},
			},
		}},
	}
	fake := &fakeStickyCatalogPlugin{}
	reg := env.a.ensurePluginRegistry()
	reg.RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)

	env.tt.SetSize(1280, 720)
	env.a.switchMode(pluginMode("sticky_vid"))
	p := env.a.activePlugin()
	env.wait(t, "catalog loaded", func() bool { return env.tt.HasText("全部作品00") })
	env.tt.Frame()

	// At top of list: sub-category bar is visible in-flow.
	if _, ok := env.tt.Find("剧集"); !ok {
		t.Fatalf("expected 剧集 filter pill visible at top: %q", env.tt.Texts())
	}

	// Scroll down past the filter bar: bar hides for reading/browsing space.
	env.tt.Scroll(640, 400, 0, 420)
	env.tt.Frame()
	env.tt.Frame()
	if p.catalog.scroll.Y <= 150 {
		t.Fatalf("expected catalog scrolled down, got scroll.Y=%.1f maxY=%.1f", p.catalog.scroll.Y, p.catalog.scroll.MaxY)
	}
	if p.catalog.sticky.revealed {
		t.Fatalf("expected sticky bar hidden while scrolling down")
	}
	if env.tt.HasText("剧集") {
		t.Fatalf("expected sub-category bar hidden after scrolling down past header (scroll.Y=%.1f)", p.catalog.scroll.Y)
	}

	// Scroll upward: floating sticky bar reveals near the top of the viewport.
	env.tt.Scroll(640, 400, 0, -80)
	env.tt.Frame()
	env.tt.Frame()
	if !p.catalog.sticky.revealed {
		t.Fatalf("expected sticky bar revealed after scrolling up (scroll.Y=%.1f)", p.catalog.scroll.Y)
	}
	pill, ok := env.tt.Find("剧集")
	if !ok {
		t.Fatalf("expected 剧集 pill revealed in sticky overlay: %q", env.tt.Texts())
	}
	if pill.Y < topBarHeight || pill.Y > topBarHeight+120 {
		t.Fatalf("expected revealed 剧集 pill near top of viewport, got rect=%+v", pill)
	}

	// Switching sub-category from the revealed bar reloads and resets scroll cleanly to top.
	if err := env.tt.Click("剧集"); err != nil {
		t.Fatalf("click revealed 剧集: %v", err)
	}
	env.wait(t, "series loaded", func() bool { return env.tt.HasText("剧集作品00") })
	env.tt.Frame()
	if p.catalog.scroll.Y > 1 {
		t.Fatalf("expected scroll reset to top after sub-category switch, got Y=%.1f", p.catalog.scroll.Y)
	}
	if p.catalog.sticky.revealed {
		t.Fatalf("expected sticky overlay cleared after resetting to top")
	}
	if !env.tt.HasText("剧集") {
		t.Fatalf("expected in-flow filter bar visible at top after switch")
	}
}

func TestPluginComicCatalogStickyBarRevealAndSwitch(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	reg := env.a.ensurePluginRegistry()
	bundle, ok := plugin.BuiltinBundle("comic")
	if !ok {
		t.Fatal("BuiltinBundle(\"comic\") not found")
	}
	if _, err := reg.Install(bundle); err != nil {
		t.Fatalf("Install(comic): %v", err)
	}

	env.tt.SetSize(1280, 720)
	env.a.switchMode(pluginMode("comic"))
	p := env.a.ensureActivePlugin()
	mgr := pluginComicManager(p)
	if mgr == nil {
		t.Fatal("pluginComicManager returned nil")
	}

	srcJS := `
class StickyComicSource extends ComicSource {
  name = "StickyComic";
  key = "sticky_comic";
  version = "1.0.0";
  minAppVersion = "1.0.0";
  category = {
    title: "漫画分类",
    parts: [{ name: "题材", type: "fixed", categories: ["热血", "恋爱"] }]
  };
  categoryComics = {
    load: async (category, param, options, page) => {
      const comics = [];
      for (let i = 0; i < 30; i++) {
        comics.push({ id: category + "-" + i, title: category + "漫画" + i, cover: "" });
      }
      return { comics, maxPage: 1 };
    }
  };
}`
	if _, err := mgr.InstallSourceScript(srcJS, "http://127.0.0.1/sticky_comic.js", "", true); err != nil {
		t.Fatalf("InstallSourceScript: %v", err)
	}
	env.a.pluginSelectRoot(pluginRootCatalog)
	env.wait(t, "comic catalog loaded", func() bool { return env.tt.HasText("热血漫画0") })
	env.tt.Frame()

	// Scroll down past comic filter bar -> hidden.
	env.tt.Scroll(640, 400, 0, 420)
	env.tt.Frame()
	env.tt.Frame()
	if p.catalog.scroll.Y <= 150 || env.tt.HasText("恋爱") {
		t.Fatalf("expected comic category bar hidden while scrolled down (Y=%.1f, maxY=%.1f, has恋爱=%v)", p.catalog.scroll.Y, p.catalog.scroll.MaxY, env.tt.HasText("恋爱"))
	}

	// Scroll up -> revealed floating comic category bar.
	env.tt.Scroll(640, 400, 0, -80)
	env.tt.Frame()
	env.tt.Frame()
	if !p.catalog.sticky.revealed || !env.tt.HasText("恋爱") {
		t.Fatalf("expected comic category bar revealed on scroll up (Y=%.1f, revealed=%v)", p.catalog.scroll.Y, p.catalog.sticky.revealed)
	}

	// Switch comic sub-category from revealed bar -> resets scroll to top & loads 恋爱 comics.
	if err := env.tt.Click("恋爱"); err != nil {
		t.Fatalf("click revealed 恋爱: %v", err)
	}
	env.wait(t, "恋爱 comics loaded", func() bool { return env.tt.HasText("恋爱漫画0") })
	env.tt.Frame()
	if p.catalog.scroll.Y > 1 {
		t.Fatalf("expected comic catalog scroll reset to top, got Y=%.1f", p.catalog.scroll.Y)
	}
}
