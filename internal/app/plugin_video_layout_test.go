package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"douyin/internal/plugin"
)

func TestAcFunChannelIconsDistinctAndParse(t *testing.T) {
	b, ok := plugin.BuiltinBundle("acfun")
	if !ok {
		t.Fatal("missing acfun bundle")
	}
	var m plugin.Manifest
	if err := json.Unmarshal(b.ManifestJSON, &m); err != nil {
		t.Fatal(err)
	}
	m.Icons = map[string][]byte{}
	for path, data := range b.Files {
		if strings.HasPrefix(path, "icons/") {
			m.Icons[path] = data
		}
	}
	p := &pluginApp{id: "acfun", manifest: m}
	seenPtr := map[string]bool{}
	seenRef := map[string]bool{}
	for _, ch := range m.Channels {
		if ch.Icon == "" || seenRef[ch.Icon] {
			t.Fatalf("channel %s missing or duplicate icon ref %q", ch.ID, ch.Icon)
		}
		seenRef[ch.Icon] = true
		svg := pluginVideoChannelIcon(p, ch)
		if svg == nil {
			t.Fatalf("channel %s SVG failed to parse", ch.ID)
		}
		key := fmt.Sprintf("%p", svg)
		if seenPtr[key] {
			t.Fatalf("channel %s reuses the same icon SVG", ch.ID)
		}
		seenPtr[key] = true
	}
}

type fakeVideoLayoutPlugin struct {
	plugin.BaseInstance
	cover  string
	avatar string
}

func (f *fakeVideoLayoutPlugin) UserProfile(_ context.Context, id string) (plugin.UserProfile, error) {
	return plugin.UserProfile{ID: id, Name: "UP主小甲", Avatar: f.avatar, Fans: 4321, Posts: 12, Desc: "UP签名"}, nil
}

func (f *fakeVideoLayoutPlugin) BrowseCatalog(_ context.Context, q plugin.BrowseQuery) (plugin.BrowsePage, error) {
	page := plugin.BrowsePage{Page: q.Page, CardAspect: "16:9"}
	if list := q.Filters["list"]; strings.HasPrefix(list, "user:") {
		page.Cards = []plugin.CatalogCard{
			{ID: "acUp1", WorkID: "acUp1", Title: "UP主页作品一", ContentKind: "video", Actors: []string{"UP主小甲"}, AuthorID: "u123", PosterURL: f.cover, DurationSec: 30, Playable: true},
		}
		return page, nil
	}
	switch q.Kind {
	case "game":
		if q.Sort == "createTime" {
			page.Cards = []plugin.CatalogCard{
				{ID: "ac209", WorkID: "ac209", Title: "游戏最新发布视频", ContentKind: "video", KindLabel: "游戏", Actors: []string{"新UP"}, PosterURL: f.cover, DurationSec: 42, HeatValue: 99, Playable: true},
			}
			page.HasMore = true
			return page, nil
		}
		if q.Page >= 2 {
			page.Cards = []plugin.CatalogCard{
				{ID: "ac202", WorkID: "ac202", Title: "游戏分区第二页视频", ContentKind: "video", KindLabel: "游戏", Actors: []string{"游戏UP主乙"}, PosterURL: f.cover, DurationSec: 50, HeatValue: 500, Playable: true},
			}
			return page, nil
		}
		page.HasMore = true
		page.Cards = []plugin.CatalogCard{
			{ID: "ac201", WorkID: "ac201", Title: "游戏分区横版视频", ContentKind: "video", KindLabel: "游戏", Actors: []string{"游戏UP主"}, PosterURL: f.cover, DurationSec: 65, HeatValue: 23456, Playable: true},
		}
	case "live":
		page.Cards = []plugin.CatalogCard{
			{ID: "live:173620", WorkID: "live:173620", Title: "正在直播的A站房间", ContentKind: "live", KindLabel: "游戏", Remarks: "1.2万 人气", PosterURL: f.cover, Playable: true},
		}
	default:
		page.Cards = []plugin.CatalogCard{
			{ID: "ac101", WorkID: "ac101", Title: "首页横版视频", ContentKind: "video", KindLabel: "动画", Actors: []string{"UP主小甲"}, AuthorID: "u123", PosterURL: f.cover, AvatarURL: f.avatar, DurationSec: 90, HeatValue: 12345, Playable: true},
		}
	}
	return page, nil
}

