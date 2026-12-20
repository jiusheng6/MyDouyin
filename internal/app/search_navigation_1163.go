package app

import "strings"

func isShortSearchPage(p *page) bool {
	return p != nil && p.grid && strings.TrimSpace(p.query) != ""
}

func (a *app) canExitShortSearch() bool {
	return len(a.pages) > 1 && isShortSearchPage(a.cur())
}

// exitShortSearch removes the contiguous search pages above the page that was
// visible before the search sequence started. The ordinary Back button still
// pops one page at a time.
func (a *app) exitShortSearch() bool {
	if !a.canExitShortSearch() {
		return false
	}
	first := len(a.pages) - 1
	for first > 0 && isShortSearchPage(a.pages[first-1]) {
		first--
	}
	if first == 0 {
		return false
	}

	a.clearNavigationForward()
	for i := len(a.pages) - 1; i >= first; i-- {
		p := a.pages[i]
		for _, s := range p.list {
			if s != a.held {
				a.release(s)
			}
		}
	}
	a.pages = a.pages[:first]
	a.sheet = nil
	a.query, a.sugFor, a.sugs = "", "", nil
	a.cancelSuggestions()
	a.paused = a.cur().paused
	a.exitTheaterIfNotPlaying()
	a.fill()
	a.redraw()
	return true
}
