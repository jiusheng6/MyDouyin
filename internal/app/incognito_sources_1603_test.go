package app

import (
	"slices"
	"testing"
	"time"

	"douyin/internal/hub"
	"douyin/internal/plugin"
)

func timelineIDs(a *app) []string {
	var ids []string
	for _, it := range a.hub.Recent(0) {
		ids = append(ids, it.ID)
	}
	slices.Sort(ids)
	return ids
}

// 无痕模式 set for one platform in 设置 stops and hides only its record, holds
// whichever way the main switch is, and is kept over a restart (#1603).
func TestIncognitoPerPlatform(t *testing.T) {
	a := settingsApp(t, `{"incognito":false}`) // as saved before #1603
	a.openHubLog()
	watch := func(id string) {
		a.recordItem(hub.Item{Source: hub.Bili, ID: "bili-" + id})
		a.recordItem(hub.Item{Source: hub.YouTube, ID: "yt-" + id})
	}
	want := func(when string, ids ...string) {
		t.Helper()
		if got := timelineIDs(a); !slices.Equal(got, ids) {
			t.Fatalf("%s: timeline %q, want %q", when, got, ids)
		}
	}
	tt := newTester(a)
	tt.SetSize(1280, 820)
	click := func(label string) {
		t.Helper()
		for range 25 {
			if r, ok := tt.Find(label); ok && r.Y > 80 && r.Y < 760 {
				break
			}
			tt.Scroll(800, 450, 0, 120)
			tt.Frame()
		}
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v %q", label, err, tt.Texts())
		}
		tt.Frame()
	}
	watch("1")
	want("both recorded", "bili-1", "yt-1")

	tt.Frame()
	click("设置")
	click("频道与账号")
	click("按平台单独设置")
	click(a.hubSourceLabel(hub.Bili) + " 无痕模式")
	if !tt.HasText("1 个单独设置") {
		t.Fatalf("the platform set apart does not show: %q", tt.Texts())
	}
	watch("2")
	want("B站 alone private", "yt-1", "yt-2")

	if err := a.flushSettings(); err != nil {
		t.Fatal(err)
	}
	a.loadSettings(a.settingsFile)
	want("after a restart", "yt-1", "yt-2")

	// The main switch on, B站 can be the one that still records.
	a.incognito = true
	a.applyIncognito()
	want("all private")
	a.setIncognitoFor(hub.Bili, false)
	watch("3")
	want("all but B站 private", "bili-1", "bili-3")

	a.incognito = false
	a.applyIncognito()
	want("off again", "bili-1", "bili-3", "yt-1", "yt-2")
	if len(a.incognitoSources) == 0 {
		t.Fatal("B站's own setting went with the main switch")
	}
}

// A plugin private on its own keeps nothing of a play in its 继续观看 either.
func TestIncognitoPluginKeepsNoRecord(t *testing.T) {
	env := newPluginTestEnv(t)
	p := env.a.ensurePlugin("dongpian")
	env.a.switchMode(p.mode())
	play := func() {
		t.Helper()
		env.a.pluginOpenWorkAt(p, plugin.CatalogCard{ID: "av_fanren_s1", Title: "凡人修仙传"}, "tok_av_fanren_s1_3", 3, "bytevod-lv5", 50*time.Second)
		env.wait(t, "playing", func() bool { return p.player != nil && p.player.pl.vp != nil && !p.player.loading })
		env.lastVideo().setPos(66 * time.Second)
		env.a.pluginCheckpointFor(p, true)
		env.a.pluginStopPlayerFor(p)
	}
	env.a.setIncognitoFor(p.hubSource(), true)
	play()
	if e, ok := p.hist.Get("av_fanren_s1"); ok {
		t.Fatalf("继续观看 has %+v", e)
	}
	env.a.setIncognitoFor(p.hubSource(), false)
	play()
	if _, ok := p.hist.Get("av_fanren_s1"); !ok || len(timelineIDs(env.a)) != 1 {
		t.Fatalf("a play is not recorded again: %v %q", ok, timelineIDs(env.a))
	}
}
