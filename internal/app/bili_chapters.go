package app

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
)

func (a *app) biliToggleChaptersMenu(bp *biliPlayer) {
	if bp == nil || len(bp.chapters) == 0 {
		return
	}
	bp.chaptersOpen = !bp.chaptersOpen
	if bp.chaptersOpen {
		bp.chaptersReveal = true
		bp.qualityOpen, bp.speedOpen, bp.volumeOpen, bp.dmSettingsOpen, bp.subtitleOpen, bp.coinOpen = false, false, false, false, false, false
		bp.sponsor.menuOpen, bp.accel.menuOpen = false, false
	}
}

func (a *app) biliCloseChapters() {
	if a.bili != nil && a.bili.player != nil {
		a.bili.player.chaptersOpen = false
	}
}

// biliChaptersMenu draws the unified chapter split pill and scrollable chapter
// list popover for Bilibili videos that carry view_point chapters (#513).
func (a *app) biliChaptersMenu(c *ui.Context, bp *biliPlayer, at time.Duration, w float32) {
	if bp == nil || len(bp.chapters) == 0 {
		return
	}
	pos := at
	if !bp.dragging {
		pos = bp.currentPos()
	}
	items := make([]chapterItem, len(bp.chapters))
	for i, ch := range bp.chapters {
		items[i] = chapterItem{at: ch.From, title: ch.Title}
	}
	a.drawChaptersControl(c, chapterMenuConfig{
		keyPrefix: "bili",
		btnKey:    "bili-chapters",
		menuKey:   "bili-chapters-menu",
		listKey:   fmt.Sprintf("bili-chapters-list:%s:%d", bp.video.BVID, bp.currentCID()),
		items:     items,
		at:        pos,
		barW:      w,
		clockFn:   biliClock,
		open:      &bp.chaptersOpen,
		reveal:    &bp.chaptersReveal,
		onToggle:  func() { a.biliToggleChaptersMenu(bp) },
		onSeek:    func(target time.Duration) { a.biliSeek(bp, target) },
	})
}
