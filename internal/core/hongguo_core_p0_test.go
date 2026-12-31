package core

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/hg"
	"douyin/internal/media"
)

// --- 1. Actor rank cards, actor detail/feed and non-misplay guard ---

type hgCoreRankService struct {
	*fakeHG
	rankFn func(content, board, cursor string) (hg.ShortRankPage, error)
}

func (s *hgCoreRankService) ShortRank(_ context.Context, content, board, cursor string) (hg.ShortRankPage, error) {
	return s.rankFn(content, board, cursor)
}

type hgCoreActorService struct {
	*hgCoreRankService
	celebrityCalls atomic.Int32
}

func (s *hgCoreActorService) Person(_ context.Context, userID string) (hg.Person, error) {
	return hg.Person{UserID: userID, Name: "备用演员", AvatarURL: "https://p3.example/fallback.jpg"}, nil
}
func (s *hgCoreActorService) PersonWorks(_ context.Context, userID, _ string) (hg.Page[hg.Series], error) {
	return hg.Page[hg.Series]{Items: []hg.Series{{ID: "s9", Title: userID + "的作品", EpisodeCount: 12}}}, nil
}
func (s *hgCoreActorService) CelebrityHomepage(_ context.Context, userID string) (hg.Person, error) {
	s.celebrityCalls.Add(1)
	return hg.Person{
		UserID: userID, Name: "张演员", AvatarURL: "https://p3.example/a1.jpg",
		Intro: "专注短剧的演员", HongguoID: "hg-1001", Followers: 8800,
	}, nil
}
func (s *hgCoreActorService) CelebrityWorks(_ context.Context, userID, _ string) (hg.Page[hg.Series], error) {
	return hg.Page[hg.Series]{
		Items:  []hg.Series{{ID: "s8", Title: "代表作一", EpisodeCount: 24}, {ID: "s9", Title: "代表作二", EpisodeCount: 30}},
		Cursor: "w2", HasMore: true,
	}, nil
}

