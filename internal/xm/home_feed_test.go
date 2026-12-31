package xm_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"douyin/internal/xm"
)

func TestHomeFeedParsesLiveModuleShapesAndDefaultTab(t *testing.T) {
	var categoryCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/revision/category/v2/albums":
			categoryCalls.Add(1)
			_, _ = io.WriteString(w, `{"ret":200,"data":{"total":1,"albums":[{"albumId":999,"albumTitle":"兜底热门"}]}}`)
		case strings.HasPrefix(r.URL.Path, "/lite-mobile/index/v1/modules/"):
			switch r.URL.Query().Get("pageId") {
			case "2":
				_, _ = io.WriteString(w, `{"ret":0,"data":{"hasMore":true,"modules":{"list":[
					{"moduleId":"9","moduleType":100004,"moduleCode":"feedStream","title":"精彩推荐","hasMore":true,"list":[
						{"itemType":"ALBUM","item":{"albumId":501,"albumTitle":"推荐流专辑一","coverLarge":"http://imagev2.xmcdn.com/a.jpg"}},
						{"itemType":"ALBUM","item":{"albumId":502,"albumTitle":"推荐流专辑二"}},
						{"itemType":"RADIO","item":{"albumId":503,"albumTitle":"非专辑条目"}}
					]}
				]}}}`)
			case "22":
				if r.URL.Query().Get("tabId") != "" {
					_, _ = io.WriteString(w, `{"ret":0,"data":{"hasMore":true,"modules":{"list":[
						{"moduleId":"11","moduleType":100011,"moduleCode":"rankingLists","title":"排行榜","list":[
							{"rankingListId":265,"rankingListName":"男频热播","list":[{"albumId":601,"albumTitle":"榜一专辑"}]}
						]},
						{"moduleId":"12","moduleType":100009,"moduleCode":"cloudLabel","title":"热门标签","list":[
							{"id":1470,"title":"爽文"}
						]},
						{"moduleId":"13","moduleType":100007,"moduleCode":"contentPool","title":"完结精选","list":[
							{"albumId":602,"albumTitle":"书架专辑"}
						]},
						{"moduleId":"14","moduleType":100004,"moduleCode":"feedStream","title":"猜你喜欢","list":[
							{"itemType":"ALBUM","item":{"albumId":603,"albumTitle":"猜你喜欢真流专辑"}}
						]}
					]}}}`)
					return
				}
				_, _ = io.WriteString(w, `{"ret":0,"data":{"hasMore":false,"modules":{"list":[
					{"moduleId":"196","moduleType":100012,"moduleCode":"pageTab","title":"","list":[
						{"tabId":5,"title":"男生听","isDefault":false},
						{"tabId":6,"title":"女生听","isDefault":false}
					]}
				]}}}`)
			default:
				http.NotFound(w, r)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := xm.New(xm.Config{Client: srv.Client(), BaseURLs: allHostsMap(srv.URL)})

	rec, err := c.HomeFeed(t.Context(), 2, 0)
	if err != nil {
		t.Fatalf("HomeFeed(2) err: %v", err)
	}
	if len(rec.Shelves) != 0 || len(rec.Items) != 2 || rec.Items[0].ID != "501" || rec.Items[1].ID != "502" {
		t.Fatalf("HomeFeed(2) shelves=%+v items=%+v, want only the 2 ALBUM feed items", rec.Shelves, rec.Items)
	}
	if categoryCalls.Load() != 0 {
		t.Fatalf("parsed feed must not call CategoryAlbums fallback, got %d calls", categoryCalls.Load())
	}

	novel, err := c.HomeFeed(t.Context(), 22, 0)
	if err != nil {
		t.Fatalf("HomeFeed(22) err: %v", err)
	}
	if len(novel.Tabs) != 2 || novel.Tabs[0].TabID != 5 || novel.Tabs[0].Title != "男生听" || novel.Tabs[1].TabID != 6 {
		t.Fatalf("HomeFeed(22) Tabs = %+v", novel.Tabs)
	}
	if novel.TabID != 5 {
		t.Fatalf("HomeFeed(22) TabID = %d, want default first tab 5", novel.TabID)
	}
	// Shelves: 排行榜 (601) + 完结精选 (602). cloudLabel must not become a shelf.
	if len(novel.Shelves) != 2 || novel.Shelves[0].Title != "男频热播" || novel.Shelves[0].Items[0].ID != "601" ||
		novel.Shelves[1].Title != "完结精选" || novel.Shelves[1].Items[0].ID != "602" {
		t.Fatalf("HomeFeed(22) Shelves = %+v", novel.Shelves)
	}
	if len(novel.Items) != 1 || novel.Items[0].ID != "603" {
		t.Fatalf("HomeFeed(22) Items = %+v, want feedStream item 603 distinct from shelves", novel.Items)
	}
	if categoryCalls.Load() != 0 {
		t.Fatalf("channel feed with content must not fall back to CategoryAlbums, got %d calls", categoryCalls.Load())
	}

	girl, err := c.HomeFeed(t.Context(), 22, 6)
	if err != nil || girl.TabID != 6 || len(girl.Tabs) != 2 {
		t.Fatalf("HomeFeed(22, 6) TabID=%d tabs=%+v err=%v, want cached tabs and TabID 6", girl.TabID, girl.Tabs, err)
	}
}

func TestHomeFeedFallbackDoesNotDuplicateShelvesAndItems(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/revision/category/v2/albums":
			_, _ = io.WriteString(w, `{"ret":200,"data":{"total":2,"albums":[
				{"albumId":701,"albumTitle":"兜底一"},
				{"albumId":702,"albumTitle":"兜底二"}
			]}}`)
		default:
			if strings.HasPrefix(r.URL.Path, "/lite-mobile/index/v1/modules/") {
				_, _ = io.WriteString(w, `{"ret":0,"data":{"modules":{"list":[]}}}`)
				return
			}
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := xm.New(xm.Config{Client: srv.Client(), BaseURLs: allHostsMap(srv.URL)})
	feed, err := c.HomeFeed(t.Context(), 2, 0)
	if err != nil {
		t.Fatalf("HomeFeed fallback err: %v", err)
	}
	if len(feed.Items) != 2 {
		t.Fatalf("fallback Items = %+v, want 2 items", feed.Items)
	}
	if len(feed.Shelves) != 0 {
		t.Fatalf("fallback Shelves = %+v, want empty so UI cannot render the same list twice", feed.Shelves)
	}
}
