package core

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"douyin/internal/hg"
)

type followAccount struct {
	*fakeHGSyncAccount
	removed []string
}

func (a *followAccount) SetCloudFavorite(_ context.Context, id string, on bool) ([]hg.CloudFavorite, error) {
	if !on {
		a.removed = append(a.removed, id)
		a.cloudFavs = slices.DeleteFunc(a.cloudFavs, func(f hg.CloudFavorite) bool { return f.Series.ID == id })
	}
	return a.cloudFavs, nil
}

func TestHongguoFollowCloudSeason(t *testing.T) {
	first := hg.Series{ID: "7300001", AlbumID: "a", Title: "长夜"}
	second := hg.Series{ID: "7300002", AlbumID: "a", Title: "黎明", EpisodeCount: 5}
	svc := &fakeHGMultiSeasonService{
		cdn:        fakeCDN(t).URL,
		seriesByID: map[string]hg.Series{second.ID: second},
		episodesByID: map[string][]hg.Episode{second.ID: {
			{Index: 1}, {Index: 2}, {Index: 3}, {Index: 4}, {Index: 5, ID: "five", Duration: time.Minute},
		}},
	}
	acct := &followAccount{fakeHGSyncAccount: &fakeHGSyncAccount{
		cloudFavs:    []hg.CloudFavorite{{Series: first}},
		cloudHistory: []hg.CloudProgress{{Series: second, EpisodeID: "five", EpisodeIndex: 5, Position: 17 * time.Second, UpdatedAt: time.Now()}},
	}}
	acct.signedIn.Store(true)
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return svc, nil })
	swap(t, &newHGAccount, func(hg.Service, string) hgAccount { return acct })
	c := startCore(t, Config{})
	var page FeedPage
	if code := call(t, c, "GET", "/api/v1/modes/hongguo/feed?channel=track", nil, &page); code != http.StatusOK {
		t.Fatal(code)
	}
	if len(page.Items) != 1 || page.Items[0].ID != second.ID || page.Items[0].Episode != 5 || page.Items[0].ProgressSec != 17 {
		t.Fatalf("favorites = %+v", page.Items)
	}
	adapter, err := c.mode(ModeHongguo)
	if err != nil {
		t.Fatal(err)
	}
	h := adapter.(*hongguoMode)
	if !h.isFavorited(second.ID) {
		t.Fatal("resumed season should show as collected")
	}
	if _, err := h.hist.ToggleFavorite(second); err != nil {
		t.Fatal(err)
	}
	cards, _, err := h.trackFavorites(t.Context(), true, "")
	if err != nil || len(cards) != 1 || cards[0].ID != second.ID || cards[0].Episode != 5 {
		t.Fatalf("duplicate favorites = %+v, %v", cards, err)
	}
	card := page.Items[0]
	sess, _ := playAndFetch(t, c, PlayRequest{Source: ModeHongguo, ID: card.ID, EpisodeIndex: card.Episode - 1})
	if sess.ResumePositionSec != 17 || !sess.Actions.Collected {
		t.Fatalf("resume = %d collected = %v", sess.ResumePositionSec, sess.Actions.Collected)
	}
	if _, err := h.hist.ToggleFavorite(second); err != nil {
		t.Fatal(err)
	}
	actions, err := h.Interact(t.Context(), Interaction{Action: "collect", ID: second.ID, On: false})
	if !slices.Equal(acct.removed, []string{first.ID}) {
		t.Fatalf("account removals = %v", acct.removed)
	}
	if err != nil || actions.Collected || len(h.hist.Favorites()) != 0 || len(h.hist.Recent()) != 1 {
		t.Fatalf("unfollow = %+v, %v", actions, err)
	}
}
