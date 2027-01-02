package core

import (
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	"douyin/internal/hg"
)

// 红果's 我的 has the account and lists of its own, which the filters of the
// 追剧 tab leave alone (#1987).
func TestHongguoMyPage(t *testing.T) {
	acct := &fakeHGSyncAccount{
		cloudFavs:    []hg.CloudFavorite{{Series: hg.Series{ID: "fav", Title: "收藏的剧", EpisodeCount: 80}}, {Series: hg.Series{ID: "new", Title: "有更新的剧", EpisodeCount: 45}}},
		resvUpcoming: []hg.CloudReservation{{ItemID: "5", Series: hg.Series{ID: "reservation:5", Title: "未上线的剧"}, PublishText: "1月8日上线"}},
	}
	acct.signedIn.Store(true)
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return &fakeHG{}, nil })
	swap(t, &newHGAccount, func(hg.Service, string) hgAccount { return acct })
	c := startCore(t, Config{})
	adapter, err := c.mode(ModeHongguo)
	if err != nil {
		t.Fatal(err)
	}
	h := adapter.(*hongguoMode)
	for _, s := range []struct {
		id string
		ep int
	}{{"half", 3}, {"done", 10}} {
		series := hg.Series{ID: s.id, Title: s.id, EpisodeCount: 10}
		if err := h.hist.RecordProgress(series, hg.Episode{ID: s.id + "-e", Index: s.ep, Duration: time.Minute}, time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.hist.FinishEpisode("done", hg.Episode{ID: "done-e", Index: 10, Duration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	h.updates = map[string]hgUpdate{"new": {Seen: 40, Latest: 45}}
	h.mu.Unlock()

	var me MyProfile
	if code := call(t, c, "GET", "/api/v1/modes/hongguo/me", nil, &me); code != http.StatusOK || me.Name != "同步测试号" {
		t.Fatalf("me = %d %+v", code, me)
	}
	if code := call(t, c, "GET", "/api/v1/modes/hongguo/privacy", nil, nil); code == http.StatusOK {
		t.Error("红果 offers privacy settings it does not have")
	}
	for _, tc := range []struct {
		list, filter string
		want         []string
	}{
		{"history", "", []string{"done", "half"}},
		{"history", "status=done", []string{"done"}},
		{"history", "status=unfinished", []string{"half"}},
		{"favorites", "", []string{"fav", "new"}},
		{"updates", "", []string{"new"}},
		{"reservations", "", []string{"reservation:5"}},
		{"producers", "", nil},
	} {
		var page FeedPage
		path := "/api/v1/modes/hongguo/feed?channel=me:" + tc.list + "&filter=" + url.QueryEscape(tc.filter)
		if code := call(t, c, "GET", path, nil, &page); code != http.StatusOK {
			t.Fatalf("%s: HTTP %d", tc.list, code)
		}
		var ids []string
		for _, it := range page.Items {
			ids = append(ids, it.ID)
		}
		if tc.list == "history" {
			slices.Sort(ids) // both were recorded in the same instant
		}
		if !slices.Equal(ids, tc.want) || len(page.Filters) != 0 {
			t.Errorf("%s %s = %v with %d filters, want %v", tc.list, tc.filter, ids, len(page.Filters), tc.want)
		}
	}

	acct.signedIn.Store(false)
	var page FeedPage
	if code := call(t, c, "GET", "/api/v1/modes/hongguo/feed?channel=me:history", nil, &page); code != http.StatusOK || len(page.Items) != 2 {
		t.Errorf("signed out, this device's history = %d, %d items", code, len(page.Items))
	}
	if code := call(t, c, "GET", "/api/v1/modes/hongguo/feed?channel=me:reservations", nil, nil); code == http.StatusOK {
		t.Error("signed out, 预约 asks for no login")
	}
}
