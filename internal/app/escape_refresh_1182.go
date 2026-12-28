package app

func (a *app) refreshAtEscapeRoot() bool {
	if !a.escapeRefresh || a.clear || a.settingsOpen {
		return false
	}
	switch a.mode {
	case modeDouyin, modeTikTok:
		if len(a.pages) != 1 || a.cur() == nil {
			return false
		}
		a.refreshKey()
		return true
	case modeBili:
		if a.bili == nil || len(a.bili.stack) != 0 {
			return false
		}
		a.biliRefreshKey()
		return true
	case modeYouTube:
		if a.yt == nil || len(a.yt.stack) != 0 {
			return false
		}
		a.ytRefreshKey()
		return true
	case modeHongguo:
		if a.hg == nil || len(a.hg.stack) != 0 {
			return false
		}
		a.hgRefreshRoot()
		return true
	case modeFanqie:
		if a.fq == nil || len(a.fq.stack) != 0 {
			return false
		}
		a.fqReloadMallTab()
		return true
	case modeRenren:
		if a.rr == nil || len(a.rr.stack) != 0 {
			return false
		}
		a.rrEnsureActiveLoaded()
		return true
	case modeTVBox:
		if a.tv == nil || len(a.tv.stack) != 0 {
			return false
		}
		a.tvEnsureActiveLoaded()
		return true
	case modeXimalaya:
		if a.xm == nil || len(a.xm.stack) != 0 {
			return false
		}
		a.xmEnsureActiveLoaded()
		return true
	case modeLive:
		if a.ml == nil {
			return false
		}
		a.liveRefreshStatuses()
		return true
	default:
		if a.mode.isPlugin() {
			if p := a.activePlugin(); p != nil && len(p.stack) == 0 {
				if fn := a.pluginReadingRefreshKey(); fn != nil {
					fn()
					return true
				}
			}
		}
		return false
	}
}
