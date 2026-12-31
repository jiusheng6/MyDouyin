package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"douyin/internal/hg"
)

// A drama's page names its 出品方, whose page lists its works and follows it;
// 追剧 → 出品方 lists those followed and says what they put out since (#1815).
func TestHGProducerPageAndTrackTab1815(t *testing.T) {
	works := []hg.Series{{ID: "7003", Title: "废土黑作坊", EpisodeCount: 60}, {ID: "7002", Title: "星河旅人", EpisodeCount: 40}}
	svc := &stubHGService{
		getSeriesFn: func(_ context.Context, id string) (hg.Series, error) {
			if id != "7003" {
				return hg.Series{ID: id, Title: "独立短剧"}, nil
			}
			return hg.Series{ID: id, Title: "废土黑作坊", EpisodeCount: 60, Producer: "幻漫剧场", ProducerID: "1611", Abstract: "末世里开一家黑作坊。"}, nil
		},
		seasonsFn: func(_ context.Context, id string) ([]hg.Season, error) {
			if id != "7003" {
				return nil, nil
			}
			return []hg.Season{{SeriesID: "7001", Label: "第1季", EpisodeCount: 50}, {SeriesID: "7003", Label: "第2季", EpisodeCount: 60}}, nil
		},
		producerWorksFn: func(_ context.Context, id, name, _ string) (hg.Person, hg.Page[hg.Series], error) {
			if id != "1611" || name != "幻漫剧场" {
				t.Errorf("asked for the works of %q %q", id, name)
			}
			return hg.Person{UserID: id, HongguoID: "208118205746", Name: name, Intro: "用漫剧演绎万千故事", Followers: 125000}, hg.Page[hg.Series]{Items: works}, nil
		},
		personWorksFn: func(context.Context, string, string) (hg.Page[hg.Series], error) {
			return hg.Page[hg.Series]{Items: works}, nil
		},
	}
	a, tt := newHGTestApp(t, svc)
	snap := func(name string) {
		if dir := os.Getenv("DY_HUB_SHOT"); dir != "" {
			tt.Frame()
			shoot(t, tt, filepath.Join(dir, "1815-"+name+".png"))
		}
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	loaded := func() bool { p := a.hg.top(); return !p.loading && p.relatedLoaded && !p.seasonsLoading }
	a.switchMode(modeHongguo)

	a.hgOpenDetail(hg.Series{ID: "8000", Title: "独立短剧"})
	waitUntil(t, a, tt, "a drama without one", loaded)
	if tt.HasText("出品方") {
		t.Fatalf("a drama without a 出品方 shows one: %q", tt.Texts())
	}
	a.hgPop()

	// A search card's company gives way to the account of the detail.
	a.hgOpenDetail(hg.Series{ID: "7003", Title: "废土黑作坊", Producer: "幻漫星河广西科技有限公司"})
	waitUntil(t, a, tt, "detail", loaded)
	tt.Frame()
	if !tt.HasText("幻漫剧场") || !tt.HasText("· 更新至 2 季") {
		t.Fatalf("detail without its 出品方: %q", tt.Texts())
	}
	click("关注")
	if !a.hg.producers.Follows(hg.Producer{UserID: "1611", Name: "幻漫剧场"}) || !tt.HasText("已关注") {
		t.Fatalf("not followed: %+v", a.hg.producers.List())
	}
	snap("detail")

	click("出品方 幻漫剧场")
	waitUntil(t, a, tt, "出品方 page", func() bool { return a.hg.top().isProducer && a.hg.top().works.loaded })
	tt.Frame()
	if !tt.HasText("星河旅人") || !tt.HasText("用漫剧演绎万千故事") || !tt.HasText("12.5万 粉丝 · 红果号：208118205746") {
		t.Fatalf("出品方 page: %q", tt.Texts())
	}
	snap("page")
	click("星河旅人")
	if p := a.hg.top(); p.kind != hgPageDetail || p.seriesID != "7002" {
		t.Fatalf("a work opened %+v", p)
	}
	a.hgPop()
	a.hgPop()
	a.hgPop()

	works = append([]hg.Series{{ID: "7004", Title: "新剧"}}, works...)
	a.hgSelectRoot(hgRootTrack)
	tt.Frame()
	waitUntil(t, a, tt, "new dramas", func() bool { return !a.hg.producersBusy && a.hg.producers.List()[0].New == 1 })
	tt.Frame()
	click("出品方 · 1 家上新")
	if !tt.HasText("上新 1 部") {
		t.Fatalf("追剧 → 出品方: %q", tt.Texts())
	}
	snap("track")
	a.orbit.theme = "dark"
	a.hg.auth.signedIn = true
	tt.SetSize(900, 640)
	snap("track-dark-narrow")
	a.hgOpenDetail(hg.Series{ID: "7003", Title: "废土黑作坊"})
	waitUntil(t, a, tt, "detail", loaded)
	snap("detail-dark-narrow")
	a.hgPop()
	tt.Frame()
	click("幻漫剧场")
	waitUntil(t, a, tt, "出品方 page again", func() bool { return a.hg.top() != nil && a.hg.top().works.loaded })
	a.hgPop()
	tt.Frame()
	if !tt.HasText("出品方 (1)") {
		t.Fatalf("still new once opened: %q", tt.Texts())
	}
	if saved := hg.NewProducerStore(a.hgDir()).List(); len(saved) != 1 || saved[0].UserID != "1611" {
		t.Fatalf("saved = %+v", saved)
	}
	click("取消关注")
	if len(a.hg.producers.List()) != 0 || !tt.HasText("还没有关注的出品方，在剧集详情页点击「关注」即可加入") {
		t.Fatalf("unfollowed: %+v, %q", a.hg.producers.List(), tt.Texts())
	}
	snap("empty")
}

type castHGService struct {
	*stubHGService
	cast []hg.Person
}

func (s castHGService) SeriesCast(context.Context, string, int, int) ([]hg.Person, error) {
	return s.cast, nil
}

// A drama's page names all who made it, and one opens their works by account
// rather than a search for the name (#1817).
func TestHGDetailCastOpensWorksByAccount1817(t *testing.T) {
	svc := castHGService{cast: []hg.Person{
		{UserID: "11", Name: "吴逸迦", Role: "饰 李青"}, {UserID: "12", Name: "章铭雯", Role: "饰 徐妙云"}, {UserID: "13", Name: "王晓虎", Role: "导演"},
	}, stubHGService: &stubHGService{
		getSeriesFn: func(_ context.Context, id string) (hg.Series, error) {
			return hg.Series{ID: id, Title: "洪武篇", Actors: []string{"吴逸迦", "章铭雯"}, Abstract: "李青穿越大明。"}, nil
		},
		personWorksFn: func(_ context.Context, id, _ string) (hg.Page[hg.Series], error) {
			if id != "12" {
				t.Errorf("asked for the works of %q", id)
			}
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "7009", Title: "极品状元"}}}, nil
		},
	}}
	for i := range 24 {
		svc.cast = append(svc.cast, hg.Person{UserID: fmt.Sprint(100 + i), Name: fmt.Sprintf("参演者%d", i), Role: "饰 路人"})
	}
	a, tt := newHGTestApp(t, svc)
	a.switchMode(modeHongguo)
	a.hgOpenDetail(hg.Series{ID: "7001", Title: "洪武篇"})
	waitUntil(t, a, tt, "the cast", func() bool { return len(a.hg.top().cast) > 0 && !a.hg.top().loading })
	tt.Frame()
	if !tt.HasText("演职人员") || !tt.HasText("王晓虎") || !tt.HasText("饰 徐妙云") {
		t.Fatalf("cast: %q", tt.Texts())
	}
	if dir := os.Getenv("DY_HUB_SHOT"); dir != "" {
		shoot(t, tt, filepath.Join(dir, "1817-detail.png"))
	}
	hgClick(t, tt, "演员 章铭雯")
	waitUntil(t, a, tt, "the works", func() bool { return a.hg.top().works != nil && a.hg.top().works.loaded })
	tt.Frame()
	if !tt.HasText("极品状元") {
		t.Fatalf("works: %q", tt.Texts())
	}
}
