package app

import "time"

// liveDMGrid records the pane geometry used to place the current messages.
// The user's display area limits the lanes available from either edge.
type liveDMGrid struct {
	width  float32
	rows   int
	weight int
}

// A centered pin wider than its pane loses both ends. Let it cross the
// picture instead, retaining the original mode in case the pane is enlarged.
func (a *app) liveBulletForWidth(b dmBullet, width float32) dmBullet {
	if dmEffectiveMode(b.Mode) != 0 && width > 0 && a.danmakuText(b.Text).w+2*dmSpritePad > width {
		b.Mode = dmModeScroll
	}
	return b
}

// liveRowBusy checks other modes sharing a row. The shared scheduler
// handles separation between scrolling messages within that row.
func (f *dmField) liveRowBusy(lane int, mode uint8, at time.Duration) bool {
	top, bottom := lane, f.live.rows-1-lane
	if mode == dmModeBottom {
		top, bottom = bottom, top
	}
	if top < f.lanes && f.topPin[top].until > at || bottom < f.lanes && f.botPin[bottom].until > at {
		return true
	}
	if mode != 0 && top < f.lanes {
		tail := f.tail[top]
		return tail.used && tail.at+f.flight+f.linger > at
	}
	return false
}
