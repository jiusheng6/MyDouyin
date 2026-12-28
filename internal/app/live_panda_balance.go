package app

import (
	"context"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
)

// A balance belongs to one account pane only. Never carry it over on a
// route/account change, display it on the public player, or persist it.
type pandaBalanceState struct {
	generation uint64
	cancel     context.CancelFunc
	amount     *int64
	failed     bool
}

func (s *pandaBalanceState) reset() {
	if s.cancel != nil {
		s.cancel()
	}
	*s = pandaBalanceState{generation: s.generation + 1}
}

func (a *app) liveReadPandaBalance(l *liveApp) {
	b, svc := &l.pandaBalance, l.service()
	name, remote := l.pandaAccount(), l.pandaRemote.enabled
	if svc == nil || name == "" || b.cancel != nil {
		return
	}
	b.reset()
	gen := b.generation
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	b.cancel = cancel
	go func() {
		defer cancel()
		n, err := svc.PandaLiveBalance(ctx, name)
		a.post(func() {
			if l != a.ml || gen != b.generation {
				return
			}
			b.cancel = nil
			if name != l.pandaAccount() || remote != l.pandaRemote.enabled {
				b.reset()
				return
			}
			if err != nil || n < 0 {
				b.failed = true
				return
			}
			b.amount = &n
		})
	}()
}

func (a *app) livePandaBalanceRow(c *ui.Context, l *liveApp) {
	b := &l.pandaBalance
	ui.Row(c).AlignItems(ui.Center).Gap(10).Padding(9, 12).Radius(10).Background(pal.well).Children(func() {
		ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconHeartFill).Size(15, 15).TextColor(ui.Hex("#ec4168"))
			ui.Text(c, tl(onOff(l.pandaRemote.enabled, "远程爱心余额", "本机爱心余额"))).FontSize(13).FontWeight(550).TextColor(pal.text)
		})
		if b.amount != nil {
			rawText(c, strconv.FormatInt(*b.amount, 10)).FontSize(18).FontWeight(boldWeight(700)).TextColor(pal.strong)
		}
		label := onOff(b.cancel != nil, "查询中…", onOff(b.amount != nil || b.failed, "刷新余额", "查看余额"))
		if ui.Button(c.Key("panda-read-balance"), tl(label)).Disabled(b.cancel != nil || l.pandaChecking()).Clicked() {
			a.liveReadPandaBalance(l)
		}
	})
	if b.failed {
		ui.Text(c, tl("余额暂不可用")).FontSize(12).TextColor(pal.muted)
	}
}
