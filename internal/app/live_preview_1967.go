package app

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

// liveEntry is how the viewer came to a live room in a list (#1967).
type liveEntry uint8

const (
	livePreviewed liveEntry = iota // met while going through a feed
	liveEntered                    // entered from its preview, which leaving it goes back to
	livePicked                     // opened by hand, from its card
)

// livePreviews reports whether s, on p, is a live room 推荐 or another feed
// came to, shown from outside: its picture and sound play as a video's do,
// and its chat is neither read nor shown until the viewer enters it.
func (a *app) livePreviews(p *page, s *slot) bool {
	return a.mode == modeDouyin && s.v.Live != nil && s.liveEntry == livePreviewed &&
		a.inFeed(p) && !p.isLiveOnly() && !p.liveStrip
}

// livePreviewsSlot is livePreviews for a room whose page is not at hand.
func (a *app) livePreviewsSlot(s *slot) bool {
	return slices.ContainsFunc(a.pages, func(p *page) bool { return a.livePreviews(p, s) && slices.Contains(p.list, s) })
}

// enterLiveRoom goes into s from its preview. The stream plays on as it is;
// syncLiveRoom joins the room and opens its chat.
func (a *app) enterLiveRoom(s *slot) {
	s.liveEntry = liveEntered
	a.liveSkip = liveSkip{slot: s, nav: a.lastNav, kept: true}
	a.setClear(false)
	a.notes, a.dms, a.sheet = nil, nil, nil
	if s.opened() {
		a.noteLiveWatched(s)
	}
	if a.paused {
		a.toggle()
	}
}

// enteredLiveRoom is the room on show on p that was entered from its preview.
func (a *app) enteredLiveRoom(p *page) *slot {
	if a.mode != modeDouyin || !p.plays() || p.idx >= len(p.list) || p.list[p.idx].liveEntry != liveEntered {
		return nil
	}
	return p.list[p.idx]
}

// leaveLiveRoom goes back from a room to its preview, at the same place in
// the feed, and reports whether there was one to leave.
func (a *app) leaveLiveRoom() bool {
	if a.mode != modeDouyin || len(a.pages) == 0 {
		return false
	}
	s := a.enteredLiveRoom(a.cur())
	if s == nil {
		return false
	}
	s.liveEntry = livePreviewed
	s.clearDanmaku()
	a.closeLiveRoom()
	return true
}

// noteLiveWatched puts s in 观看历史, once.
func (a *app) noteLiveWatched(s *slot) {
	if !s.reported {
		s.reported = true
		a.recordDouyinLiveWatch(s.v)
	}
}

// livePreviewButton is the way into the room previewed, over its picture,
// which a click enters too. It stays as the controls hide.
func (a *app) livePreviewButton(c *ui.Context, s *slot, stageH, barH float32) {
	col := ui.Column(c.Key("live-preview")).Absolute().Left(0).Right(0).AlignItems(ui.Center).PassThrough()
	if stageH >= 520 {
		col.Bottom(barH + 112) // over the caption, under the mark of a pause
	} else {
		col.Top(0).Bottom(0).Justify(ui.Center)
	}
	col.Children(func() {
		b := ui.ButtonBase(c.Key("enter")).Row().Height(44).Padding(0, 18, 0, 10).Gap(10).Radius(22).AlignItems(ui.Center).
			FocusRing(false).Cursor(ui.CursorPointer).Label(tl("点击进入直播间")).Border(1, ui.RGBA(255, 255, 255, 0.22))
		b.Background(ui.RGBA(0, 0, 0, onOff[float32](b.Hovered(), 0.78, 0.6))).Children(func() {
			ui.Row(c).Height(24).PaddingX(9).Gap(5).Radius(12).AlignItems(ui.Center).Background(vid.accent).Children(func() {
				ui.Box(c).Size(6, 6).Radius(3).Background(white)
				ui.Text(c, tl("直播中")).FontSize(12).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
			})
			ui.Text(c, tl("点击进入直播间")).FontSize(14).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
		})
		if b.Clicked() {
			a.enterLiveRoom(s)
		}
	})
}
