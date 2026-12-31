package app

import (
	"context"
	"sync"
	"testing"

	"douyin/internal/plugin"
)

type fakeTwitterHostPlugin struct {
	emptyPluginInstance
	mu          sync.Mutex
	signedIn    bool
	cards       []plugin.CatalogCard
	details     map[string]plugin.WorkDetail
	profiles    map[string]plugin.UserProfile
	detailCalls int
}

func newFakeTwitterHostManifest() plugin.Manifest {
	return plugin.Manifest{
		ID:       "twitter",
		Name:     "X",
		Label:    "X",
		Version:  "1.0.0",
		Layout:   plugin.LayoutTimeline,
		Timeline: builtinManifest("twitter").Timeline,
		Capabilities: []string{
			plugin.CapCatalog,
			plugin.CapSearch,
			plugin.CapDetail,
			plugin.CapCookieAuth,
			plugin.CapComments,
			plugin.CapInteract,
		},
		Channels: []plugin.ChannelSpec{
			{ID: "explore", Title: "发现", Kind: "grid"},
		},
		Open: plugin.OpenMatcher{
			URLHosts:          []string{"x.com", "twitter.com", "fxtwitter.com", "vxtwitter.com", "fixupx.com"},
			IDPattern:         `^(\d{15,20})$`,
			SearchQueryParams: []string{"q", "query"},
		},
	}
}

func (f *fakeTwitterHostPlugin) AuthStatus(context.Context) (plugin.AuthInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.signedIn {
		return plugin.AuthInfo{SignedIn: true, Nickname: "@demo"}, nil
	}
	return plugin.AuthInfo{}, nil
}

func (f *fakeTwitterHostPlugin) ImportCookie(_ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.signedIn = true
	return nil
}

func (f *fakeTwitterHostPlugin) Logout(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.signedIn = false
	return nil
}

func (f *fakeTwitterHostPlugin) Channels(context.Context) ([]plugin.ChannelSpec, error) {
	return slicesClone(f.M.Channels), nil
}

func (f *fakeTwitterHostPlugin) BrowseCatalog(_ context.Context, q plugin.BrowseQuery) (plugin.BrowsePage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return plugin.BrowsePage{Cards: append([]plugin.CatalogCard(nil), f.cards...), Page: q.Page}, nil
}

func (f *fakeTwitterHostPlugin) Detail(_ context.Context, id string) (plugin.WorkDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.detailCalls++
	if d, ok := f.details[id]; ok {
		return d, nil
	}
	return plugin.WorkDetail{}, nil
}

func (f *fakeTwitterHostPlugin) UserProfile(_ context.Context, id string) (plugin.UserProfile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if prof, ok := f.profiles[id]; ok {
		return prof, nil
	}
	return plugin.UserProfile{ID: id}, nil
}

func registerFakeTwitterPlugin(t *testing.T, a *app, fake *fakeTwitterHostPlugin) plugin.Manifest {
	t.Helper()
	m := newFakeTwitterHostManifest()
	reg := a.ensurePluginRegistry()
	reg.RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)
	return m
}

