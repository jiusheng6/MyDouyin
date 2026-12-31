package core

import (
	"context"
	"net/http"
	"testing"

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