func TestPluginVideoLayoutRendersMyBiliStyleGrid(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	var coverBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 640, 360))
	for y := 0; y < 360; y++ {
		for x := 0; x < 640; x++ {
			img.Set(x, y, color.RGBA{R: 220, G: 30, B: 40, A: 255})
		}
	}
	if err := png.Encode(&coverBuf, img); err != nil {
		t.Fatal(err)
	}
	coverBytes := coverBuf.Bytes()
	avatarImg := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			avatarImg.Set(x, y, color.RGBA{R: 20, G: 180, B: 90, A: 255})
		}
	}
	var avatarBuf bytes.Buffer
	if err := png.Encode(&avatarBuf, avatarImg); err != nil {
		t.Fatal(err)
	}
	avatarBytes := avatarBuf.Bytes()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		if r.URL.Path == "/avatar.png" {
			_, _ = w.Write(avatarBytes)
			return
		}
		_, _ = w.Write(coverBytes)
	}))
	defer srv.Close()

	env := newPluginTestEnv(t)
	a := env.a
	m := plugin.Manifest{
		ID: "acfun_video_ui", Name: "MyAcFun", Label: "AcFun", Group: plugin.GroupVideoCommunity,
		Layout: plugin.LayoutVideo, CardAspect: "16:9",
		Capabilities: []string{plugin.CapHome, plugin.CapCatalog, plugin.CapDetail, plugin.CapSearch},
		Channels: []plugin.ChannelSpec{
			{ID: "home", Title: "推荐", Kind: "shelves"},
			{ID: "game", Title: "游戏", Kind: "grid"},
			{ID: "live", Title: "直播", Kind: "grid"},
		},
	}
	fake := &fakeVideoLayoutPlugin{cover: srv.URL + "/cover.png", avatar: srv.URL + "/avatar.png"}
	reg := a.ensurePluginRegistry()
	reg.RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)

	cat := pluginDockCatalog(&pluginApp{id: m.ID, manifest: m})
	for _, id := range cat.order {
		lbl := cat.byID[id].label
		if lbl == "影视库" {
			t.Fatalf("video layout dock still labels 影视库: %+v", cat.order)
		}
	}
	if _, ok := cat.byID[pluginDockChannel+"live"]; !ok {
		t.Fatalf("video layout dock missing live channel: order=%v", cat.order)
	}

	env.tt.SetSize(1440, 960)
	a.switchMode(pluginMode(m.ID))
	env.wait(t, "video home cards", func() bool { return env.tt.HasText("首页横版视频") && env.tt.HasText("UP主小甲") })

	joined := strings.Join(env.tt.Texts(), "\n")
	if strings.Contains(joined, "影视库") || strings.Contains(joined, "热播影视精选") {
		t.Fatalf("video home still shows VOD copy:\n%s", joined)
	}
	if !env.tt.HasText("01:30") || !env.tt.HasText(biliCount(12345)) {
		t.Fatalf("video card missing duration or view count: %q", env.tt.Texts())
	}
	coverBottomIsAtAspect := func() bool {
		cardInfo, ok := env.tt.Access("首页横版视频")
		if !ok {
			return false
		}
		b := cardInfo.Bounds
		shot := env.tt.Image()
		isRed := func(x, y float32) bool {
			r, g, bl, _ := shot.At(int(x), int(y)).RGBA()
			return r > 30000 && r-g > 20000 && r-bl > 20000
		}
		coverH := b.W * 9.0 / 16.0
		return isRed(b.X+20, b.Y+20) && isRed(b.X+20, b.Y+coverH-35) && !isRed(b.X+20, b.Y+coverH+12)
	}
	env.wait(t, "cover image drawn", coverBottomIsAtAspect)
	env.wait(t, "uploader avatar drawn", func() bool {
		info, ok := env.tt.Access("UP主小甲")
		if !ok {
			return false
		}
		b := info.Bounds
		shot := env.tt.Image()
		for y := int(b.Y); y < int(b.Y+b.H); y++ {
			for x := int(b.X); x < int(b.X+24) && x < int(b.X+b.W); x++ {
				r, g, bl, _ := shot.At(x, y).RGBA()
				if g > 30000 && g-r > 15000 && g-bl > 15000 {
					return true
				}
			}
		}
		return false
	})
	p := a.activePlugin()
	// Clicking the uploader name opens their profile page (not playback), and 返回 preserves the list.
	if err := env.tt.Click("UP主小甲"); err != nil {
		t.Fatalf("click uploader name: %v", err)
	}
	env.wait(t, "uploader space page", func() bool {
		top := p.top()
		return top != nil && top.user != nil && top.user.prof != nil && env.tt.HasText("UP主页作品一")
	})
	top := p.top()
	if top.kind != pluginPageSearch || top.user.who.ID != "u123" || p.player != nil {
		t.Fatalf("uploader click opened wrong page: kind=%v user=%v player=%v", top.kind, top.user != nil, p.player != nil)
	}
	if !env.tt.HasText("UP签名") || !env.tt.HasText("投稿视频") {
		t.Fatalf("uploader page missing header copy: %q", env.tt.Texts())
	}
	if !a.pluginPopFor(p) {
		t.Fatal("pop uploader page failed")
	}
	env.wait(t, "back to preserved home list", func() bool { return p.top() == nil && env.tt.HasText("首页横版视频") })
	if len(pluginVideoList(p, "home").items) != 1 {
		t.Fatal("home list was reloaded after returning from uploader page")
	}
	if err := env.tt.Click("游戏"); err != nil {
		t.Fatalf("click 游戏 pill: %v", err)
	}
	env.wait(t, "game channel card", func() bool { return env.tt.HasText("游戏分区横版视频") })
	if p.root != pluginRootHome || p.video.chanID != "game" {
		t.Fatalf("after game click root=%v chanID=%q", p.root, p.video.chanID)
	}

	// Auto/manual load-more appends the next page without dropping page 1 items.
	a.pluginVideoLoad(p, pluginVideoCurrentChannel(p), true)
	env.wait(t, "game page 2 appended", func() bool { return env.tt.HasText("游戏分区第二页视频") })
	if !env.tt.HasText("游戏分区横版视频") {
		t.Fatal("page 1 items were dropped after loading page 2")
	}
	if err := env.tt.Click("最新"); err != nil {
		t.Fatalf("click 最新 sort pill: %v", err)
	}
	env.wait(t, "latest sort cards", func() bool { return env.tt.HasText("游戏最新发布视频") })

	// Sidebar live channel opens live grid via BrowseCatalog(Kind: "live").
	liveDockID := pluginDockChannel + "live"
	st := a.pluginDockState(p)(pluginDockCatalog(p).byID[liveDockID])
	if st.click == nil || st.on {
		t.Fatalf("live dock state before click = %+v", st)
	}
	st.click()
	env.wait(t, "live channel card", func() bool { return env.tt.HasText("正在直播的A站房间") })
	if !env.tt.HasText("1.2万 人气") {
		t.Fatalf("live card missing popularity: %q", env.tt.Texts())
	}

	// Search results keep the video card shape and video wording.
	p.searchQuery = "横版"
	a.pluginSearchFor(p, "横版")
	env.wait(t, "video search page", func() bool { return env.tt.HasText("共找到 1 个相关视频") })
	searchText := strings.Join(env.tt.Texts(), "\n")
	if strings.Contains(searchText, "相关影视") || strings.Contains(searchText, "正在搜索片库") {
		t.Fatalf("video search still shows VOD wording: %s", searchText)
	}
}

