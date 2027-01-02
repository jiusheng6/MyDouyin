package core

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"douyin/internal/hg"
)

type hgUpdatesService struct {
	*fakeHGMultiSeasonService
}

func (f hgUpdatesService) GetSeriesBatch(_ context.Context, ids []string) (out []hg.Series, _ error) {
	for _, id := range ids {
		if s, ok := f.seriesByID[id]; ok {
			out = append(out, s)
		}
	}
	return out, nil
}

// #1578: 检查更新 marks the followed dramas with new episodes or a new season,
// until each is opened, across a restart.
func TestHongguoCheckUpdates(t *testing.T) {
	ongoing := hg.Series{ID: "s1", Title: "追光", EpisodeCount: 40}
	first := hg.Series{ID: "s2", Title: "长夜第一季", EpisodeCount: 60, Finished: true, MultiSeason: true}
	second := hg.Season{SeriesID: "s3", Title: "长夜第二季", ReleaseStatus: hg.ReleaseUpcoming}
	fake := &fakeHGMultiSeasonService{
		seriesByID:   map[string]hg.Series{"s1": ongoing, "s2": first},
		episodesByID: map[string][]hg.Episode{"s1": {{ID: "e45", Index: 45}}, "s2": {{ID: "f60", Index: 60}}},
		seasonsByID:  map[string][]hg.Season{"s2": {{SeriesID: "s2", EpisodeCount: 60}, second}},
	}
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return hgUpdatesService{fake}, nil })
	dir := t.TempDir()
	c := startCore(t, Config{ConfigDir: dir})
	h, err := c.hongguo()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []hg.Series{ongoing, first} {
		if _, err := h.hist.ToggleFavorite(s); err != nil {
			t.Fatal(err)
		}
	}
	check := func(checked, updated int) {
		t.Helper()
		var got hgUpdatesResult
		if code := call(t, c, "POST", "/api/v1/hongguo/check-updates", nil, &got); code != http.StatusOK || got != (hgUpdatesResult{Checked: checked, Updated: updated}) {
			t.Fatalf("check: HTTP %d %+v, want %d checked, %d updated", code, got, checked, updated)
		}
	}
	badges := func(c *Core, s1, s2 any) {
		t.Helper()
		for _, fold := range []string{"", "&filter=fold%3D1"} {
			var page FeedPage
			call(t, c, "GET", "/api/v1/modes/hongguo/feed?channel=track"+fold, nil, &page)
			got := map[string]any{}
			for _, it := range page.Items {
				got[it.ID] = it.Extra["update"]
			}
			if len(got) != 2 || got["s1"] != s1 || got["s2"] != s2 {
				t.Fatalf("track%s badges = %v, want s1 %v, s2 %v", fold, got, s1, s2)
			}
			if s2 == "有新季" {
				var page FeedPage
				call(t, c, "GET", "/api/v1/modes/hongguo/feed?channel=track"+fold, nil, &page)
				for _, item := range page.Items {
					if item.ID == "s2" && item.Extra["updateSeriesId"] != "s3" {
						t.Fatalf("track%s new-season target = %v, want s3", fold, item.Extra["updateSeriesId"])
					}
				}
			}
		}
	}

	check(2, 0)
	badges(c, nil, nil)

	ongoing.EpisodeCount = 45
	second.ReleaseStatus, second.EpisodeCount = hg.ReleaseReleased, 3
	fake.seriesByID["s1"], fake.seasonsByID["s2"][1] = ongoing, second
	check(2, 2)
	badges(c, "更新至45集", "有新季")

	call(t, c, "GET", "/api/v1/modes/hongguo/detail?id=s1&episodesOnly=1", nil, nil)
	badges(c, nil, "有新季")
	c.Stop()
	c = startCore(t, Config{ConfigDir: dir})
	badges(c, nil, "有新季")
	call(t, c, "GET", "/api/v1/modes/hongguo/detail?id=s3&episodesOnly=1", nil, nil)
	badges(c, nil, nil)
	check(2, 0)
}

// #1920: 追剧 on the TV and phones says which season was watched and the newest
// one out, a side story listed after it or not, also once 有新季 was seen.
func TestHongguoTrackSaysSeasonReachedAndNewest1920(t *testing.T) {
	season := func(n int) hg.Series {
		return hg.Series{ID: fmt.Sprint("j", n), Title: fmt.Sprintf("聚宝仙盆第%d季", n), EpisodeCount: 200, Finished: true, MultiSeason: true}
	}
	listed := func(n int) hg.Season {
		return hg.Season{SeriesID: season(n).ID, Title: season(n).Title, Label: fmt.Sprintf("第%d季", n), EpisodeCount: 200}
	}
	side := hg.Season{SeriesID: "side", Title: "聚宝仙盆逆命归来", Label: "第19季", EpisodeCount: 99}
	fake := &fakeHGMultiSeasonService{
		seriesByID:   map[string]hg.Series{"j18": season(18), "j19": season(19)},
		episodesByID: map[string][]hg.Episode{"j18": {{ID: "e200", Index: 200}}},
		seasonsByID:  map[string][]hg.Season{"j18": {listed(18), side}},
	}
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return hgUpdatesService{fake}, nil })
	c := startCore(t, Config{ConfigDir: t.TempDir()})
	h, err := c.hongguo()
	if err != nil {
		t.Fatal(err)
	}
	watch := func(s hg.Series, ep int) {
		t.Helper()
		if err := h.hist.RecordProgress(s, hg.Episode{ID: fmt.Sprintf("%s-e%d", s.ID, ep), Index: ep, Duration: time.Minute}, time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.hist.ToggleFavorite(season(18)); err != nil {
		t.Fatal(err)
	}
	watch(hg.Series{ID: side.SeriesID, Title: side.Title, EpisodeCount: 99}, 99)
	watch(season(18), 200)
	check := func() { call(t, c, "POST", "/api/v1/hongguo/check-updates", nil, nil) }
	card := func(subtitle string, update any) {
		t.Helper()
		var page FeedPage
		call(t, c, "GET", "/api/v1/modes/hongguo/feed?channel=track&filter=fold%3D1", nil, &page)
		if len(page.Items) != 1 || page.Items[0].Subtitle != subtitle || page.Items[0].Extra["update"] != update {
			t.Fatalf("track = %+v, want one card saying %q with update %v", page.Items, subtitle, update)
		}
	}
	check()
	card("已看完", nil)
	fake.seasonsByID["j18"] = []hg.Season{listed(18), listed(19), side}
	check()
	card("已看完 · 更新至第19季", "有新季")
	call(t, c, "GET", "/api/v1/modes/hongguo/detail?id=j18&episodesOnly=1", nil, nil)
	card("已看完 · 更新至第19季", nil)

	watch(season(19), 3)
	card("第19季 · 继续观看 · 第3集", nil)
	watch(season(19), 200)
	card("第19季 · 已看完", nil)
}
