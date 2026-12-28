package app

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"douyin/internal/dy"
	"douyin/internal/hub"
	"douyin/internal/plugin"
	"douyin/internal/tvbox"
)

type fakeRadioPlugin1195 struct {
	plugin.BaseInstance
	stations map[string]plugin.CatalogCard
}

func (f *fakeRadioPlugin1195) HomeFeed(context.Context, string) (plugin.HomeFeed, error) {
	items := make([]plugin.CatalogCard, 0, len(f.stations))
	for _, c := range f.stations {
		items = append(items, c)
	}
	return plugin.HomeFeed{
		Sections: []plugin.FeedSection{{ID: "hot", Title: "热门电台", Cards: items}},
	}, nil
}

func (f *fakeRadioPlugin1195) Detail(_ context.Context, id string) (plugin.WorkDetail, error) {
	c, ok := f.stations[id]
	if !ok {
		c = plugin.CatalogCard{ID: id, Title: id, ContentKind: "radio", Remarks: "FM"}
	}
	return plugin.WorkDetail{
		Card:                c,
		EpisodeProgressText: "正在直播",
	}, nil
}

func (f *fakeRadioPlugin1195) AllEpisodes(_ context.Context, id string) ([]plugin.EpisodeItem, error) {
	return []plugin.EpisodeItem{{ID: id + "-live", Number: 1, Title: "直播流", Token: "tok-" + id}}, nil
}

func (f *fakeRadioPlugin1195) Episodes(ctx context.Context, id string, offset, limit int) (plugin.EpisodePage, error) {
	all, err := f.AllEpisodes(ctx, id)
	return plugin.EpisodePage{Episodes: all, Offset: offset, Limit: limit, TotalCount: len(all)}, err
}

func (f *fakeRadioPlugin1195) ResolvePlayable(_ context.Context, token, _ string) (plugin.ResolvedStream, error) {
	return plugin.ResolvedStream{
		EpisodeToken: token,
		StreamURL:    "https://radio.example/" + token + ".m3u8",
		URLKind:      "audio_live",
		DisplayName:  "高清音频",
		Label:        "主线路",
		Lines: []plugin.LineOption{
			{ID: "main", Label: "主线路", URL: "https://radio.example/" + token + ".m3u8", URLKind: "audio_live"},
		},
	}, nil
}

func registerFakeRadioPlugin1195(t *testing.T, env *pluginTestEnv, stations map[string]plugin.CatalogCard) *fakeRadioPlugin1195 {
	t.Helper()
	b, ok := plugin.BuiltinBundle("radio")
	if !ok {
		t.Fatal("missing builtin radio plugin bundle")
	}
	var m plugin.Manifest
	if err := json.Unmarshal(b.ManifestJSON, &m); err != nil {
		t.Fatal(err)
	}
	fake := &fakeRadioPlugin1195{stations: stations}
	env.a.ensurePluginRegistry().RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)
	return fake
}