func TestPluginGalleryZeroImageTextPostAndEmptyFallback(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	fake := &fakeTwitterHostPlugin{
		cards: []plugin.CatalogCard{
			{
				ID:          "1869987654321098765",
				Title:       "Pure text tweet",
				Description: "Just shipped pure-text tweets in MyDouyin waterfall.",
				Actors:      []string{"@elonmusk"},
				ContentKind: plugin.ContentKindGallery,
			},
		},
		details: map[string]plugin.WorkDetail{
			"1869987654321098765": {
				Card: plugin.CatalogCard{
					ID:          "1869987654321098765",
					Title:       "Pure text tweet",
					ContentKind: plugin.ContentKindGallery,
					Actors:      []string{"@elonmusk"},
				},
				Description: "Just shipped pure-text tweets in MyDouyin waterfall.",
				Social: &plugin.NoteSocial{
					AuthorID:   "44196397",
					AuthorName: "Elon Musk",
					TimeText:   "2h ago",
				},
			},
			"empty-post": {
				Card: plugin.CatalogCard{
					ID:          "empty-post",
					ContentKind: plugin.ContentKindGallery,
				},
			},
		},
	}
	registerFakeTwitterPlugin(t, env.a, fake)
	env.tt.SetSize(1400, 960)
	env.a.switchMode(pluginMode("twitter"))
	p := env.a.activePlugin()

	// 1. Waterfall card with empty PosterURL renders the text excerpt instead of a blank box.
	env.wait(t, "waterfall text card", func() bool {
		return env.tt.HasText("Just shipped pure-text tweets in MyDouyin waterfall.")
	})

	// 2. Opening a 0-image gallery post with text loads cleanly without the missing-images error.
	env.a.pluginOpenCardFor(p, fake.cards[0])
	env.wait(t, "text gallery loaded", func() bool {
		top := p.top()
		return top != nil && top.kind == pluginPageGallery && top.gallery != nil && top.gallery.detail != nil
	})
	env.tt.Frame()
	if p.top().gallery.err != "" {
		t.Fatalf("expected no error for pure-text gallery post, got %q", p.top().gallery.err)
	}
	if env.tt.HasText("这个图文已经没有图片了") {
		t.Fatalf("unexpected empty-image error on pure-text post: %q", env.tt.Texts())
	}
	if !env.tt.HasText("Just shipped pure-text tweets in MyDouyin waterfall.") || !env.tt.HasText("Elon Musk") {
		t.Fatalf("pure-text gallery stage missing post body or author: %q", env.tt.Texts())
	}
	if env.tt.HasText("上一张") || env.tt.HasText("下一张") {
		t.Fatalf("pure-text gallery post should not show image navigation arrows: %q", env.tt.Texts())
	}

	// 3. Opening a 0-image gallery post with empty title & description still reports the error.
	env.a.pluginOpenCardFor(p, plugin.CatalogCard{ID: "empty-post", ContentKind: plugin.ContentKindGallery})
	env.wait(t, "empty gallery error", func() bool {
		return env.tt.HasText("这个图文已经没有图片了")
	})
}

func TestPluginPlayerHandsOffToGalleryForUnknownContentKind(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	fake := &fakeTwitterHostPlugin{
		details: map[string]plugin.WorkDetail{
			"1869987654321098765": {
				Card: plugin.CatalogCard{
					ID:          "1869987654321098765",
					Title:       "URL-opened photo tweet",
					ContentKind: plugin.ContentKindGallery,
					Actors:      []string{"@golang"},
				},
				Description: "Opened via pasted URL and handed off to gallery.",
				Images:      []plugin.GalleryImage{{URL: "https://pbs.twimg.com/media/example.jpg"}},
				Social:      &plugin.NoteSocial{AuthorName: "Go"},
			},
		},
	}
	registerFakeTwitterPlugin(t, env.a, fake)
	env.tt.SetSize(1400, 960)
	env.a.switchMode(pluginMode("twitter"))
	p := env.a.activePlugin()

	// Mimic MatchOpen opening a card whose ContentKind is initially unknown ("").
	env.a.pluginOpenCardFor(p, plugin.CatalogCard{ID: "1869987654321098765", Title: "1869987654321098765"})
	env.wait(t, "handoff to gallery", func() bool {
		top := p.top()
		return top != nil && top.kind == pluginPageGallery && top.gallery != nil && top.gallery.detail != nil
	})
	env.tt.Frame()

	if p.player != nil {
		t.Fatalf("expected p.player to be cleared after gallery handoff, got %+v", p.player)
	}
	if len(p.stack) != 1 {
		t.Fatalf("expected stack depth 1 with no dead player page underneath, got %d", len(p.stack))
	}
	if env.tt.HasText("暂无可播放的剧集源") {
		t.Fatalf("dead player error leaked onto screen: %q", env.tt.Texts())
	}
	if !env.tt.HasText("Opened via pasted URL and handed off to gallery.") {
		t.Fatalf("handed-off gallery missing description: %q", env.tt.Texts())
	}
}