func TestHongguoActorRankCardsAndPages(t *testing.T) {
	trustImageHosts(t)
	svc := &hgCoreActorService{hgCoreRankService: &hgCoreRankService{fakeHG: &fakeHG{}}}
	svc.rankFn = func(content, board, cursor string) (hg.ShortRankPage, error) {
		if board == "ranklist_celebrity" || content == "ranklist_celebrity" {
			return hg.ShortRankPage{
				Content: "ranklist_celebrity", Board: "ranklist_celebrity",
				HasMore: true, Cursor: "rank-c2",
				Items: []hg.RankItem{
					{Position: 1, Actor: "张演员", UserID: "u1001", AvatarURL: "https://p3.example/a1.jpg", Score: "120万人气", Intro: "代表作：逆风飞驰"},
					{Position: 2, Actor: "李演员", AvatarURL: "https://p3.example/a2.jpg", Score: "98万人气", Intro: "65部作品"},
					{Position: 3}, // empty placeholder row is still skipped
				},
			}, nil
		}
		return hg.ShortRankPage{
			Content: "all", Board: "hot", HasMore: true, Cursor: "hot-c2",
			Items: []hg.RankItem{
				{Position: 1, SeriesID: "drama1", Title: "普通热剧", CoverURL: "https://p3.example/c1.jpg", Score: "9.2分", EpisodeCount: 80},
			},
		}, nil
	}
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return svc, nil })
	c := startCore(t, Config{})

	var channelsResp struct {
		Channels []ChannelTab `json:"channels"`
	}
	if code := call(t, c, "GET", "/api/v1/modes/hongguo/channels", nil, &channelsResp); code != http.StatusOK {
		t.Fatalf("channels HTTP %d", code)
	}
	channels := channelsResp.Channels
	if len(channels) != 8 {
		t.Fatalf("channels count = %d, want 8 with 上新", len(channels))
	}

	var actorPage FeedPage
	actorRankFilter := url.QueryEscape("board=ranklist_celebrity")
	if code := call(t, c, "GET", "/api/v1/modes/hongguo/feed?channel=rank&filter="+actorRankFilter, nil, &actorPage); code != http.StatusOK {
		t.Fatalf("actor rank HTTP %d", code)
	}
	if len(actorPage.Items) != 2 || !actorPage.HasMore || actorPage.NextCursor != "rank-c2" {
		t.Fatalf("actor rank items = %+v", actorPage)
	}
	first := actorPage.Items[0]
	if first.Extra["kind"] != "user" || first.Extra["actor"] != true || first.Title != "张演员" ||
		first.AuthorID != "u1001" || first.ID != "actor:u1001" || first.Aspect != Aspect1x1 ||
		!strings.Contains(first.Cover, "/api/v1/image?") || first.Badge != "TOP 1" || first.Score != "" {
		t.Fatalf("first actor card = %+v", first)
	}
	if first.Extra["popularity"] != "120万人气" || first.Extra["userId"] != "u1001" {
		t.Fatalf("actor extra = %+v", first.Extra)
	}
	if actorPage.Items[1].ID != "actor:name:李演员" {
		t.Fatalf("name-only actor id = %q", actorPage.Items[1].ID)
	}

	var dramaPage FeedPage
	dramaRankFilter := url.QueryEscape("board=hot")
	if code := call(t, c, "GET", "/api/v1/modes/hongguo/feed?channel=rank&filter="+dramaRankFilter, nil, &dramaPage); code != http.StatusOK {
		t.Fatalf("drama rank HTTP %d", code)
	}
	if len(dramaPage.Items) != 1 || dramaPage.Items[0].ID != "drama1" || dramaPage.Items[0].Extra["kind"] == "user" ||
		dramaPage.Items[0].Aspect != Aspect3x4 || dramaPage.Items[0].Extra["rating"] != "9.2" {
		t.Fatalf("drama rank card = %+v", dramaPage.Items)
	}

	// Detail on an actor card opens a non-playable profile with works in Related.
	var d Detail
	actorDetailURL := "/api/v1/modes/hongguo/detail?id=" + url.QueryEscape("actor:u1001")
	if code := call(t, c, "GET", actorDetailURL, nil, &d); code != http.StatusOK {
		t.Fatalf("actor detail HTTP %d", code)
	}
	if d.Card.Title != "张演员" || d.Card.Extra["kind"] != "user" || d.Description != "专注短剧的演员" ||
		len(d.Routes) != 0 || len(d.Related) != 2 || d.Related[0].ID != "s8" || d.CanCollect || d.CanFollow {
		t.Fatalf("actor detail = %+v", d)
	}
	if svc.celebrityCalls.Load() == 0 {
		t.Fatalf("CelebrityHomepage was not preferred")
	}

	// author:<id> feed also lists the actor's works.
	var authorPage FeedPage
	if code := call(t, c, "GET", "/api/v1/modes/hongguo/feed?channel=author:u1001", nil, &authorPage); code != http.StatusOK {
		t.Fatalf("actor feed HTTP %d", code)
	}
	if authorPage.Hero == nil || authorPage.Hero.Extra["kind"] != "user" || len(authorPage.Items) != 2 || !authorPage.HasMore {
		t.Fatalf("actor feed = %+v", authorPage)
	}

	// Even a client that tries to play the card directly is refused cleanly.
	var errBody struct {
		Error *Error `json:"error"`
	}
	code := call(t, c, "POST", "/api/v1/play", PlayRequest{Source: ModeHongguo, ID: "actor:u1001"}, &errBody)
	if code != http.StatusNotImplemented || errBody.Error == nil || errBody.Error.Code != "unsupported" {
		t.Fatalf("actor play = HTTP %d, %+v", code, errBody)
	}
}

// --- 2. DetailQuery.Refresh ---

type hgRefreshService struct {
	*fakeHG
	mu      sync.Mutex
	s1Calls int
	s2Calls int
	epCalls int
	title   string
	epCount int
}