func TestLocalBookmarks1195RadioStationBookmarkAndReopenWithoutLogin(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	station := plugin.CatalogCard{
		ID:          "bbc-ws",
		Title:       "BBC World Service",
		ContentKind: "radio",
		Remarks:     "英国 · 新闻",
		Area:        "UK",
	}
	registerFakeRadioPlugin1195(t, env, map[string]plugin.CatalogCard{station.ID: station})

	env.a.switchMode(pluginMode("radio"))
	p := env.a.activePlugin()
	env.wait(t, "radio home", func() bool { return env.tt.HasText("BBC World Service") })

	env.a.pluginOpenCardFor(p, station)
	env.wait(t, "radio stream playing", func() bool {
		return p.player != nil && p.player.pl.vp != nil && env.tt.HasText("本地收藏")
	})

	// Click 1-click bookmark button in radio player header without any login.
	if err := env.tt.Click("加入本地收藏"); err != nil {
		t.Fatalf("click 加入本地收藏: %v", err)
	}
	env.tt.Frame()
	if !env.a.hub.IsBookmarked(hub.Source("radio"), "bbc-ws") {
		t.Fatal("expected BBC World Service to be locally bookmarked")
	}
	if !env.tt.HasText("已本地收藏") {
		t.Fatalf("expected 已本地收藏 button state; texts=%q", env.tt.Texts())
	}
	bms := env.a.hub.Bookmarks()
	if len(bms) != 1 || !bms[0].Live || bms[0].ContentKind != "radio" || bms[0].Title != "BBC World Service" {
		t.Fatalf("saved radio bookmark = %+v", bms)
	}

	// Switch to Douyin mode and reopen the bookmarked station via dock 本地收藏.
	env.a.switchMainMode(modeDouyin)
	env.tt.Frame()
	if err := env.tt.Click("本地收藏"); err != nil {
		t.Fatalf("click dock 本地收藏: %v", err)
	}
	env.tt.Frame()
	if !env.a.hubUI.open || env.a.hubUI.mode != hubPanelBookmarks {
		t.Fatalf("hubUI = open:%v mode:%v, want bookmarks", env.a.hubUI.open, env.a.hubUI.mode)
	}
	if !env.tt.HasText("BBC World Service") {
		t.Fatalf("bookmarks panel missing radio station: %q", env.tt.Texts())
	}

	if err := env.tt.Click("BBC World Service"); err != nil {
		t.Fatalf("click bookmarked station: %v", err)
	}
	env.wait(t, "radio station reopened from bookmarks", func() bool {
		return !env.a.hubUI.open && env.a.mode == pluginMode("radio") &&
			env.a.activePlugin() != nil && env.a.activePlugin().player != nil &&
			env.a.activePlugin().player.card.ID == "bbc-ws" &&
			env.a.activePlugin().player.pl.vp != nil
	})
}

func TestLocalBookmarks1195XHSNoteSignedOutBookmarkAndReopen(t *testing.T) {
	t.Parallel()
	fake := &fakeBoardNotePlugin{}
	fake.signedIn = false
	env, p := setupXHSBoardTest(t, fake)

	if p.authInfo.SignedIn {
		t.Fatal("expected XHS plugin to be signed out")
	}
	if err := env.tt.Click("加入本地收藏"); err != nil {
		t.Fatalf("click 加入本地收藏 in XHS note: %v", err)
	}
	env.tt.Frame()
	if p.authOpen {
		t.Fatal("local bookmark must not prompt XHS login dialog")
	}
	if !env.a.hub.IsBookmarked(hub.Source("xhs"), "n1") {
		t.Fatal("expected XHS note n1 to be locally bookmarked")
	}
	if bms := env.a.hub.Bookmarks(); len(bms) != 1 || bms[0].ContentKind != plugin.ContentKindGallery || bms[0].Title != "不敢细想" {
		t.Fatalf("saved XHS bookmark = %+v", bms)
	}

	// Leave XHS and reopen the note directly from 本地收藏.
	env.a.pluginPopFor(p)
	env.a.switchMainMode(modeDouyin)
	env.a.openHubBookmarks()
	env.tt.Frame()
	if !env.tt.HasText("不敢细想") {
		t.Fatalf("bookmarks panel missing XHS note: %q", env.tt.Texts())
	}
	if err := env.tt.Click("不敢细想"); err != nil {
		t.Fatalf("click bookmarked XHS note: %v", err)
	}
	env.wait(t, "XHS gallery note reopened", func() bool {
		ap := env.a.activePlugin()
		return !env.a.hubUI.open && env.a.mode == pluginMode("xhs") &&
			ap != nil && ap.top() != nil && ap.top().kind == pluginPageGallery &&
			ap.top().gallery != nil && ap.top().gallery.card.ID == "n1"
	})
}

