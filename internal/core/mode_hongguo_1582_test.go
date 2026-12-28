package core

import (
	"context"
	"maps"
	"net/url"
	"slices"
	"testing"

	"douyin/internal/hg"
)

type hgCategoryService struct {
	hg.Service
	panels []string
	genre  string
	picks  map[string]string
}

func (s *hgCategoryService) ShortFilterPanel(_ context.Context, genre string) ([]hg.FilterRow, error) {
	s.panels = append(s.panels, genre)
	return []hg.FilterRow{
		{Key: "genre", Name: "全部体裁", Options: []hg.FilterOption{{Name: "全部体裁"}, {Name: "漫剧", Value: "comic_series"}}},
		{Key: "category_dim_theme", Name: "全部主题", Options: []hg.FilterOption{{Name: "全部主题"}, {Name: "动作", Value: genre + "1"}}},
		{Key: "sort", Name: "全部推荐", Options: []hg.FilterOption{{Name: "全部推荐"}, {Name: "最新上架", Value: "online_time"}}},
	}, nil
}

func (s *hgCategoryService) ShortFilter(_ context.Context, genre string, picks map[string]string, cursor string) (hg.Page[hg.Series], error) {
	s.genre, s.picks = genre, picks
	return hg.Page[hg.Series]{Items: []hg.Series{{ID: "d" + cursor}}, Cursor: cursor + "n", HasMore: cursor != "n"}, nil
}

// #1582: 分类 pages through 红果's library under the filters the app shows;
// a theme picked under one genre is not asked for under another.
func TestHongguoCategoryFiltersAndPages(t *testing.T) {
	t.Parallel()
	svc := &hgCategoryService{}
	h := hongguoMode{svc: svc}
	read := func(cursor string, filter url.Values, want map[string]string) FeedPage {
		t.Helper()
		page, err := h.Feed(t.Context(), FeedQuery{Channel: "category", Cursor: cursor, Filter: filter})
		if err != nil || len(page.Items) != 1 || svc.genre != filter.Get("genre") || !maps.Equal(svc.picks, want) {
			t.Fatalf("%v: %+v, %v; asked genre %q, %v", filter, page, err, svc.genre, svc.picks)
		}
		return page
	}
	page := read("", nil, map[string]string{})
	var keys []string
	for _, g := range page.Filters {
		keys = append(keys, g.Key+"|"+g.Label+"|"+g.Options[1].Label)
	}
	if want := []string{"genre|体裁|漫剧", ".category_dim_theme|主题|动作", "sort|推荐|最新上架"}; !slices.Equal(keys, want) {
		t.Fatalf("filters %v, want %v", keys, want)
	}
	filter := url.Values{".category_dim_theme": {"1"}, "sort": {"online_time"}}
	page = read("", filter, map[string]string{"category_dim_theme": "1", "sort": "online_time"})
	if page = read(page.NextCursor, filter, svc.picks); page.HasMore || len(page.Filters) != 0 {
		t.Fatalf("last page: %+v", page)
	}

	filter.Set("genre", "comic_series")
	page = read("", filter, map[string]string{"genre": "comic_series", "sort": "online_time"})
	filter.Set(page.Filters[1].Key, "comic_series1")
	read("", filter, map[string]string{"genre": "comic_series", "sort": "online_time", "category_dim_theme": "comic_series1"})
	if want := []string{"", "", "comic_series", "comic_series"}; !slices.Equal(svc.panels, want) {
		t.Fatalf("panels asked for %q, want %q", svc.panels, want)
	}
}
