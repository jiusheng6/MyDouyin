package app

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	livepkg "douyin/internal/live"
)

func TestPandaBookmarkFromOfflineSearch(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a, b := env.a, env.backend
	a.switchMode(modeLive)
	env.settle()
	off := livepkg.SearchRoom{Platform: livepkg.PlatformPandaLive, RoomID: "off123", Anchor: "Offline", State: livepkg.StateOffline}
	var on atomic.Bool
	var writes atomic.Int32
	b.pandaNick = "test"
	b.searchResults = []livepkg.SearchRoom{off}
	b.pandaFollows = func(context.Context, int) ([]livepkg.SearchRoom, bool, error) {
		if on.Load() {
			return []livepkg.SearchRoom{off}, false, nil
		}
		return nil, false, nil
	}
	b.pandaBookmark = func(_ context.Context, id, action string) (bool, error) {
		if id != off.RoomID || (action != "panda_bookmark_add" && action != "panda_bookmark_remove") {
			t.Errorf("wrong bookmark: %s %s", id, action)
		}
		writes.Add(1)
		on.Store(action == "panda_bookmark_add")
		return on.Load(), nil
	}
	a.liveLoadDiscover(off.RoomID, 1)
	env.settle()
	shot(t, env.tt, "live-panda-bookmark-search.png")
	click := func(label string) {
		t.Helper()
		if err := env.tt.Click(label); err != nil {
			t.Fatal(err)
		}
		env.settle()
	}
	click("管理关注与订阅")
	if writes.Load() != 0 || len(a.ml.follows.List()) != 0 || env.lastPlayer() != nil {
		t.Fatal("opening the save menu changed a follow or started playback")
	}
	shot(t, env.tt, "panda-menu-empty.png")
	click("关注到 PandaLive 官网")
	if !on.Load() || !a.ml.bookmarks.ids[off.RoomID] || len(a.ml.follows.List()) != 0 || env.lastPlayer() != nil {
		t.Fatal("website follow should not subscribe locally or start playback")
	}
	click("管理关注与订阅")
	shot(t, env.tt, "panda-menu-followed.png")
	click("加入本地订阅")
	click("我的关注")
	if !a.ml.pandaFollowing || len(a.ml.discoverResults) != 1 {
		t.Fatal("missing website follow")
	}
	click("管理关注与订阅")
	shot(t, env.tt, "panda-menu-both.png")
	click("取消 PandaLive 官网关注")
	if writes.Load() != 1 {
		t.Fatal("unfollowed before confirmation")
	}
	click("再次点击取消官网关注")
	if writes.Load() != 2 || on.Load() || len(a.ml.discoverResults) != 0 || len(a.ml.follows.List()) != 1 {
		t.Fatal("should remove only the website bookmark")
	}
	click("本地订阅")
	click("管理关注与订阅")
	click("移除本地订阅")
	if len(a.ml.follows.List()) != 1 {
		t.Fatal("removed local subscription without confirmation")
	}
	a.liveEscape()
	env.settle()
	click("管理关注与订阅")
	click("移除本地订阅")
	click("再次点击移除本地订阅")
	if len(a.ml.follows.List()) != 0 || writes.Load() != 2 || env.lastPlayer() != nil {
		t.Fatal("removing locally must not write to PandaLive or start playback")
	}
}

func TestPandaBookmarkIgnoresLateReplyAfterAccountSwitch(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a, b := env.a, env.backend
	a.switchMode(modeLive)
	env.settle()
	b.pandaNick = "first"
	started, release := make(chan struct{}), make(chan struct{})
	b.pandaBookmark = func(ctx context.Context, id, action string) (bool, error) {
		close(started)
		<-release
		if ctx.Err() == nil {
			t.Error("old operation was not canceled")
		}
		return true, nil
	}
	a.liveSetPandaBookmark(a.ml, "off123", true)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("bookmark never started")
	}
	b.pandaNick = "second"
	a.liveRefreshPandaRooms()
	close(release)
	env.settle()
	if a.ml.bookmarks.pending != "" || a.ml.bookmarks.ids["off123"] {
		t.Fatal("old account bookmark leaked into the next session")
	}
}

