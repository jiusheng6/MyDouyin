package core

import (
	"testing"
	"time"

	"douyin/internal/hub"
)

// #1586: a series saved at episode 2 and watched on to 5 opens from 本地收藏 at 5.
func TestLocalBookmarkFollowsWhatWasWatchedSince(t *testing.T) {
	c, err := Start(t.TempDir(), t.TempDir(), Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Stop)
	const path = "/api/v1/hub/bookmarks"
	call(t, c, "PUT", path, MediaCard{Source: "dongpian", ID: "av_1", Title: "剧", Episode: 2, TotalEpisodes: 12}, nil)
	c.env.hub.Record(hub.Item{
		Source: "dongpian", ID: "av_1", Episode: 5, Progress: 90 * time.Second, Duration: 40 * time.Minute,
		WatchedAt: time.Now().Add(time.Minute),
	})
	var cards []MediaCard
	call(t, c, "GET", path, nil, &cards)
	if len(cards) != 1 || cards[0].Episode != 5 || cards[0].ProgressSec != 90 || cards[0].TotalEpisodes != 12 {
		t.Fatalf("bookmark: %+v", cards)
	}
}

func TestLocalBookmarksSurviveHistoryClearAndRestart(t *testing.T) {
	data, cache := t.TempDir(), t.TempDir()
	start := func() *Core {
		c, err := Start(data, cache, Config{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.Stop)
		return c
	}
	c := start()
	c.env.hub.SetPaused(true)
	c.env.hub.SaveBookmark(hub.Item{Source: "radio", ID: "same", ContentKind: "radio", Live: true})
	const path = "/api/v1/hub/bookmarks"
	for _, card := range []MediaCard{
		{Source: ModeTVBox, ID: "same", Title: "电影", Episode: 2},
		{Source: ModeTVBox, ID: "channel", IsLive: true},
		{Source: ModeHongguo, ID: "same", Episode: 8},
		{Source: ModeBili, ID: "same", Ref: 55},
	} {
		if st := call(t, c, "PUT", path, card, nil); st != 200 {
			t.Fatalf("save bookmark: HTTP %d", st)
		}
	}
	call(t, c, "DELETE", "/api/v1/hub/history", nil, nil)
	c.Stop()
	c = start()
	var cards []MediaCard
	call(t, c, "GET", path, nil, &cards)
	if len(cards) != 5 || cards[0].Ref != 55 || cards[1].Episode != 8 || !cards[2].IsLive || cards[3].Episode != 2 || !cards[4].IsLive {
		t.Fatalf("restored cards: %+v", cards)
	}
	call(t, c, "DELETE", path+"?source=radio&id=same", nil, nil)
	if c.env.hub.IsBookmarked("radio", "same") || !c.env.hub.IsBookmarked(hub.Bili, "same") {
		t.Fatal("removal must use the same source and id as radio")
	}
}
