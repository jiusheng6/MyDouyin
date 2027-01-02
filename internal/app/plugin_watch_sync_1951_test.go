package app

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"douyin/internal/hub"
	"douyin/internal/plugin"
)

// watchedElsewhere is 看剧AI with an account that has a history on the site.
type watchedElsewhere struct {
	*fakeDPPlugin
	records []plugin.WatchRecord
}

func (f *watchedElsewhere) WatchHistory(context.Context) ([]plugin.WatchRecord, error) {
	return f.records, nil
}

// 看剧AI gives a visitor the session cookie as well: signing in with the cookie
// unchanged was never noticed once the visitor had been checked three times.
func TestVisitorSessionSignInNoticed1951(t *testing.T) {
	m, _ := plugin.ShippedManifest("kanju")
	fake := newFakeDPPlugin()
	now := time.Now()
	list := func(domain string) ([]mygo.Cookie, error) {
		if domain != "kanju.ai" {
			return nil, nil
		}
		return []mygo.Cookie{{Name: "ai_movie_session", Value: "ums_same", Domain: ".kanju.ai"}}, nil
	}
	member := false
	inst := &visitorThenMember{fakeDPPlugin: fake, member: &member}
	poll := newPluginCookieWebPollState(m)
	tick := func() bool {
		now = now.Add(pluginCookieWebPollInterval)
		_, in, _, err := poll.step(context.Background(), inst, list, []string{"kanju.ai"}, false, now, nil)
		if err != nil {
			t.Fatal(err)
		}
		return in
	}
	for range 10 {
		if tick() {
			t.Fatal("a visitor is not signed in")
		}
	}
	if inst.checks > 6 {
		t.Fatalf("the visitor was checked %d times in 12 s", inst.checks)
	}
	member = true
	for range 6 {
		if tick() {
			return
		}
	}
	t.Fatal("signed in on the page, not noticed")
}

type visitorThenMember struct {
	*fakeDPPlugin
	member *bool
	checks int
}

func (v *visitorThenMember) AuthStatus(context.Context) (plugin.AuthInfo, error) {
	v.checks++
	return plugin.AuthInfo{SignedIn: *v.member, IsGuest: !*v.member, UserID: "u1"}, nil
}

func TestSiteHistoryJoinsContinueWatching1951(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	env := newPluginTestEnv(t)
	a, tt := env.a, env.tt
	at := time.Now().Add(-time.Hour)
	record := func(id, title string, ep int, pos float64, at time.Time) plugin.WatchRecord {
		return plugin.WatchRecord{
			Card:      plugin.CatalogCard{ID: id, Title: title, ContentKind: "series"},
			EpisodeID: id + "-ep", EpisodeNum: ep, PositionSec: pos, DurationSec: 2400, WatchedAt: at.UnixMilli(),
		}
	}
	m, _ := plugin.ShippedManifest("kanju")
	fake := &watchedElsewhere{fakeDPPlugin: newFakeDPPlugin(), records: []plugin.WatchRecord{
		record("av_fire", "火场追凶", 8, 106, at),
		record("av_xinsu", "心诉", 1, 5, at.Add(-time.Hour)),
	}}
	a.ensurePluginRegistry().RegisterCustom(m, func(m plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: m, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)
	p := a.ensurePlugin("kanju")
	p.hist.Put(plugin.HistoryEntry{VariantID: "av_xinsu", Title: "心诉", ContentKind: "series", EpisodeNum: 1, PositionSec: 1113, DurationSec: 2400, UpdatedAt: at})
	a.switchMode(p.mode())
	tt.Frame()
	if tt.HasText("火场追凶") {
		t.Fatal("signed out, nothing to sync")
	}

	a.pluginImportCookieFor(p, "ai_movie_session=ums_member; other=1")
	env.wait(t, "the site's history in 继续观看", func() bool { return tt.HasText("火场追凶") })
	shotTo(t, tt, "1951-continue")
	if e, _ := p.hist.Get("av_fire"); e.EpisodeNum != 8 || e.PositionSec != 106 || e.EpisodeID != "av_fire-ep" {
		t.Fatalf("synced %+v", e)
	}
	if e, _ := p.hist.Get("av_xinsu"); e.PositionSec != 1113 {
		t.Fatalf("an older record on the site moved this device's back: %+v", e)
	}

	a.pluginForgetWatched(p, "av_fire")
	if got := a.pluginVisibleRecords(p, fake.records); len(got) != 1 || got[0].Card.ID != "av_xinsu" {
		t.Fatalf("deleted here, back from the site: %+v", got)
	}
	a.setIncognitoFor(hub.Source("kanju"), true)
	if got := a.pluginVisibleRecords(p, fake.records); len(got) != 0 {
		t.Fatalf("synced under 无痕模式: %+v", got)
	}
}