func TestMyLivePandaLiveFollowing(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a, b := env.a, env.backend
	const p = livepkg.PlatformPandaLive
	var pages []int
	b.pandaFollows = func(_ context.Context, page int) ([]livepkg.SearchRoom, bool, error) {
		pages = append(pages, page)
		if page == 1 {
			return []livepkg.SearchRoom{
				{Platform: p, RoomID: "stage01", Anchor: "Live Stage", IsAdult: true, State: livepkg.StateLive},
				{Platform: p, RoomID: "stage02", Anchor: "Next Week", State: livepkg.StateOffline},
			}, true, nil
		}
		if len(pages) == 2 {
			return nil, false, errors.New("temporary upstream failure")
		}
		return []livepkg.SearchRoom{{Platform: p, RoomID: "stage03", Anchor: "Encore", State: livepkg.StateLive}}, false, nil
	}
	env.tt.SetSize(minWinW, minWinH)
	a.switchMode(modeLive)
	// Sign in after initial polling so only gallery requests are recorded.
	b.pandaNick = "Test Panda"
	l := a.ml
	if err := l.follows.AddGroup("Other group"); err != nil {
		t.Fatal(err)
	}
	l.foldGroup("Other group", true)
	l.onlyLive = true
	a.liveFilterPlatform(p)
	env.settle()
	click := func(label string) {
		t.Helper()
		if err := env.tt.Click(label); err != nil {
			t.Fatal(err)
		}
		env.settle()
	}
	click("我的关注")
	if !l.pandaFollowing || !l.discoverHasMore || len(l.discoverResults) != 2 || len(l.follows.List()) != 0 {
		t.Fatalf("site follows should be a separate list: %+v", l.discoverResults)
	}
	for _, label := range []string{"直播中", "未开播", "19+", "Next Week", "Live Stage"} {
		if !env.tt.HasText(label) {
			t.Fatalf("missing %q in site follows", label)
		}
	}
	defer setUILang(langChinese)
	for _, lang := range []string{langEnglish, langChinese} {
		setUILang(lang)
		env.settle()
		shot(t, env.tt, "live-panda-follows-"+lang+".png")
		var right float32
		refresh, found := env.tt.Find(tl("刷新列表"))
		brand, hasBrand := env.tt.Find(tl("切换模式"))
		if !found || !hasBrand || refresh.X < brand.X+brand.W || refresh.Y >= brand.Y+brand.H {
			t.Fatalf("%s refresh not beside brand: %v, %v", lang, refresh, brand)
		}
		for _, label := range []string{"官网关注", "本地订阅", "上一页", "下一页"} {
			r, ok := env.tt.Find(tl(label))
			if !ok || r.X < right || r.X+r.W > 288 {
				t.Fatalf("%s missing or clipped control %q at %v", lang, label, r)
			}
			right = r.X + r.W
		}
	}
	click("下一页")
	if l.discoverErr == "" || !env.tt.HasText("官网关注加载失败，请重试") || env.tt.HasText("没有匹配的订阅直播间") {
		t.Fatal("a temporary failure should offer a retry")
	}
	click("重试")
	click("刷新列表")
	if !slices.Equal(pages, []int{1, 2, 2, 2}) || !env.tt.HasText("Encore") || l.discoverHasMore {
		t.Fatalf("lost page after retry or refresh: %v", pages)
	}
	click("上一页")
	click("管理关注与订阅")
	click("加入本地订阅")
	click("本地订阅")
	if l.discoverOpen || l.pandaFollowing || len(l.discoverResults) != 0 || len(l.follows.List()) != 1 {
		t.Fatal("only the explicitly added room should be stored locally")
	}
	if local := l.pandaLocalRooms(); len(local) != 1 || local[0].RoomID != "stage01" || !local[0].IsAdult {
		t.Fatalf("unexpected local subscriptions: %+v", local)
	}
	click("官网关注")
	if !l.pandaFollowing || len(l.discoverResults) != 2 || len(l.follows.List()) != 1 {
		t.Fatal("switching sources should not change either membership")
	}
	click("推荐")
	if l.pandaFollowing || len(l.discoverResults) != 0 || len(pages) != 6 {
		t.Fatal("recommendations still reference account follows")
	}
	click("虎牙")
	if !slices.Contains(l.follows.CollapsedGroups(), "Other group") || !l.onlyLive {
		t.Fatal("PandaLive overwrote filters of other platforms")
	}
}

