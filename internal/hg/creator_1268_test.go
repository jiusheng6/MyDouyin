package hg

import (
	"context"
	"testing"

	"github.com/beilunyang/openhongguo/sdk/model"
)

func TestMapSeriesDetailExtractsAuthorAndSchemaID1268(t *testing.T) {
	m := &model.Series{
		SeriesSummary: model.SeriesSummary{
			ID:    "9001",
			Title: "测试短剧",
		},
		Rows: []model.InfoRow{
			{Kind: model.InfoAuthorName, Text: "作者：墨白", Schema: "dragon://profile?user_id=887766"},
			{Kind: model.InfoTwoActors, Text: "演员·张三 李四"},
		},
	}
	got := mapSeriesDetail(m)
	if got.Author != "墨白" {
		t.Fatalf("Author = %q, want 墨白", got.Author)
	}
	if got.AuthorID != "887766" {
		t.Fatalf("AuthorID = %q, want 887766", got.AuthorID)
	}

	// Summary Author field is also preserved directly.
	sums := mapSeriesSummaries([]model.SeriesSummary{{ID: "9002", Title: "第二部", Author: "原著：墨白"}})
	if len(sums) != 1 || sums[0].Author != "墨白" {
		t.Fatalf("mapSeriesSummaries Author = %+v", sums)
	}
}

type stubAuthorService struct {
	Service
	personWorks []Series
	searchHits  []Series
	batch       []Series
	personCalls int
	searchCalls int
	batchCalls  int
}

func (s *stubAuthorService) PersonWorks(_ context.Context, _ string, _ string) (Page[Series], error) {
	s.personCalls++
	return Page[Series]{Items: s.personWorks}, nil
}

func (s *stubAuthorService) Search(_ context.Context, _ string, _ string, _ SearchFilter) (Page[Series], error) {
	s.searchCalls++
	return Page[Series]{Items: s.searchHits}, nil
}

func (s *stubAuthorService) GetSeriesBatch(_ context.Context, _ []string) ([]Series, error) {
	s.batchCalls++
	return s.batch, nil
}

func TestFetchAuthorWorksFiltersAndDeduplicates1268(t *testing.T) {
	svc := &stubAuthorService{
		searchHits: []Series{
			{ID: "cur", Title: "当前剧"},
			{ID: "season2", Title: "同系列第二季"},
			{ID: "w1", Title: "同作者剧一"},
			{ID: "other", Title: "别人写的剧"},
			{ID: "w2", Title: "同作者剧二"},
		},
		batch: []Series{
			{ID: "w1", Title: "同作者剧一", Author: "墨白"},
			{ID: "other", Title: "别人写的剧", Author: "路人甲"},
			{ID: "w2", Title: "同作者剧二", Author: "作者：墨白"},
		},
	}
	got, err := FetchAuthorWorks(context.Background(), svc, Series{ID: "cur", Author: "墨白"}, map[string]bool{"season2": true})
	if err != nil {
		t.Fatalf("FetchAuthorWorks: %v", err)
	}
	if svc.searchCalls != 1 || svc.batchCalls != 1 {
		t.Fatalf("calls search=%d batch=%d, want 1/1", svc.searchCalls, svc.batchCalls)
	}
	if len(got) != 2 || got[0].ID != "w1" || got[1].ID != "w2" {
		t.Fatalf("got = %+v, want [w1 w2]", got)
	}
}

func TestFetchAuthorWorksPrefersAuthorIDPersonWorks1268(t *testing.T) {
	svc := &stubAuthorService{
		personWorks: []Series{
			{ID: "cur", Title: "当前剧"},
			{ID: "p1", Title: "作者主页剧一"},
			{ID: "p2", Title: "作者主页剧二"},
		},
	}
	got, err := FetchAuthorWorks(context.Background(), svc, Series{ID: "cur", Author: "墨白", AuthorID: "887766"}, map[string]bool{"p2": true})
	if err != nil {
		t.Fatalf("FetchAuthorWorks: %v", err)
	}
	if svc.personCalls != 1 || svc.searchCalls != 0 {
		t.Fatalf("calls person=%d search=%d, want 1/0", svc.personCalls, svc.searchCalls)
	}
	if len(got) != 1 || got[0].ID != "p1" {
		t.Fatalf("got = %+v, want [p1]", got)
	}
}
