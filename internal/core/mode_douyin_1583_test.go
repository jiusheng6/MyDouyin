package core

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"douyin/internal/dy"
)

type portraitFeedAPI struct {
	fakeDYAPI
	appErr error
}

func (f *portraitFeedAPI) AppRecommend() dy.Pager[dy.Video] { return slicePager(f.appPages, f.appErr) }

// #1583: 推荐 asked for with 仅竖屏 is read from the App's feed, mostly
// portrait, and from the web's once the App's gives nothing.
func TestDouyinPortraitRecommendReadsTheAppFeed(t *testing.T) {
	c := startCore(t, Config{})
	a, err := c.modeLocked(ModeDouyin)
	if err != nil {
		t.Fatal(err)
	}
	api := &portraitFeedAPI{fakeDYAPI: fakeDYAPI{
		recommend: []dy.Video{{ID: "web1"}},
		appPages:  [][]dy.Video{{{ID: "app1"}}},
	}}
	a.(*dyMode).testAPI = api
	check := func(filter, cursor, want string) string {
		t.Helper()
		var got FeedPage
		q := url.Values{"channel": {"recommend"}, "cursor": {cursor}, "filter": {filter}}
		code := call(t, c, "GET", "/api/v1/modes/douyin/feed?"+q.Encode(), nil, &got)
		var ids []string
		for _, card := range got.Items {
			ids = append(ids, card.ID)
		}
		if code != http.StatusOK || !slices.Equal(ids, []string{want}) {
			t.Fatalf("filter %q: HTTP %d, %v; want %s", filter, code, ids, want)
		}
		return got.NextCursor
	}
	next := check("orient=portrait", "", "app1")
	check("orient=portrait", next, "web1") // the App's ended
	api.recommend = []dy.Video{{ID: "web2"}}
	check("", "", "web2")
	api.recommend, api.appErr = []dy.Video{{ID: "web3"}}, errors.New("held back")
	check("orient=portrait", "", "web3")
}
