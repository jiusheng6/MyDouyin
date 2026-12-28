package app

import (
	"context"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

type fakeTagNavComicPlugin struct {
	emptyPluginInstance
	mu      sync.Mutex
	queries []plugin.BrowseQuery
}

func (f *fakeTagNavComicPlugin) HomeFeed(context.Context, string) (plugin.HomeFeed, error) {
	return plugin.HomeFeed{
		Sections: []plugin.FeedSection{{
			ID:    "sec",
			Title: "精选漫画",
			Cards: []plugin.CatalogCard{{
				ID:          "m1",
				Title:       "星辰漫画",
				ContentKind: "comic",
				Genres:      []string{"热血", "奇幻", "日常"},
			}},
		}},
	}, nil
}

func (f *fakeTagNavComicPlugin) Detail(context.Context, string) (plugin.WorkDetail, error) {
	return plugin.WorkDetail{
		Card: plugin.CatalogCard{
			ID:          "m1",
			Title:       "星辰漫画",
			ContentKind: "comic",
			Genres:      []string{"热血", "奇幻", "日常"},
		},
		Description: "用于测试漫画详情页可点击标签导航。",
		Tags: []plugin.TagLink{
			{Label: "热血", Action: "category", Category: "hot_action", Param: "p42"},
			{Label: "奇幻", Action: "list", List: "tag:fantasy"},
			{Label: "日常"},
		},
	}, nil
}

func (f *fakeTagNavComicPlugin) AllEpisodes(context.Context, string) ([]plugin.EpisodeItem, error) {
	return []plugin.EpisodeItem{{ID: "ch1", Title: "第1话", Token: "ch1", Number: 1}}, nil
}

func (f *fakeTagNavComicPlugin) BrowseCatalog(_ context.Context, q plugin.BrowseQuery) (plugin.BrowsePage, error) {
	f.mu.Lock()
	f.queries = append(f.queries, q)
	f.mu.Unlock()
	if q.Kind == "category" && q.Filters["category"] == "hot_action" && q.Filters["param"] == "p42" {
		return plugin.BrowsePage{
			Page:  1,
			Cards: []plugin.CatalogCard{{ID: "c-hot", Title: "分类结果：热血王座", ContentKind: "comic"}},
		}, nil
	}
	if q.Filters["list"] == "tag:fantasy" {
		return plugin.BrowsePage{
			Page:  1,
			Cards: []plugin.CatalogCard{{ID: "c-fan", Title: "列表结果：奇幻物语", ContentKind: "comic"}},
		}, nil
	}
	if q.Query == "日常" {
		return plugin.BrowsePage{
			Page:  1,
			Cards: []plugin.CatalogCard{{ID: "c-sol", Title: "搜索结果：日常漫步", ContentKind: "comic"}},
		}, nil
	}
	return plugin.BrowsePage{Page: 1}, nil
}

func TestComicDetailTagsClickableNavigationAndBack(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	m := plugin.Manifest{
		ID:           "tag_comic",
		Name:         "TagComic",
		Label:        "标签漫画",
		Group:        plugin.GroupReadListen,
		Capabilities: []string{plugin.CapHome, plugin.CapCatalog, plugin.CapDetail, plugin.CapSearch, plugin.CapComic},
	}
	fake := &fakeTagNavComicPlugin{}
	reg := env.a.ensurePluginRegistry()
	reg.RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)

	env.tt.SetSize(1280, 900)
	env.a.switchMode(pluginMode("tag_comic"))
	p := env.a.activePlugin()
	env.wait(t, "home card", func() bool { return env.tt.HasText("星辰漫画") })

	// Open comic detail page.
	if err := env.tt.Click("星辰漫画"); err != nil {
		t.Fatalf("open comic detail: %v", err)
	}
	env.wait(t, "detail loaded", func() bool {
		return env.tt.HasText("用于测试漫画详情页可点击标签导航。") && env.tt.HasText("热血") && env.tt.HasText("日常")
	})

	// Detail tags render as interactive buttons.
	for _, tagName := range []string{"热血", "奇幻", "日常"} {
		acc, ok := env.tt.Access(tagName)
		if !ok {
			t.Fatalf("tag %q missing from accessibility tree", tagName)
		}
		if acc.Role != ui.RoleButton {
			t.Fatalf("tag %q role = %v, want RoleButton", tagName, acc.Role)
		}
	}

	// 1. Click tag with explicit category target -> navigates to category page.
	if err := env.tt.Click("热血"); err != nil {
		t.Fatalf("click 热血 tag: %v", err)
	}
	env.wait(t, "category tag results", func() bool { return env.tt.HasText("分类结果：热血王座") })
	if !env.tt.HasText("标签分类") {
		t.Fatalf("expected 标签分类 badge on category tag page")
	}
	// Back restores comic detail page cleanly.
	if err := env.tt.Click("返回"); err != nil {
		t.Fatalf("click 返回 from category tag: %v", err)
	}
	env.tt.Frame()
	if top := p.top(); top == nil || top.kind != pluginPageComicDetail {
		t.Fatalf("expected back to restore comic detail, top=%+v", top)
	}
	if !env.tt.HasText("章节目录") {
		t.Fatalf("comic detail content missing after Back")
	}

	// 2. Click tag with explicit list target -> navigates via Filters["list"].
	if err := env.tt.Click("奇幻"); err != nil {
		t.Fatalf("click 奇幻 tag: %v", err)
	}
	env.wait(t, "list tag results", func() bool { return env.tt.HasText("列表结果：奇幻物语") })
	if err := env.tt.Click("返回"); err != nil {
		t.Fatalf("click 返回 from list tag: %v", err)
	}
	env.tt.Frame()
	if top := p.top(); top == nil || top.kind != pluginPageComicDetail {
		t.Fatalf("expected back to restore comic detail after list tag, top=%+v", top)
	}

	// 3. Click plain tag -> falls back cleanly to tag search.
	if err := env.tt.Click("日常"); err != nil {
		t.Fatalf("click 日常 tag: %v", err)
	}
	env.wait(t, "search tag results", func() bool { return env.tt.HasText("搜索结果：日常漫步") })
	if err := env.tt.Click("返回"); err != nil {
		t.Fatalf("click 返回 from search tag: %v", err)
	}
	env.tt.Frame()
	if top := p.top(); top == nil || top.kind != pluginPageComicDetail {
		t.Fatalf("expected back to restore comic detail after search tag, top=%+v", top)
	}
}

