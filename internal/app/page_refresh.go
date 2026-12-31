package app

import (
	"fmt"
	"runtime"

	"douyin/internal/plugin"

	"github.com/egoist/mygo/ui"
)

var pageRefreshKeys = onOff(runtime.GOOS == "darwin", "F5 / ⌘R", "F5 / Ctrl+R")

// Resolve the visible list at activation time. A nil action means this is not
// a refreshable page (in particular, don't restart a player or rerun AI).
func (a *app) pageRefresh() (label string, busy bool, run func()) {
	switch a.mode {
	case modeDouyin, modeTikTok:
		return a.shortVideoPageRefresh()
	case modeHongguo:
		return a.hgPageRefresh()
	case modeBili:
		return a.biliPageRefresh()
	case modeLive:
		return a.livePageRefresh()
	case modeYouTube:
		return a.ytPageRefresh()
	case modeRenren:
		return a.rrPageRefresh()
	case modeTVBox:
		return a.tvPageRefresh()
	case modeFanqie:
		return a.fqPageRefresh()
	case modeXimalaya:
		return a.xmPageRefresh()
	default:
		if a.mode.isPlugin() {
			return a.pluginPageRefresh()
		}
	}
	return "", false, nil
}

func (a *app) shortVideoPageRefresh() (string, bool, func()) {
	if len(a.pages) == 0 || a.cur() == nil {
		return "", false, nil
	}
	p := a.cur()
	if a.isHome(p) {
		src := a.orbitSourcePage(a.orbit.source)
		if a.orbit.hidden || src == nil {
			return "", false, nil
		}
		return "换一批", a.orbit.pendingAdvance || len(src.list) == 0 && src.fetching, a.cycleOrbit
	}
	if a.isFeed(p) || p == a.ttFeed {
		if !p.grid || !p.playing {
			return onOff(p == a.nearby, "刷新同城", "刷新推荐"), p.verifying || p.fetching && len(p.list) == 0, func() { a.refresh(p) }
		}
	}
	if p.plays() || p.restart == nil {
		return "", false, nil
	}
	return onOff(p == a.live, "刷新列表", "刷新"), p.verifying || p.fetching && len(p.list) == 0, func() { a.refresh(p) }
}

func (a *app) pluginPageRefresh() (string, bool, func()) {
	p := a.activePlugin()
	if p == nil || p.inst == nil {
		return "", false, nil
	}
	busy := p.authLoading || p.logoutBusy
	if top := p.top(); top != nil {
		if top.kind == pluginPageSearch && top.search != nil {
			return "刷新", busy || top.search.loading, func() { a.pluginLoadSearchPage(p, top, false) }
		}
		return "", false, nil
	}
	switch p.root {
	case pluginRootWaterfall:
		if ch, ok := p.waterfallChannel(); ok {
			return "刷新", busy || p.wf.chansBusy || p.waterfallList(ch).loading, func() { a.pluginWaterfallRefresh(p, ch) }
		}
	case pluginRootHome:
		if p.hasCap(plugin.CapHome) {
			return "刷新", busy || p.homeLoading, func() { a.pluginLoadHomeFor(p, false) }
		}
	case pluginRootCatalog, pluginRootRanking:
		if list, _, _ := p.activeCatalog(); list != nil {
			return "刷新", busy || list.loading, func() { a.pluginLoadCatalogFor(p, false) }
		}
	case pluginRootShortDrama:
		return "刷新", busy || p.shortLoading, func() { a.pluginLoadShortDramaFor(p, false) }
	case pluginRootCalendar:
		return "刷新", busy || p.calLoading, func() { a.pluginLoadCalendarFor(p, true) }
	}
	return "", false, nil
}

func (a *app) refreshPageKey(c *ui.Context) {
	if c.ShortcutRepeated() || a.brandMenuOpen {
		return
	}
	_, busy, run := a.pageRefresh()
	// A plugin can own its toolbar (feed, gallery, reader). Use the same
	// fallback as browser reload without registering the shortcut twice.
	if run == nil && a.mode.isPlugin() {
		run = a.pluginActiveRefreshFunc()
	}
	if run != nil && !busy {
		a.pageRefreshPulse++
		run()
	}
}

// The refresh icon precedes hover-only siblings so moving the pointer to it
// never changes its position. A keyboard press spins the same glyph once.
func (a *app) pageRefreshButton(c *ui.Context) {
	label, busy, run := a.pageRefresh()
	if run == nil {
		return
	}
	hint := onOff(busy, "刷新中", label)
	draw := func(c *ui.Context, b ui.Element, icon *ui.SVG, size float32) ui.Element {
		return spinningRefreshWithKey(c, b, icon, size, a.pageRefreshPulse)
	}
	btn := iconButtonWith(c.Key("page-refresh"), iconRefresh, 16, onOff(busy, pal.accent, pal.muted), label, draw).
		Shrink(0).Tooltip(fmt.Sprintf("%s  %s", tl(hint), pageRefreshKeys)).Disabled(busy)
	if btn.Clicked() && !busy {
		run()
	}
}
