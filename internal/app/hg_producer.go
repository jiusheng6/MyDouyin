package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

// hgTabProducers is the 出品方 tab of 追剧, beside those trackTab lists.
const hgTabProducers = 3

// hgDetailProducer is the 出品方 of the drama on p, without a name until known.
func hgDetailProducer(p *hgPage) hg.Producer {
	if p.series.ProducerID != "" {
		return hg.Producer{UserID: p.series.ProducerID, Name: p.series.Producer}
	}
	return hg.Producer{UserID: p.related.ProducerID, Name: p.related.Producer}
}

// producer is the 出品方 whose page p is.
func (p *hgPage) producer() hg.Producer {
	return hg.Producer{UserID: p.person.UserID, Name: p.person.Name}
}

func (a *app) hgOpenProducer(pr hg.Producer, avatar string) {
	h := a.ensureHG()
	p := &hgPage{
		kind:       hgPagePerson,
		title:      pr.Name,
		userID:     pr.UserID,
		person:     hg.Person{UserID: pr.UserID, Name: pr.Name, AvatarURL: avatar},
		isProducer: true,
		works:      newHGSeriesList(),
	}
	h.stack = append(h.stack, p)
	a.hgLoadPerson(p)
}

// hgShowProducer puts who, as the first page of works came with, on p.
func (h *hgApp) hgShowProducer(p *hgPage, who hg.Person, works []hg.Series) {
	if who.UserID != "" {
		p.person, p.title = who, who.Name
	}
	h.producers.Saw(p.producer(), p.person.AvatarURL, works)
}

func (a *app) hgFollowProducer(pr hg.Producer, avatar string, on bool) {
	if err := a.hg.producers.Follow(pr, avatar, on); err != nil {
		a.toast = "关注失败：" + err.Error()
		return
	}
	a.toast = onOff(on, "已关注出品方", "已取消关注")
}

func (a *app) hgProducerFollowButton(c *ui.Context, pr hg.Producer, avatar string) {
	on := a.hg.producers.Follows(pr)
	if a.hgPill(c, "hg-producer-follow", onOff(on, "已关注", "关注"), on) {
		a.hgFollowProducer(pr, avatar, !on)
	}
}

// hgDetailProducerLine is the line over a drama's title: its 出品方, which
// opens the 出品方's page, and how many seasons are out (#1815).
func (a *app) hgDetailProducerLine(c *ui.Context, p *hgPage) {
	pr := hgDetailProducer(p)
	if pr.Name == "" {
		return
	}
	ui.Row(c.Key("hg-detail-producer")).Gap(10).AlignItems(ui.Center).Children(func() {
		b := ui.ButtonBase(c.Key("open")).Row().Gap(5).AlignItems(ui.Center).Shrink(1).MinWidth(0).Radius(4).
			FocusRing(false).Label(tl("出品方 " + pr.Name))
		b.Children(func() {
			tone := onOff(b.Hovered(), pal.accent, pal.muted)
			ui.Text(c, tl("出品方")).FontSize(12.5).TextColor(tone).SingleLine().Shrink(0)
			rawText(c, pr.Name).FontSize(12.5).FontWeight(boldWeight(600)).TextColor(tone).SingleLine().Shrink(1).MinWidth(0)
			if n := hgDramaSizeOf(p.seasons).Seasons; n > 1 {
				ui.Text(c, tl(fmt.Sprintf("· 更新至 %d 季", n))).FontSize(12.5).TextColor(tone).SingleLine().Shrink(0)
			}
			ui.Icon(c, iconNext).Size(12, 12).TextColor(tone).Shrink(0)
		})
		if b.Clicked() {
			a.hgOpenProducer(pr, "")
		}
		a.hgProducerFollowButton(c, pr, "")
	})
}

