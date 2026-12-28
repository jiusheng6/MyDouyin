package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
	"douyin/internal/hub"
)

// hgCardMenu is what a right click on a card of 追剧 offers, as a long press
// does on the phone (#1688).
type hgCardMenu struct {
	series hg.Series // what 查看详情, 追剧, 本地收藏 and 下载封面 are about
	season string    // which season that is, on the card of several
	known  bool      // false for a reservation the account gives no series of
	play   string    // empty while there is nothing to play
	start  func()
	drop   string // takes the card out of its list; empty when it cannot
	remove func()
}

// hgTrackCardMenu is the menu of g's card in 我的追剧 (tab 0) or 最近观看.
func (a *app) hgTrackCardMenu(tab int, g hgSeasonGroup[hgTrackEntry]) hgCardMenu {
	e := g.Primary.Item
	m := hgCardMenu{
		series: e.series(),
		season: onOff(g.MultiSeason(), g.Primary.SeasonLabel, ""),
		known:  true,
		play:   onOff(hgTrackGroupStatus(g) == hgTrackWatching, "继续播放", "立即播放"),
		start:  func() { a.hgOpenPlayer(hgTrackResume(g).series(), nil, 0) },
	}
	if tab == 1 {
		m.drop, m.remove = "删除记录", func() { a.hgRemoveHistory(e.SeriesID, e.InCloud) }
	}
	return m
}

// hgResCardMenu is the menu of g's card in 我的预约.
func (a *app) hgResCardMenu(h *hgApp, g hgSeasonGroup[hgReservation]) hgCardMenu {
	it := g.Primary.Item
	m := hgCardMenu{
		series: it.Series,
		season: onOff(g.MultiSeason(), hgFirstNonEmpty(g.Primary.SeasonLabel, it.SeasonLabel), ""),
		known:  it.Playable,
	}
	if it.Playable && it.Online {
		m.play, m.start = "立即播放", func() { a.hgOpenPlayer(it.Series, nil, 0) }
	}
	if (it.InLocal || (it.InCloud && h.auth.signedIn)) && !h.auth.resvDeleting[hgReservationCloudID(it)] {
		m.drop, m.remove = onOff(it.Online, "移除", "取消预约"), func() { a.hgDeleteReservation(it) }
	}
	return m
}

// hgCardContextMenu gives el the menu of its card, after the new-tab items
// when Browser Mode offers them.
func (a *app) hgCardContextMenu(el ui.Element, openInTab func(background bool), menu func() hgCardMenu) {
	a.browserCardInput(el, openInTab)
	el.ContextMenu(func(m *ui.Menu) {
		card := menu()
		s := card.series
		chosen := func(label string) bool {
			if card.season != "" {
				label = card.season + " · " + label
			}
			return m.Item(tl(label)).Chosen()
		}
		if a.browser.on && openInTab != nil {
			a.browserAddTabMenuItems(m, openInTab)
			m.Separator()
		}
		if card.play != "" && m.Item(tl(card.play)).Chosen() {
			card.start()
		}
		if card.known {
			if m.Item(tl("查看详情")).Chosen() {
				a.hgOpenDetail(s)
			}
			m.Separator()
			if on := hgIsFavorited(a.hg, s.ID); chosen(onOff(on, "取消追剧", "加入追剧")) {
				a.hgSetFavorite(s, !on)
			}
			if a.hub != nil && chosen(onOff(a.isLocalBookmarked(hub.Hongguo, s.ID), "取消本地收藏", "加入本地收藏")) {
				it := hub.Item{Source: hub.Hongguo, ID: s.ID, Title: s.Title, Cover: s.CoverURL, TotalEpisodes: s.EpisodeCount}
				a.toast = onOff(a.toggleLocalBookmark(it), "已加入本地收藏", "已取消本地收藏")
			}
		}
		if strings.TrimSpace(s.CoverURL) != "" && m.Item(tl("下载封面")).Chosen() {
			a.downloadCover(s.CoverURL, platformHongguo, s.Title, s.ID, a.hg.img.fetch)
		}
		if card.drop != "" {
			m.Separator()
			if chosen(card.drop) {
				card.remove()
			}
		}
	})
}
