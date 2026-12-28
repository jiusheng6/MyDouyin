package hg

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

type fakeRelatedSvc struct {
	Service

	seasons       []Season
	seasonsErr    error
	searchAll     map[string][]Series
	searchComic   map[string][]Series
	searchErr     error
	discoverComic []Series
	discoverErr   error
	discoverHits  atomic.Int32
	batchByID     map[string]Series
	batchErr      error
	recommends    []Series
	recErr        error
	delay         time.Duration
	sameIP        []string
}

func (f *fakeRelatedSvc) SameIP(context.Context, string) ([]string, error) { return f.sameIP, nil }

func (f *fakeRelatedSvc) Seasons(ctx context.Context, _ string) ([]Season, error) {
	if err := f.wait(ctx); err != nil {
		return nil, err
	}
	return f.seasons, f.seasonsErr
}

func (f *fakeRelatedSvc) Search(ctx context.Context, query, _ string, filter SearchFilter) (Page[Series], error) {
	if err := f.wait(ctx); err != nil {
		return Page[Series]{}, err
	}
	if f.searchErr != nil {
		return Page[Series]{}, f.searchErr
	}
	if filter == SearchComic {
		return Page[Series]{Items: f.searchComic[query]}, nil
	}
	return Page[Series]{Items: f.searchAll[query]}, nil
}

func (f *fakeRelatedSvc) Discover(ctx context.Context, channel, _ string) (Page[Series], error) {
	if err := f.wait(ctx); err != nil {
		return Page[Series]{}, err
	}
	if channel == comicDiscoverChannel {
		f.discoverHits.Add(1)
		if f.discoverErr != nil {
			return Page[Series]{}, f.discoverErr
		}
		return Page[Series]{Items: f.discoverComic}, nil
	}
	return Page[Series]{}, nil
}

