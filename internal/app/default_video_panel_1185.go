package app

func (a *app) applyDefaultVideoPanel(s *slot) {
	if s == nil || s.v.Live != nil || a.clear || a.defaultVideoPanel == "" {
		return
	}
	var tab sheetTab
	switch normalizeDefaultVideoPanel(a.defaultVideoPanel) {
	case "comments":
		tab = sheetTabComments
	case "author":
		tab = sheetTabAuthor
	case "related":
		tab = sheetTabRelated
	default:
		return
	}
	if a.mode == modeDouyin || a.mode == modeTikTok {
		if a.tabShows(tab, s.v) {
			a.toggleVideoSheet(s, tab)
		}
	}
}
