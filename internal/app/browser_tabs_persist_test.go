package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/fq"
	"douyin/internal/hg"
	"douyin/internal/yt"
)

func TestBrowserTabsPersistSettingsRoundTrip(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")

	a, _, _ := newTestBrowserApp()
	a.loadSettings(file)

	// Default value of BrowserRestoreSession must be true when absent from disk.
	if !a.browser.restoreSession {
		t.Fatal("expected BrowserRestoreSession to default to true")
	}
	if a.browser.autoPip {
		t.Fatal("expected BrowserAutoPip to default to false")
	}
	if a.browser.sleepMinutes != 0 {
		t.Fatalf("expected BrowserSleepMinutes to default to 0, got %d", a.browser.sleepMinutes)
	}

	a.setBrowserMode(true)
	a.browser.autoPip = true
	a.browser.sleepMinutes = 30
	a.browser.groups = []*browserTabGroup{
		{id: 2, name: "学习", colorHex: "#3b82f6", collapsed: true},
		{id: 5, name: "娱乐", colorHex: "#ec4899", collapsed: false},
	}
	a.browser.nextGroupID = 6

	dyTab := a.browser.tabs[0]
	dyTab.pinned = true
	dyTab.groupID = 2
	dyTab.customTitle = "我的抖音"
	a.pages = append(a.pages, &page{title: "搜索：猫猫", grid: true, query: "猫猫"})

	biliTab := a.openModeBrowserTab(modeBili, false)
	biliTab.muted = true
	biliTab.groupID = 5
	biliTab.customTitle = "B站视频"
	a.bili.player = &biliPlayer{video: bili.Video{BVID: "BV1xx411c7mD", Title: "B站视频"}}
	a.bili.stack = append(a.bili.stack, &biliPage{
		kind:  biliPagePlayer,
		title: "B站视频",
		video: bili.Video{BVID: "BV1xx411c7mD", Title: "B站视频"},
	})

	nt := a.openNewBrowserTab()
	nt.omnibox = "yt: lofi"
	// Make Bilibili tab active (index 1).
	a.activateBrowserTab(biliTab.id)

	flushTestSettings(t, a)

	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read settings.json: %v", err)
	}
	var disk settings
	if err := json.Unmarshal(raw, &disk); err != nil {
		t.Fatalf("unmarshal settings.json: %v", err)
	}
	if !disk.BrowserMode || !disk.BrowserAutoPip || disk.BrowserSleepMinutes != 30 {
		t.Fatalf("disk browser settings mismatch: mode=%v autoPip=%v sleep=%d", disk.BrowserMode, disk.BrowserAutoPip, disk.BrowserSleepMinutes)
	}
	if disk.BrowserRestoreSession != nil {
		t.Fatalf("expected omitted BrowserRestoreSession when true, got %v", *disk.BrowserRestoreSession)
	}
	if disk.BrowserSavedActive != 1 {
		t.Fatalf("BrowserSavedActive = %d, want 1", disk.BrowserSavedActive)
	}
	if len(disk.BrowserSavedGroups) != 2 || disk.BrowserSavedGroups[0].ID != 2 || disk.BrowserSavedGroups[1].ID != 5 {
		t.Fatalf("BrowserSavedGroups = %+v", disk.BrowserSavedGroups)
	}
	if len(disk.BrowserSavedTabs) != 3 {
		t.Fatalf("BrowserSavedTabs len = %d, want 3", len(disk.BrowserSavedTabs))
	}
	if disk.BrowserSavedTabs[0].Query != "猫猫" || !disk.BrowserSavedTabs[0].Pinned || disk.BrowserSavedTabs[0].GroupID != 2 {
		t.Fatalf("saved tab[0] = %+v", disk.BrowserSavedTabs[0])
	}
	if disk.BrowserSavedTabs[1].TargetID != "BV1xx411c7mD" || !disk.BrowserSavedTabs[1].Muted || disk.BrowserSavedTabs[1].GroupID != 5 {
		t.Fatalf("saved tab[1] = %+v", disk.BrowserSavedTabs[1])
	}
	if disk.BrowserSavedTabs[2].Kind != "new" || disk.BrowserSavedTabs[2].Omnibox != "yt: lofi" {
		t.Fatalf("saved tab[2] = %+v", disk.BrowserSavedTabs[2])
	}

	// Verify out-of-range sleepMinutes in JSON normalizes to 0 (1–1440 are valid, #1211).
	disk.BrowserSleepMinutes = 1441
	badBytes, err := json.Marshal(disk)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, badBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	checkNorm, _, _ := newTestBrowserApp()
	checkNorm.loadSettings(file)
	if checkNorm.browser.sleepMinutes != 0 {
		t.Fatalf("invalid sleepMinutes 1441 normalized to %d, want 0", checkNorm.browser.sleepMinutes)
	}
}