func (s *hgRefreshService) GetSeries(_ context.Context, id string) (hg.Series, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == "s2" {
		s.s2Calls++
		return hg.Series{ID: "s2", Title: "另一部剧", EpisodeCount: s.epCount}, nil
	}
	s.s1Calls++
	return hg.Series{ID: id, Title: s.title, EpisodeCount: s.epCount}, nil
}

func (s *hgRefreshService) ListEpisodes(_ context.Context, id string) ([]hg.Episode, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.epCalls++
	n := s.epCount
	if id == "s2" {
		n = 2
	}
	eps := make([]hg.Episode, 0, n)
	for i := 1; i <= n; i++ {
		eps = append(eps, hg.Episode{ID: id + "-ep" + strconv.Itoa(i), Index: i, Title: s.title + "-第" + strconv.Itoa(i) + "集", Duration: 60 * time.Second})
	}
	return eps, nil
}

func (s *hgRefreshService) counts() (int, int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.s1Calls, s.s2Calls, s.epCalls
}

func TestHongguoDetailRefreshBypassesCache(t *testing.T) {
	svc := &hgRefreshService{fakeHG: &fakeHG{}, title: "旧剧名", epCount: 2}
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return svc, nil })
	c := startCore(t, Config{})

	get := func(query string) Detail {
		var d Detail
		if code := call(t, c, "GET", "/api/v1/modes/hongguo/detail?"+query, nil, &d); code != http.StatusOK {
			t.Fatalf("detail %s HTTP %d", query, code)
		}
		return d
	}

	d1 := get("id=s1&episodesOnly=1")
	if d1.Card.Title != "旧剧名" || len(d1.Routes[0].Episodes) != 2 {
		t.Fatalf("initial detail = %+v", d1)
	}
	// Second series cached separately.
	_ = get("id=s2&episodesOnly=1")

	svc.mu.Lock()
	svc.title, svc.epCount = "新剧名", 3
	svc.mu.Unlock()

	d2 := get("id=s1&episodesOnly=1")
	if d2.Card.Title != "旧剧名" || len(d2.Routes[0].Episodes) != 2 {
		t.Fatalf("cached detail changed without refresh = %+v", d2)
	}
	c1, c2, epC := svc.counts()
	if c1 != 1 || c2 != 1 || epC != 2 {
		t.Fatalf("counts before refresh = %d, %d, %d", c1, c2, epC)
	}

	d3 := get("id=s1&episodesOnly=1&refresh=1")
	if d3.Card.Title != "新剧名" || len(d3.Routes[0].Episodes) != 3 || d3.Routes[0].Episodes[2].Title != "新剧名-第3集" {
		t.Fatalf("refreshed detail = %+v", d3)
	}
	d4 := get("id=s1&episodesOnly=1")
	if d4.Card.Title != "新剧名" || len(d4.Routes[0].Episodes) != 3 {
		t.Fatalf("cache was not updated by refresh = %+v", d4)
	}
	c1, c2, epC = svc.counts()
	if c1 != 2 || epC != 3 {
		// s1 ListEpisodes: initial 1 + refresh 1 = 2; s2 ListEpisodes = 1 -> total 3.
		t.Fatalf("counts after refresh = s1:%d s2:%d ep:%d, want 2,1,3", c1, c2, epC)
	}
	if c2 != 1 {
		t.Fatalf("refresh of s1 evicted/refetched unrelated s2: %d", c2)
	}
}

// --- 3. SeekPreviewEndpoint and SeekPreview ---

type hgSeekPreviewService struct {
	*fakeHG
	framesByEp map[string]*media.Frames
	resolveN   atomic.Int32
}

func (s *hgSeekPreviewService) ResolvePlayback(ctx context.Context, ep string) (hg.Playback, error) {
	s.resolveN.Add(1)
	pb, err := s.fakeHG.ResolvePlayback(ctx, ep)
	if err != nil {
		return pb, err
	}
	pb.Frames = s.framesByEp[ep]
	return pb, nil
}

