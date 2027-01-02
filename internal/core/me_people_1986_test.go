package core

import (
	"slices"
	"testing"

	"douyin/internal/dy"
	"douyin/internal/tiktok"
)

// 我的's 关注 puts those on air first, whatever page they are on, each with the
// room it opens; 粉丝 and 观看历史 are lists of their own (#1986).
func TestDouyinMyPeopleAndHistory(t *testing.T) {
	room := func(id, author string) dy.Video {
		return dy.Video{ID: "live:" + id, Author: author, AuthorID: "sec-" + author, AuthorUID: "9", Live: &dy.Live{RoomID: id, WebRID: id}}
	}
	api := &fakeDYAPI{
		selfUser: dy.User{ID: "sec-self", Name: "阿岚"},
		followingPages: map[string][][]dy.User{"sec-self": {
			{{ID: "sec-a", Name: "甲", Followers: 30}, {ID: "sec-b", Name: "乙", Followers: 20}, {ID: "sec-d", Name: "丁", OnAir: true}},
			{{ID: "sec-c", Name: "丙"}, {ID: "sec-e", Name: "戊"}},
		}},
		followerPages: map[string][][]dy.User{"sec-self": {{{ID: "sec-f", Name: "己"}, {ID: "sec-b", Name: "乙", FollowStatus: 2}}}},
		followLive:    []dy.Video{room("77", "c"), room("88", "b")},
		historyPages:  [][]dy.Video{makeDYVideos("seen-", 1, 2)},
	}
	m := newTestDYMode(t, api, true)
	read := func(channel, cursor string) (names []string, p FeedPage) {
		t.Helper()
		p, err := m.Feed(t.Context(), FeedQuery{Channel: channel, Cursor: cursor})
		if err != nil {
			t.Fatalf("%s: %v", channel, err)
		}
		for _, c := range p.Items {
			line := c.AuthorID + " " + c.Badge
			if id, ok := c.Extra["liveId"].(string); ok {
				line += " " + id
			}
			names = append(names, line)
		}
		return names, p
	}
	first, p1 := read("me:following", "")
	if want := []string{"sec-c 直播中 live:77", "sec-b 直播中 live:88", "sec-a ", "sec-d 直播中"}; !slices.Equal(first, want) {
		t.Errorf("关注 = %q, want %q", first, want)
	}
	if p1.Items[1].Title != "乙" || p1.Items[1].Extra["followers"] != 20 || p1.Items[0].Extra["followed"] != true {
		t.Errorf("on air, the accounts are %+v", p1.Items[:2])
	}
	if second, _ := read("me:following", p1.NextCursor); !slices.Equal(second, []string{"sec-e "}) {
		t.Errorf("关注 page 2 = %q", second)
	}
	if fans, p := read("me:followers", ""); !slices.Equal(fans, []string{"sec-f ", "sec-b 直播中 live:88"}) || p.Items[0].Extra["followed"] != false {
		t.Errorf("粉丝 = %q, %+v", fans, p.Items[0].Extra)
	}
	if _, p := read("me:history", ""); len(p.Items) != 2 || p.Items[0].ID != "seen-1" {
		t.Errorf("观看历史 = %+v", p.Items)
	}

	api.followLiveEr, api.followLive = dy.ErrNeedLogin, nil
	if got, _ := read("me:following", ""); len(got) != 3 {
		t.Errorf("without the rooms 关注 = %q", got)
	}
	if _, err := newTestDYMode(t, api, false).Feed(t.Context(), FeedQuery{Channel: "me:followers"}); err == nil || asError(err).Action != ActionLogin {
		t.Errorf("signed out, 粉丝 says %v", err)
	}
}

func TestTikTokMyPeople(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	client, err := tiktok.New()
	if err != nil {
		t.Fatal(err)
	}
	client.SetWeb(&selfPage{replies: map[string]string{
		"/api/user/list/": `{"userList":[{"user":{"id":"1","secUid":"MS5a","uniqueId":"bo","nickname":"Bo"},"stats":{"followerCount":7}}]}`,
	}})
	if err := client.SaveCookies([]dy.Cookie{{Name: "sessionid", Value: "s"}}); err != nil {
		t.Fatal(err)
	}
	m := &ttMode{e: startCore(t, Config{}).env, c: client, people: newCursorPages[dy.User]()}
	for _, tab := range []string{"following", "followers"} {
		p, err := m.myFeed(t.Context(), tab, "")
		if err != nil || len(p.Items) != 1 || p.Items[0].AuthorID != "MS5a" || p.Items[0].Subtitle != "@bo" || p.Items[0].Extra["followed"] != (tab == "following") {
			t.Errorf("%s = %+v, %v", tab, p.Items, err)
		}
	}
}
