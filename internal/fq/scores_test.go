// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package fq

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/beilunyang/openhongguo/sdk"
)

func TestNormalizeBookScore(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"9.4", "9.4"},
		{" 9.8分 ", "9.8"},
		{"★ 9.6 分", "9.6"},
		{"9", "9.0"},
		{"10", "10.0"},
		{"10.0", "10.0"},
		{"9.44", "9.4"},
		{"0", ""},
		{"0.0", ""},
		{"0.04", ""},
		{"-1", ""},
		{"10.5", ""},
		{"93325", ""},
		{"2550万热度", ""},
		{"3.031亿热度", ""},
		{"98.5万", ""},
		{"平台推荐", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := NormalizeBookScore(tc.in); got != tc.want {
			t.Errorf("NormalizeBookScore(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

type funcOHGTransport func(ctx context.Context, req *sdk.Request) (*sdk.Response, error)

func (f funcOHGTransport) Do(ctx context.Context, req *sdk.Request) (*sdk.Response, error) {
	return f(ctx, req)
}

func TestOHGCatalogExtractsRawScoresAndFiltersHeat(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	tr := funcOHGTransport(func(ctx context.Context, req *sdk.Request) (*sdk.Response, error) {
		u, err := url.Parse(req.URL)
		if err != nil {
			return nil, err
		}
		switch u.Path {
		case "/service/2/device_register/":
			return &sdk.Response{StatusCode: 200, Body: []byte(`{"new_user":1,"device_id_str":"7100000000000001","install_id_str":"7100000000000002"}`)}, nil
		case "/reading/bookapi/bookmall/tab/v":
			return &sdk.Response{StatusCode: 200, Body: []byte(`{"code":0,"message":"SUCCESS","data":{"tab_item":[{"tab_type":2,"title":"小说","has_more":false,"cell_data":[{"cell_data":[{"book_data":[{"book_id":"7143038691944959011","book_name":"十日终焉","author":"杀虫队队员","score":"9.9","rank_score":"3.031亿热度"},{"book_id":"7143038691944959012","book_name":"无评分新书","author":"新人","score":"0","rank_score":"12万热度"}]}]}]}]}}`)}, nil
		case "/reading/bookapi/new_category/front/v1/":
			return &sdk.Response{StatusCode: 200, Body: []byte(`{"code":0,"message":"SUCCESS","data":{"category_tab_config":{"tab_type_list":[8],"tab_name_list":["全部"],"default_tab":8}}}`)}, nil
		case "/reading/bookapi/new_category/landing/v1/":
			return &sdk.Response{StatusCode: 200, Body: []byte(`{"code":0,"message":"SUCCESS","data":{"offset":10,"has_more":false,"category":{"id":1,"name":"都市"},"book_info":[{"book_id":"7276384138653862966","book_name":"我不是戏神","author":"三九音域","score":"9.8分","word_number":"200000"}]}}`)}, nil
		default:
			return &sdk.Response{StatusCode: 404, Body: []byte(`{}`)}, nil
		}
	})

	cfg := DefaultConfig(t.TempDir())
	cfg.OHGTransport = tr
	cfg.DisableAppChannel = true
	cfg.WebBaseURL = "http://127.0.0.1:1"
	cfg.SearchBaseURL = "http://127.0.0.1:1"
	cfg.QPS = 100
	cfg.Burst = 100
	svc, err := NewService(cfg)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	disc, err := svc.Discover(context.Background(), "")
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(disc.Items) != 2 {
		t.Fatalf("Discover items = %d, want 2", len(disc.Items))
	}
	if disc.Items[0].Score != "9.9" {
		t.Fatalf("Discover[0].Score = %q, want 9.9", disc.Items[0].Score)
	}
	if disc.Items[1].Score != "" {
		t.Fatalf("Discover[1].Score = %q, want empty (zero score and heat ignored)", disc.Items[1].Score)
	}

	cat, err := svc.Categories(context.Background(), "1")
	if err != nil {
		t.Fatalf("Categories: %v", err)
	}
	if len(cat.Items) != 1 || cat.Items[0].Score != "9.8" {
		t.Fatalf("Categories items = %+v, want score 9.8", cat.Items)
	}
}

func TestServiceBatchScoreEnrichmentCacheAndShelfPersistence(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var multiCalls atomic.Int32

	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/service/2/device_register/":
			_, _ = w.Write([]byte(`{"device_id_str":"7100000000000001","install_id_str":"7100000000000002"}`))
		case "/api/novel/channel/homepage/search/search/v1/":
			// Web search returns no score (matches real Fanqie web search behavior).
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"has_more":false,"offset":2,"ret_data":[
				{"book_id":"7143038691944959011","title":"十日终焉","author":"杀虫队队员","genre":"0","score":""},
				{"book_id":"7276384138653862966","title":"冷门新作","author":"新人","genre":"0","score":"0"}
			]}}`))
		case "/page/7143038691944959011":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><script>window.__INITIAL_STATE__={"page":{"bookId":"7143038691944959011","bookName":"十日终焉","author":"杀虫队队员","abstract":"简介","category":"悬疑","wordNumber":100000,"chapterTotal":10}};</script></html>`))
		case "/reading/bookapi/multi-detail/v":
			multiCalls.Add(1)
			ids := strings.Split(r.URL.Query().Get("book_id"), ",")
			rows := make([]map[string]any, 0, len(ids))
			for _, id := range ids {
				switch id {
				case "7143038691944959011":
					rows = append(rows, map[string]any{"book_id": id, "score": "9.9"})
				case "7276384138653862966":
					rows = append(rows, map[string]any{"book_id": id, "score": "0"})
				case "7300000000000000001":
					rows = append(rows, map[string]any{"book_id": id, "score": "9.3"})
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "SUCCESS", "data": rows})
		default:
			http.NotFound(w, r)
		}
	}))

	dir := t.TempDir()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	makeCfg := func() Config {
		cfg := DefaultConfig(dir)
		cfg.DisableOHG = true
		cfg.QPS = 100
		cfg.Burst = 100
		cfg.HTTPClient = srv.Client()
		cfg.WebBaseURL = srv.URL
		cfg.SearchBaseURL = srv.URL
		cfg.AppAPIOrigin = srv.URL
		cfg.AppRegisterOrigin = srv.URL
		cfg.Now = func() time.Time { return now }
		return cfg
	}

	svc, err := NewService(makeCfg())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	// 1. Search triggers one batch multi-detail lookup; scored book gets 9.9, unscored stays empty.
	sr, err := svc.Search(context.Background(), "十日终焉", 0, 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(sr.Items) != 2 || sr.Items[0].Score != "9.9" || sr.Items[1].Score != "" {
		t.Fatalf("Search items = %+v, want scores [9.9, \"\"]", sr.Items)
	}
	if multiCalls.Load() != 1 {
		t.Fatalf("multi-detail calls after 1st search = %d, want 1", multiCalls.Load())
	}

	// 2. Second Search hits positive + negative cache with zero extra multi-detail calls.
	sr2, err := svc.Search(context.Background(), "十日终焉", 0, 10)
	if err != nil {
		t.Fatalf("Search 2: %v", err)
	}
	if sr2.Items[0].Score != "9.9" || sr2.Items[1].Score != "" {
		t.Fatalf("Search 2 items = %+v", sr2.Items)
	}
	if multiCalls.Load() != 1 {
		t.Fatalf("multi-detail calls after cached search = %d, want 1", multiCalls.Load())
	}

	// 3. BookDetail SSR lacks score, gets 9.9 from cache with zero extra multi-detail calls.
	det, err := svc.BookDetail(context.Background(), BuiltinSourceID, "7143038691944959011")
	if err != nil {
		t.Fatalf("BookDetail: %v", err)
	}
	if det.Score != "9.9" || multiCalls.Load() != 1 {
		t.Fatalf("BookDetail score=%q calls=%d, want 9.9 and 1", det.Score, multiCalls.Load())
	}

	// 4. Add book without score to shelf -> EnrichShelfScores fetches 9.3 and persists it.
	if _, err := svc.AddToShelf(ShelfItem{BookID: "7300000000000000001", Title: "书架旧书"}); err != nil {
		t.Fatalf("AddToShelf: %v", err)
	}
	if upd := svc.EnrichShelfScores(context.Background()); upd != 1 {
		t.Fatalf("EnrichShelfScores updated = %d, want 1", upd)
	}
	if it, ok := svc.GetShelfItem(BuiltinSourceID, "7300000000000000001"); !ok || it.Score != "9.3" {
		t.Fatalf("shelf item after enrich = (%+v, %v), want score 9.3", it, ok)
	}
	if multiCalls.Load() != 2 {
		t.Fatalf("multi-detail calls after shelf enrich = %d, want 2", multiCalls.Load())
	}

	// 5. Restarting Service reloads persisted scores from disk cache and shelf store without network.
	svc2, err := NewService(makeCfg())
	if err != nil {
		t.Fatalf("NewService 2: %v", err)
	}
	defer svc2.Close()
	if shelf := svc2.ListShelf(); len(shelf) != 1 || shelf[0].Score != "9.3" {
		t.Fatalf("reloaded shelf = %+v, want score 9.3", shelf)
	}
	det2, err := svc2.BookDetail(context.Background(), BuiltinSourceID, "7143038691944959011")
	if err != nil {
		t.Fatalf("BookDetail after restart: %v", err)
	}
	if det2.Score != "9.9" || multiCalls.Load() != 2 {
		t.Fatalf("reloaded BookDetail score=%q calls=%d, want 9.9 and 2", det2.Score, multiCalls.Load())
	}

	// 6. Export/Import preserves Score.
	exp, err := svc2.ExportShelfJSON()
	if err != nil {
		t.Fatalf("ExportShelfJSON: %v", err)
	}
	if !strings.Contains(string(exp), `"score": "9.3"`) {
		t.Fatalf("export missing score: %s", string(exp))
	}
	// RecordBookScore updates an existing shelf item.
	if got := svc2.RecordBookScore(BuiltinSourceID, "7300000000000000001", "9.6分"); got != "9.6" {
		t.Fatalf("RecordBookScore = %q, want 9.6", got)
	}
	if it, ok := svc2.GetShelfItem(BuiltinSourceID, "7300000000000000001"); !ok || it.Score != "9.6" {
		t.Fatalf("shelf item after RecordBookScore = (%+v, %v), want 9.6", it, ok)
	}
}

