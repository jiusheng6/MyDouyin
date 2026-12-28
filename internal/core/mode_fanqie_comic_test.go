package core

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/fq"
	"douyin/internal/hg"
)

func swapFakeFQComicServer(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	swap(t, &newFQService, func(cfg fq.Config) (*fq.Service, error) {
		cfg.DisableOHG = true
		cfg.DisableAppChannel = true
		cfg.QPS, cfg.Burst = 1000, 1000
		cfg.WebBaseURL, cfg.SearchBaseURL = srv.URL, srv.URL
		cfg.HTTPClient = srv.Client()
		return fq.NewService(cfg)
	})
}

type fakeHGComicService struct {
	hg.Service

	seriesByID   map[string]hg.Series
	episodesByID map[string][]hg.Episode
	batchCalls   atomic.Int32
}

func (f *fakeHGComicService) MediaClient() *http.Client { return nil }
func (f *fakeHGComicService) GetSeries(_ context.Context, id string) (hg.Series, error) {
	if s, ok := f.seriesByID[id]; ok {
		return s, nil
	}
	return hg.Series{ID: id}, nil
}
func (f *fakeHGComicService) ListEpisodes(_ context.Context, id string) ([]hg.Episode, error) {
	return f.episodesByID[id], nil
}
func (f *fakeHGComicService) Seasons(context.Context, string) ([]hg.Season, error) {
	return nil, nil
}
func (f *fakeHGComicService) Search(context.Context, string, string, hg.SearchFilter) (hg.Page[hg.Series], error) {
	return hg.Page[hg.Series]{}, nil
}
func (f *fakeHGComicService) SeriesRecommend(context.Context, string) ([]hg.Series, error) {
	return nil, nil
}
func (f *fakeHGComicService) GetSeriesBatch(_ context.Context, ids []string) ([]hg.Series, error) {
	f.batchCalls.Add(1)
	out := make([]hg.Series, 0, len(ids))
	for _, id := range ids {
		if s, ok := f.seriesByID[id]; ok {
			out = append(out, s)
		}
	}
	return out, nil
}

