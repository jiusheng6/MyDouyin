package app

import "github.com/egoist/mygo/ui"

const (
	pluginStickyDefaultThreshold = float32(72)
	pluginStickyTopSnap          = float32(8)
	pluginStickyRevealDelta      = float32(12)
	pluginStickyHideDelta        = float32(12)
)

// pluginStickyBar drives reveal-on-scroll-up behavior for plugin catalog and
// sub-category filter strips. When at the top of the list the bar renders
// in-flow; scrolling down past the header hides it for maximum browsing space;
// scrolling upward reveals it as a floating overlay pinned to the top of the
// scroll viewport with zero layout jump.
type pluginStickyBar struct {
	headerH      float32
	lastY        float32
	downAcc      float32
	upAcc        float32
	revealed     bool
	pastHeader   bool
	resetPending bool
}

func (s *pluginStickyBar) reset() {
	if s == nil {
		return
	}
	s.lastY = 0
	s.downAcc = 0
	s.upAcc = 0
	s.revealed = false
	s.pastHeader = false
}

// applyPendingReset zeroes scroll before TrackScroll runs so resets triggered
// by a click in a floating overlay rendered after ui.Scroll always take effect
// on the next frame instead of being overwritten by the prior frame's layout.
func (s *pluginStickyBar) applyPendingReset(scroll *ui.ScrollState) {
	if s == nil || !s.resetPending {
		return
	}
	s.resetPending = false
	if scroll != nil {
		scroll.X = 0
		scroll.Y = 0
	}
}

func (s *pluginStickyBar) threshold() float32 {
	if s != nil && s.headerH > 0 {
		return max(float32(36), s.headerH)
	}
	return pluginStickyDefaultThreshold
}

func (s *pluginStickyBar) trackHeight(c *ui.Context, el ui.Element) {
	if s == nil || c == nil {
		return
	}
	if h := el.Bounds().H; h > 0 {
		s.headerH = h
	}
}

// update advances the sticky bar state from the current scroll offset.
// showOverlay is true when the floating sticky bar should be shown pinned at
// the top of the scroll viewport. hideInFlow is true when the in-flow bar
// should be replaced by a same-height spacer to preserve exact scroll geometry
// and avoid off-screen duplicate controls.
func (s *pluginStickyBar) update(scrollY float32) (showOverlay, hideInFlow bool) {
	if s == nil {
		return false, false
	}
	if scrollY < 0 {
		scrollY = 0
	}
	thresh := s.threshold()
	if scrollY <= pluginStickyTopSnap {
		s.lastY = scrollY
		s.downAcc = 0
		s.upAcc = 0
		s.revealed = false
		s.pastHeader = false
		return false, false
	}

	dy := scrollY - s.lastY
	s.lastY = scrollY

	if scrollY > thresh {
		s.pastHeader = true
	}
	if !s.pastHeader {
		return false, false
	}

	if dy > 0 {
		s.upAcc = 0
		s.downAcc += dy
		if s.downAcc >= pluginStickyHideDelta {
			s.revealed = false
		}
	} else if dy < 0 {
		s.downAcc = 0
		s.upAcc += -dy
		if s.upAcc >= pluginStickyRevealDelta {
			s.revealed = true
		}
	}

	if s.revealed {
		return true, true
	}
	return false, s.headerH > 0 && scrollY > thresh
}

func pluginResetScrollAndSticky(scroll *ui.ScrollState, sticky *pluginStickyBar) {
	if scroll != nil {
		scroll.X = 0
		scroll.Y = 0
	}
	if sticky != nil {
		sticky.reset()
		sticky.resetPending = true
	}
}

func pluginStickyBarContainer(c *ui.Context, key string, floating bool, padY, padX, gap, radius float32) ui.Element {
	el := ui.Column(c.Key(key)).Padding(padY, padX).Gap(gap).Radius(radius)
	if floating {
		el.Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 28, -8, pal.cardShadow)
	} else {
		el.Background(pal.raised).Border(1, pal.cardBorder)
	}
	return el
}

func pluginStickyOverlay(c *ui.Context, key string, left, right float32, sticky *pluginStickyBar, render func() ui.Element) {
	ui.Box(c.Key(key)).Absolute().Top(6).Left(left).Right(right).ZIndex(25).Children(func() {
		sticky.trackHeight(c, render())
	})
}