func TestHongguoSeekPreviewEndpointAndHTTP(t *testing.T) {
	trustImageHosts(t)
	cdn := fakeCDN(t)
	frames1 := &media.Frames{
		URLs: []string{"https://p3.example/sheet-a.jpg", "https://p3.example/sheet-b.jpg"},
		N:    20, Cols: 5, Rows: 2, W: 160, H: 90, Interval: 4 * time.Second,
	}
	svc := &hgSeekPreviewService{
		fakeHG:     &fakeHG{cdn: cdn.URL},
		framesByEp: map[string]*media.Frames{"e1": frames1}, // e2 has none
	}
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return svc, nil })
	c := startCore(t, Config{})

	s1, _ := playAndFetch(t, c, PlayRequest{Source: ModeHongguo, ID: "s1", EpisodeIndex: 0})
	if s1.SeekPreviewEndpoint == "" || !strings.Contains(s1.SeekPreviewEndpoint, "source=hongguo") ||
		!strings.Contains(s1.SeekPreviewEndpoint, "id=s1") || !strings.Contains(s1.SeekPreviewEndpoint, "ep=0") {
		t.Fatalf("SeekPreviewEndpoint = %q", s1.SeekPreviewEndpoint)
	}
	resolvesAfterPlay := svc.resolveN.Load()
	if resolvesAfterPlay != 1 {
		t.Fatalf("play ResolvePlayback calls = %d, want 1", resolvesAfterPlay)
	}

	var sp SeekPreview
	if code := call(t, c, "GET", s1.SeekPreviewEndpoint, nil, &sp); code != http.StatusOK {
		t.Fatalf("seek-preview HTTP %d", code)
	}
	if sp.Count != 20 || sp.Cols != 5 || sp.Rows != 2 || sp.Width != 160 || sp.IntervalMs != 4000 ||
		len(sp.Sheets) != 2 || !strings.Contains(sp.Sheets[0], "/api/v1/image?") || !strings.Contains(sp.Sheets[0], "source=hongguo") {
		t.Fatalf("seek preview = %+v", sp)
	}
	// Served from the frames cached during Play: no second ResolvePlayback.
	if svc.resolveN.Load() != resolvesAfterPlay {
		t.Fatalf("cached SeekPreview re-resolved playback: %d -> %d", resolvesAfterPlay, svc.resolveN.Load())
	}
	// The proxied sheet URL fetches through core's image endpoint.
	imgResp, err := http.Get(sp.Sheets[0])
	if err != nil {
		t.Fatal(err)
	}
	imgResp.Body.Close()
	if imgResp.StatusCode != http.StatusOK {
		t.Fatalf("sheet image proxy HTTP %d", imgResp.StatusCode)
	}

	// Episode without frames leaves SeekPreviewEndpoint empty in Play, and the
	// direct endpoint answers Count 0.
	s2, _ := playAndFetch(t, c, PlayRequest{Source: ModeHongguo, ID: "s1", EpisodeIndex: 1})
	if s2.SeekPreviewEndpoint != "" {
		t.Fatalf("episode without frames advertised SeekPreviewEndpoint %q", s2.SeekPreviewEndpoint)
	}
	var empty SeekPreview
	if code := call(t, c, "GET", "/api/v1/seek-preview?source=hongguo&id=s1&ep=1", nil, &empty); code != http.StatusOK {
		t.Fatalf("empty seek-preview HTTP %d", code)
	}
	if empty.Count != 0 || empty.Sheets == nil || len(empty.Sheets) != 0 {
		t.Fatalf("empty seek preview = %+v", empty)
	}
}

// --- 4. 上新 channel and Feed ---

type hgNewReleaseService struct {
	*fakeHG
	gotDates   []string
	gotCursors []string
}