func TestFanqieShelfKindFilterAndHongguoComicCards(t *testing.T) {
	const (
		novelID = "7200000000000000011"
		comic1  = "7300000000000000001"
		comic2  = "7300000000000000002"
		drama3  = "7300000000000000003"
	)

	swapFakeFQComicServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("x-tt-agw-login", "1")
		switch r.URL.Path {
		case "/api/reader/user/info":
			_, _ = io.WriteString(w, `{"code":0,"message":"success","data":{"id":"889901","name":"漫剧读者"}}`)
		case "/reading/bookapi/bookshelf/info/v:version/":
			_, _ = io.WriteString(w, `{"code":0,"message":"SUCCESS","data":{"book_shelf_info":[{"book_id":"`+novelID+`","book_type":0,"add_shelf_time":1796600000}]}}`)
		case "/api/bookshelf/multidetail":
			_, _ = io.WriteString(w, `{"code":0,"message":"success","data":{"detail_list":[{"book_id":"`+novelID+`","book_name":"番茄长篇","author":"作者甲","serial_count":"88"}]}}`)
		case "/api/book/simple/info":
			_, _ = io.WriteString(w, `{"code":0,"message":"success","data":{"bookList":[]}}`)
		case "/reading/bookapi/read_history/list/v:version/":
			_, _ = io.WriteString(w, `{"code":0,"message":"SUCCESS","data":{"has_more":false,"data_list":[]}}`)
		case "/reading/bookapi/bookshelf/video/info/v1/":
			_, _ = io.WriteString(w, `{"code":0,"message":"SUCCESS","data":{"has_more":false,"video_shelf_info":[`+
				`{"series_id":"`+comic1+`","series_title":"星际漫剧","series_cover_url":"https://img.example/c1.jpg","content_type":1004,"collect_time":1796600200,"video_data":{"series_id":"`+comic1+`","episode_cnt":60}},`+
				`{"series_id":"`+drama3+`","series_title":"番茄短剧","series_cover_url":"https://img.example/d3.jpg","content_type":1,"collect_time":1796600100,"video_data":{"series_id":"`+drama3+`","episode_cnt":30}}`+
				`]}}`)
		case "/reading/bookapi/bookshelf/video/list/v1/":
			_, _ = io.WriteString(w, `{"code":0,"message":"SUCCESS","data":{"video_shelf_info":[`+
				`{"series_id":"`+comic2+`","book_type":2,"content_type":1004,"collect_time":1796600300}`+
				`]}}`)
		default:
			http.NotFound(w, r)
		}
	})

	hgSvc := &fakeHGComicService{
		seriesByID: map[string]hg.Series{
			comic2: {
				ID:           comic2,
				Title:        "水合漫剧",
				CoverURL:     "https://img.example/c2.heic",
				EpisodeCount: 45,
				ContentType:  hg.ContentTypeMotionComic,
			},
		},
	}
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return hgSvc, nil })

	c := startCore(t, Config{})

	// Record local Hongguo watch progress for comic2 so the comic shelf enriches progress.
	hgAdapter, err := c.mode(ModeHongguo)
	if err != nil {
		t.Fatal(err)
	}
	hm := hgAdapter.(*hongguoMode)
	if err := hm.hist.RecordProgress(hg.Series{ID: comic2, Title: "水合漫剧", EpisodeCount: 45}, hg.Episode{ID: "ep-12", Index: 12}, 35*time.Second); err != nil {
		t.Fatal(err)
	}

	if st := call(t, c, "POST", "/api/v1/auth/fanqie/import", []map[string]string{{"name": "sessionid", "value": "valid-sess"}}, nil); st != http.StatusOK {
		t.Fatalf("fanqie import HTTP %d", st)
	}

	// Default shelf returns kind filter (小说 / 漫剧) and novel cards.
	var novelPage FeedPage
	if st := call(t, c, "GET", "/api/v1/modes/fanqie/feed?channel=shelf", nil, &novelPage); st != http.StatusOK {
		t.Fatalf("novel shelf HTTP %d", st)
	}
	wantKindOpts := []FilterOption{{Value: fqShelfKindNovel, Label: "小说"}, {Value: fqShelfKindComic, Label: "漫剧"}}
	if len(novelPage.Filters) != 1 || novelPage.Filters[0].Key != "kind" || !slices.Equal(novelPage.Filters[0].Options, wantKindOpts) {
		t.Fatalf("novel shelf filters = %+v", novelPage.Filters)
	}
	if len(novelPage.Items) != 1 || novelPage.Items[0].Source != ModeFanqie || novelPage.Items[0].ID != novelID || novelPage.Items[0].Title != "番茄长篇" {
		t.Fatalf("novel shelf items = %+v", novelPage.Items)
	}

	// Comic shelf hydrates lightweight IDs via Hongguo GetSeriesBatch and attaches watch progress.
	var comicPage FeedPage
	if st := call(t, c, "GET", "/api/v1/modes/fanqie/feed?channel=shelf&filter="+url.QueryEscape("kind=comic"), nil, &comicPage); st != http.StatusOK {
		t.Fatalf("comic shelf HTTP %d", st)
	}
	if len(comicPage.Filters) != 1 || comicPage.Filters[0].Key != "kind" {
		t.Fatalf("comic shelf filters = %+v", comicPage.Filters)
	}
	if hgSvc.batchCalls.Load() != 1 {
		t.Fatalf("GetSeriesBatch calls = %d, want 1", hgSvc.batchCalls.Load())
	}
	if len(comicPage.Items) != 3 {
		t.Fatalf("comic shelf len = %d, want 3: %+v", len(comicPage.Items), comicPage.Items)
	}

	byID := make(map[string]MediaCard, len(comicPage.Items))
	for _, it := range comicPage.Items {
		byID[it.ID] = it
	}
	c2 := byID[comic2]
	if c2.Source != ModeHongguo || c2.Title != "水合漫剧" || c2.CoverFormat != "heic" || c2.Aspect != Aspect3x4 || !c2.IsVertical ||
		c2.Badge != "漫剧" || c2.Episode != 12 || c2.ProgressSec != 35 || c2.Subtitle != "看到第12集" || c2.TotalEpisodes != 45 ||
		c2.WatchedAt == nil || c2.Extra["favSource"] != "fanqie" || c2.Extra["fanqieOnly"] != true {
		t.Fatalf("hydrated comic2 card = %+v", c2)
	}
	c1 := byID[comic1]
	if c1.Source != ModeHongguo || c1.Badge != "漫剧" || c1.Subtitle != "共60集" || c1.TotalEpisodes != 60 || !c1.IsVertical {
		t.Fatalf("comic1 card = %+v", c1)
	}
	d3 := byID[drama3]
	if d3.Source != ModeHongguo || d3.Badge != "番茄" || d3.Subtitle != "共30集" || !d3.IsVertical {
		t.Fatalf("drama3 card = %+v", d3)
	}
}

