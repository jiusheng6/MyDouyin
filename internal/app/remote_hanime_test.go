package app

import (
	"context"
	"douyin/internal/core"
	"douyin/internal/plugin"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestHanimeIndependentSettings(t *testing.T) {
	testServerOrigin(t, "https://jp.example.com")
	for _, raw := range []string{"", "http://invalid.example", "https://user:secret@site.example", "https://jp.example.com:443/", "https://site.example/?private"} {
		if (remoteOptions{HanimeOrigin: raw}).hanimeServer() != "" {
			t.Fatal("accepted unsupported server")
		}
	}
	var r remoteDesktop
	r.configure(remoteOptions{HanimeOrigin: "https://MEDIA.example:443/", HanimeRemote: true})
	if r.options.hanimeServer() != "https://media.example" || r.options.origin() != remoteJapan {
		t.Fatal("routes coupled")
	}
	if runtime.GOOS != "windows" {
		return
	}
	a, tt := allModesApp(t)
	a.remote.configure(remoteOptions{})
	reg, err := plugin.NewRegistry(plugin.RegistryOptions{PluginsDir: t.TempDir(), DisableBuiltin: true})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	b, ok := plugin.BuiltinBundle(plugin.HanimeID)
	if !ok {
		t.Fatal("missing bundle")
	}
	if _, err = reg.Install(b); err != nil {
		t.Fatal(err)
	}
	a.pluginReg = reg
	a.ensurePluginRegistry()
	if !slices.Contains(a.groupModes(pluginModeGroupID(plugin.GroupVODDrama)), pluginMode(plugin.HanimeID)) {
		t.Fatal("not in video group")
	}
	tt.SetSize(1100, 990)
	tt.Frame()
	if err = tt.Click("切换模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("HAnime1") {
		t.Fatal("missing HAnime1 tile")
	}
	if err = tt.Click("远程服务器"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("HAnime1") || !tt.HasText("登录独立站") {
		t.Fatal("missing independent route settings")
	}
	p := a.ensurePlugin(plugin.HanimeID)
	if p == nil || !p.hasCap(plugin.CapWebLogin) {
		t.Fatal("local mode missing web login")
	}
	old := a.remote.options
	a.remote.configure(r.options)
	a.refreshRemotePlatforms(old, false)
	remote := a.ensurePlugin(plugin.HanimeID)
	if _, ok := remote.inst.(*hanimeServerPlugin); !ok || remote.hasCap(plugin.CapWebLogin) || p == remote {
		t.Fatal("kept local credentials or old feed")
	}
	if _, err := remote.inst.HomeFeed(t.Context(), ""); err == nil {
		t.Fatal("missing native API should fail closed")
	}
	a.remote.configure(old)
	a.refreshRemotePlatforms(r.options, false)
	if !a.ensurePlugin(plugin.HanimeID).hasCap(plugin.CapWebLogin) {
		t.Fatal("failed to restore local plugin")
	}
}

func TestHanimeNativeRemote(t *testing.T) {
	released := make(chan bool, 2)
	const mode = plugin.HanimeRemoteID
	card := core.MediaCard{ID: "77", Source: mode, Title: "Sample", Cover: "/api/v1/image?source=hanime_remote&url=sample"}
	g := &mockVideoGateway{request: func(method string, u *url.URL, body any) (any, error) {
		switch method + " " + u.Path {
		case "GET /api/v1/plugins":
			return map[string]any{"plugins": []core.PluginInfo{{ID: plugin.HanimeID}, {ID: mode}}}, nil
		case "GET /api/v1/modes/hanime_remote/feed":
			if u.Query().Get("channel") == "home" {
				return core.FeedPage{Shelves: []core.Shelf{{ID: "hot", Title: "推荐", Items: []core.MediaCard{card}}}}, nil
			}
			filters, err := url.ParseQuery(u.Query().Get("filter"))
			if err != nil || filters.Get("genre") != "MMD" || filters.Get("sort") != "本週排行" {
				t.Error("wrong catalog filters")
			}
			if u.Query().Get("cursor") != "2" {
				t.Error("wrong page")
			}
			return core.FeedPage{Items: []core.MediaCard{card}}, nil
		case "GET /api/v1/search":
			if u.Query().Get("q") != "测试" || u.Query().Get("mode") != mode {
				t.Error("unscoped request")
			}
			return map[string]any{"sections": []core.SearchSection{{Source: mode, Items: []core.MediaCard{card}}}}, nil
		case "GET /api/v1/modes/hanime_remote/detail":
			return core.Detail{Card: card}, nil
		case "POST /api/v1/play":
			req := body.(core.PlayRequest)
			if req.ID != "77" || req.Quality != "720p" || req.Source != mode {
				t.Error("play not scoped to remote plugin")
			}
			return core.PlaySession{Source: mode, StreamURL: "/media/ha/index.m3u8", StreamType: "hls", SessionID: "xyz", Qualities: []core.Quality{{ID: "720p", Active: true}}}, nil
		case "DELETE /api/v1/play/xyz":
			released <- true
			return nil, nil
		default:
			t.Errorf("unexpected path %s", u.Path)
			return nil, nil
		}
	}}
	h := &hanimeServerPlugin{api: g}
	ctx := context.Background()
	home, e := h.HomeFeed(ctx, "")
	if e != nil || len(home.Sections) != 1 || home.Sections[0].Cards[0].PosterURL != card.Cover {
		t.Fatal(home, e)
	}
	for _, q := range []plugin.BrowseQuery{{Page: 2, Genre: "MMD", Sort: "本週排行"}, {Query: "测试"}} {
		p, e := h.BrowseCatalog(ctx, q)
		if e != nil || len(p.Cards) != 1 {
			t.Fatal(e)
		}
	}
	if det, e := h.Detail(ctx, "77"); e != nil || det.Card.ID != "77" {
		t.Fatal(det, e)
	}
	if _, e := h.poster("https://example.org/test"); e == nil {
		t.Fatal("cover escaped")
	}
	st, sess, e := pluginStreamForPlayer(ctx, h, "77", "720p")
	if e != nil || st.URLKind != "m3u8" || !strings.HasPrefix(st.StreamURL, "http://127.0.0.1:") || len(st.Lines) != 1 || st.ProviderID != "720p" {
		t.Fatal(st, e)
	}
	pl := players{serverSession: sess}
	pl.close()
	pl.close()
	select {
	case <-released:
	case <-time.After(time.Second):
		t.Fatal("session leaked")
	}
}
