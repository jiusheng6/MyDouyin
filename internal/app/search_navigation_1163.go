package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// searchEntered reports Enter in in, a search box holding q, and takes the
// focus from the box as it searches: its dropdown shows while it is focused
// and would cover the results (#1485).
func searchEntered(c *ui.Context, in ui.Element, q string) bool {
	if !in.Submitted() || in.Composing() {
		return false
	}
	if strings.TrimSpace(q) != "" {
		dropFocus(c)
	}
	return true
}

// dropFocus takes the focus from what has it: it goes with a box gone in the
// next build.
func dropFocus(c *ui.Context) {
	ui.Box(c.Key("drop-focus")).Absolute().Size(0, 0).Focus(ui.FocusOptions{PreventScroll: true})
	c.Invalidate()
}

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
	a.query, a.sugFor, a.sugs = "", "", nil
	a.cancelSuggestions()
	a.uncover()
	a.fill()
	a.redraw()
	return true
}
