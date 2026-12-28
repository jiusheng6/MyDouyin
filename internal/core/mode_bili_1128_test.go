package core

import (
	"context"
	"testing"
	"time"

	"douyin/internal/bili"
)

type fakeBiliSeasonParts struct {
	fakeBili
}

func (f *fakeBiliSeasonParts) VideoDetail(_ context.Context, bvid string) (bili.VideoDetail, error) {
	return bili.VideoDetail{
		Video: bili.Video{AID: 7, BVID: bvid, Title: "合集视频", Owner: bili.Author{MID: 9, Name: "UP"}},
		Pages: []bili.Page{
			{CID: 11, Index: 1, Part: "P1", Duration: 300 * time.Second, Width: 1920, Height: 1080},
			{CID: 12, Index: 2, Part: "P2", Duration: 400 * time.Second, Width: 1920, Height: 1080},
		},
		Season: &bili.Season{
			ID:    99,
			Title: "周更合集",
			Episodes: []bili.SeasonEpisode{
				{AID: 7, BVID: "BV1aa411c7mD", CID: 21, Title: "合集第一集"},
				{AID: 7, BVID: fakeBV, CID: 12, Title: "本视频"},
				{AID: 7, BVID: "BV1cc411c7mD", CID: 31, Title: "合集第三集"},
			},
		},
	}, nil
}

// Picking a video from B站's 合集 route keeps the selected video's 分P route
// alongside the active collection route (#1128, #1129).
func TestBiliCollectionPickPreservesVideoParts1128(t *testing.T) {
	cdn := fakeCDN(t)
	fake := &fakeBiliSeasonParts{fakeBili: fakeBili{cdn: cdn.URL}}
	swap(t, &newBiliService, func(bili.Config) tvBiliService { return fake })
	c := startCore(t, Config{})

	s, body := playAndFetch(t, c, PlayRequest{
		Source:       ModeBili,
		ID:           fakeBV,
		RouteID:      biliRouteSeason,
		EpisodeIndex: 2,
		EpisodeID:    "BV1cc411c7mD",
	})
	if len(s.Episodes) != 3 || s.Episodes[2].ID != "BV1cc411c7mD" || s.CurrentEpisodeIndex != 2 {
		t.Fatalf("active collection session = episodes=%+v current=%d", s.Episodes, s.CurrentEpisodeIndex)
	}
	if len(s.Routes) != 2 || s.Routes[0].ID != biliRouteParts || !s.Routes[1].Active {
		t.Fatalf("routes = %+v", s.Routes)
	}
	if got := s.Routes[0].Episodes; len(got) != 2 || got[0].Ref != 11 || got[1].Ref != 12 {
		t.Fatalf("selected video's parts = %+v", got)
	}
	if got := s.Routes[1].Episodes; len(got) != 0 {
		t.Fatalf("active collection route unexpectedly carries a second list = %+v", got)
	}
	if body != "FAKE-VIDEO:/ok/bili-11.mp4" {
		t.Fatalf("selected collection stream = %q", body)
	}
}