func TestBrowserTabsPersistRestoreAcrossRestart(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")

	// Session 1: create groups + 3 tabs with distinct modes, pinned/muted/group/query/target.
	first, _, _ := newTestBrowserApp()
	first.loadSettings(file)
	first.setBrowserMode(true)
	first.browser.groups = []*browserTabGroup{
		{id: 3, name: "工作", colorHex: "#22c55e", collapsed: true},
		{id: 7, name: "追剧", colorHex: "#a855f7", collapsed: false},
	}
	first.browser.nextGroupID = 8

	t0 := first.browser.tabs[0]
	t0.pinned = true
	t0.groupID = 3
	t0.customTitle = "抖音猫猫"
	first.pages = append(first.pages, &page{title: "搜索：猫猫", grid: true, query: "猫猫"})

	t1 := first.openModeBrowserTab(modeBili, false)
	t1.muted = true
	t1.groupID = 7
	t1.customTitle = "B站Go教程"
	first.bili.stack = append(first.bili.stack, &biliPage{
		kind:    biliPageSearch,
		title:   "搜索：golang",
		query:   "golang",
		results: newBiliVideoList(),
	})

	t2 := first.openModeBrowserTab(modeYouTube, false)
	t2.customTitle = "YT Video"
	first.yt.player = &ytPlayer{video: yt.Video{ID: "dQw4w9WgXcQ", Title: "YT Video"}}
	first.yt.stack = append(first.yt.stack, &ytPage{
		kind:  ytPagePlayer,
		title: "YT Video",
		video: yt.Video{ID: "dQw4w9WgXcQ", Title: "YT Video"},
	})

	// Activate tab 1 (Bili) as the active tab before closing.
	first.activateBrowserTab(t1.id)
	flushTestSettings(t, first)

	// Session 2: cold restart (a.win == nil during loadSettings -> stashes pending restore).
	second, _, _ := newTestBrowserApp()
	second.loadSettings(file)
	if !second.browser.on || !second.browser.restoreSession {
		t.Fatalf("expected browser on & restoreSession true after loadSettings")
	}
	if !second.browser.pendingRestoreReady || len(second.browser.pendingRestoreTabs) != 3 {
		t.Fatalf("expected pending restore stashed before WhenReady, ready=%v tabs=%d", second.browser.pendingRestoreReady, len(second.browser.pendingRestoreTabs))
	}
	// Exporting before WhenReady must preserve the stashed session instead of clobbering it.
	preTabs, preGroups, preActive := second.browserExportSavedSession()
	if len(preTabs) != 3 || len(preGroups) != 2 || preActive != 1 {
		t.Fatalf("pre-ready export = (%d tabs, %d groups, active=%d), want (3, 2, 1)", len(preTabs), len(preGroups), preActive)
	}

	// Simulate WhenReady calling browserMaybeRestoreOnReady().
	second.browserMaybeRestoreOnReady()
	if second.browser.pendingRestoreReady {
		t.Fatal("pendingRestoreReady should be cleared after browserMaybeRestoreOnReady")
	}
	if len(second.browser.groups) != 2 {
		t.Fatalf("restored groups = %d, want 2", len(second.browser.groups))
	}
	if second.browser.nextGroupID <= 7 {
		t.Fatalf("nextGroupID = %d, want > 7", second.browser.nextGroupID)
	}
	if len(second.browser.tabs) != 3 {
		t.Fatalf("restored tabs = %d, want 3", len(second.browser.tabs))
	}
	if second.browserActiveIndex() != 1 {
		t.Fatalf("active index = %d, want 1", second.browserActiveIndex())
	}

	r0, r1, r2 := second.browser.tabs[0], second.browser.tabs[1], second.browser.tabs[2]
	if r0.mode != modeDouyin || !r0.pinned || r0.groupID != 3 || !r0.sleeping || r0.short != nil {
		t.Fatalf("restored background tab 0 mismatch: mode=%v pinned=%v group=%d sleeping=%v hasShort=%v", r0.mode, r0.pinned, r0.groupID, r0.sleeping, r0.short != nil)
	}
	if r1.mode != modeBili || !r1.muted || r1.groupID != 7 || r1.sleeping || second.mode != modeBili {
		t.Fatalf("restored active tab 1 mismatch: mode=%v muted=%v group=%d sleeping=%v appMode=%v", r1.mode, r1.muted, r1.groupID, r1.sleeping, second.mode)
	}
	if second.bili == nil || second.bili.top() == nil || second.bili.top().query != "golang" {
		t.Fatalf("expected active restored Bili tab to restore search query 'golang', got bili=%v", second.bili)
	}
	if r2.mode != modeYouTube || !r2.sleeping || r2.yt != nil {
		t.Fatalf("restored background tab 2 mismatch: mode=%v sleeping=%v hasYT=%v", r2.mode, r2.sleeping, r2.yt != nil)
	}

	// Sleeping tabs' saved Query/TargetID must survive re-export even before wakeup.
	reTabs, _, _ := second.browserExportSavedSession()
	if len(reTabs) != 3 || reTabs[0].Query != "猫猫" || reTabs[2].TargetID != "dQw4w9WgXcQ" {
		t.Fatalf("re-exported sleeping tab context lost: %+v", reTabs)
	}

	// Waking background tab 0 restores its Douyin query.
	second.activateBrowserTab(r0.id)
	second.browserApplyPendingActiveContext()
	if r0.sleeping {
		t.Fatal("expected activated tab 0 to be awake")
	}
	if second.query != "猫猫" {
		t.Fatalf("expected woke Douyin tab query '猫猫', got %q", second.query)
	}

	// Session 3: turning restoreSession OFF omits saved tabs for privacy and does not restore them.
	second.browser.restoreSession = false
	flushTestSettings(t, second)
	rawOff, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawOff), "browserSavedTabs") || strings.Contains(string(rawOff), "browserSavedGroups") {
		t.Fatalf("expected saved tabs/groups omitted when restoreSession=false, got:\n%s", string(rawOff))
	}
	third, _, _ := newTestBrowserApp()
	third.loadSettings(file)
	third.browserMaybeRestoreOnReady()
	if third.browser.restoreSession {
		t.Fatal("expected restoreSession=false on third launch")
	}
	if len(third.browser.tabs) != 1 {
		t.Fatalf("expected only 1 bootstrap tab when restoreSession=false, got %d", len(third.browser.tabs))
	}
}