type wheelFeedPlugin struct {
	plugin.BaseInstance
	cover string
}

func (w *wheelFeedPlugin) BrowseCatalog(_ context.Context, q plugin.BrowseQuery) (plugin.BrowsePage, error) {
	pageNum := max(1, q.Page)
	out := plugin.BrowsePage{Page: pageNum, CardAspect: "16:9", HasMore: pageNum < 2}
	for i := 0; i < 24; i++ {
		id := fmt.Sprintf("p%d-c%d", pageNum, i)
		out.Cards = append(out.Cards, plugin.CatalogCard{
			ID: id, Title: "推荐流卡片 " + id, ContentKind: "video", Actors: []string{"UP主"}, DurationSec: 60, PosterURL: w.cover, Playable: true,
		})
	}
	return out, nil
}

func TestPluginVideoWheelScrollAutoLoadsMore(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var coverBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 64, 36))
	for y := 0; y < 36; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, color.RGBA{R: 60, G: 120, B: 220, A: 255})
		}
	}
	if err := png.Encode(&coverBuf, img); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(coverBuf.Bytes())
	}))
	defer srv.Close()

	env := newPluginTestEnv(t)
	a := env.a
	m := plugin.Manifest{
		ID: "video_wheel", Name: "VideoWheel", Label: "视频流", Layout: plugin.LayoutVideo, CardAspect: "16:9",
		Capabilities: []string{plugin.CapHome, plugin.CapCatalog, plugin.CapDetail},
		Channels:     []plugin.ChannelSpec{{ID: "home", Title: "推荐", Kind: "shelves"}},
	}
	fake := &wheelFeedPlugin{}
	reg := a.ensurePluginRegistry()
	reg.RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)
	env.tt.SetSize(1440, 900)
	a.switchMode(pluginMode(m.ID))

	p := a.activePlugin()
	if p == nil {
		t.Fatal("plugin not opened")
	}
	env.wait(t, "first 24 cards", func() bool { return len(pluginVideoList(p, "home").items) == 24 })

	l := pluginVideoList(p, "home")
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && len(l.items) < 48 {
		env.tt.Scroll(500, 500, 0, 900)
		for {
			select {
			case fn := <-a.posted:
				fn()
			default:
				goto drained
			}
		}
	drained:
		env.tt.Advance(250 * time.Millisecond)
		env.tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
	if len(l.items) != 48 {
		t.Fatalf("after wheel scroll items=%d, want 48 (page 1 + auto-loaded page 2)", len(l.items))
	}
	ids := map[string]bool{}
	for _, c := range l.items {
		ids[c.ID] = true
	}
	for i := 0; i < 24; i++ {
		if !ids[fmt.Sprintf("p1-c%d", i)] {
			t.Fatalf("page 1 card p1-c%d missing after auto-load", i)
		}
	}
}