func (s *hgNewReleaseService) NewReleases(_ context.Context, date, cursor string) (hg.NewReleasePage, error) {
	s.gotDates = append(s.gotDates, date)
	s.gotCursors = append(s.gotCursors, cursor)
	if cursor == "page-2" {
		return hg.NewReleasePage{
			Items: []hg.Series{{ID: "9002", Title: "第二页剧", EpisodeCount: 40, ReleaseStatus: hg.ReleaseReleased}},
		}, nil
	}
	return hg.NewReleasePage{
		Days: []hg.NewReleaseDay{
			{Date: "20261229", Label: "今天", Selected: true},
			{Date: "20261230", Label: "明天"},
		},
		Items: []hg.Series{
			{ID: "9001", Title: "今日上线剧", EpisodeCount: 60, ReleaseStatus: hg.ReleaseReleased},
			{ID: "9003", Title: "明日待播剧", EpisodeCount: 0, ReleaseStatus: hg.ReleaseUpcoming, StatusText: "预计12月30日上线"},
			{ID: "", Title: "无ID预告"},
			{ID: "reservation:77", Title: "合成预约ID"},
		},
		HasMore: true, Cursor: "page-2",
	}, nil
}

func TestHongguoNewReleasesChannelAndFeed(t *testing.T) {
	svc := &hgNewReleaseService{fakeHG: &fakeHG{}}
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return svc, nil })
	c := startCore(t, Config{})

	var channelsResp struct {
		Channels []ChannelTab `json:"channels"`
	}
	call(t, c, "GET", "/api/v1/modes/hongguo/channels", nil, &channelsResp)
	channels := channelsResp.Channels
	found := false
	for _, ch := range channels {
		if ch.ID == hgChNew {
			found = ch.Title == "上新" && ch.Kind == "grid"
		}
	}
	if !found {
		t.Fatalf("上新 channel missing: %+v", channels)
	}

	var page FeedPage
	if code := call(t, c, "GET", "/api/v1/modes/hongguo/feed?channel=new_releases", nil, &page); code != http.StatusOK {
		t.Fatalf("new_releases HTTP %d", code)
	}
	if len(page.Items) != 2 || page.Items[0].ID != "9001" || page.Items[1].ID != "9003" {
		t.Fatalf("new_releases items = %+v", page.Items)
	}
	if page.Items[0].Extra["reservationOnly"] == true {
		t.Fatalf("released title marked reservationOnly")
	}
	if page.Items[1].Extra["reservationOnly"] != true || page.Items[1].Badge != "待上线" || page.Items[1].Subtitle != "预计12月30日上线" {
		t.Fatalf("upcoming card = %+v", page.Items[1])
	}
	if !page.HasMore || page.NextCursor != "page-2" || len(page.Filters) != 1 || page.Filters[0].Key != "date" || len(page.Filters[0].Options) != 2 {
		t.Fatalf("new_releases paging/filters = %+v", page)
	}

	var p2 FeedPage
	dayFilter := url.QueryEscape("date=20261230")
	if code := call(t, c, "GET", "/api/v1/modes/hongguo/feed?channel=new_releases&cursor=page-2&filter="+dayFilter, nil, &p2); code != http.StatusOK {
		t.Fatalf("new_releases page2 HTTP %d", code)
	}
	if len(p2.Items) != 1 || p2.Items[0].ID != "9002" || p2.HasMore || p2.NextCursor != "" {
		t.Fatalf("new_releases page2 = %+v", p2)
	}
	if len(svc.gotDates) != 2 || svc.gotDates[1] != "20261230" || svc.gotCursors[1] != "page-2" {
		t.Fatalf("NewReleases args = %v %v", svc.gotDates, svc.gotCursors)
	}
}

// --- 5. SearchFiltered mapping and fallback ---

type hgSearchOptService struct {
	*fakeHG
	optCalls   []string
	optErr     error
	searchArgs []hg.SearchFilter
}

func (s *hgSearchOptService) SearchWithOptions(_ context.Context, _, _ string, filter hg.SearchFilter, tab string, unwatched bool) (hg.Page[hg.Series], error) {
	s.optCalls = append(s.optCalls, string(filter)+"|"+tab+"|"+strconv.FormatBool(unwatched))
	if s.optErr != nil {
		return hg.Page[hg.Series]{}, s.optErr
	}
	return hg.Page[hg.Series]{Items: []hg.Series{{ID: "opt1", Title: "筛选命中剧", EpisodeCount: 20}}, Cursor: "next-s", HasMore: true}, nil
}

