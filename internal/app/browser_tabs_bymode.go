package app

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

// 按模式独立标签页 and 点视频在新标签页打开 (#1731). With the first, the tab bar
// and its keys take the tabs of the mode shown, and switching modes goes to
// the other mode's tabs instead of turning the tab into it. All tabs stay in
// browser.tabs; a 新标签页 is of the mode it was opened in.

// browserTabsBeside are the tabs in the bar with t.
func (a *app) browserTabsBeside(t *browserTab) []*browserTab {
	if !a.browser.byMode || t == nil {
		return a.browser.tabs
	}
	return slices.DeleteFunc(slices.Clone(a.browser.tabs), func(o *browserTab) bool { return o.mode != t.mode })
}

func (a *app) browserShownTabs() []*browserTab {
	return a.browserTabsBeside(a.browserActiveTab())
}

// browserLastUsed is the tab last shown of those ok takes, nil for none.
func (a *app) browserLastUsed(ok func(*browserTab) bool) *browserTab {
	var last *browserTab
	for _, t := range a.browser.tabs {
		if ok(t) && (last == nil || t.lastActiveAt.After(last.lastActiveAt)) {
			last = t
		}
	}
	return last
}

// browserTabAfter is the tab to show once t goes: its neighbor in the bar,
// or after a mode's last one, the tab last used of the others.
func (a *app) browserTabAfter(t *browserTab) *browserTab {
	beside := a.browserTabsBeside(t)
	if len(beside) > 1 {
		i := slices.Index(beside, t)
		return beside[onOff(i+1 < len(beside), i+1, i-1)]
	}
	return a.browserLastUsed(func(o *browserTab) bool { return o != t })
}

// browserShowMode goes to the tab of m last used, or a new one.
func (a *app) browserShowMode(m appMode) {
	if t := a.browserLastUsed(func(t *browserTab) bool { return t.kind == browserTabMode && t.mode == m }); t != nil {
		a.activateBrowserTab(t.id)
		return
	}
	a.openModeBrowserTab(m, false)
}

func (a *app) browserVideoTabs() bool { return a.browser.on && a.browser.videoTabs }

// browserHandleVideoClick is browserHandleCardClick for a video's card, whose
// plain click opens a tab too if so set.
func (a *app) browserHandleVideoClick(el ui.Element, openInTab func(background bool)) bool {
	if a.browserHandleCardClick(el, openInTab) {
		return true
	}
	if !a.browserVideoTabs() || openInTab == nil {
		return false
	}
	openInTab(false)
	return true
}

// browserOpenShortListTab plays list[i] in a new tab, with the rest of what
// its grid has loaded to go on to.
func (a *app) browserOpenShortListTab(title string, list []*slot, i int) {
	own := make([]*slot, len(list)) // the grid's slots stay with its tab
	for j, s := range list {
		own[j] = &slot{v: s.v, resolve: s.resolve}
	}
	t := a.openModeBrowserTab(a.mode, false)
	a.browserRunInTab(t, func() {
		a.open(&page{title: title, list: own, idx: i, done: true})
		a.pickLiveRoom(own[i])
		a.applyDefaultVideoPanel(own[i])
	})
}

// browserModeTabRows are the two switches, under 浏览器标签页模式 in 设置.
func (a *app) browserModeTabRows(s *settingsUI) {
	c := s.c
	s.row("按模式独立标签页", "标签栏只显示当前模式的标签页，切换模式时换成那个模式的一组。「全部标签页」里仍能看到所有模式的", func() {
		if ui.Switch(c.Key("browserTabsByMode"), &a.browser.byMode).Label(tl("按模式独立标签页开关")).Changed() {
			a.saveSettings()
			a.redraw()
		}
	})
	s.row("点视频在新标签页打开", "在抖音、TikTok、B 站、YouTube 和视频插件的列表里点视频时，新开标签页播放，列表留在原来的标签页", func() {
		if ui.Switch(c.Key("browserVideoTabs"), &a.browser.videoTabs).Label(tl("点视频在新标签页打开开关")).Changed() {
			a.saveSettings()
		}
	})
}

func init() {
	enText["按模式独立标签页"] = "Separate Tabs for Each Mode"
	enText["标签栏只显示当前模式的标签页，切换模式时换成那个模式的一组。「全部标签页」里仍能看到所有模式的"] = "The tab bar shows only the current mode's tabs, and switching modes switches to that mode's set. All Tabs still lists every mode's."
	enText["按模式独立标签页开关"] = "Separate tabs for each mode toggle"
	enText["点视频在新标签页打开"] = "Open Videos in a New Tab"
	enText["在抖音、TikTok、B 站、YouTube 和视频插件的列表里点视频时，新开标签页播放，列表留在原来的标签页"] = "Selecting a video in a Douyin, TikTok, Bilibili, YouTube or video plugin list plays it in a new tab. The list stays in its own tab."
	enText["点视频在新标签页打开开关"] = "Open videos in a new tab toggle"
	enText["已在后台打开，切到%s可以看到"] = "Opened in the background. Switch to %s to see it."
}