func TestFanqieEmptyComicShelfDoesNotInitHongguo(t *testing.T) {
	swapFakeFQComicServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	var hgCreated atomic.Int32
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) {
		hgCreated.Add(1)
		return &fakeHGComicService{}, nil
	})
	c := startCore(t, Config{})

	var comicPage FeedPage
	if st := call(t, c, "GET", "/api/v1/modes/fanqie/feed?channel=shelf&filter="+url.QueryEscape("kind=comic"), nil, &comicPage); st != http.StatusOK {
		t.Fatalf("empty comic shelf HTTP %d", st)
	}
	if len(comicPage.Items) != 0 {
		t.Fatalf("expected empty comic shelf, got %+v", comicPage.Items)
	}
	if hgCreated.Load() != 0 || c.env.loadedPeerMode(ModeHongguo) != nil {
		t.Fatalf("empty comic shelf unexpectedly initialized hongguo (created=%d)", hgCreated.Load())
	}
}

func TestHongguoTrackFavoritesMergesFanqieWithSourceFilterAndReadOnlyDetail(t *testing.T) {
	const (
		bothID = "7300000000000000101"
		fqID   = "7300000000000000102"
		hgID   = "7300000000000000103"
	)

	var fqVideoSyncCalls atomic.Int32
	swapFakeFQComicServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("x-tt-agw-login", "1")
		switch r.URL.Path {
		case "/api/reader/user/info":
			_, _ = io.WriteString(w, `{"code":0,"message":"success","data":{"id":"889902","name":"跨端读者"}}`)
		case "/reading/bookapi/bookshelf/info/v:version/":
			_, _ = io.WriteString(w, `{"code":0,"message":"SUCCESS","data":{"book_shelf_info":[]}}`)
		case "/api/bookshelf/multidetail":
			_, _ = io.WriteString(w, `{"code":0,"message":"success","data":{"detail_list":[]}}`)
		case "/api/book/simple/info":
			_, _ = io.WriteString(w, `{"code":0,"message":"success","data":{"bookList":[]}}`)
		case "/reading/bookapi/read_history/list/v:version/":
			_, _ = io.WriteString(w, `{"code":0,"message":"SUCCESS","data":{"has_more":false,"data_list":[]}}`)
		case "/reading/bookapi/bookshelf/video/info/v1/":
			fqVideoSyncCalls.Add(1)
			_, _ = io.WriteString(w, `{"code":0,"message":"SUCCESS","data":{"has_more":false,"video_shelf_info":[`+
				`{"series_id":"`+bothID+`","series_title":"两端共追漫剧","series_cover_url":"https://img.example/both.jpg","content_type":1004,"collect_time":1796600400,"video_data":{"series_id":"`+bothID+`","episode_cnt":50}}`+
				`]}}`)
		case "/reading/bookapi/bookshelf/video/list/v1/":
			_, _ = io.WriteString(w, `{"code":0,"message":"SUCCESS","data":{"video_shelf_info":[`+
				`{"series_id":"`+fqID+`","book_type":2,"content_type":1004,"collect_time":1796600500}`+
				`]}}`)
		default:
			http.NotFound(w, r)
		}
	})

	hgSvc := &fakeHGComicService{
		seriesByID: map[string]hg.Series{
			fqID: {
				ID:           fqID,
				Title:        "番茄独有漫剧",
				CoverURL:     "https://img.example/fqonly.jpg",
				EpisodeCount: 36,
				ContentType:  hg.ContentTypeMotionComic,
			},
		},
		episodesByID: map[string][]hg.Episode{
			fqID: {{ID: "ep-1", Index: 1, Duration: 90 * time.Second}},
		},
	}
	hgAcct := &fakeHGSyncAccount{
		cloudFavs: []hg.CloudFavorite{
			{Series: hg.Series{ID: bothID, Title: "两端共追漫剧", EpisodeCount: 50, ContentType: hg.ContentTypeMotionComic}, CollectedAt: time.Unix(1796600400, 0)},
			{Series: hg.Series{ID: hgID, Title: "红果独有短剧", EpisodeCount: 80, ContentType: hg.ContentTypeShortSeries}, CollectedAt: time.Unix(1796600300, 0)},
		},
	}
	hgAcct.signedIn.Store(true)
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return hgSvc, nil })
	swap(t, &newHGAccount, func(hg.Service, string) hgAccount { return hgAcct })

	cfgDir := t.TempDir()
	c := startCore(t, Config{ConfigDir: cfgDir})

	if st := call(t, c, "POST", "/api/v1/auth/fanqie/import", []map[string]string{{"name": "sessionid", "value": "valid-sess"}}, nil); st != http.StatusOK {
		t.Fatalf("fanqie import HTTP %d", st)
	}

	getTrack := func(filter string) FeedPage {
		t.Helper()
		var p FeedPage
		path := "/api/v1/modes/hongguo/feed?channel=track&filter=" + url.QueryEscape(filter)
		if st := call(t, c, "GET", path, nil, &p); st != http.StatusOK {
			t.Fatalf("hongguo track (%s) HTTP %d", filter, st)
		}
		return p
	}

	// 1. Default merged favorites exposes 来源 filter and 红果/番茄/两端 badges.
	allPage := getTrack("track=favorites")
	if len(allPage.Filters) != 3 || allPage.Filters[2].Key != "source" || allPage.Filters[2].Label != "来源" {
		t.Fatalf("merged filters = %+v", allPage.Filters)
	}
	wantSrcOpts := []FilterOption{{Value: "all", Label: "全部"}, {Value: "hongguo", Label: "红果"}, {Value: "fanqie", Label: "番茄"}}
	if !slices.Equal(allPage.Filters[2].Options, wantSrcOpts) {
		t.Fatalf("source options = %+v, want %+v", allPage.Filters[2].Options, wantSrcOpts)
	}
	if len(allPage.Items) != 3 {
		t.Fatalf("merged items len = %d, want 3: %+v", len(allPage.Items), allPage.Items)
	}
	byID := make(map[string]MediaCard, len(allPage.Items))
	for _, it := range allPage.Items {
		byID[it.ID] = it
	}
	if card := byID[bothID]; card.Badge != "两端" || card.Extra["favSource"] != "both" || card.Extra["fanqieOnly"] != nil {
		t.Fatalf("both card = %+v", card)
	}
	if card := byID[fqID]; card.Title != "番茄独有漫剧" || card.Badge != "番茄" || card.Extra["favSource"] != "fanqie" ||
		card.Extra["fanqieOnly"] != true || card.Extra["contentType"] != float64(hg.ContentTypeMotionComic) {
		t.Fatalf("fanqie-only card = %+v", card)
	}
	if card := byID[hgID]; card.Badge != "红果" || card.Extra["favSource"] != "hongguo" || card.Extra["fanqieOnly"] != nil {
		t.Fatalf("hongguo-only card = %+v", card)
	}

	// 2. source=hongguo keeps 红果 + 两端; source=fanqie keeps 番茄 + 两端.
	hgOnly := getTrack("track=favorites&source=hongguo")
	if len(hgOnly.Items) != 2 || hgOnly.Items[0].ID != bothID || hgOnly.Items[1].ID != hgID {
		t.Fatalf("source=hongguo items = %+v", hgOnly.Items)
	}
	fqOnly := getTrack("track=favorites&source=fanqie")
	if len(fqOnly.Items) != 2 || fqOnly.Items[0].ID != fqID || fqOnly.Items[1].ID != bothID {
		t.Fatalf("source=fanqie items = %+v", fqOnly.Items)
	}

	// 3. Fanqie-only card reports Collected=false on Hongguo Detail (read-only server truth).
	var det Detail
	if st := call(t, c, "GET", "/api/v1/modes/hongguo/detail?id="+fqID, nil, &det); st != http.StatusOK {
		t.Fatalf("detail HTTP %d", st)
	}
	if det.Collected {
		t.Fatalf("Fanqie-only detail.Collected = true, want false")
	}

	// 4. POST /api/v1/hongguo/sync forces a Fanqie cloud shelf refresh when Fanqie is loaded & signed in.
	beforeSync := fqVideoSyncCalls.Load()
	if st := call(t, c, "POST", "/api/v1/hongguo/sync", nil, nil); st != http.StatusOK {
		t.Fatalf("hongguo sync HTTP %d", st)
	}
	if fqVideoSyncCalls.Load() <= beforeSync {
		t.Fatalf("hongguo SyncNow did not refresh Fanqie cloud shelf (calls=%d)", fqVideoSyncCalls.Load())
	}

	// 5. Cold-start disk detection: a fresh Core over the same ConfigDir opens Hongguo track directly
	// without calling any Fanqie endpoint first and still merges Fanqie video favorites from disk.
	c2 := startCore(t, Config{ConfigDir: cfgDir})
	if c2.env.loadedPeerMode(ModeFanqie) != nil {
		t.Fatal("fanqie should not be loaded before first track request")
	}
	var coldPage FeedPage
	if st := call(t, c2, "GET", "/api/v1/modes/hongguo/feed?channel=track&filter="+url.QueryEscape("track=favorites"), nil, &coldPage); st != http.StatusOK {
		t.Fatalf("cold-start hongguo track HTTP %d", st)
	}
	if len(coldPage.Filters) != 3 || len(coldPage.Items) != 3 {
		t.Fatalf("cold-start merged page = %+v", coldPage)
	}
}

