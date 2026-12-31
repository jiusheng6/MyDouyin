package app

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"

	"douyin/internal/plugin"
)

// fakeInsOwnProfile is an account whose name is another account's username.
type fakeInsOwnProfile struct {
	emptyPluginInstance
	asked atomic.Value
}

func (f *fakeInsOwnProfile) AuthStatus(context.Context) (plugin.AuthInfo, error) {
	return plugin.AuthInfo{SignedIn: true, UserID: "77990", Nickname: "g2vv"}, nil
}

func (f *fakeInsOwnProfile) Channels(context.Context) ([]plugin.ChannelSpec, error) {
	return []plugin.ChannelSpec{{ID: "me", Title: "主页", Kind: "me"}}, nil
}

func (f *fakeInsOwnProfile) UserProfile(_ context.Context, id string) (plugin.UserProfile, error) {
	f.asked.Store(id)
	if id == "77990" {
		return plugin.UserProfile{ID: "g2vv990", Name: "G2vv", RedID: "@g2vv990", Desc: "我自己的简介"}, nil
	}
	return plugin.UserProfile{ID: "g2vv", Name: "Stranger", RedID: "@g2vv", Desc: "别人的简介"}, nil
}

// #1764: 主页 asks for the account by its ID, not by its name.
func TestPluginInsOwnPageGoesByID1764(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	b, _ := plugin.BuiltinBundle("ins")
	var m plugin.Manifest
	if err := json.Unmarshal(b.ManifestJSON, &m); err != nil {
		t.Fatal(err)
	}
	fake := &fakeInsOwnProfile{}
	env := newPluginTestEnv(t)
	t.Cleanup(env.a.pluginsClose)
	env.tt.SetSize(1440, 960)
	env.a.ensurePluginRegistry().RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)
	env.a.switchMode(pluginMode("ins"))
	env.wait(t, "the own page", func() bool { return env.tt.HasText("我自己的简介") || env.tt.HasText("别人的简介") })
	if id := fake.asked.Load(); id != "77990" || !env.tt.HasText("g2vv990") {
		t.Fatalf("主页 asked for %v and shows %q", id, env.tt.Texts())
	}
}