func TestVeneraComicDetailTagClickEndToEnd(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	reg := env.a.ensurePluginRegistry()
	bundle, ok := plugin.BuiltinBundle("comic")
	if !ok {
		t.Fatal("BuiltinBundle(\"comic\") missing")
	}
	if _, err := reg.Install(bundle); err != nil {
		t.Fatalf("Install(comic): %v", err)
	}
	env.tt.SetSize(1280, 900)
	env.a.switchMode(pluginMode("comic"))
	p := env.a.ensureActivePlugin()
	mgr := pluginComicManager(p)

	srcJS := `
class VeneraTagSource extends ComicSource {
  name = "VeneraTag";
  key = "venera_tag";
  version = "1.0.0";
  minAppVersion = "1.0.0";
  explore = [{
    title: "发现",
    type: "singlePageWithMultiPart",
    load: async () => ({
      "推荐": [new Comic({ id: "v1", title: "异界旅人", cover: "", tags: ["冒险"] })]
    })
  }];
  category = {
    title: "分类",
    parts: [{ name: "全部", type: "fixed", categories: ["全部"] }]
  };
  categoryComics = {
    load: async (category, param, options, page) => ({
      comics: [new Comic({ id: "cat1", title: "漫源分类命中：" + category + ":" + (param || ""), cover: "" })],
      maxPage: 1
    })
  };
  search = {
    load: async (keyword, options, page) => ({
      comics: [new Comic({ id: "s1", title: "漫源搜索命中：" + keyword, cover: "" })],
      maxPage: 1
    })
  };
  comic = {
    loadInfo: async (id) => new ComicDetails({
      title: "异界旅人",
      tags: { "题材": ["冒险", "治愈"] },
      chapters: new Map([["c1", "第1话"]])
    }),
    onClickTag: (ns, tag) => {
      if (tag === "冒险") return { action: "category", keyword: "adv_cat", param: "p-adv" };
      return null;
    }
  };
}`
	if _, err := mgr.InstallSourceScript(srcJS, "http://127.0.0.1/venera_tag.js", "", true); err != nil {
		t.Fatalf("InstallSourceScript: %v", err)
	}
	env.wait(t, "initial empty home settled", func() bool { return !p.homeLoading })
	env.a.pluginLoadHomeFor(p, false)
	env.wait(t, "venera home card", func() bool { return env.tt.HasText("异界旅人") })

	if err := env.tt.Click("异界旅人"); err != nil {
		t.Fatalf("open venera detail: %v", err)
	}
	env.wait(t, "venera detail tags", func() bool { return env.tt.HasText("冒险") && env.tt.HasText("治愈") })

	// Tag with onClickTag category target.
	if err := env.tt.Click("冒险"); err != nil {
		t.Fatalf("click 冒险: %v", err)
	}
	env.wait(t, "venera category hit", func() bool { return env.tt.HasText("漫源分类命中：adv_cat:p-adv") })

	if err := env.tt.Click("返回"); err != nil {
		t.Fatalf("back from 冒险: %v", err)
	}
	env.tt.Frame()

	// Plain tag without onClickTag target falls back to source search.
	if err := env.tt.Click("治愈"); err != nil {
		t.Fatalf("click 治愈: %v", err)
	}
	env.wait(t, "venera search hit", func() bool { return env.tt.HasText("漫源搜索命中：治愈") })
}
