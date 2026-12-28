package app

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

type verticalSitePlugin struct{ plugin.BaseInstance }

var verticalSiteCards = []plugin.CatalogCard{{ID: "a", Title: "视频甲"}, {ID: "b", Title: "视频乙"}, {ID: "c", Title: "视频丙"}}

func (f *verticalSitePlugin) HomeFeed(context.Context, string) (plugin.HomeFeed, error) {
	return plugin.HomeFeed{Sections: []plugin.FeedSection{{ID: "new", Title: "最新", Cards: verticalSiteCards}}}, nil
}

func (f *verticalSitePlugin) Detail(_ context.Context, id string) (plugin.WorkDetail, error) {
	return plugin.WorkDetail{Card: plugin.CatalogCard{ID: id, Title: "视频" + id}, Related: []plugin.CatalogCard{{ID: "r", Title: "接着看这个"}}}, nil
}

func (f *verticalSitePlugin) AllEpisodes(_ context.Context, id string) ([]plugin.EpisodeItem, error) {
	return []plugin.EpisodeItem{{ID: id, Number: 1, Token: id}}, nil
}

func (f *verticalSitePlugin) ResolvePlayable(_ context.Context, token, _ string) (plugin.ResolvedStream, error) {
	return plugin.ResolvedStream{StreamURL: "https://cdn.example.com/" + token + ".mp4", URLKind: "mp4", EpisodeID: token, EpisodeToken: token}, nil
}

// #1449: a plugin that asks for vertical play goes through the list it was
// opened from by wheel, by key and at a video's end, fills the stage unless the
// user chose otherwise, and lists its related works.
func TestPluginDeclaredVerticalPlayer(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	a := env.a
	t.Cleanup(a.pluginsClose)
	m := plugin.Manifest{
		ID: "site", Name: "Site", Label: "站点", Version: "1.0.0", APIVersion: 2,
		Capabilities: []string{plugin.CapHome, plugin.CapDetail},
		Channels:     []plugin.ChannelSpec{{ID: "home", Title: "推荐", Kind: "shelves"}},
		Player:       plugin.PlayerSpec{Flow: plugin.PlayerFlowVertical, Fit: plugin.PlayerFitCover},
	}
	a.ensurePluginRegistry().RegisterCustom(m, func(m plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		return &verticalSitePlugin{plugin.BaseInstance{M: m, Hist: hist}}, nil
	})
	internPluginManifest(m)
	env.tt.SetSize(1600, 1000)
	a.switchMode(pluginMode("site"))
	p := a.ensurePlugin("site")
	env.wait(t, "home cards", func() bool { return env.tt.HasText("视频甲") })
	if err := env.tt.Click("视频甲"); err != nil {
		t.Fatal(err)
	}
	playing := func(id string) {
		t.Helper()
		env.wait(t, "video "+id, func() bool {
			return p.player != nil && p.player.card.ID == id && p.player.pl.vp != nil && p.player.detailLoaded
		})
	}
	playing("a")
	if !env.tt.HasText("相关推荐") || !env.tt.HasText("接着看这个") {
		t.Fatalf("no related works: %q", env.tt.Texts())
	}
	env.tt.Scroll(500, 400, 0, 120)
	playing("b")
	env.tt.Key(0, ui.KeyDown)
	playing("c")
	env.tt.Key(0, ui.KeyUp)
	playing("b")
	a.pluginFinish(p, p.player)
	playing("c")
	if len(p.stack) != 1 {
		t.Fatalf("%d pages to go back through", len(p.stack))
	}

	if a.pluginVideoFit(p) != ui.Cover {
		t.Fatal("the picture does not fill the stage as the plugin asks")
	}
	a.setPluginInputPref("site", pluginInputPrefs{Fit: pluginFitContain, Wheel: pluginInputVolume})
	if a.pluginVideoFit(p) != ui.Contain {
		t.Fatal("the user's choice does not win over the plugin's")
	}
	env.tt.Advance(time.Second)
	env.tt.Scroll(500, 400, 0, -120)
	env.tt.Frame()
	if p.player.card.ID != "c" {
		t.Fatal("the wheel still steps after the user gave it the volume")
	}
}

// A plugin this version cannot run says why on its page, not an empty one.
func TestPluginPageTellsWhyItDoesNotOpen(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	t.Cleanup(env.a.pluginsClose)
	m := plugin.Manifest{ID: "site", Name: "Site", Label: "站点", APIVersion: 99, Capabilities: []string{plugin.CapHome}}
	env.a.ensurePluginRegistry().RegisterCustom(m, func(m plugin.Manifest, _ plugin.RuntimeConfig, _ *plugin.HistoryStore) (plugin.Instance, error) {
		return nil, m.CheckHost()
	})
	internPluginManifest(m)
	env.a.switchMode(pluginMode("site"))
	env.wait(t, "the reason", func() bool { return env.tt.HasText(m.CheckHost().Error()) })
}