func (s *hgSearchOptService) Search(_ context.Context, _, _ string, filter hg.SearchFilter) (hg.Page[hg.Series], error) {
	s.searchArgs = append(s.searchArgs, filter)
	return hg.Page[hg.Series]{Items: []hg.Series{
		{ID: "watched", Title: "看过的剧"},
		{ID: "fresh", Title: "没看的剧"},
	}}, nil
}

func TestHongguoSearchFilteredMappingAndFallback(t *testing.T) {
	svc := &hgSearchOptService{fakeHG: &fakeHG{}}
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return svc, nil })
	c := startCore(t, Config{})

	var sr searchPage
	filter := url.Values{"type": {string(hg.SearchShortPlay)}}.Encode()
	call(t, c, "GET", "/api/v1/search?mode=hongguo&q=剧&filter="+url.QueryEscape(filter), nil, &sr)
	if len(sr.Sections) != 1 || len(sr.Sections[0].Items) != 1 || sr.Sections[0].Items[0].ID != "opt1" ||
		sr.Sections[0].NextCursor != "next-s" || len(sr.Sections[0].Filters) == 0 {
		t.Fatalf("filtered search over HTTP = %+v", sr.Sections)
	}
	if len(svc.optCalls) != 1 || svc.optCalls[0] != string(hg.SearchShortPlay)+"|"+"|false" {
		t.Fatalf("SearchWithOptions calls = %v", svc.optCalls)
	}

	// 剧集 tab 29 + 只看未看.
	filter2 := url.Values{"tab": {"29"}, "unwatched": {"1"}}.Encode()
	call(t, c, "GET", "/api/v1/search?mode=hongguo&q=剧&filter="+url.QueryEscape(filter2), nil, &sr)
	if len(svc.optCalls) != 2 || svc.optCalls[1] != string(hg.SearchAll)+"|29|true" {
		t.Fatalf("SearchWithOptions tab29 call = %v", svc.optCalls)
	}

	// SearchWithOptions error -> graceful fallback to Search with sf, with
	// local unwatched filtering when unwatched was requested.
	svc.optErr = errors.New("tab search failed")
	a, err := c.mode(ModeHongguo)
	if err != nil {
		t.Fatal(err)
	}
	hm := a.(*hongguoMode)
	if err := hm.hist.RecordProgress(hg.Series{ID: "watched"}, hg.Episode{ID: "we", Index: 2}, time.Second); err != nil {
		t.Fatal(err)
	}
	sec, err := hm.SearchFiltered(t.Context(), "剧", "", url.Values{"type": {string(hg.SearchComic)}, "unwatched": {"1"}})
	if err != nil || len(sec.Items) != 1 || sec.Items[0].ID != "fresh" || len(sec.Filters) == 0 {
		t.Fatalf("fallback = %+v, %v", sec, err)
	}
	if len(svc.searchArgs) == 0 || svc.searchArgs[len(svc.searchArgs)-1] != hg.SearchComic {
		t.Fatalf("fallback filter = %v", svc.searchArgs)
	}

	// Plain fakeHG (no SearchWithOptions) exercises pure Search fallback without unwatched.
	plain := &fakeHG{}
	h2 := &hongguoMode{svc: plain, e: &env{}, hist: plainHist(t)}
	got, err := h2.SearchFiltered(t.Context(), "x", "", url.Values{"type": {string(hg.SearchShortPlay)}})
	if err != nil || len(got.Items) != 1 || got.Items[0].ID != "s1" {
		t.Fatalf("plain fallback = %+v, %v", got, err)
	}
}

func plainHist(t *testing.T) *hg.HistoryStore {
	t.Helper()
	st, err := hg.NewHistoryStore("")
	if err != nil {
		t.Fatal(err)
	}
	return st
}