func TestHongguoTrackFavoritesWithoutFanqieHasNoSourceFilter(t *testing.T) {
	var fqCreated atomic.Int32
	swap(t, &newFQService, func(cfg fq.Config) (*fq.Service, error) {
		fqCreated.Add(1)
		return fq.NewService(cfg)
	})
	hgAcct := &fakeHGSyncAccount{
		cloudFavs: []hg.CloudFavorite{
			{Series: hg.Series{ID: "7300000000000000201", Title: "纯红果短剧", EpisodeCount: 60}, CollectedAt: time.Unix(1796600300, 0)},
		},
	}
	hgAcct.signedIn.Store(true)
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return &fakeHGComicService{}, nil })
	swap(t, &newHGAccount, func(hg.Service, string) hgAccount { return hgAcct })

	c := startCore(t, Config{})
	var page FeedPage
	if st := call(t, c, "GET", "/api/v1/modes/hongguo/feed?channel=track&filter="+url.QueryEscape("track=favorites"), nil, &page); st != http.StatusOK {
		t.Fatalf("pure hongguo track HTTP %d", st)
	}
	if len(page.Filters) != 2 || page.Filters[0].Key != "track" || page.Filters[1].Key != "status" {
		t.Fatalf("expected no source filter group without Fanqie data, got %+v", page.Filters)
	}
	if len(page.Items) != 1 || page.Items[0].Badge != "" || page.Items[0].Extra["favSource"] != nil {
		t.Fatalf("expected unchanged Hongguo card without Fanqie data, got %+v", page.Items)
	}
	if fqCreated.Load() != 0 || c.env.loadedPeerMode(ModeFanqie) != nil {
		t.Fatalf("pure Hongguo session unexpectedly initialized Fanqie (created=%d)", fqCreated.Load())
	}
}
