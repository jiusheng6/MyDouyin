package app

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"douyin/internal/dy"
	livepkg "douyin/internal/live"
)

// #1945: a platform switched off leaves the filter, 热门, 直播大厅, 全网搜索, the
// subscriptions and 历史记录, and none of them asks for it; switched on again
// all of it is back.
func TestLivePlatformSwitches1945(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a := env.a
	room := func(p livepkg.Platform) livepkg.SearchRoom {
		return livepkg.SearchRoom{Platform: p, RoomID: "77", Title: "跨年直播", Anchor: livePlatformLabel(p) + "跨年", State: livepkg.StateLive, Online: 2263}
	}
	env.backend.searchResults = []livepkg.SearchRoom{room(livepkg.PlatformHuya), room(livepkg.PlatformSOOP), room(livepkg.PlatformTwitch)}
	env.backend.hotFn = func(livepkg.Platform) dy.Pager[livepkg.SearchRoom] { // one that leaves nothing out
		asked := false
		return func() ([]livepkg.SearchRoom, error) {
			if asked {
				return nil, nil
			}
			asked = true
			return []livepkg.SearchRoom{room(livepkg.PlatformHuya), room(livepkg.PlatformSOOP)}, nil
		}
	}
	a.switchMode(modeLive)
	env.settle()
	l := a.ml
	for _, p := range []livepkg.Platform{livepkg.PlatformHuya, livepkg.PlatformSOOP} {
		if _, _, err := l.follows.Add(livepkg.Channel{Platform: p, RoomID: "5", Name: livePlatformLabel(p) + "订阅"}); err != nil {
			t.Fatal(err)
		}
		a.liveOpenRoomInSlot(0, p, "6", "看过的", livePlatformLabel(p)+"看过", "", "")
		env.settle()
	}
	a.liveCloseCell(0)
	env.settle()
	click := func(label string) {
		t.Helper()
		if err := env.tt.Click(label); err != nil {
			t.Fatalf("%s: %v in %q", label, err, env.tt.Texts())
		}
		env.settle()
	}
	shows := func(text string, want bool) {
		t.Helper()
		if env.tt.HasText(text) != want {
			t.Fatalf("%q shown: %v, want %v, in %q", text, !want, want, env.tt.Texts())
		}
	}
	shows("SOOP订阅", true)
	saveLiveShot(t, env.tt, "1945-all-on")

	click("平台开关")
	shows("直播平台", true)
	click("显示 SOOP")
	click("显示 Twitch")
	env.advance(time.Second) // the switches slide over
	saveLiveShot(t, env.tt, "1945-switches")
	click("平台开关")
	for _, chip := range []string{"SOOP", "Twitch", "SOOP订阅"} {
		shows(chip, false)
	}
	shows("虎牙订阅", true)
	shows("开播 0/1", true)
	if got := a.current().HiddenDocks["live"]; !slices.Equal(got, []string{"pf:soop", "pf:twitch"}) {
		t.Fatalf("saved %v", got)
	}

	off := []livepkg.Platform{livepkg.PlatformTwitch, livepkg.PlatformSOOP}
	last := func(skips [][]livepkg.Platform) []livepkg.Platform {
		t.Helper()
		if len(skips) == 0 {
			t.Fatal("nothing was asked for")
		}
		return skips[len(skips)-1]
	}
	click("热门直播")
	shows("虎牙跨年", true)
	shows("SOOP跨年", false)
	if got := last(env.backend.hotSkips); !slices.Equal(got, off) {
		t.Fatalf("热门 left out %v, want %v", got, off)
	}
	saveLiveShot(t, env.tt, "1945-hot")
	click("历史记录")
	shows("虎牙主播6", true)
	shows("SOOP主播6", false)

	l.rawInput = "跨年"
	a.liveSubmitInput()
	env.settle()
	shows("虎牙跨年", true)
	shows("SOOP跨年", false)
	shows("Twitch跨年", false)
	if got := last(env.backend.searchSkips); !slices.Equal(got, off) {
		t.Fatalf("the search left out %v, want %v", got, off)
	}
	saveLiveShot(t, env.tt, "1945-search")

	// On again with the results showing, the search is made again.
	a.liveSwitchPlatform(livepkg.PlatformSOOP, true)
	env.settle()
	shows("SOOP跨年", true)

	for _, p := range liveFilterPlatforms {
		a.liveSwitchPlatform(p, false)
	}
	env.settle()
	shows("直播平台已全部关闭", true)
	saveLiveShot(t, env.tt, "1945-all-off")
	click("开启全部平台")
	shows("虎牙跨年", true)
	shows("直播平台已全部关闭", false)
	if got := a.current().HiddenDocks["live"]; got != nil {
		t.Fatalf("saved %v", got)
	}
}

// #1945: switching off the platform the filter and 直播大厅 are at moves both off
// it, and a list with only subscriptions put away says so.
func TestLivePlatformOffWhileChosen1945(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a := env.a
	env.backend.hotFn = func(p livepkg.Platform) dy.Pager[livepkg.SearchRoom] {
		n := 0
		return func() ([]livepkg.SearchRoom, error) {
			if n++; n > 1 {
				return nil, nil
			}
			return []livepkg.SearchRoom{{Platform: p, RoomID: "1", Title: fmt.Sprintf("大厅%s", p), Anchor: "主播", State: livepkg.StateLive}}, nil
		}
	}
	a.switchMode(modeLive)
	env.settle()
	l := a.ml
	if _, _, err := l.follows.Add(livepkg.Channel{Platform: livepkg.PlatformKick, RoomID: "5", Name: "Kick订阅"}); err != nil {
		t.Fatal(err)
	}
	a.liveFilterPlatform(livepkg.PlatformKick)
	a.liveToggleHall()
	env.settle()
	if !env.tt.HasText("大厅kick") {
		t.Fatalf("no hall: %q", env.tt.Texts())
	}
	a.liveSwitchPlatform(livepkg.PlatformKick, false)
	env.settle()
	if l.platformFilter != "" || l.hall.rooms.platform != livepkg.PlatformHuya || !env.tt.HasText("大厅huya") || env.tt.HasText("大厅kick") {
		t.Fatalf("filter %q, hall %q: %q", l.platformFilter, l.hall.rooms.platform, env.tt.Texts())
	}
	if !env.tt.HasText("订阅的主播都在已关闭的平台") {
		t.Fatalf("no word of the subscription put away: %q", env.tt.Texts())
	}
	saveLiveShot(t, env.tt, "1945-follows-away")

	// A link to it still opens, and is told why its subscription does not show.
	l.rawInput = "https://kick.com/somebody"
	a.liveSubmitInput()
	env.settle()
	if c := l.cells[0]; c.platform != livepkg.PlatformKick || c.roomID != "somebody" {
		t.Fatalf("a link opened %s %s", c.platform, c.roomID)
	}
}
