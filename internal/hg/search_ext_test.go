package hg

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/beilunyang/openhongguo/sdk"
)

func TestSearchWithOptionsDefaultMatchesSearchAndUnwatched(t *testing.T) {
	var lastSelected string
	var lastTabType string
	c := newOfficialMockClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != searchTabPath {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		lastSelected = q.Get("selected_items")
		lastTabType = q.Get("tab_type")
		fmt.Fprint(w, `{"code":0,"search_tabs":[{"tab_type":11,"has_more":true,"next_offset":12,"data":[
			{"video_data":[{"series_id":"7100000000000051","content_type":1,"video_detail":{"series_title":"综合短剧"}},{"series_id":"7100000000000052","content_type":1003,"album_info":{"album_id_str":"88001","title":"测试合集","episode_cnt":5}}]},
			{"celebrity_user_list":[{"user_id":"99001","base_info":{"user_name":"某账号"}}]},
			{"post_data":[{"post_id":"88002","title":"某讨论帖"}]}
		]}]}`)
	}))

	page, err := c.SearchWithOptions(t.Context(), "甜", "0", SearchAll, "", false)
	if err != nil {
		t.Fatalf("default SearchWithOptions: %v", err)
	}
	if lastTabType != "11" || lastSelected != "" {
		t.Fatalf("default tab/selected = %q / %q", lastTabType, lastSelected)
	}
	// 合集 album should be inserted, 讨论帖 not surfaced by SDK for tab 11.
	var ids []string
	for _, s := range page.Items {
		ids = append(ids, s.ID)
	}
	if !strings.Contains(strings.Join(ids, ","), "7100000000000051") || !strings.Contains(strings.Join(ids, ","), "88001") {
		t.Fatalf("expected series and album cards, got %v", ids)
	}
	if c.contentType("7100000000000051") != 1 {
		t.Fatalf("expected contentType 1 cached for series, got %d", c.contentType("7100000000000051"))
	}

	if _, err := c.SearchWithOptions(t.Context(), "甜", "0", SearchShortPlay, "", true); err != nil {
		t.Fatalf("unwatched SearchWithOptions: %v", err)
	}
	if !strings.Contains(lastSelected, "content_type_short_play") || !strings.Contains(lastSelected, sdk.SearchFilterUnwatched) {
		t.Fatalf("selected_items = %q, want both content_type_short_play and %s", lastSelected, sdk.SearchFilterUnwatched)
	}
}

func TestSearchWithOptionsTabsFilterNonSeriesCards(t *testing.T) {
	c := newOfficialMockClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != searchTabPath {
			http.NotFound(w, r)
			return
		}
		tab := r.URL.Query().Get("tab_type")
		sel := r.URL.Query().Get("selected_items")
		if tab != "11" && sel != "" {
			t.Errorf("tab %s received selected_items=%q, filters should be omitted off 综合 tab", tab, sel)
		}
		fmt.Fprintf(w, `{"code":0,"search_tabs":[{"tab_type":%s,"has_more":true,"next_offset":20,"data":[
			{"video_data":[{"series_id":"7100000000000061","content_type":29,"video_detail":{"series_title":"剧集卡片"}}]},
			{"celebrity_user_list":[{"user_id":"7100000000000991","base_info":{"user_name":"用户卡片"}}]},
			{"post_data":[{"post_id":"7100000000000992","title":"讨论卡片"}]}
		]}]}`, tab)
	}))

	for _, tab := range []string{"29", "剧集"} {
		page, err := c.SearchWithOptions(t.Context(), "剧", "", SearchShortPlay, tab, true)
		if err != nil {
			t.Fatalf("tab %q: %v", tab, err)
		}
		if len(page.Items) != 1 || page.Items[0].ID != "7100000000000061" || page.Items[0].ContentType != 29 {
			t.Fatalf("tab %q items: %+v", tab, page.Items)
		}
	}

	for _, tab := range []string{"27", "用户", "31", "讨论"} {
		page, err := c.SearchWithOptions(t.Context(), "剧", "", SearchAll, tab, false)
		if err != nil {
			t.Fatalf("tab %q: %v", tab, err)
		}
		for _, s := range page.Items {
			if s.ID == "7100000000000991" || s.ID == "7100000000000992" {
				t.Fatalf("tab %q leaked non-series card: %+v", tab, s)
			}
		}
		if len(page.Items) != 1 || page.Items[0].ID != "7100000000000061" {
			t.Fatalf("tab %q should keep the series card only, got %+v", tab, page.Items)
		}
	}
}

func TestSearchWithOptionsEmptyAndInvalidTab(t *testing.T) {
	c := newOfficialMockClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != searchTabPath {
			http.NotFound(w, r)
			return
		}
		tab := r.URL.Query().Get("tab_type")
		fmt.Fprintf(w, `{"code":0,"search_tabs":[{"tab_type":%s,"has_more":false,"next_offset":0,"data":[]}]}`, tab)
	}))

	// Default tab keeps Search's ErrAnonymousLimited semantics.
	if _, err := c.SearchWithOptions(t.Context(), "空", "", SearchAll, "", false); !errors.Is(err, sdk.ErrAnonymousLimited) {
		t.Fatalf("default tab empty err = %v, want ErrAnonymousLimited", err)
	}
	// Non-default tab degrades empty to an empty page without error.
	page, err := c.SearchWithOptions(t.Context(), "空", "", SearchAll, "29", false)
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("tab 29 empty = %+v, err=%v", page, err)
	}
	// Invalid tab returns an error.
	if _, err := c.SearchWithOptions(t.Context(), "空", "", SearchAll, "nonexistent-tab", false); err == nil {
		t.Fatal("expected error for unsupported tab")
	}
}