func TestMyLivePandaLiveFollowingGuestAndRestore(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a, b := env.a, env.backend
	const p = livepkg.PlatformPandaLive
	b.pandaFollows = func(_ context.Context, _ int) ([]livepkg.SearchRoom, bool, error) {
		if b.PandaLiveAccount() == "" {
			t.Error("requested site follows anonymously")
		}
		return []livepkg.SearchRoom{{Platform: p, RoomID: "website", Anchor: "Site", State: livepkg.StateOffline}}, false, nil
	}
	a.switchMode(modeLive)
	a.liveFilterPlatform(p)
	env.settle()
	l := a.ml
	if err := l.follows.AddGroup("Other group"); err != nil {
		t.Fatal(err)
	}
	l.foldGroup("Other group", true)
	l.onlyLive = true
	a.liveSubscribeSearchRoom(livepkg.SearchRoom{Platform: p, RoomID: "local", Anchor: "Local", State: livepkg.StateOffline})
	if err := env.tt.Click("我的关注"); err != nil {
		t.Fatal(err)
	}
	env.settle()
	if l.discoverOpen || !env.tt.HasText("Local") || !env.tt.HasText("登录 PandaLive 后可查看官网关注") || env.tt.HasText("仅看开播") {
		t.Fatal("guest should see local offline subscriptions and a sign-in hint without unrelated filters")
	}
	if err := env.tt.Click("官网关注"); err != nil {
		t.Fatal(err)
	}
	env.settle()
	if !l.auth.open || l.auth.platform != p || l.discoverOpen {
		t.Fatal("the site tab should offer sign-in without dropping local subscriptions")
	}
	a.liveCloseAuthDialog()
	l.pandaLogin.restoring = true
	env.settle()
	if !env.tt.HasText("正在恢复 PandaLive 登录…") {
		t.Fatal("missing restore state")
	}
	l.pandaLogin.restoring = false
	b.pandaNick, b.pandaUnverified = "Test Panda", true
	a.liveRefreshPandaRooms()
	env.settle()
	if !l.pandaFollowing || !env.tt.HasText("Site") || l.pandaAdultOnly {
		t.Fatal("sign-in did not open site follows for an unverified account")
	}
	b.SignOutPandaLive()
	env.settle()
	if l.discoverOpen || l.pandaFollowing || len(l.discoverResults) != 0 || len(l.pandaLocalRooms()) != 1 || env.tt.HasText("Site") {
		t.Fatal("expired account retained site follows or lost local subscriptions")
	}
}

func TestMyLivePandaLiveFollowingDiscardsStaleResults(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a, b := env.a, env.backend
	const p = livepkg.PlatformPandaLive
	started, cancelled := make(chan struct{}), make(chan struct{})
	b.pandaFollows = func(ctx context.Context, _ int) ([]livepkg.SearchRoom, bool, error) {
		close(started)
		<-ctx.Done()
		close(cancelled)
		return []livepkg.SearchRoom{{Platform: p, RoomID: "old", Anchor: "First account"}}, true, nil
	}
	a.switchMode(modeLive)
	// The blocking request belongs to the gallery, not the initial account poll.
	b.pandaNick = "First"
	l := a.ml
	a.liveFilterPlatform(p)
	env.settle()
	a.liveOpenPandaFollows(l)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("first request did not start")
	}
	b.mu.Lock()
	b.pandaNick = "Second"
	b.pandaFollows = func(_ context.Context, _ int) ([]livepkg.SearchRoom, bool, error) {
		return []livepkg.SearchRoom{{Platform: p, RoomID: "new", Anchor: "Second account"}}, false, nil
	}
	b.mu.Unlock()
	a.liveRefreshPandaRooms()
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("account change did not cancel pending request")
	}
	env.settle()
	if len(l.discoverResults) != 1 || l.discoverResults[0].RoomID != "new" || l.discoverHasMore || env.tt.HasText("First account") {
		t.Fatal("a previous account replaced the new results")
	}
}

// PandaLive has its own tabs in place of 订阅, 热门 and 历史: 本地订阅 lists the
// subscriptions whichever of those was open before, and leaves it open.
func TestMyLivePandaLocalFollowsOverOtherLists(t *testing.T) {
	const p = livepkg.PlatformPandaLive
	env := newMyLiveTestEnv(t)
	a := env.a
	env.backend.pandaNick = "Viewer"
	a.switchMode(modeLive)
	a.liveSubscribeSearchRoom(livepkg.SearchRoom{Platform: p, RoomID: "local", Anchor: "Local", State: livepkg.StateOffline})
	a.liveOpenRoomInSlot(0, livepkg.PlatformHuya, "1", "", "", "", "")
	env.settle()
	click := func(label string) {
		t.Helper()
		if err := env.tt.Click(label); err != nil {
			t.Fatalf("%s: %v in %q", label, err, env.tt.Texts())
		}
		env.settle()
	}
	for _, list := range []struct {
		tab   string
		shelf int
	}{{"历史记录", liveDockHistory}, {"热门直播", liveDockHot}} {
		click(list.tab)
		click("PandaLive")
		click("我的关注")
		click("本地订阅")
		if !env.tt.HasText("Local") || env.tt.HasText("还没有观看记录") {
			t.Fatalf("本地订阅 after %s lists %q", list.tab, env.tt.Texts())
		}
		if name, _, _ := a.livePageRefresh(); name != "刷新开播状态" {
			t.Fatalf("本地订阅 after %s offers %s", list.tab, name)
		}
		click("全平台")
		if a.ml.shelf != list.shelf {
			t.Fatalf("%s is no longer open", list.tab)
		}
	}
}
