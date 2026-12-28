package app

import (
	"context"
	"fmt"
	"strconv"
	"time"

	livepkg "douyin/internal/live"
	"douyin/internal/live/pandalive"
	"github.com/egoist/mygo/ui"
)

type pandaProfilePanel struct {
	id, account             string
	remote, loading, failed bool
	cancel                  context.CancelFunc
	data                    pandalive.Profile
}

func pandaFanTerms(rule *pandalive.FanRule) string {
	if rule == nil || rule.Level <= 0 || rule.Hearts <= 0 || rule.Days <= 0 {
		return "平台未提供粉丝等级有效期"
	}
	return fmt.Sprintf("粉丝 %d 级 · 门槛 %d 爱心 · 有效期 %d 天", rule.Level, rule.Hearts, rule.Days)
}

func (l *liveApp) closePandaProfile() {
	if l.profile != nil {
		if m := l.bookmarks.menu; m != nil && m.key == pandaSaveKey("profile", l.profile.id) {
			l.bookmarks.menu = nil
		}
		l.profile.cancel()
		l.profile = nil
	}
}

func (a *app) openPandaProfile(l *liveApp, id string) {
	svc := l.service()
	if svc == nil || !livepkg.ValidPandaLiveID(id) {
		return
	}
	l.closePandaProfile()
	l.bookmarks.menu = nil
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	panel := &pandaProfilePanel{id: id, loading: true, cancel: cancel, remote: l.pandaRemote.enabled, account: l.pandaAccount()}
	l.profile = panel
	go func() {
		defer cancel()
		q, err := svc.PandaLiveProfile(ctx, id)
		a.post(func() {
			if a.ml != l || l.profile != panel {
				return
			}
			panel.loading = false
			panel.failed = err != nil || q.ID != id
			if !panel.failed {
				panel.data = q
			}
		})
	}()
}

func (a *app) pandaAvatarLink(c *ui.Context, l *liveApp, key, id, avatar, cover string, size float32) {
	b := ui.ButtonBase(c.Key(key+"-profile-avatar")).Size(size, size).Center().Shrink(0).Label(tl("查看主播资料")).Tooltip(tl("查看主播资料"))
	b.Children(func() { l.pandaAvatar(c, avatar, cover, size) })
	if b.Clicked() {
		a.openPandaProfile(l, id)
	}
}

func (a *app) pandaNameLink(c *ui.Context, l *liveApp, key, id, name string, enabled bool, ink ui.Color) {
	if !enabled {
		rawText(c, name).FontSize(13).FontWeight(boldWeight(650)).TextColor(ink).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		return
	}
	b := ui.ButtonBase(c.Key(key + "-profile-name")).Row().AlignItems(ui.Center).Justify(ui.Start).Grow(1).MinWidth(0).Shrink(1).Label(tl("查看主播资料")).Tooltip(tl("查看主播资料"))
	b.Children(func() {
		rawText(c, name).FontSize(13).FontWeight(boldWeight(650)).TextColor(onOff(b.Hovered(), pal.accent, ink)).SingleLine().Shrink(1).MinWidth(0)
	})
	if b.Clicked() {
		a.openPandaProfile(l, id)
	}
}