func TestCloudShelfSyncPreservesScores(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/reading/bookapi/bookshelf/info/v:version/":
			_, _ = w.Write([]byte(`{"code":0,"message":"SUCCESS","data":{"book_shelf_info":[{"book_id":"7500000001","book_type":0,"add_shelf_time":1796600000}]}}`))
		case "/api/bookshelf/multidetail":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"detail_list":[{"book_id":"7500000001","book_name":"云端好书","author":"作者","thumb_url":"https://img.example.com/1.jpg","score":"9.5"}]}}`))
		case "/reading/bookapi/read_history/list/v:version/":
			_, _ = w.Write([]byte(`{"code":0,"message":"SUCCESS","data":{"has_more":false,"data_list":[]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := DefaultConfig(t.TempDir())
	cfg.DisableOHG = true
	cfg.DisableAppChannel = true
	cfg.WebBaseURL = srv.URL
	cfg.SearchBaseURL = srv.URL
	cfg.HTTPClient = srv.Client()
	cfg.QPS = 1000
	cfg.Burst = 1000
	svc, err := NewService(cfg)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()
	if _, err := svc.SetAuthCookies(map[string]string{"sessionid": "valid"}); err != nil {
		t.Fatalf("SetAuthCookies: %v", err)
	}
	if _, err := svc.SyncCloudShelf(context.Background()); err != nil {
		t.Fatalf("SyncCloudShelf: %v", err)
	}
	shelf := svc.ListShelf()
	if len(shelf) != 1 || shelf[0].Score != "9.5" {
		t.Fatalf("cloud synced shelf = %+v, want score 9.5", shelf)
	}
}