func TestBrowserTabsPersistExtractAllModesAndCap(t *testing.T) {
	t.Parallel()
	a := &app{mode: modeDouyin}
	a.browser.on = true

	biliLive := &biliApp{
		live:  &biliLivePlayer{room: bili.LiveRoom{RoomID: 889900}},
		stack: []*biliPage{{kind: biliPageLive, live: bili.LiveRoom{RoomID: 889900}}},
	}
	ytSearch := &ytApp{
		stack: []*ytPage{{kind: ytPageSearch, query: "synthwave"}},
	}
	hgDetail := &hgApp{
		stack: []*hgPage{{kind: hgPageDetail, seriesID: "hg-101", series: hg.Series{ID: "hg-101"}}},
	}
	hgSearch := &hgApp{
		stack: []*hgPage{{kind: hgPageSearch, search: &hgSearchState{query: "甜宠"}}},
	}
	fqBook := &fqApp{
		stack: []*fqPage{{kind: fqPageDetail, detail: &fqDetailState{bookID: "fq-777", summary: fq.BookSummary{BookID: "fq-777"}}}},
	}
	fqSearch := &fqApp{
		stack: []*fqPage{{kind: fqPageSearch, search: &fqSearchState{query: "玄幻"}}},
	}
	rrSearch := &rrApp{
		stack: []*rrPage{{kind: rrPageSearch, query: "美剧"}},
	}
	tvSearch := &tvApp{
		stack: []*tvPage{{kind: tvPageSearch, search: &tvSearchState{query: "科幻"}}},
	}
	xmSearch := &xmApp{
		stack: []*xmPage{{kind: xmPageSearch, search: &xmSearchState{keyword: "郭德纲"}}},
	}
	plgMode := pluginMode("demo_plg")
	plgSearch := &pluginApp{
		id:    "demo_plg",
		stack: []*pluginPage{{kind: pluginPageSearch, query: "插件词"}},
	}

	a.browser.tabs = []*browserTab{
		nil, // skipped safely
		{id: 1, kind: browserTabMode, mode: modeBili, bili: biliLive},
		{id: 2, kind: browserTabMode, mode: modeYouTube, yt: ytSearch},
		{id: 3, kind: browserTabMode, mode: modeHongguo, hg: hgDetail},
		{id: 4, kind: browserTabMode, mode: modeHongguo, hg: hgSearch},
		{id: 5, kind: browserTabMode, mode: modeFanqie, fq: fqBook},
		{id: 6, kind: browserTabMode, mode: modeFanqie, fq: fqSearch},
		{id: 7, kind: browserTabMode, mode: modeRenren, rr: rrSearch},
		{id: 8, kind: browserTabMode, mode: modeTVBox, tv: tvSearch},
		{id: 9, kind: browserTabMode, mode: modeXimalaya, xm: xmSearch},
		{id: 10, kind: browserTabMode, mode: plgMode, pluginID: "demo_plg", plugin: plgSearch},
		{id: 11, kind: browserTabMode, mode: modeDouyin}, // nil short session: must not panic
	}
	a.browser.activeID = 5

	exported, _, activeIdx := a.browserExportSavedSession()
	if len(exported) != 11 {
		t.Fatalf("exported len = %d, want 11", len(exported))
	}
	if activeIdx != 4 {
		t.Fatalf("activeIdx = %d, want 4", activeIdx)
	}
	if exported[0].TargetID != "live:889900" {
		t.Fatalf("bili live target = %q, want live:889900", exported[0].TargetID)
	}
	if exported[1].Query != "synthwave" {
		t.Fatalf("yt query = %q, want synthwave", exported[1].Query)
	}
	if exported[2].TargetID != "hg-101" {
		t.Fatalf("hg detail target = %q, want hg-101", exported[2].TargetID)
	}
	if exported[3].Query != "甜宠" {
		t.Fatalf("hg query = %q, want 甜宠", exported[3].Query)
	}
	if exported[4].TargetID != "fq-777" {
		t.Fatalf("fq book target = %q, want fq-777", exported[4].TargetID)
	}
	if exported[5].Query != "玄幻" {
		t.Fatalf("fq query = %q, want 玄幻", exported[5].Query)
	}
	if exported[6].Query != "美剧" {
		t.Fatalf("rr query = %q, want 美剧", exported[6].Query)
	}
	if exported[7].Query != "科幻" {
		t.Fatalf("tv query = %q, want 科幻", exported[7].Query)
	}
	if exported[8].Query != "郭德纲" {
		t.Fatalf("xm query = %q, want 郭德纲", exported[8].Query)
	}
	if exported[9].Query != "插件词" || exported[9].PluginID != "demo_plg" {
		t.Fatalf("plugin saved tab = %+v", exported[9])
	}

	// Verify 30-tab cap.
	a.browser.tabs = nil
	for i := 1; i <= 40; i++ {
		a.browser.tabs = append(a.browser.tabs, &browserTab{id: uint64(i), kind: browserTabNew, mode: modeDouyin})
	}
	a.browser.activeID = 35
	capped, _, cappedActive := a.browserExportSavedSession()
	if len(capped) != browserMaxSavedTabs {
		t.Fatalf("capped len = %d, want %d", len(capped), browserMaxSavedTabs)
	}
	if cappedActive != 0 {
		t.Fatalf("out-of-range activeIdx = %d, want clamped 0", cappedActive)
	}
}

