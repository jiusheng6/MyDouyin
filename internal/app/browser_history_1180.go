package app

// browser_history_1180.go keeps the side-button navigation path shared by
// Browser Tab Mode and the classic single-window mode. Browser tabs already
// own their forward stack. Classic mode needs the same snapshot when one of
// its existing per-mode back stacks is popped.

func (a *app) sideNavigationEnabled() bool {
	return !a.mouseSideNavigationConfigured || a.mouseSideNavigation
}

func (a *app) clearNavigationForward() {
	if a.browser.on {
		if t := a.browserActiveTab(); t != nil {
			t.forward = nil
		}
		return
	}
	delete(a.classicForward, a.mode)
}

func (a *app) pushClassicForward(entry browserTabForwardEntry) {
	if a.classicForward == nil {
		a.classicForward = make(map[appMode][]browserTabForwardEntry)
	}
	stack := append(a.classicForward[a.mode], entry)
	if len(stack) > browserMaxForwardHistory {
		stack = stack[len(stack)-browserMaxForwardHistory:]
	}
	a.classicForward[a.mode] = stack
}

func (a *app) classicCanGoForward() bool {
	return len(a.classicForward[a.mode]) > 0
}

func (a *app) classicGoBack() bool {
	switch a.mode {
	case modeDouyin, modeTikTok:
		if len(a.pages) == 0 {
			return false
		}
		p := a.cur()
		if p.grid && p.playing {
			a.pushClassicForward(browserTabForwardEntry{
				shortGridPlay:   true,
				shortGridPage:   p,
				shortGridIdx:    p.idx,
				shortGridPaused: a.paused,
			})
			a.back()
			return true
		}
		if len(a.pages) <= 1 {
			return false
		}
		a.pushClassicForward(browserTabForwardEntry{shortPage: p})
		a.back()
		return true

	case modeBili:
		if a.bili == nil || len(a.bili.stack) == 0 {
			return false
		}
		a.pushClassicForward(browserTabForwardEntry{biliPage: a.bili.top()})
		a.biliPop()
		a.redraw()
		return true

	case modeYouTube:
		if a.yt == nil || len(a.yt.stack) == 0 {
			return false
		}
		a.pushClassicForward(browserTabForwardEntry{ytPage: a.yt.top()})
		a.ytPop()
		a.redraw()
		return true

	case modeHongguo:
		if a.hg == nil || len(a.hg.stack) == 0 {
			return false
		}
		a.pushClassicForward(browserTabForwardEntry{hgPage: a.hg.top()})
		a.hgPop()
		a.redraw()
		return true

	case modeFanqie:
		if a.fq == nil || len(a.fq.stack) == 0 {
			return false
		}
		a.pushClassicForward(browserTabForwardEntry{fqPage: a.fq.top()})
		a.fqPop()
		a.redraw()
		return true

	case modeRenren:
		if a.rr == nil || len(a.rr.stack) == 0 {
			return false
		}
		a.pushClassicForward(browserTabForwardEntry{rrPage: a.rr.top()})
		a.rrPop()
		a.redraw()
		return true

	case modeTVBox:
		if a.tv == nil || len(a.tv.stack) == 0 {
			return false
		}
		a.pushClassicForward(browserTabForwardEntry{tvPage: a.tv.top()})
		a.tvPop()
		a.redraw()
		return true

	case modeXimalaya:
		if a.xm == nil || len(a.xm.stack) == 0 {
			return false
		}
		a.pushClassicForward(browserTabForwardEntry{xmPage: a.xm.top()})
		a.xmPop()
		a.redraw()
		return true

	default:
		if a.mode.isPlugin() {
			p := a.activePlugin()
			if p == nil || len(p.stack) == 0 {
				return false
			}
			a.pushClassicForward(browserTabForwardEntry{pluginPage: p.top()})
			a.pluginPop()
			a.redraw()
			return true
		}
		return false
	}
}

