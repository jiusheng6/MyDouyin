package core

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"douyin/internal/hg"
)

type errSetFavAccount struct {
	*followAccount
	setErr error
}

func (a *errSetFavAccount) SetCloudFavorite(ctx context.Context, id string, on bool) ([]hg.CloudFavorite, error) {
	if a.setErr != nil {
		return nil, a.setErr
	}
	return a.followAccount.SetCloudFavorite(ctx, id, on)
}

type failingGetSeriesHG struct {
	*fakeHGMultiSeasonService
	failID string
}

func (f *failingGetSeriesHG) GetSeries(ctx context.Context, id string) (hg.Series, error) {
	if id == f.failID {
		return hg.Series{}, errors.New("series delisted")
	}
	return f.fakeHGMultiSeasonService.GetSeries(ctx, id)
}

func TestHongguoUnfollowSeasonPersistsAcrossRefreshAndRestart1267(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	s1 := hg.Series{ID: "7500001", AlbumID: "album-1267", Title: "长夜 第1季", EpisodeCount: 10}
	s2 := hg.Series{ID: "7500002", AlbumID: "album-1267", Title: "长夜 第2季", EpisodeCount: 10}
	svc := &fakeHGMultiSeasonService{
		cdn: fakeCDN(t).URL, seriesByID: map[string]hg.Series{s1.ID: s1, s2.ID: s2},
		episodesByID: map[string][]hg.Episode{s1.ID: {{Index: 1, ID: "s1-1"}}, s2.ID: {{Index: 1, ID: "s2-1"}, {Index: 2, ID: "s2-2"}}},
	}
	acct := &followAccount{fakeHGSyncAccount: &fakeHGSyncAccount{
		cloudFavs: []hg.CloudFavorite{{Series: s1, CollectedAt: now.Add(-2 * time.Hour)}, {Series: s2, CollectedAt: now.Add(-time.Hour)}},
		cloudHistory: []hg.CloudProgress{
			{Series: s1, EpisodeID: "s1-1", EpisodeIndex: 1, Position: 10 * time.Second, UpdatedAt: now.Add(-2 * time.Hour)},
			{Series: s2, EpisodeID: "s2-2", EpisodeIndex: 2, Position: 20 * time.Second, UpdatedAt: now.Add(-10 * time.Minute)},
		},
	}}
	acct.signedIn.Store(true)
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return svc, nil })
	swap(t, &newHGAccount, func(hg.Service, string) hgAccount { return acct })
	c1 := startCore(t, Config{ConfigDir: dir})
	var actions PlayActions
	if code := call(t, c1, "POST", "/api/v1/play/interact", Interaction{Source: ModeHongguo, ID: s2.ID, Action: "collect", On: false}, &actions); code != http.StatusOK || actions.Collected {
		t.Fatalf("unfollow s2 HTTP %d actions=%+v", code, actions)
	}
	if ids, resumes := trackIDs(t, c1); !slices.Equal(ids, []string{s1.ID}) || len(resumes) != 0 {
		t.Fatalf("refresh track=%v resumes=%v, want [%s]", ids, resumes, s1.ID)
	}
	c2 := startCore(t, Config{ConfigDir: dir})
	var page FeedPage
	if code := call(t, c2, "GET", "/api/v1/modes/hongguo/feed?channel=track", nil, &page); code != http.StatusOK || len(page.Items) != 1 || page.Items[0].ID != s1.ID || page.Items[0].Extra["albumId"] != "album-1267" {
		t.Fatalf("restart track HTTP %d items=%+v", code, page.Items)
	}
}

func TestHongguoInteractCloudErrorAndSiblingSeasonCache1267(t *testing.T) {
	s1 := hg.Series{ID: "7600001", Title: "风起 第1季", EpisodeCount: 2}
	s2 := hg.Series{ID: "7600002", Title: "风起 第2季", EpisodeCount: 2}
	seasons := []hg.Season{
		{SeriesID: s1.ID, Title: s1.Title, Label: "第1季", EpisodeCount: 2, ReleaseStatus: hg.ReleaseFinished, Current: true},
		{SeriesID: s2.ID, Title: s2.Title, Label: "第2季", EpisodeCount: 2, ReleaseStatus: hg.ReleaseReleased},
	}
	svc := &failingGetSeriesHG{fakeHGMultiSeasonService: &fakeHGMultiSeasonService{
		cdn: fakeCDN(t).URL, seriesByID: map[string]hg.Series{s1.ID: s1, s2.ID: s2},
		episodesByID: map[string][]hg.Episode{s1.ID: {{ID: "e1", Index: 1}}, s2.ID: {{ID: "e2", Index: 1}}},
		seasonsByID:  map[string][]hg.Season{s1.ID: seasons},
	}}
	acct := &errSetFavAccount{followAccount: &followAccount{fakeHGSyncAccount: &fakeHGSyncAccount{cloudFavs: []hg.CloudFavorite{{Series: s1}}}}, setErr: hg.ErrFavoriteUnconfirmed}
	acct.signedIn.Store(true)
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return svc, nil })
	swap(t, &newHGAccount, func(hg.Service, string) hgAccount { return acct })
	c := startCore(t, Config{})
	if code := call(t, c, "POST", "/api/v1/play/interact", Interaction{Source: ModeHongguo, ID: s1.ID, Action: "collect", On: false}, nil); code == http.StatusOK {
		t.Fatalf("expected error on SetCloudFavorite failure, got 200")
	}
	acct.setErr, svc.failID = nil, s1.ID
	if code := call(t, c, "POST", "/api/v1/play/interact", Interaction{Source: ModeHongguo, ID: s1.ID, Action: "collect", On: false}, nil); code != http.StatusOK {
		t.Fatalf("delisted unfollow HTTP %d", code)
	}
	svc.failID = ""
	var d1, d2 Detail
	if code := call(t, c, "GET", "/api/v1/modes/hongguo/detail?id="+s1.ID, nil, &d1); code != http.StatusOK {
		t.Fatalf("detail s1 HTTP %d", code)
	}
	before := svc.seasonsCalls
	if code := call(t, c, "GET", "/api/v1/modes/hongguo/detail?id="+s2.ID+"&episodesOnly=1", nil, &d2); code != http.StatusOK || svc.seasonsCalls != before {
		t.Fatalf("detail s2 HTTP %d extraCalls=%d", code, svc.seasonsCalls-before)
	}
	if raw, _ := d2.Card.Extra["seasons"].([]any); len(raw) != 2 || raw[0].(map[string]any)["current"] != false || raw[1].(map[string]any)["current"] != true {
		t.Fatalf("s2 cached seasons = %v", raw)
	}
}
