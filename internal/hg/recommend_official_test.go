package hg

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/beilunyang/openhongguo/adapters/memstore"
	"github.com/beilunyang/openhongguo/sdk"
)

func newOfficialMockClient(t *testing.T, handler http.Handler) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	store := memstore.New()
	if err := store.Save(context.Background(), &sdk.DeviceProfile{
		DeviceID: "7100000000000901", InstallID: "7200000000000901", TTReq: "test-ttreq",
	}); err != nil {
		t.Fatal(err)
	}
	sc, err := sdk.NewClient(sdk.Options{
		Transport:      newSDKTransport(true),
		ProfileStore:   store,
		APIOrigin:      srv.URL,
		RegisterOrigin: srv.URL,
		RetryAttempts:  1,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &Client{
		cfg: Config{Direct: true},
		clientRuntime: clientRuntime{
			profiles: store,
			sdk:      sc,
		},
		officialBaseURL: srv.URL,
		officialHTTP:    srv.Client(),
	}
}

func TestRecommendSeriesMapsAndHydratesBookInfo(t *testing.T) {
	c := newOfficialMockClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == videoRecommendBookPath:
			q := r.URL.Query()
			if q.Get("video_series_id") != "7700000000000001" || q.Get("vs_id_type") != "1" {
				t.Errorf("unexpected query: %v", q)
			}
			if r.Header.Get("X-Gorgon") == "" || !strings.Contains(r.Header.Get("Cookie"), "ttreq=test-ttreq") {
				t.Errorf("missing signature headers or ttreq cookie: %#v", r.Header)
			}
			fmt.Fprint(w, `{"code":0,"data":{"title":"同类小说","book_info":[
				{"book_id":"7100000000000011","book_name":"甲剧","thumb_url":"https://img/11.heic","abstract":"简介甲","category":"都市","tags":"都市,逆袭"},
				{"book_id":"7700000000000001","book_name":"当前剧"},
				{"book_id":"7100000000000012","book_name":"乙漫","thumb_url":"https://img/12.heic","content_type":1004},
				{"book_id":"7100000000000011","book_name":"甲剧重复"}
			]}}`)
		case strings.Contains(r.URL.Path, "multi_video_detail"):
			fmt.Fprint(w, `{"code":0,"data":{
				"7100000000000011":{"video_data":{"series_id_str":"7100000000000011","series_title":"甲剧详情","series_cover":"https://img/11d.heic","episode_cnt":80,"content_type":7,"series_status":2}},
				"7100000000000012":{"video_data":{"series_id_str":"7100000000000012","series_title":"乙漫详情","episode_cnt":60,"content_type":1004,"series_status":2}}
			}}`)
		default:
			http.NotFound(w, r)
		}
	}))

	items, err := c.RecommendSeries(context.Background(), "7700000000000001", 0)
	if err != nil {
		t.Fatalf("RecommendSeries: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("items len = %d, want 2 (%+v)", len(items), items)
	}
	if items[0].ID != "7100000000000011" || items[0].Title != "甲剧" || items[0].CoverURL != "https://img/11.heic" {
		t.Fatalf("item0 base mismatch: %+v", items[0])
	}
	if items[0].ContentType != 7 || items[0].EpisodeCount != 80 {
		t.Fatalf("item0 hydration mismatch: %+v", items[0])
	}
	if items[1].ContentType != 1004 {
		t.Fatalf("item1 content type = %d, want 1004", items[1].ContentType)
	}
	if c.contentType("7100000000000011") != 7 || c.contentType("7100000000000012") != 1004 {
		t.Fatalf("noteContentType not recorded: %v %v", c.contentType("7100000000000011"), c.contentType("7100000000000012"))
	}
}