func TestLocalBookmarks1195TVBoxVodAndLiveBookmarkAndReopen(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	a, tt, _ := newTVTestApp(t, svc)
	a.now = tt.Now
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })
	a.tv.liveGroups = svc.groups
	a.tv.liveLoaded = true

	// 1) Bookmark a TVBox VOD.
	a.tvOpenVod(tvbox.Vod{ID: "v1", SiteKey: "alist", Title: "漫长的季节"})
	waitTV(t, a, tt, "VOD player ready", func() bool {
		return a.tv.player != nil && !a.tv.player.live && a.tv.player.pl.vp != nil
	})
	if err := tt.Click("加入本地收藏"); err != nil {
		t.Fatalf("click 加入本地收藏 on TVBox VOD: %v", err)
	}
	tt.Frame()
	if !a.hub.IsBookmarked(hub.TVBox, tvHubEncodeID("alist", "v1")) {
		t.Fatal("TVBox VOD not locally bookmarked")
	}
	tt.Move(10, 10)
	tt.Advance(6 * time.Second)
	tt.Frame()

	// 2) Bookmark a TVBox Live channel.
	ch := svc.groups[1].Channels[0] // 浙江卫视
	ch.Group = svc.groups[1].Name
	a.tvOpenLive(ch)
	waitTV(t, a, tt, "Live TV player ready", func() bool {
		return a.tv.player != nil && a.tv.player.live && a.tv.player.pl.vp != nil
	})
	if err := tt.Click("加入本地收藏"); err != nil {
		t.Fatalf("click 加入本地收藏 on TVBox Live: %v", err)
	}
	tt.Frame()
	liveID := tvHubEncodeLiveID("卫视", "浙江卫视")
	if !a.hub.IsBookmarked(hub.TVBox, liveID) {
		t.Fatal("TVBox Live channel not locally bookmarked")
	}

	// Close player and reopen the live channel from 本地收藏.
	a.tvPop()
	a.openHubBookmarks()
	tt.Frame()
	if !tt.HasText("漫长的季节") || !tt.HasText("浙江卫视") {
		t.Fatalf("bookmarks panel missing TVBox items: %q", tt.Texts())
	}
	if err := tt.Click("浙江卫视"); err != nil {
		t.Fatalf("click bookmarked TVBox live channel: %v", err)
	}
	waitTV(t, a, tt, "TVBox live channel reopened", func() bool {
		return !a.hubUI.open && a.tv.player != nil && a.tv.player.live && a.tv.player.channel.Name == "浙江卫视"
	})
}

func TestLocalBookmarks1195DouyinSignedOutCollectFallback(t *testing.T) {
	a := newHubApp(t)
	a.signedIn = false
	p := stub("推荐", 1)
	p.list[0].v = dy.Video{ID: "dy-42", Desc: "免登录收藏测试视频", Author: "创作者甲", Duration: 30 * time.Second}
	ready(t, p.list[0])
	a.pages = []*page{p}
	s := p.list[0]

	tt := newTester(a)
	tt.Frame()
	if err := tt.Click("收藏"); err != nil {
		t.Fatalf("click 收藏 signed out: %v", err)
	}
	tt.Frame()
	if !s.v.Saved || !a.hub.IsBookmarked(hub.Douyin, "dy-42") {
		t.Fatalf("expected signed-out collect to bookmark locally: saved=%v bookmarked=%v", s.v.Saved, a.hub.IsBookmarked(hub.Douyin, "dy-42"))
	}
	if !tt.HasText("未登录账号，已保存到「本地收藏」") {
		t.Fatalf("missing signed-out local bookmark notice; texts=%q", tt.Texts())
	}

	// Clicking again removes it from local bookmarks.
	if err := tt.Click("取消收藏"); err != nil {
		t.Fatalf("click 取消收藏 signed out: %v", err)
	}
	tt.Frame()
	if s.v.Saved || a.hub.IsBookmarked(hub.Douyin, "dy-42") {
		t.Fatalf("expected second click to remove local bookmark: saved=%v", s.v.Saved)
	}
	if !tt.HasText("已从「本地收藏」移除") {
		t.Fatalf("missing removal notice; texts=%q", tt.Texts())
	}
}

