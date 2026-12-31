package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/dy"
	"douyin/internal/plugin"
)

func shownModes(a *app) (modes []appMode) {
	for _, t := range a.browserShownTabs() {
		modes = append(modes, t.mode)
	}
	return modes
}

// With 按模式独立标签页 the bar and its keys keep to one mode's tabs, and
// switching modes goes between the sets.
func TestTabsByMode1731(t *testing.T) {
	t.Parallel()
	a := newBrowserOpenTestApp(t)
	now := time.Now()
	a.now = func() time.Time { now = now.Add(time.Second); return now }
	a.browser.byMode = true
	douyin := a.browserActiveTab()

	a.switchMainMode(modeBili)
	first := a.browserActiveTab()
	if douyin.mode != modeDouyin || first == douyin || len(a.browser.tabs) != 2 {
		t.Fatalf("switching modes turned the 抖音 tab into %v", douyin.mode)
	}
	second := a.openModeBrowserTab(modeBili, false)
	if got := shownModes(a); len(got) != 2 || got[0] != modeBili || got[1] != modeBili {
		t.Fatalf("bar = %v", got)
	}
	a.cycleBrowserTab(1)
	if a.browserActiveTab() != first {
		t.Fatal("the next tab after B站's last is not its first")
	}
	a.jumpBrowserTabIndex(8)
	if a.browserActiveTab() != second {
		t.Fatal("⌘9 is not B站's last tab")
	}

	a.switchMainMode(modeDouyin)
	if a.browserActiveTab() != douyin || a.mode != modeDouyin || len(shownModes(a)) != 1 {
		t.Fatalf("back in 抖音: %v", shownModes(a))
	}
	a.switchMainMode(modeBili)
	if a.browserActiveTab() != second {
		t.Fatal("B站 does not come back to the tab last used")
	}

	// + opens beside them; picking a mode there takes the page to its tabs.
	nt := a.openNewBrowserTab()
	if len(shownModes(a)) != 3 {
		t.Fatalf("+ in B站 shows %v", shownModes(a))
	}
	a.browserLaunchModeInTab(nt, modeHongguo)
	if got := shownModes(a); len(got) != 1 || got[0] != modeHongguo {
		t.Fatalf("红果 from + shows %v", got)
	}

	// Closing a mode's last tab goes to the one used before it.
	a.closeBrowserTab(nt.id)
	if a.browserActiveTab() != second {
		t.Fatalf("after 红果's last tab: %v", a.browserActiveTab().mode)
	}
	a.closeOtherBrowserTabs(second.id)
	if len(a.browser.tabs) != 2 || a.browserTabByID(douyin.id) == nil {
		t.Fatal("关闭其他标签页 closed tabs of a mode not shown")
	}
	a.closeBrowserTab(second.id)
	a.closeBrowserTab(douyin.id)
	if !a.browserActiveIsNewTab() || len(a.browser.tabs) != 1 {
		t.Fatal("closing the last tab of all leaves no 新标签页")
	}

	a.openModeBrowserTab(modeYouTube, true)
	if a.toast == "" {
		t.Fatal("a tab opened out of sight says nothing")
	}
}

// Both switches, and the tabs of every mode, come back at the next launch.
func TestTabsByModePersist1731(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := newBrowserOpenTestApp(t)
	a.loadSettings(file)
	t.Cleanup(func() { stopSettingsSave(a) })
	if a.browser.byMode || a.browser.videoTabs {
		t.Fatal("on by default")
	}
	a.setBrowserMode(true)
	a.browser.byMode, a.browser.videoTabs = true, true
	a.openModeBrowserTab(modeBili, false)
	a.openModeBrowserTab(modeBili, false)
	if err := a.flushSettings(); err != nil {
		t.Fatal(err)
	}
	next := newBrowserOpenTestApp(t)
	next.loadSettings(file)
	t.Cleanup(func() { stopSettingsSave(next) })
	next.browserMaybeRestoreOnReady()
	if !next.browser.byMode || !next.browser.videoTabs || len(next.browser.tabs) != 3 || len(shownModes(next)) != 2 || next.mode != modeBili {
		t.Fatalf("restored byMode=%v videoTabs=%v tabs=%d shown=%v", next.browser.byMode, next.browser.videoTabs, len(next.browser.tabs), shownModes(next))
	}
}