func TestBrowserTabsPersistMacCloseMenu(t *testing.T) {
	t.Parallel()
	mainWin := new(mygo.Window)
	childWin := new(mygo.Window)

	a, _, _ := newTestBrowserApp()

	closedWins := 0
	var lastClosed *mygo.Window
	closeSpy := func(w *mygo.Window) {
		closedWins++
		lastClosed = w
	}

	// 1. Classic mode: Cmd+W closes the window directly.
	if a.onMacCloseMenuWith(mainWin, closeSpy) {
		t.Fatal("classic mode should not intercept Cmd+W as tab close")
	}
	if closedWins != 1 || lastClosed != mainWin {
		t.Fatalf("classic mode closedWins=%d lastClosed=%p", closedWins, lastClosed)
	}

	// 2. Browser mode with 2 tabs: Cmd+W on main window closes active tab, NOT window.
	a.setBrowserMode(true)
	a.openModeBrowserTab(modeDouyin, false)
	if len(a.browser.tabs) != 2 {
		t.Fatalf("tabs = %d, want 2", len(a.browser.tabs))
	}
	if !a.onMacCloseMenuWith(nil, closeSpy) {
		t.Fatal("browser mode should intercept Cmd+W on main window")
	}
	if closedWins != 1 {
		t.Fatalf("main window should not be closed while closing a tab, closedWins=%d", closedWins)
	}
	if len(a.browser.tabs) != 1 {
		t.Fatalf("expected 1 tab remaining, got %d", len(a.browser.tabs))
	}

	// 3. Browser mode with child window focused: Cmd+W closes child window, leaves tabs untouched.
	a.win = mainWin
	if a.onMacCloseMenuWith(childWin, closeSpy) {
		t.Fatal("child window Cmd+W should not close a main browser tab")
	}
	a.win = nil
	if closedWins != 2 || lastClosed != childWin {
		t.Fatalf("expected child window closed, closedWins=%d lastClosed=%p", closedWins, lastClosed)
	}
	if len(a.browser.tabs) != 1 {
		t.Fatalf("tabs should be untouched after child window close, got %d", len(a.browser.tabs))
	}

	// 4. Browser mode with 1 mode tab: Cmd+W closes it (turns into sole New Tab), NOT window.
	if !a.onMacCloseMenuWith(nil, closeSpy) {
		t.Fatal("closing the last mode tab should be intercepted and leave a New Tab")
	}
	if closedWins != 2 || !a.browserActiveIsNewTab() || len(a.browser.tabs) != 1 {
		t.Fatalf("after closing last mode tab: closedWins=%d newTab=%v tabs=%d", closedWins, a.browserActiveIsNewTab(), len(a.browser.tabs))
	}

	// 5. Browser mode with sole New Tab: Cmd+W falls through and closes the window.
	a.win = mainWin
	if a.onMacCloseMenuWith(mainWin, closeSpy) {
		t.Fatal("sole New Tab should allow Cmd+W to close the window")
	}
	a.win = nil
	if closedWins != 3 || lastClosed != mainWin {
		t.Fatalf("expected main window closed on sole New Tab, closedWins=%d lastClosed=%p", closedWins, lastClosed)
	}
}