// hgProducersLabel is the name of 追剧's 出品方 tab.
func hgProducersLabel(list []hg.FollowedProducer) string {
	if n := hg.CountNewProducers(list); n > 0 {
		return fmt.Sprintf("出品方 · %d 家上新", n)
	}
	if len(list) > 0 {
		return fmt.Sprintf("出品方 (%d)", len(list))
	}
	return "出品方"
}

// hgCheckProducers looks for new dramas of the 出品方 followed: every
// hgUpdateInterval while 追剧 shows, or at once by hand.
func (a *app) hgCheckProducers(now time.Time, manual bool) {
	h := a.hg
	if h == nil || h.svc == nil || h.producersBusy || !manual && now.Before(h.producersNext) || len(h.producers.List()) == 0 {
		return
	}
	h.producersBusy, h.producersNext = true, now.Add(hgUpdateInterval)
	svc := h.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
		n := h.producers.Check(ctx, svc)
		cancel()
		a.post(func() {
			h.producersBusy = false
			if manual {
				a.toast = onOff(n > 0, fmt.Sprintf("%d 家出品方上新", n), "出品方暂无上新")
			}
		})
	}()
}

// hgProducersView is 追剧 → 出品方, those followed.
func (a *app) hgProducersView(c *ui.Context, h *hgApp, list []hg.FollowedProducer) {
	if len(list) == 0 {
		ui.Column(c.Key("hg-producers-empty")).Grow(1).Center().Padding(24).Gap(8).Children(func() {
			ui.Icon(c, iconUser).Size(36, 36).TextColor(pal.faint)
			ui.Text(c, tl("还没有关注的出品方，在剧集详情页点击「关注」即可加入")).FontSize(13.5).TextColor(pal.muted)
		})
		return
	}
	ui.Row(c.Key("hg-producers-bar")).Height(36).Padding(2, 24+barGutter, 2, 24).AlignItems(ui.Center).Justify(ui.End).Children(func() {
		if ui.Button(c.Key("hg-producers-check"), tl(onOff(h.producersBusy, "检查中…", "检查更新"))).Disabled(h.producersBusy).Clicked() {
			a.hgCheckProducers(c.Now(), true)
		}
	})
	a.registerBackToTopList(&h.producersList)
	ui.List(c.Key("hg-producers"), &h.producersList, len(list), func(row int) {
		p := list[row]
		ui.Box(c).Padding(5, 24+barGutter, 5, 24).Children(func() {
			ui.Row(c.Key("hg-producer:"+p.UserID+":"+p.Name)).FillWidth().Padding(12, 14).Gap(14).Radius(12).
				AlignItems(ui.Center).Background(pal.raised).Border(1, pal.hairline).Children(func() {
				open := ui.ButtonBase(c.Key("open")).Row().Grow(1).Shrink(1).MinWidth(0).Gap(14).
					AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(rawStr(p.Name))
				open.Children(func() {
					a.hgAvatar(c, h, p.Avatar, p.Name, 48)
					rawText(c, p.Name).FontSize(14.5).FontWeight(boldWeight(600)).
						TextColor(onOff(open.Hovered(), pal.strong, pal.text)).SingleLine().Shrink(1).MinWidth(0)
					if p.New > 0 {
						hgTag(c, fmt.Sprintf("上新 %d 部", p.New), pal.accent)
					}
				})
				if open.Clicked() {
					a.hgOpenProducer(p.Producer, p.Avatar)
				}
				if ui.Button(c.Key("unfollow"), tl("取消关注")).Clicked() {
					a.hgFollowProducer(p.Producer, p.Avatar, false)
				}
			})
		})
	}).Grow(1).Padding(4, 0, 12, 0)
}

// hgProducerMeta is what a 出品方's page says beside its name.
func hgProducerMeta(who hg.Person) string {
	var parts []string
	if who.Followers > 0 {
		parts = append(parts, tl(fmt.Sprintf("%s 粉丝", biliCount(who.Followers))))
	}
	if who.HongguoID != "" {
		parts = append(parts, tl("红果号："+who.HongguoID))
	}
	return strings.Join(parts, " · ")
}
