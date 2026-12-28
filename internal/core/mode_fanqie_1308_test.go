package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"

	"douyin/internal/fq"
	"github.com/beilunyang/openhongguo/sdk"
)

type stubFQOHGTransport struct {
	fn func(*sdk.Request) (*sdk.Response, error)
}

func (s stubFQOHGTransport) Do(_ context.Context, req *sdk.Request) (*sdk.Response, error) {
	return s.fn(req)
}

func TestFanqieDiscoverFiltersCategoryRoutingAndSearchTags1308(t *testing.T) {
	var seenCatGenders []string
	var seenLandingCat, seenLandingGender, seenLandingStatus string

	webSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/author/book/category_list/v0/":
			seenCatGenders = append(seenCatGenders, r.URL.Query().Get("gender"))
			if r.URL.Query().Get("gender") == "0" {
				_, _ = w.Write([]byte(`{"code":0,"data":[{"category_id":5,"label":"主分类","name":"古代言情"},{"category_id":3,"label":"主分类","name":"现代言情"}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":0,"data":[{"category_id":1,"label":"主分类","name":"都市"},{"category_id":7,"label":"主分类","name":"玄幻"}]}`))
		case "/api/rank/recommend/list":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"total":2,"list":[
				{"bookId":"7001","bookName":"斩神都市","author":"作者甲","category":"都市脑洞·爽文","creationStatus":"0","score":"9.4","thumbUri":"https://p3-reading-sign.fqnovelpic.com/a.jpg"},
				{"bookId":"7002","bookName":"低分连载","author":"作者乙","category":"玄幻","creationStatus":"1","score":"7.8","thumbUri":"https://p3-reading-sign.fqnovelpic.com/b.jpg"}
			]}}`))
		case "/api/novel/channel/homepage/search/search/v1/":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"ret_data": []map[string]any{
						{
							"book_id":         "8001",
							"title":           "高分玄幻录",
							"author":          "甲作者",
							"category":        "玄幻/东方仙侠",
							"creation_status": "0",
							"genre":           "0",
							"score":           "9.3",
							"thumb_url":       "https://p3-reading-sign.fqnovelpic.com/s1.jpg",
						},
						{
							"book_id":         "8002",
							"title":           "都市日常记",
							"author":          "乙作者",
							"category":        "都市",
							"creation_status": "1",
							"genre":           "0",
							"score":           "8.2",
							"thumb_url":       "https://p3-reading-sign.fqnovelpic.com/s2.jpg",
						},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer webSrv.Close()

	ohgTr := stubFQOHGTransport{fn: func(req *sdk.Request) (*sdk.Response, error) {
		u, _ := url.Parse(req.URL)
		switch u.Path {
		case "/service/2/device_register/":
			return &sdk.Response{StatusCode: 200, Body: []byte(`{"new_user":1,"device_id_str":"7100000000000001","install_id_str":"7100000000000002"}`)}, nil
		case "/reading/bookapi/new_category/front/v1/":
			return &sdk.Response{StatusCode: 200, Body: []byte(`{"code":0,"message":"SUCCESS","data":{"category_tab_config":{"tab_type_list":[8,1,0],"tab_name_list":["全部","男生","女生"],"default_tab":8}}}`)}, nil
		case "/reading/bookapi/new_category/landing/v1/":
			seenLandingCat = u.Query().Get("category_id")
			seenLandingGender = u.Query().Get("query_gender")
			seenLandingStatus = u.Query().Get("book_status")
			return &sdk.Response{StatusCode: 200, Body: fmt.Appendf(nil, `{"code":0,"message":"SUCCESS","data":{"offset":%d,"has_more":true,"category":{"id":7,"name":"玄幻","description":""},"rule":{"book_status":[{"name":"全部","value":"2"},{"name":"完结","value":"0"}]},"book_info":[{"book_id":"9001","book_name":"玄幻分类书","author":"玄幻作者","category":"玄幻","score":"9.5","word_number":"800000","thumb_url":"https://p3-reading-sign.fqnovelpic.com/c.jpg"}]}}`, adaptAtoi(u.Query().Get("offset"))+10)}, nil
		default:
			return &sdk.Response{StatusCode: 404, Body: []byte(`{}`)}, nil
		}
	}}

	old := newFQService
	newFQService = func(cfg fq.Config) (*fq.Service, error) {
		cfg.DisableAppChannel = true
		cfg.OHGTransport = ohgTr
		cfg.QPS, cfg.Burst = 100, 100
		cfg.WebBaseURL, cfg.SearchBaseURL = webSrv.URL, webSrv.URL
		cfg.HTTPClient = webSrv.Client()
		return fq.NewService(cfg)
	}
	t.Cleanup(func() { newFQService = old })

	c := startCore(t, Config{})

	// 1. Default discover returns filter groups (频道/分类/状态/评分) and keeps recommend feed items.
	var page FeedPage
	if code := call(t, c, "GET", "/api/v1/modes/fanqie/feed?channel=discover", nil, &page); code != http.StatusOK {
		t.Fatalf("discover default: HTTP %d", code)
	}
	if len(page.Filters) < 4 {
		t.Fatalf("expected >=4 filter groups on fanqie discover, got %+v", page.Filters)
	}
	if page.Filters[0].Key != "gender" || page.Filters[1].Key != "category" {
		t.Fatalf("unexpected first two filter groups: %+v", page.Filters[:2])
	}
	if len(page.Filters[1].Options) < 3 || page.Filters[1].Options[0].Label != "推荐" || page.Filters[1].Options[1].Label != "都市" {
		t.Fatalf("unexpected category options: %+v", page.Filters[1].Options)
	}
	if len(page.Items) != 2 {
		t.Fatalf("discover default items = %d, want 2", len(page.Items))
	}

	// 2. Local status + score filter on discover filters down to high-rated finished books.
	var filtered FeedPage
	if code := call(t, c, "GET", "/api/v1/modes/fanqie/feed?channel=discover&filter="+url.QueryEscape("status=0&score=9.0"), nil, &filtered); code != http.StatusOK {
		t.Fatalf("discover filtered: HTTP %d", code)
	}
	if len(filtered.Items) != 1 || filtered.Items[0].ID != "7001" {
		t.Fatalf("status=0&score=9.0 items = %+v, want only 7001", filtered.Items)
	}

	// 3. Picking category + gender + upstream filter routes through CategoryLanding and exposes upstream groups.
	var catPage FeedPage
	q := url.QueryEscape("gender=1&category=7&status=0")
	if code := call(t, c, "GET", "/api/v1/modes/fanqie/feed?channel=discover&filter="+q, nil, &catPage); code != http.StatusOK {
		t.Fatalf("discover category: HTTP %d", code)
	}
	if seenLandingCat != "7" || seenLandingGender != "1" || seenLandingStatus != "0" {
		t.Fatalf("CategoryLanding params cat=%q gender=%q status=%q", seenLandingCat, seenLandingGender, seenLandingStatus)
	}
	// One book is no screenful, so four more pages were read (#1718).
	if len(catPage.Items) != 1 || catPage.Items[0].ID != "9001" || !catPage.HasMore || catPage.NextCursor != "50" {
		t.Fatalf("category page = %+v", catPage)
	}
	if !slices.ContainsFunc(catPage.Filters, func(g FilterGroup) bool { return g.Key == "status" && g.Label == "状态" && g.Options[0].Value == "" }) {
		t.Fatalf("expected upstream status filter group, got %+v", catPage.Filters)
	}

	// 4. Search cards populate Score, Badge, Extra["category"], Extra["tags"], and Extra["status"].
	var searchResp struct {
		Sections []SearchSection `json:"sections"`
	}
	if code := call(t, c, "GET", "/api/v1/search?mode=fanqie&q="+url.QueryEscape("玄幻"), nil, &searchResp); code != http.StatusOK {
		t.Fatalf("search fanqie: HTTP %d", code)
	}
	if len(searchResp.Sections) != 1 || len(searchResp.Sections[0].Items) != 2 {
		t.Fatalf("search sections = %+v", searchResp.Sections)
	}
	first := searchResp.Sections[0].Items[0]
	if first.Score != "9.3" || first.Badge != "玄幻" || first.Extra["category"] != "玄幻/东方仙侠" || first.Extra["status"] != "已完结" {
		t.Fatalf("search card metadata = %+v", first)
	}
	tags, _ := first.Extra["tags"].([]any)
	if len(tags) != 2 || tags[0] != "玄幻" || tags[1] != "东方仙侠" {
		t.Fatalf("search card tags = %+v", first.Extra["tags"])
	}
	if len(seenCatGenders) == 0 {
		t.Fatal("expected CategoryList to be queried")
	}
}