func TestBrowserTabsPersistSettingsUIControls(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 2)}})
	a.loadSettings(file)

	tt := ui.NewTester(func(c *ui.Context) {
		testViewMu.Lock()
		defer testViewMu.Unlock()
		a.view(c)
	}, 1100, 960)

	a.openSettings(settingsLook)
	// Filter settings to each persistence control so unrelated browser rows never push it past the 600px dialog.
	a.settingsQuery = "恢复上次"
	tt.Frame()

	if !a.browser.restoreSession || a.browser.autoPip || a.browser.sleepMinutes != 0 {
		t.Fatalf("initial browser prefs = restore:%v autoPip:%v sleep:%d", a.browser.restoreSession, a.browser.autoPip, a.browser.sleepMinutes)
	}

	if err := tt.Click("启动时恢复上次的标签页开关"); err != nil {
		t.Fatalf("click browserRestoreSession: %v; texts=%q", err, tt.Texts())
	}
	tt.Frame()
	if a.browser.restoreSession {
		t.Fatal("expected restoreSession to toggle off")
	}

	a.settingsQuery = "悬浮小窗"
	tt.Frame()
	if err := tt.Click("切走播放标签时自动弹出小窗开关"); err != nil {
		t.Fatalf("click browserAutoPip: %v; texts=%q", err, tt.Texts())
	}
	tt.Frame()
	if !a.browser.autoPip {
		t.Fatal("expected autoPip to toggle on")
	}

	a.settingsQuery = "后台空闲"
	tt.Frame()
	if err := tt.Click("30 分钟"); err != nil {
		t.Fatalf("click 30 分钟: %v; texts=%q", err, tt.Texts())
	}
	tt.Frame()
	if a.browser.sleepMinutes != 30 {
		t.Fatalf("expected sleepMinutes=30, got %d", a.browser.sleepMinutes)
	}

	flushTestSettings(t, a)
	next := &app{}
	next.loadSettings(file)
	if next.browser.restoreSession {
		t.Fatal("expected reloaded restoreSession=false")
	}
	if !next.browser.autoPip {
		t.Fatal("expected reloaded autoPip=true")
	}
	if next.browser.sleepMinutes != 30 {
		t.Fatalf("expected reloaded sleepMinutes=30, got %d", next.browser.sleepMinutes)
	}
}

