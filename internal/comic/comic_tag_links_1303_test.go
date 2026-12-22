package comic

import (
	"context"
	"testing"

	"douyin/internal/plugin"
)

func TestVeneraOnClickTagAndDetailTagLinks(t *testing.T) {
	t.Parallel()
	mgr := NewManager(t.TempDir(), "")
	t.Cleanup(func() { _ = mgr.Close() })

	srcJS := `
class TagSource extends ComicSource {
  name = "TagSource";
  key = "tag_src";
  version = "1.0.0";
  minAppVersion = "1.0.0";
  category = {
    title: "分类",
    parts: [{ name: "默认", type: "fixed", categories: ["全部"] }]
  };
  categoryComics = {
    load: async (category, param, options, page) => ({
      comics: [{ id: "cat-1", title: "分类命中:" + category + ":" + (param || ""), cover: "" }],
      maxPage: 1
    })
  };
  search = {
    load: async (keyword, options, page) => ({
      comics: [{ id: "s-1", title: "搜索命中:" + keyword, cover: "" }],
      maxPage: 1
    })
  };
  comic = {
    loadInfo: async (id) => new ComicDetails({
      title: "测试漫画",
      tags: {
        "作者": ["原作者"],
        "题材": ["热血", "奇幻"]
      },
      chapters: new Map([["ch1", "第1话"]])
    }),
    onClickTag: (namespace, tag) => {
      if (tag === "热血") {
        return { action: "category", keyword: "hot_tag", param: "p-hot" };
      }
      if (tag === "奇幻") {
        return { action: "search", keyword: namespace + ":" + tag };
      }
      return null;
    }
  };
}`
	if _, err := mgr.InstallSourceScript(srcJS, "http://127.0.0.1/tag_src.js", "", true); err != nil {
		t.Fatalf("InstallSourceScript: %v", err)
	}
	inst, err := newPluginInstance(plugin.Manifest{ID: "comic"}, plugin.RuntimeConfig{ProfileDir: t.TempDir()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	adapter := inst.(*PluginInstance)
	_ = adapter.mgr.Close()
	adapter.mgr = mgr

	ctx := context.Background()
	det, err := adapter.Detail(ctx, EncodeComicID("tag_src", "c1"))
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	byLabel := map[string]plugin.TagLink{}
	for _, tl := range det.Tags {
		byLabel[tl.Label] = tl
	}
	hot, ok := byLabel["热血"]
	if !ok || hot.Action != "category" || hot.Category != "hot_tag" || hot.Param != "p-hot" || hot.SourceKey != "tag_src" {
		t.Fatalf("expected 热血 category tag link, got %+v (all=%+v)", hot, det.Tags)
	}
	fantasy, ok := byLabel["奇幻"]
	if !ok || fantasy.Action != "search" || fantasy.Query != "题材:奇幻" {
		t.Fatalf("expected 奇幻 search tag link, got %+v", fantasy)
	}

	// Unlisted category from onClickTag must not be overwritten with flat[0] ("全部").
	page, err := adapter.BrowseCatalog(ctx, plugin.BrowseQuery{
		Kind:    "category",
		Genre:   hot.Category,
		Filters: map[string]string{"source": "tag_src", "category": hot.Category, "param": hot.Param},
	})
	if err != nil {
		t.Fatalf("BrowseCatalog category: %v", err)
	}
	if len(page.Cards) != 1 || page.Cards[0].Title != "分类命中:hot_tag:p-hot" {
		t.Fatalf("unexpected category cards: %+v", page.Cards)
	}
}
