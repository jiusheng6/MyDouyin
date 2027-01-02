package app

import (
	"context"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
)

// biliSeasonSub is whether the account subscribes to a 合集, for every player
// of a video in it (#1972).
type biliSeasonSub struct {
	on   bool
	busy bool // being changed
	gen  int  // drops an answer asked for before a change
}

// biliSeasonSubOf is the 合集 of bp's subscription, asked for once per video.
func (a *app) biliSeasonSubOf(bp *biliPlayer, svc bili.SeasonSubscriptionService) *biliSeasonSub {
	b, id := a.bili, bp.detail.Season.ID
	sub := b.seasonSubs[id]
	if sub == nil {
		if b.seasonSubs == nil {
			b.seasonSubs = map[int64]*biliSeasonSub{}
		}
		sub = &biliSeasonSub{}
		b.seasonSubs[id] = sub
	}
	if bp.seasonSub == sub || !bp.detailLoaded || !b.signedIn {
		return sub
	}
	bp.seasonSub = sub
	gen, bvid := sub.gen, bp.video.BVID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), biliRequestTimeout)
		on, err := svc.SeasonSubscribed(ctx, bvid)
		cancel()
		a.postTab(b, func() {
			if err == nil && sub.gen == gen {
				sub.on = on
			}
		})
	}()
	return sub
}

func (a *app) biliToggleSeasonSub(bp *biliPlayer, sub *biliSeasonSub, svc bili.SeasonSubscriptionService) {
	if !a.biliRequireLogin("请先扫码登录 B 站账号") || sub.busy {
		return
	}
	b, id, on := a.bili, bp.detail.Season.ID, !sub.on
	sub.busy = true
	sub.gen++
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), biliRequestTimeout)
		err := svc.SubscribeSeason(ctx, id, on)
		cancel()
		a.postTab(b, func() {
			sub.busy = false
			if a.bili != b || b.seasonSubs[id] != sub { // another account's by now
				return
			}
			if err != nil {
				a.biliNotify(bp, err.Error())
				return
			}
			sub.on = on
			if b.mine != nil { // 我的 → 合集与订阅 lists it anew when next shown
				cols := &b.mine.collections
				cols.gen++
				cols.loaded, cols.loading, cols.err = false, false, ""
			}
			a.biliNotify(bp, onOff(on, "已订阅合集，可在「我的 → 合集与订阅」里查看", "已取消订阅合集"))
		})
	}()
}

// biliSeasonSubPill subscribes to the 合集 of bp, or takes it off again.
func (a *app) biliSeasonSubPill(c *ui.Context, bp *biliPlayer) {
	svc, ok := a.bili.svc.(bili.SeasonSubscriptionService)
	if !ok || bp.detail.Season.ID <= 0 {
		return
	}
	sub := a.biliSeasonSubOf(bp, svc)
	label := onOff(sub.on, "已订阅", "订阅合集")
	btn := ui.ButtonBase(c.Key("bili-season-sub")).Height(22).PaddingX(9).Radius(11).Shrink(0).Center().
		FocusRing(false).Disabled(sub.busy).Label(tl(label)).
		Tooltip(tl(onOff(sub.on, "点击取消订阅这个合集", "订阅后可在「我的 → 合集与订阅」里找到这个合集")))
	if sub.on {
		btn.Background(onOff(btn.Hovered(), pal.press, pal.hover))
	} else {
		btn.Background(onOff(btn.Hovered(), pal.accent.Alpha(0.9), pal.accent))
	}
	btn.Children(func() {
		ui.Text(c, tl(label)).FontSize(11).FontWeight(boldWeight(600)).TextColor(onOff(sub.on, pal.muted, white)).SingleLine()
	})
	if btn.Clicked() {
		a.biliToggleSeasonSub(bp, sub, svc)
	}
}