// A click on a video in B站's list opens a tab for each, the list staying as
// it was; without the switch it plays in the list's own tab.
func TestVideoClickOpensTab1731(t *testing.T) {
	videos := []bili.Video{
		{AID: 1, BVID: "BV1aa411c7m1", CID: 11, Title: "第一个视频", Duration: time.Minute},
		{AID: 2, BVID: "BV1aa411c7m2", CID: 12, Title: "第二个视频", Duration: time.Minute},
	}
	svc := &stubBiliService{recommendFn: func(context.Context, int) ([]bili.Video, error) { return videos, nil }}
	a, tt, _ := newBiliTestApp(t, svc)
	tt.SetSize(1280, 800)
	a.setBrowserMode(true)
	a.browser.byMode = true
	a.switchMode(modeBili)
	listTab := a.browserActiveTab()
	click := func(label string) {
		t.Helper()
		waitUntil(t, a, tt, label, func() bool { return tt.HasText(label) })
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("第一个视频")
	if a.browserActiveTab() != listTab || a.bili.top() == nil {
		t.Fatal("off, the click does not play in its own tab")
	}
	a.biliPop()
	tt.Frame()

	a.browser.videoTabs = true
	click("第一个视频")
	one := a.browserActiveTab()
	if one == listTab || a.bili.top() == nil || a.bili.top().video.BVID != "BV1aa411c7m1" || listTab.bili.top() != nil {
		t.Fatal("the click did not open the video in a tab of its own")
	}
	a.activateBrowserTab(listTab.id)
	tt.Frame()
	click("第二个视频")
	if a.bili.top().video.BVID != "BV1aa411c7m2" || len(shownModes(a)) != 3 || len(a.browser.tabs) != 4 {
		t.Fatalf("tabs = %d, bar = %v", len(a.browser.tabs), shownModes(a))
	}
	if dir := os.Getenv("DY_HUB_SHOT"); dir != "" {
		snap := func(name string) { tt.Frame(); shoot(t, tt, filepath.Join(dir, "1731-"+name+".png")) }
		snap("bili")
		a.setBrowserTabLayout(browserTabsSide)
		snap("bili-side")
		a.orbit.theme = "dark"
		a.setBrowserTabLayout(browserTabsTop)
		snap("bili-dark")
		a.switchMainMode(modeDouyin)
		snap("douyin-dark")
		a.orbit.theme = "light"
		a.openSettings(settingsLook)
		a.settingsQuery = "新标签页打开"
		tt.Frame()
		snap("settings")
	}
}

// 抖音's grid goes along: the wheel steps through it in the new tab, opening
// none.
func TestShortVideoTabKeepsList1731(t *testing.T) {
	t.Parallel()
	grid := &page{title: "精选", grid: true, done: true}
	for _, id := range []string{"1", "2", "3"} {
		grid.list = append(grid.list, &slot{v: dy.Video{ID: id, Desc: "视频" + id, Author: "作者"}, loading: true})
	}
	a := withRoots(&app{pages: []*page{grid}, mode: modeDouyin, posted: make(chan func(), 64)})
	a.picks = grid
	a.img = newImages(fakeCover, a.post)
	a.setBrowserMode(true)
	a.browser.videoTabs = true
	listTab := a.browserActiveTab()
	tt := ui.NewTester(func(c *ui.Context) {
		defer lockTestView(a)()
		ui.Row(c).Children(func() {
			for i, s := range grid.list {
				a.card(c.Key(i), grid, i, s, ui.Element{}).Width(200)
			}
		})
	}, 700, 500)
	tt.Frame()
	if err := tt.Click("视频2"); err != nil {
		t.Fatal(err)
	}
	p := a.cur()
	if a.browserActiveTab() == listTab || p == grid || p.idx != 1 || len(p.list) != 3 || p.list[1] == grid.list[1] || grid.playing {
		t.Fatalf("the click opened %q at %d of %d", p.title, p.idx, len(p.list))
	}
	a.step(1)
	if a.cur().idx != 2 || len(a.browser.tabs) != 2 {
		t.Fatalf("a step went to %d, tabs %d", a.cur().idx, len(a.browser.tabs))
	}
}

// A站 and the other video plugins open a tab for a video; a list of theirs
// opens where it is.
func TestPluginVideoClickOpensTab1731(t *testing.T) {
	a := newBrowserRemainingPlatformsTestApp(t, true)
	a.browser.videoTabs = true
	p := a.plugins["testplug"]
	p.manifest.Layout = plugin.LayoutVideo
	picked := ""
	tt := ui.NewTester(func(c *ui.Context) {
		defer lockTestView(a)()
		ui.Row(c).Gap(12).Children(func() {
			for _, card := range []plugin.CatalogCard{{ID: "v", Title: "一个视频"}, {ID: "l", Title: "一个合集", ContentKind: plugin.ContentKindList}} {
				a.pluginPosterCard(c, p, card.ID, card, 200, "", 0, func(card plugin.CatalogCard) { picked = card.ID }, nil)
			}
		})
	}, 700, 400)
	tt.Frame()
	if err := tt.Click("一个合集"); err != nil || picked != "l" || len(a.browser.tabs) != 1 {
		t.Fatalf("list: %v, picked %q, %d tabs", err, picked, len(a.browser.tabs))
	}
	tt.Frame()
	if err := tt.Click("一个视频"); err != nil || picked != "l" || len(a.browser.tabs) != 2 || a.browserActiveTab().mode != pluginMode("testplug") {
		t.Fatalf("video: %v, picked %q, %d tabs", err, picked, len(a.browser.tabs))
	}
}
