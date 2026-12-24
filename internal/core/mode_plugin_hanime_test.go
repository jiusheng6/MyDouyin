package core

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"testing"

	"douyin/internal/plugin"
)

type hanimeCatalogReader struct {
	plugin.BaseInstance
	last plugin.BrowseQuery
}

func (r *hanimeCatalogReader) BrowseCatalog(_ context.Context, q plugin.BrowseQuery) (plugin.BrowsePage, error) {
	r.last = q
	return plugin.BrowsePage{Cards: []plugin.CatalogCard{{ID: "77"}}, HasMore: true}, nil
}

func TestHanimeRankingFeed(t *testing.T) {
	b, ok := plugin.BuiltinBundle(plugin.HanimeID)
	if !ok {
		t.Fatal("missing HAnime1")
	}
	for _, mode := range []Mode{plugin.HanimeID, plugin.HanimeRemoteID} {
		reader := &hanimeCatalogReader{}
		if err := json.Unmarshal(b.ManifestJSON, &reader.M); err != nil {
			t.Fatal(err)
		}
		reader.M.ID = string(mode)
		p := &pluginMode{mode: mode, inst: reader, e: &env{}}
		c := Core{env: p.e, modes: map[Mode]*lazyMode{mode: {a: p}}}
		tabs, err := p.Channels(t.Context())
		if err != nil || len(tabs) != 3 || tabs[0].ID != "home" || tabs[1].ID != "catalog" || tabs[2].ID != "ranking" || tabs[2].Title != "榜单" {
			t.Fatal(mode, tabs, err)
		}
		load := func(channel, cursor, sort string) FeedPage {
			t.Helper()
			filter := url.Values{"genre": {"MMD"}, "sort": {sort}}
			query := url.Values{"channel": {channel}, "cursor": {cursor}, "filter": {filter.Encode()}}
			req := httptest.NewRequest("GET", "/feed?"+query.Encode(), nil)
			req.SetPathValue("mode", string(mode))
			res, err := c.feed(req)
			if err != nil {
				t.Fatal(err)
			}
			return res.(FeedPage)
		}
		for sort, expected := range map[string]string{"": "本日排行", "最新上傳": "本日排行", "本週排行": "本週排行", "本月排行": "本月排行"} {
			first := load("ranking", "", sort)
			if len(first.Filters) != 1 || first.Filters[0].Key != "sort" || len(first.Filters[0].Options) != 3 || len(first.Items) != 1 || first.Items[0].Source != mode || !first.HasMore || first.NextCursor != "2" {
				t.Fatal(first)
			}
			load("ranking", first.NextCursor, sort)
			if q := reader.last; q.Page != 2 || q.Kind != "" || q.Genre != "" || q.Sort != expected || len(q.Filters) != 1 || q.Filters["sort"] != expected {
				t.Fatalf("unexpected ranking query for %s: %+v", mode, q)
			}
		}
		page := load("catalog", "", "最新上傳")
		if len(page.Filters) < 2 || reader.last.Genre != "MMD" || reader.last.Sort != "最新上傳" || reader.last.Page != 1 {
			t.Fatal("ranking changed catalog filtering", page.Filters, reader.last)
		}
	}
}
