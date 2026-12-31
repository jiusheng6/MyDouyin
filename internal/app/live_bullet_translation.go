package app

import (
	"strings"
	"time"

	"douyin/internal/aisub"
	"github.com/egoist/mygo/ui"
)

// Bound the extra delay even if the model is loading or busy with speech.
// Keep the original immutable until dispatch so its block words still apply.
const liveBulletWait = 900 * time.Millisecond

type liveHeldBullet struct {
	bullet dmBullet
	source string
}

func (a *app) liveQueueBullet(cell *liveCell, b dmBullet, source string) {
	if !a.chatWindowVisible(cell.owner) || !aisub.LocalSupported() || cell.paused {
		a.liveReleaseBullets(cell, nil, b.At)
		a.liveAppendBullet(&cell.liveChatFeed, b)
		return
	}
	if a.dmBlocked(b.Text) {
		return
	}
	if len(cell.heldBullets) == 0 {
		zh := liveChatReactionTranslation(source)
		if m := cell.chatTranslation; m != nil && zh == "" {
			zh = m.results[source]
		}
		if zh != "" || a.aiSub.cfg.HyMTDir == "" || liveChatSource(source) == "" {
			if zh != "" {
				b.Text = strings.TrimSuffix(b.Text, source) + zh
			}
			a.liveAppendBullet(&cell.liveChatFeed, b)
			return
		}
	}
	// Keep arrivals ordered, including Chinese messages between foreign ones.
	if len(cell.heldBullets) >= liveMaxCellMessages {
		cell.heldBullets = cell.heldBullets[1:]
	}
	cell.heldBullets = append(cell.heldBullets, liveHeldBullet{b, source})
}

func (a *app) liveTranslateBullets(c *ui.Context, layer ui.Element, cell *liveCell) {
	if cell == nil {
		return
	}
	var m *liveChatTranslation
	if a.aiSub.cfg.HyMTDir != "" && a.ml.showsDanmaku(cell) {
		m = a.liveTranslationView(layer, cell)
	} else if old := cell.chatTranslation; a.aiSub.cfg.HyMTDir == "" && old != nil && old.dir != "" {
		// The model directory can be cleared while only the overlay is visible.
		cell.stopChatTranslation()
	}
	if len(cell.heldBullets) == 0 {
		return
	}
	now := max(0, a.clockNow().Sub(cell.startedAt))
	if wait := a.liveReleaseBullets(cell, m, now); wait > 0 {
		c.After(wait)
	}
}

// Finalize each bullet exactly once, before measuring its width or assigning
// its lane. A later response may still update the drawer, never a flying line.
func (a *app) liveReleaseBullets(cell *liveCell, m *liveChatTranslation, now time.Duration) time.Duration {
	for len(cell.heldBullets) > 0 {
		held := cell.heldBullets[0]
		b, src := held.bullet, held.source
		if m != nil && m.dir != "" && src != "" && !m.failed {
			zh, done := m.results[src]
			left := b.At + liveBulletWait - now
			if !done {
				zh = liveChatReactionTranslation(src)
			}
			if !done && left > 0 && zh == "" && liveChatSource(src) != "" {
				if m.ready() {
					m.submit(a, src)
				}
				return left
			}
			if zh != "" && !a.dmBlocked(b.Text) {
				b.Text = strings.TrimSuffix(b.Text, src) + zh
			}
		}
		cell.heldBullets[0] = liveHeldBullet{}
		cell.heldBullets = cell.heldBullets[1:]
		b.At = max(b.At, min(now, b.At+liveBulletWait))
		a.liveAppendBullet(&cell.liveChatFeed, b)
	}
	return 0
}
