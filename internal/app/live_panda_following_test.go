package app

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	livepkg "douyin/internal/live"
)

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
	l.groupFilter, l.onlyLive = "Other group", true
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
	click("订阅主播")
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
	if l.groupFilter != "Other group" || !l.onlyLive {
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
	l.groupFilter, l.onlyLive = "Other group", true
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