func TestBrowserTabsPersistVolumeScaleRoundTrip(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")

	first, _, _ := newTestBrowserApp()
	first.loadSettings(file)
	first.setBrowserMode(true)

	t0 := first.browser.tabs[0] // default 1.0 -> omitted
	t1 := first.openModeBrowserTab(modeBili, false)
	first.setBrowserTabVolumeScale(t1.id, 0.5)
	t2 := first.openModeBrowserTab(modeYouTube, false)
	first.setBrowserTabVolumeScale(t2.id, 0.25)
	t3 := first.openModeBrowserTab(modeXimalaya, false)
	first.setBrowserTabVolumeScale(t3.id, 1.0) // explicit 1.0 -> omitted

	exported, groups, activeIdx := first.browserExportSavedSession()
	if len(exported) != 4 {
		t.Fatalf("exported len = %d, want 4", len(exported))
	}
	if exported[0].VolumeScale != 0 {
		t.Fatalf("default volumeScale should be omitted (0), got %v", exported[0].VolumeScale)
	}
	if exported[1].VolumeScale != 0.5 {
		t.Fatalf("tab 1 volumeScale = %v, want 0.5", exported[1].VolumeScale)
	}
	if exported[2].VolumeScale != 0.25 {
		t.Fatalf("tab 2 volumeScale = %v, want 0.25", exported[2].VolumeScale)
	}
	if exported[3].VolumeScale != 0 {
		t.Fatalf("1.0 volumeScale should be omitted (0), got %v", exported[3].VolumeScale)
	}

	// Persist to disk and restore into a fresh app.
	flushTestSettings(t, first)

	second, _, _ := newTestBrowserApp()
	second.loadSettings(file)
	second.browserMaybeRestoreOnReady()
	if len(second.browser.tabs) != 4 {
		t.Fatalf("restored tabs = %d, want 4", len(second.browser.tabs))
	}
	if browserTabVolumeScale(second.browser.tabs[0]) != 1.0 || second.browser.tabs[0].volumeScale != 0 {
		t.Fatalf("restored tab 0 scale = %v (raw %v), want 1.0 (0)", browserTabVolumeScale(second.browser.tabs[0]), second.browser.tabs[0].volumeScale)
	}
	if browserTabVolumeScale(second.browser.tabs[1]) != 0.5 {
		t.Fatalf("restored tab 1 scale = %v, want 0.5", browserTabVolumeScale(second.browser.tabs[1]))
	}
	if browserTabVolumeScale(second.browser.tabs[2]) != 0.25 {
		t.Fatalf("restored tab 2 scale = %v, want 0.25", browserTabVolumeScale(second.browser.tabs[2]))
	}
	if browserTabVolumeScale(second.browser.tabs[3]) != 1.0 || second.browser.tabs[3].volumeScale != 0 {
		t.Fatalf("restored tab 3 scale = %v (raw %v), want 1.0 (0)", browserTabVolumeScale(second.browser.tabs[3]), second.browser.tabs[3].volumeScale)
	}

	// Direct browserRestoreSavedSession clamps extreme values safely.
	exported[0].VolumeScale = 0.01 // below min -> clamped to 0.1
	exported[3].VolumeScale = 1.5  // >= 0.999 -> normalized to 0 (1.0)
	second.browserRestoreSavedSession(exported, groups, activeIdx)
	if second.browser.tabs[0].volumeScale != 0.1 || browserTabVolumeScale(second.browser.tabs[0]) != 0.1 {
		t.Fatalf("expected low saved volumeScale clamped to 0.1, got raw=%v eff=%v", second.browser.tabs[0].volumeScale, browserTabVolumeScale(second.browser.tabs[0]))
	}
	if second.browser.tabs[3].volumeScale != 0 || browserTabVolumeScale(second.browser.tabs[3]) != 1.0 {
		t.Fatalf("expected >=1.0 saved volumeScale normalized to 0/1.0, got raw=%v eff=%v", second.browser.tabs[3].volumeScale, browserTabVolumeScale(second.browser.tabs[3]))
	}
	_ = t0
}
