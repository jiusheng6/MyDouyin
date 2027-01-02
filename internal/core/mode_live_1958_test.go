package core

import (
	"net/http"
	"net/url"
	"testing"

	"douyin/internal/bili"
)

// A followed room that is off the air says on its card that it is followed, in
// 关注, in the platform's own list and in search, so a client can unfollow it
// without playing it (#1958).
func TestLiveCardsSayWhichRoomsAreFollowed(t *testing.T) {
	off := bili.LiveRoom{RoomID: 21678026, UID: 9, Title: "舰长有日历啦", UName: "兔牙Sinar酱", LiveStatus: 0}
	on := bili.LiveRoom{RoomID: 888, UID: 8, Title: "兔牙粉丝台", UName: "别的主播", LiveStatus: 1}
	fb := &fakeLiveBili{
		recRooms: []bili.LiveRoom{off, on}, searchRooms: []bili.LiveRoom{off, on},
		roomInfos:  map[int64]bili.LiveRoom{21678026: off},
		batchInfos: map[int64]bili.LiveRoomBaseInfo{21678026: {RoomID: 21678026, UID: 9, Title: off.Title, UName: off.UName}},
	}
	swap(t, &newBiliService, func(bili.Config) tvBiliService { return fb })
	c := startCore(t, Config{})
	interact := func(on bool) {
		t.Helper()
		var act PlayActions
		if code := call(t, c, "POST", "/api/v1/play/interact", Interaction{Source: ModeLive, ID: "bilibili:21678026", Action: "follow", On: on}, &act); code != http.StatusOK || act.Followed != on {
			t.Fatalf("follow %v: HTTP %d %+v", on, code, act)
		}
	}
	followed := func(path string) map[string]bool {
		t.Helper()
		var page FeedPage
		if code := call(t, c, "GET", path, nil, &page); code != http.StatusOK {
			t.Fatalf("%s: HTTP %d", path, code)
		}
		got := map[string]bool{}
		for _, card := range page.Items {
			got[card.ID], _ = card.Extra["followed"].(bool)
		}
		return got
	}
	const all, directory = "/api/v1/modes/live/feed?channel=live&filter=follow%3Dall", "/api/v1/modes/live/feed?channel=rec_bili"

	interact(true)
	if got := followed(all); len(got) != 1 || !got["bilibili:21678026"] {
		t.Errorf("全部关注 = %v", got)
	}
	if got := followed(directory); !got["bilibili:21678026"] || got["bilibili:888"] {
		t.Errorf("B站 = %v", got)
	}
	var found searchPage
	if code := call(t, c, "GET", "/api/v1/search?mode=live&q="+url.QueryEscape("兔牙"), nil, &found); code != http.StatusOK || len(found.Sections) != 1 {
		t.Fatalf("search: HTTP %d %+v", code, found)
	}
	for _, card := range found.Sections[0].Items {
		if got, _ := card.Extra["followed"].(bool); got != (card.ID == "bilibili:21678026") {
			t.Errorf("search: %s followed = %v", card.ID, got)
		}
	}

	interact(false)
	if got := followed(all); len(got) != 0 {
		t.Errorf("全部关注 after unfollowing = %v", got)
	}
	if got := followed(directory); got["bilibili:21678026"] {
		t.Errorf("B站 after unfollowing = %v", got)
	}
}