func (f *fakeRelatedSvc) GetSeriesBatch(ctx context.Context, ids []string) ([]Series, error) {
	if err := f.wait(ctx); err != nil {
		return nil, err
	}
	if f.batchErr != nil {
		return nil, f.batchErr
	}
	out := make([]Series, 0, len(ids))
	for _, id := range ids {
		if s, ok := f.batchByID[id]; ok {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *fakeRelatedSvc) SeriesRecommend(ctx context.Context, _ string) ([]Series, error) {
	if err := f.wait(ctx); err != nil {
		return nil, err
	}
	return f.recommends, f.recErr
}

func (f *fakeRelatedSvc) wait(ctx context.Context) error {
	if f.delay <= 0 {
		return nil
	}
	select {
	case <-time.After(f.delay):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestHGResolveRelatedNovelAdaptationsAndParallelComicRecs(t *testing.T) {
	svc := &fakeRelatedSvc{
		seasons: []Season{
			{SeriesID: "1001", Title: "好一个乖乖女第一季", Label: "第1季", EpisodeCount: 88, ReleaseStatus: ReleaseFinished, Current: true},
			{SeriesID: "1002", Title: "好一个乖乖女第二季", Label: "第2季", EpisodeCount: 80, ReleaseStatus: ReleaseFinished},
		},
		searchAll: map[string][]Series{
			"好一个乖乖女": {
				{ID: "1001", Title: "好一个乖乖女第一季"},
				{ID: "1002", Title: "好一个乖乖女第二季"},
				{ID: "2001", Title: "好一个乖乖女（新版）", EpisodeCount: 76},
				{ID: "2002", Title: "好一个乖乖女（漫剧版）", EpisodeCount: 60},
				{ID: "2999", Title: "完全不相关的短剧", EpisodeCount: 50},
			},
		},
		searchComic: map[string][]Series{
			"都市甜宠": {
				{ID: "2002", Title: "好一个乖乖女（漫剧版）"}, // already in adaptations -> deduped
				{ID: "4001", Title: "甜宠漫剧甲", EpisodeCount: 72},
				{ID: "4002", Title: "甜宠漫剧乙", EpisodeCount: 64, Score: "3100.0万热度"},
			},
		},
		batchByID: map[string]Series{
			"2001": {
				ID:           "2001",
				Title:        "好一个乖乖女（新版）",
				EpisodeCount: 76,
				Score:        "4520.0万热度",
				ContentType:  ContentTypeShortPlay,
				Actors:       []string{"王凯沐", "马秋元"},
				RelatedNovel: &RelatedNovel{BookID: "book-99", Title: "《好一个乖乖女》"},
			},
			"2002": {
				ID:           "2002",
				Title:        "好一个乖乖女（漫剧版）",
				EpisodeCount: 60,
				Score:        "2890.0万热度",
				ContentType:  ContentTypeMotionComic,
				RelatedNovel: &RelatedNovel{BookID: "book-99", Title: "《好一个乖乖女》"},
			},
			"4001": {
				ID:           "4001",
				Score:        "1980.0万热度",
				EpisodeCount: 72,
				ContentType:  ContentTypeMotionComic,
			},
		},
		recommends: []Series{
			{ID: "1001", Title: "好一个乖乖女第一季"},
			{ID: "4001", Title: "甜宠漫剧甲", ContentType: ContentTypeMotionComic},
			{ID: "3001", Title: "同类真人短剧", EpisodeCount: 70, Score: "890.0万热度"},
		},
	}

	cur := Series{
		ID:           "1001",
		Title:        "好一个乖乖女（第一季）",
		Category:     "都市甜宠",
		ContentType:  ContentTypeShortPlay,
		EpisodeCount: 88,
		Score:        "6000.0万热度",
		Actors:       []string{"柯淳", "余茵"},
		RelatedNovel: &RelatedNovel{
			BookID:     "book-99",
			Title:      "《好一个乖乖女》",
			ShortTitle: "好一个乖乖女",
		},
	}

	got := ResolveRelated(context.Background(), svc, cur, RelatedOptions{
		IncludeComicRecs:   true,
		AllowComicDiscover: false,
	})

	if got.Novel == nil || got.Novel.BookID != "book-99" {
		t.Fatalf("Novel = %+v, want book-99", got.Novel)
	}
	if !got.HasAdaptationList() {
		t.Fatal("expected HasAdaptationList() == true")
	}
	// Adaptations include current (1001), season 2 (1002), live-action remake (2001), motion comic (2002).
	wantAdaptIDs := []string{"1001", "1002", "2001", "2002"}
	if len(got.Adaptations) != len(wantAdaptIDs) {
		t.Fatalf("Adaptations len = %d, want %d: %+v", len(got.Adaptations), len(wantAdaptIDs), got.Adaptations)
	}
	for i, wantID := range wantAdaptIDs {
		if got.Adaptations[i].Series.ID != wantID {
			t.Fatalf("Adaptations[%d].ID = %q, want %q", i, got.Adaptations[i].Series.ID, wantID)
		}
	}
	if !got.Adaptations[0].Current || got.Adaptations[1].Current || got.Adaptations[2].Current || got.Adaptations[3].Current {
		t.Fatalf("only current series should have Current=true: %+v", got.Adaptations)
	}
	if AdaptationFormatLabel(got.Adaptations[2].Series) != "真人短剧" {
		t.Fatalf("2001 format = %q, want 真人短剧", AdaptationFormatLabel(got.Adaptations[2].Series))
	}
	if AdaptationFormatLabel(got.Adaptations[3].Series) != "漫剧" {
		t.Fatalf("2002 format = %q, want 漫剧", AdaptationFormatLabel(got.Adaptations[3].Series))
	}
	if got.Adaptations[2].Kind != AdaptationSameNovel || got.Adaptations[3].Kind != AdaptationSameNovel {
		t.Fatalf("expected AdaptationSameNovel on hydrated adaptations: %+v", got.Adaptations[2:])
	}

	// OtherAdaptations excludes current for TV parity.
	others := got.OtherAdaptations()
	if len(others) != 3 || others[0].Series.ID != "1002" || others[1].Series.ID != "2001" || others[2].Series.ID != "2002" {
		t.Fatalf("OtherAdaptations = %+v", others)
	}

	// Parallel comic recs deduped against adaptations (2002 excluded) and heat-hydrated (4001).
	if len(got.ComicRecs) != 2 || got.ComicRecs[0].ID != "4001" || got.ComicRecs[1].ID != "4002" {
		t.Fatalf("ComicRecs = %+v, want [4001, 4002]", got.ComicRecs)
	}
	if got.ComicRecs[0].Score != "1980.0万热度" {
		t.Fatalf("ComicRecs[0].Score = %q, want hydrated 1980.0万热度", got.ComicRecs[0].Score)
	}
	if svc.discoverHits.Load() != 0 {
		t.Fatalf("expected 0 Discover(漫剧) calls when AllowComicDiscover=false, got %d", svc.discoverHits.Load())
	}

	// General recommends excludes current, adaptations, and comic recs.
	if len(got.Recommends) != 1 || got.Recommends[0].ID != "3001" {
		t.Fatalf("Recommends = %+v, want [3001]", got.Recommends)
	}
}

func TestHGResolveRelatedRecoversNovelFromSiblingAdaptation(t *testing.T) {
	svc := &fakeRelatedSvc{
		searchAll: map[string][]Series{
			"引她入室": {
				{ID: "a2", Title: "引她入室（漫剧版）", EpisodeCount: 50},
			},
		},
		batchByID: map[string]Series{
			"a2": {
				ID:           "a2",
				Title:        "引她入室（漫剧版）",
				ContentType:  ContentTypeMotionComic,
				EpisodeCount: 50,
				RelatedNovel: &RelatedNovel{
					BookID:     "fq-7788",
					Title:      "《引她入室》",
					ShortTitle: "引她入室",
				},
			},
		},
	}

	cur := Series{ID: "a1", Title: "引她入室", ContentType: ContentTypeShortPlay, EpisodeCount: 68}
	got := ResolveRelated(context.Background(), svc, cur, RelatedOptions{})

	if got.Novel == nil || got.Novel.BookID != "fq-7788" {
		t.Fatalf("expected fallback novel fq-7788 from hydrated sibling, got %+v", got.Novel)
	}
	if len(got.Adaptations) != 2 || !got.Adaptations[0].Current || got.Adaptations[1].Series.ID != "a2" {
		t.Fatalf("Adaptations = %+v", got.Adaptations)
	}
	if got.Adaptations[0].Kind != AdaptationSameNovel || got.Adaptations[1].Kind != AdaptationSameNovel {
		t.Fatalf("expected both adaptations classified as AdaptationSameNovel: %+v", got.Adaptations)
	}
}

func TestHGResolveRelatedGracefulDegradationOnErrorsAndTimeout(t *testing.T) {
	svc := &fakeRelatedSvc{
		seasonsErr:  errors.New("seasons down"),
		searchErr:   errors.New("search throttled"),
		batchErr:    errors.New("batch down"),
		recErr:      errors.New("rec down"),
		discoverErr: errors.New("discover down"),
	}
	cur := Series{ID: "e1", Title: "测试剧", Category: "悬疑"}
	got := ResolveRelated(context.Background(), svc, cur, RelatedOptions{
		IncludeComicRecs:   true,
		AllowComicDiscover: true,
	})
	if got.Novel != nil {
		t.Fatalf("expected nil novel, got %+v", got.Novel)
	}
	if got.HasAdaptationList() {
		t.Fatalf("expected HasAdaptationList() == false with only self: %+v", got.Adaptations)
	}
	if len(got.ComicRecs) != 0 || len(got.Recommends) != 0 {
		t.Fatalf("expected empty recs on total upstream failure: %+v", got)
	}

	// Bounded timeout returns promptly even if RPCs hang.
	slowSvc := &fakeRelatedSvc{delay: 5 * time.Second}
	start := time.Now()
	_ = ResolveRelated(context.Background(), slowSvc, cur, RelatedOptions{
		IncludeComicRecs: true,
		Timeout:          40 * time.Millisecond,
	})
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("ResolveRelated ignored timeout: took %v", elapsed)
	}
}

func TestHGCoreTitleAndMatching(t *testing.T) {
	for raw, want := range map[string]string{
		"《好一个乖乖女》":       "好一个乖乖女",
		"好一个乖乖女第2季":      "好一个乖乖女",
		"好一个乖乖女（新版）":     "好一个乖乖女",
		"引她入室【真人版】第3部":   "引她入室",
		"废土黑作坊：从造一级弹开始3": "废土黑作坊：从造一级弹开始",
	} {
		if got := CoreTitle(raw); got != want {
			t.Errorf("CoreTitle(%q) = %q, want %q", raw, got, want)
		}
	}
	keys := []string{NormTitleKey("好一个乖乖女")}
	if !SameWorkMatch("好一个乖乖女（男频版）", keys) {
		t.Fatal("expected bracketed adaptation to match")
	}
	if SameWorkMatch("完全不同的短剧", keys) {
		t.Fatal("unexpected match for unrelated title")
	}
}

// 红果's own list names works no title search finds; one it took down since
// has no detail and is left out (#1626).
func TestHGResolveRelatedListsOfficialSameIP(t *testing.T) {
	raw := []byte(`{"code":0,"data":[{"show_type":547,"book_data":[{"related_bookids":"{\"8662\":{\"203\":[7714156230582750232],\"205\":[7671575707239058457,7658361264380333080]},\"1967\":{\"1\":[7664432469617151038]}}"}]}]}`)
	ids := sameIPIDs(raw)
	svc := &fakeRelatedSvc{
		sameIP: ids,
		batchByID: map[string]Series{
			"7714156230582750232": {ID: "7714156230582750232", Title: "替嫁医心，予君光亮许我心安"},
			"7658361264380333080": {ID: "7658361264380333080", Title: "步步陷爱，原来可以这么甜"},
		},
		recommends: []Series{{ID: "7658361264380333080", Title: "步步陷爱，原来可以这么甜"}, {ID: "9001", Title: "绝色未婚妻宠我上天"}},
	}
	got := ResolveRelated(context.Background(), svc, Series{ID: "7704254303334042686", Title: "与君候晴光"}, RelatedOptions{})
	var titles []string
	for _, ad := range got.OtherAdaptations() {
		if ad.Kind != AdaptationSameNovel {
			t.Errorf("%s kind = %v, want same novel", ad.Series.Title, ad.Kind)
		}
		titles = append(titles, ad.Series.Title)
	}
	if want := []string{"替嫁医心，予君光亮许我心安", "步步陷爱，原来可以这么甜"}; !slices.Equal(titles, want) {
		t.Fatalf("same IP = %v, want %v", titles, want)
	}
	if len(got.Recommends) != 1 || got.Recommends[0].ID != "9001" {
		t.Fatalf("recommends = %+v, want only the unrelated one", got.Recommends)
	}
}