func TestLocalBookmarks1195HubSwitchFilterSearchStarRowAndIncognito(t *testing.T) {
	a := newHubApp(t)
	hub.RegisterSource(hub.Source("radio"), "全球直播")
	hub.RegisterSource(hub.Source("xhs"), "小红书")

	a.hub.Record(hub.Item{Source: hub.Douyin, ID: "v-hist", Title: "历史里的猫视频", Author: "铲屎官"})
	a.hub.SaveBookmark(hub.Item{Source: hub.Source("radio"), ID: "r1", Title: "东京调频电台", Author: "Japan · Music", Live: true})
	a.hub.SaveBookmark(hub.Item{Source: hub.TVBox, ID: "s1::m1", Title: "沙丘2", Author: "主站"})
	a.hub.SaveBookmark(hub.Item{Source: hub.Source("xhs"), ID: "n9", Title: "京都赏樱攻略", Author: "旅行家", ContentKind: plugin.ContentKindGallery})

	tt := newTester(a)
	tt.Frame()

	// 1) Open 历史 and pin a watch-history row directly via its star button.
	a.openHubHistory()
	drainPost(t, a)
	tt.Frame()
	if !tt.HasText("历史里的猫视频") {
		t.Fatalf("watch history missing seeded item: %q", tt.Texts())
	}
	if err := tt.Click("本地收藏 历史里的猫视频"); err != nil {
		t.Fatalf("click row star in watch history: %v", err)
	}
	tt.Frame()
	if !a.hub.IsBookmarked(hub.Douyin, "v-hist") {
		t.Fatal("row star in watch history did not bookmark item")
	}

	// 2) Switch to 本地收藏 via header mode switcher.
	if err := tt.Click("本地收藏"); err != nil {
		t.Fatalf("click hub mode switcher 本地收藏: %v", err)
	}
	tt.Frame()
	if a.hubUI.mode != hubPanelBookmarks {
		t.Fatalf("mode = %v, want hubPanelBookmarks", a.hubUI.mode)
	}
	for _, want := range []string{"历史里的猫视频", "东京调频电台", "沙丘2", "京都赏樱攻略"} {
		if !tt.HasText(want) {
			t.Fatalf("本地收藏 missing %q: %q", want, tt.Texts())
		}
	}

	// 3) Source filter chips narrow the list.
	if err := tt.Click("影视"); err != nil {
		t.Fatalf("click 影视 chip: %v", err)
	}
	tt.Frame()
	if a.hubUI.bookmarkFilter != hub.TVBox {
		t.Fatalf("bookmarkFilter = %q, want tvbox", a.hubUI.bookmarkFilter)
	}
	if !tt.HasText("沙丘2") || tt.HasText("东京调频电台") || tt.HasText("京都赏樱攻略") {
		t.Fatalf("filtered bookmarks mismatch: %q", tt.Texts())
	}

	// Reset filter to 全部 and filter by instant keyword search.
	if err := tt.Click("全部"); err != nil {
		t.Fatalf("click 全部 chip: %v", err)
	}
	a.hubUI.bookmarkQuery = "赏樱"
	tt.Frame()
	if !tt.HasText("京都赏樱攻略") || tt.HasText("沙丘2") || tt.HasText("东京调频电台") {
		t.Fatalf("search-filtered bookmarks mismatch: %q", tt.Texts())
	}
	a.hubUI.bookmarkQuery = ""

	// 4) Incognito hides watch history, but 本地收藏 remains fully visible.
	a.incognito = true
	a.applyIncognito()
	tt.Frame()
	texts := tt.Texts()
	if !slices.Contains(texts, "东京调频电台") || !slices.Contains(texts, "沙丘2") {
		t.Fatalf("incognito hid local bookmarks: %q", texts)
	}
}