func (a *app) livePandaProfileDialog(c *ui.Context, l *liveApp) {
	p := l.profile
	if p.account != l.pandaAccount() || p.remote != l.pandaRemote.enabled {
		l.closePandaProfile()
		return
	}
	open := true
	w, h := c.Size()
	q := p.data
	ui.DialogBase(c.Key("panda-profile"), &open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.48))
		panel.Width(min(w-32, 410)).MaxHeight(h-32).Radius(16).Clip().Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 18, 50, -10, pal.cardShadow).Label(tl("主播资料"))
		ui.Column(c).Padding(18).Gap(14).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				pandaLogo(c, 18)
				ui.Text(c, "PandaLive").TextColor(pal.muted).FontSize(12).FontWeight(boldWeight(600)).Grow(1)
				if iconButton(c.Key("panda-profile-close"), iconClose, 15, pal.muted, "关闭").Clicked() {
					open = false
				}
			})
			if p.loading {
				ui.Text(c, tl("正在读取主播资料…")).TextColor(pal.muted)
				return
			}
			if p.failed {
				ui.Text(c, tl("主播资料暂不可用")).TextColor(pal.muted)
				if ui.Button(c.Key("profile-retry"), tl("重新加载")).Clicked() {
					a.openPandaProfile(l, p.id)
				}
				return
			}
			ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
				l.pandaAvatar(c, q.Avatar, "", 56)
				ui.Column(c).Gap(4).Grow(1).MinWidth(0).Children(func() {
					rawText(c, firstNonEmptyStr(q.Nick, p.id)).FontSize(18).FontWeight(boldWeight(700)).SingleLine().TextColor(pal.strong)
					rawText(c, "@"+p.id).FontSize(12).TextColor(pal.muted).SingleLine()
				})
				ch, _ := l.isChannelSubscribed(livepkg.PlatformPandaLive, p.id)
				a.pandaSaveButton(c, l, "profile", livepkg.SearchRoom{
					Platform: livepkg.PlatformPandaLive, RoomID: p.id, Anchor: firstNonEmptyStr(q.Nick, p.id),
					Avatar: q.Avatar, Title: q.Title, State: onOff(q.Live, livepkg.StateLive, livepkg.StateOffline),
					PandaRoomType: q.Kind, PasswordRequired: q.Password, PandaReplay: q.Replay,
				}, ch.ID)
			})
			if q.Fans != nil || q.Bookmarks != nil {
				ui.Row(c).Gap(14).AlignItems(ui.Center).Children(func() {
					stat := func(n *int64, label string) {
						if n != nil {
							ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
								rawText(c, strconv.FormatInt(*n, 10)).FontSize(15).FontWeight(boldWeight(650)).TextColor(pal.strong)
								ui.Text(c, tl(label)).FontSize(12).TextColor(pal.muted)
							})
						}
					}
					stat(q.Fans, "粉丝人数")
					stat(q.Bookmarks, "收藏人数")
				})
			}
			if q.Headline != "" && q.Headline != q.Nick {
				rawText(c, q.Headline).FontSize(13).FontWeight(boldWeight(600)).TextColor(pal.strong).MaxLines(2)
			}
			if q.About != "" && q.About != q.Headline {
				rawText(c, q.About).FontSize(13).TextColor(pal.muted).MaxLines(5).Tooltip(rawStr(q.About))
			}
			ui.Box(c).Height(1).Background(pal.hairline)
			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				if !q.Live {
					ui.Text(c, tl("未开播")).TextColor(pal.muted)
					return
				}
				if q.Replay || q.Hint != "" {
					pandaReplayBadge(c, q.Title, q.Replay)
				} else {
					ui.Text(c, tl("直播中")).FontSize(12).FontWeight(boldWeight(650)).TextColor(liveRailInk())
				}
				pandaRoomBadge(c, q.Kind, q.Password, false)
				if q.Viewers > 0 {
					ui.Icon(c, iconEye).Size(14, 14).TextColor(pal.muted)
					rawText(c, strconv.FormatInt(q.Viewers, 10)).FontSize(12).TextColor(pal.muted)
				}
			})
			if q.Live {
				if q.Kind == livepkg.PandaFan {
					ui.Text(c, tl(pandaFanTerms(q.FanRule))).FontSize(12).TextColor(pal.muted)
				}
				if q.Title != "" {
					rawText(c, q.Title).FontSize(13).TextColor(pal.strong).MaxLines(2)
				}
				if ui.Button(c.Key("panda-profile-watch"), tl(onOff(q.Replay, "查看录播", "进入直播间"))).Clicked() {
					open = false
					if !a.livePandaGate(l, q.Kind, q.Password) {
						a.liveSelectRoom(l.targetPlaySlot(), livepkg.PlatformPandaLive, p.id, q.Title, q.Nick, "", "")
					}
				}
			}
		})
	})
	if !open && l.profile == p {
		l.closePandaProfile()
	}
}
