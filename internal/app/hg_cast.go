package app

import (
	"context"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

func init() {
	enText["演职人员"] = "Cast & crew"
	enText["饰 %s"] = "as %s"
	enText["编剧"] = "Writer"
}

// hgLoadCast asks who made the drama on p (#1817).
func (a *app) hgLoadCast(p *hgPage, gen int, id string) {
	svc, ok := a.hg.svc.(hg.CastLister)
	if !ok {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
		cast, _ := svc.SeriesCast(ctx, id, 0, 100)
		cancel()
		a.post(func() {
			if p.gen == gen && len(cast) > 0 {
				p.cast = cast
				a.hg.saveDetailCache(p)
			}
		})
	}()
}

// hgDetailCast is a pill for each who made the drama, which opens their
// works: the two 主演 its detail names until the cast is here.
func (a *app) hgDetailCast(c *ui.Context, p *hgPage) {
	label, cast := "演职人员", p.cast
	if len(cast) == 0 {
		label = "主演"
		for _, name := range p.series.Actors {
			cast = append(cast, hg.Person{Name: name})
		}
	}
	if len(cast) == 0 {
		return
	}
	ui.Row(c.Key("hg-detail-actors")).Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl(label)).FontSize(12).FontWeight(boldWeight(600)).TextColor(pal.faint)
		for _, who := range cast {
			b := ui.ButtonBase(c.Key("actor:" + who.UserID + who.Name)).Height(26).PaddingX(10).Radius(13).Gap(4).
				AlignItems(ui.Center).FocusRing(false).Label(tl("演员 " + who.Name))
			b.Background(onOff(b.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder)
			b.Children(func() {
				rawText(c, who.Name).FontSize(12).TextColor(pal.text).SingleLine()
				if who.Role != "" {
					ui.Text(c, tl(who.Role)).FontSize(11).TextColor(pal.faint).SingleLine()
				}
			})
			if b.Clicked() {
				a.hgOpenPerson(who.UserID, who.Name, who.AvatarURL)
			}
		}
	})
}
