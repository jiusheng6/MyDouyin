package app

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
)

// biliSeasonOrder is the 合集 of a player's video as B站 lists it and how it is
// put in order here (#1965). bp.detail.Season holds the episodes as shown, and
// as 上一集, 下一集 and 连播 step through them.
type biliSeasonOrder struct {
	source []bili.SeasonEpisode // in B站's order; nil when that is by publish time, or a time is missing
	byDate bool                 // what bp.detail.Season is in now
	ask    bool                 // the order has not been chosen yet
	open   bool                 // the dialog asking is up
}

func biliEpisodesByDate(a, b bili.SeasonEpisode) int { return a.PubDate.Compare(b.PubDate) }

// biliSeasonMisordered reports that an episode comes before one published
// earlier. Without every publish time there is no telling.
func biliSeasonMisordered(eps []bili.SeasonEpisode) bool {
	return !slices.ContainsFunc(eps, func(ep bili.SeasonEpisode) bool { return ep.PubDate.IsZero() }) &&
		!slices.IsSortedFunc(eps, biliEpisodesByDate)
}

// biliReadSeason takes the 合集 of bp's detail, just loaded: in the order
// chosen for it before, or else asking for one. A 播放列表 goes by an order of
// its own, so nothing is asked over it.
func (a *app) biliReadSeason(bp *biliPlayer) {
	bp.season = biliSeasonOrder{}
	sn := bp.detail.Season
	if sn == nil || !biliSeasonMisordered(sn.Episodes) {
		return
	}
	bp.season.source = sn.Episodes
	ask := !bp.hasPlaylist()
	bp.season.ask, bp.season.open = ask, ask
	a.biliSyncSeason(bp)
}

// biliSyncSeason puts bp's 合集 in the order chosen for it, here or in another
// window.
func (a *app) biliSyncSeason(bp *biliPlayer) {
	s := &bp.season
	if s.source == nil || bp.detail.Season == nil {
		return
	}
	byDate, chosen := a.biliSeasonByDate[bp.detail.Season.ID]
	if !chosen {
		return
	}
	s.ask, s.open = false, false
	if byDate == s.byDate {
		return
	}
	s.byDate = byDate
	sn := *bp.detail.Season // the one shown before may be another player's too
	sn.Episodes = s.source
	if byDate {
		sn.Episodes = slices.SortedStableFunc(slices.Values(s.source), biliEpisodesByDate)
	}
	bp.detail.Season = &sn
	bp.epsLocated = false
}

func (a *app) biliOrderSeason(bp *biliPlayer, byDate bool) {
	if bp.detail.Season == nil {
		return
	}
	if a.biliSeasonByDate == nil {
		a.biliSeasonByDate = map[int64]bool{}
	}
	a.biliSeasonByDate[bp.detail.Season.ID] = byDate
	a.biliSyncSeason(bp)
}

// biliSeasonOrderDialog asks once per 合集 whether to go by publish time.
// Shutting it without an answer leaves B站's order.
func (a *app) biliSeasonOrderDialog(c *ui.Context, bp *biliPlayer) {
	a.biliSyncSeason(bp)
	if !bp.season.ask {
		return
	}
	width, _ := c.Size()
	const ask = "检测到本合集顺序与发布时间不一致，是否按发布时间重排？"
	ui.DialogBase(c.Key("bili-season-order"), &bp.season.open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.5))
		panel.Width(min(400, width-32)).Radius(16).Padding(20).Gap(12).Background(pal.popover).Label(tl(ask))
		ui.Text(c, tl(ask)).FontSize(16).LineHeight(1.4).FontWeight(boldWeight(700)).TextColor(pal.strong)
		ui.Text(c, tl("只在本机按从早到晚重排，连播也按新顺序；之后可在「选集」里随时切回原序。")).FontSize(13).LineHeight(1.5).TextColor(pal.muted)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c.Key("keep"), tl("否，保持原序")).Clicked() {
				a.biliOrderSeason(bp, false)
			}
			yes := ui.ButtonBase(c.Key("by-date")).Height(32).PaddingX(14).Radius(8).Center().Label(tl("是，重排"))
			yes.Background(onOff(yes.Hovered(), pal.accent.Alpha(0.88), pal.accent)).Children(func() {
				ui.Text(c, tl("是，重排")).FontSize(13).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
			})
			if yes.Clicked() {
				a.biliOrderSeason(bp, true)
			}
		})
	})
	if bp.season.ask && !bp.season.open {
		a.biliOrderSeason(bp, false)
	}
}

// biliSeasonHead stays over the side panel's list of a 合集, which opens at the
// video playing, its own head out of sight: its order and 订阅合集 (#1972).
func (a *app) biliSeasonHead(c *ui.Context, bp *biliPlayer) {
	note := fmt.Sprintf("共 %d 个视频", len(bp.detail.Season.Episodes))
	if bp.season.source != nil {
		note = onOff(bp.season.byDate, "合集按发布时间排列", "合集按 B 站原序排列")
	}
	ui.Row(c.Key("bili-season-head")).Padding(8, 18, 6, 18).Gap(8).Shrink(0).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl(note)).FontSize(12).TextColor(pal.muted).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		a.biliSeasonOrderPill(c, bp, pal)
		a.biliSeasonSubPill(c, bp)
	})
}

// biliSeasonOrderPill switches a 合集 out of order between publish time and
// B站's order, in the colors p of the 选集 it is over.
func (a *app) biliSeasonOrderPill(c *ui.Context, bp *biliPlayer, p palette) {
	if bp.season.source == nil {
		return
	}
	label := onOff(bp.season.byDate, "恢复原序", "按发布时间")
	b := ui.ButtonBase(c.Key("bili-season-order-pill")).Height(22).PaddingX(8).Radius(11).Shrink(0).
		AlignItems(ui.Center).FocusRing(false).Label(tl(label)).
		Tooltip(tl(onOff(bp.season.byDate, "现在按发布时间从早到晚排列，点击恢复 B 站的顺序", "现在是 B 站的顺序，点击按发布时间从早到晚排列")))
	b.Background(onOff(b.Hovered(), p.press, p.hover)).Children(func() {
		ui.Text(c, tl(label)).FontSize(11).FontWeight(500).TextColor(onOff(b.Hovered(), p.accent, p.text)).SingleLine()
	})
	if b.Clicked() {
		a.biliOrderSeason(bp, !bp.season.byDate)
	}
}