func (a *app) classicGoForward() bool {
	if !a.classicCanGoForward() {
		return false
	}
	stack := a.classicForward[a.mode]
	entry := stack[len(stack)-1]
	stack[len(stack)-1] = browserTabForwardEntry{}
	a.classicForward[a.mode] = stack[:len(stack)-1]

	switch a.mode {
	case modeDouyin, modeTikTok:
		if entry.shortGridPlay {
			p := a.cur()
			if p == nil || !p.grid || p.playing || (entry.shortGridPage != nil && p != entry.shortGridPage) {
				return false
			}
			if entry.shortGridIdx >= 0 && (len(p.list) == 0 || entry.shortGridIdx < len(p.list)) {
				p.idx = entry.shortGridIdx
			}
			p.playing = true
			p.paused = entry.shortGridPaused
			a.sheet = nil
			a.paused = entry.shortGridPaused
			a.fill()
			a.redraw()
			return true
		}
		if entry.shortPage == nil {
			return false
		}
		a.cover(entry.shortPage)
		a.pages = append(a.pages, entry.shortPage)
		a.uncover()
		a.fill()
		a.redraw()
		return true

	case modeBili:
		if a.bili == nil || entry.biliPage == nil {
			return false
		}
		if entry.biliPage.kind == biliPagePlayer && entry.biliPage.video.BVID != "" && a.bili.svc != nil {
			a.biliOpenVideo(entry.biliPage.video)
		} else if entry.biliPage.kind == biliPageLive && entry.biliPage.live.RoomID > 0 && a.bili.svc != nil {
			a.biliOpenLive(entry.biliPage.live)
		} else {
			a.bili.stack = append(a.bili.stack, entry.biliPage)
			a.biliEnsureActiveLoaded()
		}
		a.redraw()
		return true

	case modeYouTube:
		if a.yt == nil || entry.ytPage == nil {
			return false
		}
		if entry.ytPage.kind == ytPagePlayer && entry.ytPage.video.ID != "" && a.yt.svc != nil {
			a.ytOpenVideo(entry.ytPage.video)
		} else {
			a.yt.stack = append(a.yt.stack, entry.ytPage)
			a.ytEnsureActiveLoaded()
		}
		a.redraw()
		return true

	case modeHongguo:
		if a.hg == nil || entry.hgPage == nil {
			return false
		}
		a.hg.stack = append(a.hg.stack, entry.hgPage)
		a.hgEnsureActiveLoaded()
		a.redraw()
		return true

	case modeFanqie:
		if a.fq == nil || entry.fqPage == nil {
			return false
		}
		a.fq.stack = append(a.fq.stack, entry.fqPage)
		a.fqEnsureActiveLoaded()
		a.redraw()
		return true

	case modeRenren:
		if a.rr == nil || entry.rrPage == nil {
			return false
		}
		a.rr.stack = append(a.rr.stack, entry.rrPage)
		a.rrEnsureActiveLoaded()
		a.redraw()
		return true

	case modeTVBox:
		if a.tv == nil || entry.tvPage == nil {
			return false
		}
		a.tv.stack = append(a.tv.stack, entry.tvPage)
		a.tvEnsureActiveLoaded()
		a.redraw()
		return true

	case modeXimalaya:
		if a.xm == nil || entry.xmPage == nil {
			return false
		}
		a.xm.stack = append(a.xm.stack, entry.xmPage)
		a.xmEnsureActiveLoaded()
		a.redraw()
		return true

	default:
		if a.mode.isPlugin() && entry.pluginPage != nil {
			if p := a.activePlugin(); p != nil {
				p.stack = append(p.stack, entry.pluginPage)
				a.pluginEnsureActiveLoaded()
				a.redraw()
				return true
			}
		}
		return false
	}
}

func (a *app) navigationGoBack() bool {
	if a.leaveLiveRoom() {
		return true
	}
	if a.browser.on {
		if a.browserTabGoBack() {
			return true
		}
	} else if a.classicGoBack() {
		return true
	}
	switch {
	case a.isShortVideo():
		return a.refreshHistoryGoBack()
	case a.mode == modeBili:
		return a.biliRefreshHistoryGoBack()
	case a.mode == modeYouTube:
		return a.ytRefreshHistoryGoBack()
	case a.mode == modeHongguo:
		return a.hgRefreshHistoryGoBack()
	}
	return false
}

func (a *app) navigationGoForward() bool {
	if a.browser.on {
		if a.browserTabGoForward() {
			return true
		}
	} else if a.classicGoForward() {
		return true
	}
	switch {
	case a.isShortVideo():
		return a.refreshHistoryGoForward()
	case a.mode == modeBili:
		return a.biliRefreshHistoryGoForward()
	case a.mode == modeYouTube:
		return a.ytRefreshHistoryGoForward()
	case a.mode == modeHongguo:
		return a.hgRefreshHistoryGoForward()
	}
	return false
}