func TestPluginProfileMetaHandleAndNeutralCookieAuth(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	fake := &fakeTwitterHostPlugin{
		profiles: map[string]plugin.UserProfile{
			"44196397": {
				ID:       "44196397",
				Name:     "Elon Musk",
				RedID:    "@elonmusk",
				Location: "Austin, TX",
				Desc:     "Mars & Rockets",
				Follows:  900,
				Fans:     200000000,
			},
		},
	}
	registerFakeTwitterPlugin(t, env.a, fake)
	env.tt.SetSize(1400, 960)
	env.a.switchMode(pluginMode("twitter"))
	p := env.a.activePlugin()

	// 1. Profile @handle and location render without Xiaohongshu labels.
	env.a.pluginOpenUser(p, plugin.NoteUser{ID: "44196397", Name: "Elon Musk"})
	env.wait(t, "profile loaded", func() bool { return env.tt.HasText("Mars & Rockets") })
	if !env.tt.HasText("@elonmusk") || !env.tt.HasText("Austin, TX") {
		t.Fatalf("expected bare @handle and location, got texts: %q", env.tt.Texts())
	}
	if env.tt.HasText("小红书号：") || env.tt.HasText("IP属地：") {
		t.Fatalf("Xiaohongshu-specific labels leaked onto twitter profile: %q", env.tt.Texts())
	}

	// Verify XHS formatting stays intact and non-@ IDs on other plugins use neutral label.
	xhsMeta := pluginUserProfileMeta(builtinManifest("xhs"), &plugin.UserProfile{RedID: "12345", Location: "上海"})
	if len(xhsMeta) != 2 || xhsMeta[0] != "小红书号：12345" || xhsMeta[1] != "IP属地：上海" {
		t.Fatalf("xhs meta = %q, want Xiaohongshu labels preserved", xhsMeta)
	}
	otherMeta := pluginUserProfileMeta(plugin.Manifest{ID: "other"}, &plugin.UserProfile{RedID: "u99", Location: "Tokyo"})
	if len(otherMeta) != 2 || otherMeta[0] != "账号：u99" || otherMeta[1] != "Tokyo" {
		t.Fatalf("other meta = %q, want neutral account/location labels", otherMeta)
	}

	// 2. Cookie-only auth dialog on non-AISearch plugin shows neutral copy and neutral logout toast.
	p.authOpen = true
	env.tt.Frame()
	if !env.tt.HasText("当前状态：访客模式（未登录，可浏览公开内容；导入 Cookie 解锁完整时间线与互动）") {
		t.Fatalf("missing neutral guest status copy: %q", env.tt.Texts())
	}
	if env.tt.HasText("匿名直连") || env.tt.HasText("AI 智能找片") {
		t.Fatalf("Dongpian VOD/AI copy leaked into twitter auth dialog: %q", env.tt.Texts())
	}

	p.cookieDraft = "auth_token=tok123; ct0=csrf456"
	if err := env.tt.Click("保存会话"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "cookie signed in", func() bool { return !p.authOpen && p.authInfo.SignedIn })

	env.a.pluginLogoutFor(p)
	env.wait(t, "logged out with neutral toast", func() bool {
		return !p.authInfo.SignedIn && !p.logoutBusy && env.tt.HasText("已退出登录，恢复访客模式")
	})
}

func TestBrowserOmniboxAndClipboardMatchTwitterPluginURL(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	fake := &fakeTwitterHostPlugin{
		details: map[string]plugin.WorkDetail{
			"1869987654321098765": {
				Card: plugin.CatalogCard{
					ID:          "1869987654321098765",
					Title:       "Omnibox tweet",
					ContentKind: plugin.ContentKindGallery,
				},
				Description: "Opened straight from Omnibox!",
			},
		},
	}
	registerFakeTwitterPlugin(t, env.a, fake)
	env.tt.SetSize(1400, 960)
	env.a.setBrowserMode(true)

	// 1. Bare and full Twitter/X URLs match via pluginReg.MatchOpen for clipboard suggestions.
	for _, raw := range []string{
		"x.com/elonmusk/status/1869987654321098765",
		"https://twitter.com/elonmusk/status/1869987654321098765",
		"https://fxtwitter.com/elonmusk/status/1869987654321098765",
		"https://vxtwitter.com/elonmusk/status/1869987654321098765",
		"https://fixupx.com/elonmusk/status/1869987654321098765",
	} {
		cand, plat, ok := env.a.browserMatchClipboardURLForApp(raw)
		if !ok || cand == "" || plat != "X" {
			t.Fatalf("browserMatchClipboardURLForApp(%q) = (%q, %q, %v), want matched platform X", raw, cand, plat, ok)
		}
	}

	// 2. Pasting a bare x.com status URL in Omnibox routes directly to the twitter plugin
	// and hands off cleanly to the gallery page.
	if !env.a.browserOpenOmnibox("x.com/elonmusk/status/1869987654321098765", false) {
		t.Fatal("browserOpenOmnibox returned false for bare x.com status URL")
	}
	if env.a.mode != pluginMode("twitter") {
		t.Fatalf("active mode = %v, want twitter plugin mode %v", env.a.mode, pluginMode("twitter"))
	}
	p := env.a.activePlugin()
	env.wait(t, "omnibox opened gallery tweet", func() bool {
		top := p.top()
		return top != nil && top.kind == pluginPageGallery && top.gallery != nil && top.gallery.detail != nil
	})
	env.tt.Frame()
	if !env.tt.HasText("Opened straight from Omnibox!") {
		t.Fatalf("omnibox tweet missing body text: %q", env.tt.Texts())
	}
}