func TestRecommendSeriesSurvivesHydrationFailure(t *testing.T) {
	c := newOfficialMockClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == videoRecommendBookPath {
			if r.URL.Query().Get("vs_id_type") != "2" {
				t.Errorf("vs_id_type = %q, want 2", r.URL.Query().Get("vs_id_type"))
			}
			fmt.Fprint(w, `{"code":0,"data":{"book_info":[{"book_id":"7100000000000021","book_name":"独立卡片","thumb_url":"https://img/21.heic","content_type":1}]}}`)
			return
		}
		http.Error(w, "no batch", http.StatusInternalServerError)
	}))
	items, err := c.RecommendSeries(context.Background(), "7700000000000001", 2)
	if err != nil {
		t.Fatalf("RecommendSeries should not fail when hydration fails: %v", err)
	}
	if len(items) != 1 || items[0].ID != "7100000000000021" || items[0].Title != "独立卡片" || items[0].ContentType != 1 {
		t.Fatalf("unexpected fallback cards: %+v", items)
	}
}

func TestRecommendSeriesAPIErrorAndEmptyInput(t *testing.T) {
	c := newOfficialMockClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"code":100103,"message":"param invalid"}`)
	}))
	if _, err := c.RecommendSeries(context.Background(), "7700000000000001", 1); err == nil {
		t.Fatal("expected error on non-zero code")
	}
	if _, err := c.RecommendSeries(context.Background(), "  ", 1); err == nil {
		t.Fatal("expected error on empty seriesID")
	}
}

func TestSeriesRecommendPrefersOfficialAndFallsBack(t *testing.T) {
	var planCalls atomic.Int32
	var officialMode atomic.Value
	officialMode.Store("ok")
	c := newOfficialMockClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case videoRecommendBookPath:
			switch officialMode.Load().(string) {
			case "ok":
				fmt.Fprint(w, `{"code":0,"data":{"book_info":[{"book_id":"7700000000000001","book_name":"当前剧"},{"book_id":"7100000000000031","book_name":"官方推荐"}]}}`)
			case "empty":
				fmt.Fprint(w, `{"code":0,"data":{"book_info":[]}}`)
			default:
				fmt.Fprint(w, `{"code":-1,"message":"err"}`)
			}
		case planPath:
			planCalls.Add(1)
			fmt.Fprint(w, `{"code":0,"data":[{"show_type":160,"cell_name":"相关","video_data":[{"series_id":"7100000000000099","series_title":"Plan兜底剧"}]}]}`)
		default:
			http.NotFound(w, r)
		}
	}))

	got, err := c.SeriesRecommend(context.Background(), "7700000000000001")
	if err != nil || len(got) != 1 || got[0].ID != "7100000000000031" {
		t.Fatalf("official preferred got=%+v err=%v", got, err)
	}
	if planCalls.Load() != 0 {
		t.Fatalf("plan called %d times on official hit", planCalls.Load())
	}

	officialMode.Store("err")
	planCalls.Store(0)
	got, err = c.SeriesRecommend(context.Background(), "7700000000000001")
	if err != nil || len(got) != 1 || got[0].ID != "7100000000000099" || got[0].Title != "Plan兜底剧" {
		t.Fatalf("fallback on official error got=%+v err=%v", got, err)
	}
	if planCalls.Load() != 1 {
		t.Fatalf("expected plan fallback once, got %d", planCalls.Load())
	}

	officialMode.Store("empty")
	got, err = c.SeriesRecommend(context.Background(), "7700000000000001")
	if err != nil || len(got) != 1 || got[0].ID != "7100000000000099" {
		t.Fatalf("fallback on official empty got=%+v err=%v", got, err)
	}
}

func TestSameIPIDsFiltersBookTypes(t *testing.T) {
	raw := []byte(`{"code":0,"data":[{"show_type":547,"book_data":[{"related_bookids":"{\"8662\":{\"203\":[7714156230582750232],\"205\":[7671575707239058457],\"1\":[7550000000000001],\"208\":[7680000000000001]},\"1967\":{\"1\":[7664432469617151038]}}"}]}]}`)
	got := sameIPIDs(raw)
	want := []string{"7714156230582750232", "7671575707239058457"}
	// sort+reverse descending: 7714... then 7671...
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		b, _ := json.Marshal(got)
		t.Fatalf("sameIPIDs = %s, want %v", string(b), want)
	}
}
