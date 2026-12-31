package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

// plugin_video.go is the desktop surface for Manifest.Layout == LayoutVideo:
// a horizontal video community like AcFun, laid out like MyBili. Channels
// from the manifest fill the left sidebar and the home partition pills, each
// list is loaded through BrowseCatalog(Kind: channel.ID), and cards use 16:9
// covers with duration, view count, uploader name and the standard plugin
// player page on click.

type pluginVideoState struct {
	chanID string
	sort   string // "rankScore" (default) or "createTime"
	lists  map[string]*pluginCardList
}

func pluginIsVideo(p *pluginApp) bool {
	return p != nil && p.manifest.Layout == plugin.LayoutVideo
}

func pluginVideoChannels(p *pluginApp) []plugin.ChannelSpec {
	if p != nil {
		out := make([]plugin.ChannelSpec, 0, len(p.manifest.Channels))
		for _, ch := range p.manifest.Channels {
			if strings.TrimSpace(ch.ID) == "" {
				continue
			}
			if ch.ID == "home" || strings.EqualFold(ch.Kind, "grid") {
				out = append(out, ch)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return []plugin.ChannelSpec{{ID: "home", Title: "推荐", Kind: "grid"}}
}

func pluginVideoCurrentChannel(p *pluginApp) plugin.ChannelSpec {
	chs := pluginVideoChannels(p)
	if p != nil && p.video.chanID != "" {
		for _, ch := range chs {
			if ch.ID == p.video.chanID {
				return ch
			}
		}
	}
	return chs[0]
}

func pluginVideoSort(p *pluginApp) string {
	if p != nil && p.video.sort == "createTime" {
		return "createTime"
	}
	return "rankScore"
}

func pluginVideoList(p *pluginApp, channelID string) *pluginCardList {
	if p.video.lists == nil {
		p.video.lists = map[string]*pluginCardList{}
	}
	key := channelID + "\x00" + pluginVideoSort(p)
	l := p.video.lists[key]
	if l == nil {
		l = newPluginCardList()
		p.video.lists[key] = l
	}
	return l
}

func pluginVideoChannelIcon(p *pluginApp, ch plugin.ChannelSpec) *ui.SVG {
	if strings.TrimSpace(ch.Icon) != "" {
		if svg := pluginResolveCustomSVG(p, ch.Icon); svg != nil {
			return svg
		}
	}
	switch strings.ToLower(strings.TrimSpace(ch.ID)) {
	case "home":
		return iconCompass
	case "live":
		return iconLive
	case "anime":
		return iconDrama
	case "music":
		return iconFilm
	}
	if strings.EqualFold(ch.Kind, "live") {
		return iconLive
	}
	return iconGrid
}

func (a *app) pluginVideoEnsure(p *pluginApp) {
	if p == nil || p.inst == nil {
		return
	}
	ch := pluginVideoCurrentChannel(p)
	if p.video.chanID == "" {
		p.video.chanID = ch.ID
	}
	l := pluginVideoList(p, ch.ID)
	if !l.loaded && !l.loading && l.err == "" {
		a.pluginVideoLoad(p, ch, false)
	}
}

func (a *app) pluginVideoLoad(p *pluginApp, ch plugin.ChannelSpec, more bool) {
	if p == nil || p.inst == nil {
		return
	}
	l := pluginVideoList(p, ch.ID)
	if l.loading || (more && !l.hasMore) {
		return
	}
	reqPage := 1
	if more {
		reqPage = max(1, l.page)
	} else {
		l.reset()
	}
	l.loading = true
	l.err = ""
	gen := l.gen
	q := plugin.BrowseQuery{Kind: ch.ID, Page: reqPage, Limit: pluginCatalogPageLimit}
	if ch.ID != "live" {
		q.Sort = pluginVideoSort(p)
	}
	inst := p.inst
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
		res, err := inst.BrowseCatalog(ctx, q)
		cancel()
		a.post(func() {
			if !a.pluginAlive(p) || l.gen != gen {
				return
			}
			l.loading = false
			if err != nil {
				l.err = err.Error()
				return
			}
			l.loaded = true
			if aspect := pluginFirstNonEmpty(res.CardAspect, res.Aspect); aspect != "" {
				l.cardAspect = aspect
			}
			added := l.appendUnique(res.Cards)
			l.page = reqPage + 1
			l.hasMore = res.HasMore && added > 0
		})
	}()
}

func (a *app) pluginVideoSelectChannel(p *pluginApp, channelID string) {
	if p == nil {
		return
	}
	var ch plugin.ChannelSpec
	found := false
	for _, c := range pluginVideoChannels(p) {
		if c.ID == channelID {
			ch, found = c, true
			break
		}
	}
	if !found {
		return
	}
	samePage := len(p.stack) == 0 && p.root == pluginRootHome && p.video.chanID == ch.ID
	for len(p.stack) > 0 {
		a.pluginPopFor(p)
	}
	p.root = pluginRootHome
	p.video.chanID = ch.ID
	if samePage {
		a.pluginVideoLoad(p, ch, false)
		return
	}
	a.pluginVideoEnsure(p)
}

func (a *app) pluginVideoSelectSort(p *pluginApp, sort string) {
	if p == nil {
		return
	}
	if sort != "createTime" {
		sort = "rankScore"
	}
	if pluginVideoSort(p) == sort {
		return
	}
	p.video.sort = sort
	a.pluginVideoEnsure(p)
}

func (a *app) pluginVideoGridLayout(c *ui.Context) (inset float32, cols int, cardW, rowGap float32) {
	winW, _ := a.roomSize(c)
	avail := max(360, winW-a.pageLeft())
	inset = biliFeedMargin(avail)
	cols, spec := biliGridForWidth(avail, "medium", 0)
	inner := max(320, avail-inset*2-barGutter)
	cardW = max(120, (inner-spec.gap*float32(cols-1))/float32(cols))
	return inset, cols, cardW, spec.rowGap
}

func pluginVideoPill(c *ui.Context, key, label string, active bool) bool {
	btn := ui.ButtonBase(c.Key(key)).Height(32).PaddingX(13).Radius(16).
		Center().FocusRing(false).Label(tl(label)).Shrink(0)
	switch {
	case active:
		btn.Background(pal.accent.Alpha(0.18)).Border(1, pal.accent.Alpha(0.45))
	case btn.Hovered():
		btn.Background(pal.pillHoverBg)
	default:
		btn.Background(pal.pillBg)
	}
	btn.Children(func() {
		ui.Text(c, tl(label)).FontSize(13).FontWeight(boldWeight(onOff(active, 600, 500))).
			TextColor(onOff(active, pal.accent, pal.text)).SingleLine()
	})
	return btn.Clicked()
}

func (a *app) pluginVideoHomeView(c *ui.Context, p *pluginApp) {
	prefix := "pl-" + p.id
	chs := pluginVideoChannels(p)
	ch := pluginVideoCurrentChannel(p)
	l := pluginVideoList(p, ch.ID)
	inset, cols, cardW, rowGap := a.pluginVideoGridLayout(c)

	ui.Column(c.Key(prefix+"-video-bar-wrap")).Padding(6, inset+barGutter, 10, inset).Gap(10).Children(func() {
		ui.Row(c.Key(prefix + "-video-channel-bar")).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.ScrollHorizontal(c.Key(prefix + "-video-channel-pills")).Grow(1).MinWidth(0).Height(38).Gap(8).AlignItems(ui.Center).Children(func() {
				for _, item := range chs {
					itemID := item.ID
					lbl := pluginFirstNonEmpty(item.Title, item.ID)
					if pluginVideoPill(c, prefix+"-chpill:"+itemID, lbl, itemID == ch.ID) && itemID != ch.ID {
						a.pluginVideoSelectChannel(p, itemID)
					}
				}
			})
			if ch.ID != "live" && !strings.EqualFold(ch.Kind, "live") {
				curSort := pluginVideoSort(p)
				if pluginVideoPill(c, prefix+"-sort-hot", "热门", curSort == "rankScore") && curSort != "rankScore" {
					a.pluginVideoSelectSort(p, "rankScore")
				}
				if pluginVideoPill(c, prefix+"-sort-latest", "最新", curSort == "createTime") && curSort != "createTime" {
					a.pluginVideoSelectSort(p, "createTime")
				}
			}
			a.pluginRefreshBtn(c, prefix+"-video-refresh", l.loading, func() { a.pluginVideoLoad(p, ch, false) })
		})
	})

	a.registerBackToTopScroll(&l.scroll)
	ui.Scroll(c.Key(prefix+"-video-scroll:"+ch.ID+":"+pluginVideoSort(p))).Grow(1).Padding(4, inset+barGutter, 28, inset).
		TrackScroll(&l.scroll).Children(func() {
		ui.Column(c.Key(prefix + "-video-body")).Gap(14).AlignItems(ui.Stretch).Children(func() {
			a.pluginErrorBanner(c, prefix+":video", l.err, func() { a.pluginVideoLoad(p, ch, false) })
			if l.loading && len(l.items) == 0 {
				ui.Text(c, tl("正在加载视频…")).FontSize(13.5).TextColor(pal.muted).Padding(20, 0)
				return
			}
			if l.loaded && len(l.items) == 0 && l.err == "" {
				ui.Text(c, tl("该分区暂无视频")).FontSize(13.5).TextColor(pal.muted).Padding(20, 0)
				return
			}
			ui.Column(c.Key(prefix + "-video-grid")).Gap(rowGap).AlignItems(ui.Stretch).Children(func() {
				a.pluginCardGridWithAspect(c, p, prefix+"-video-cards", l.items, cols, cardW, l.cardAspect)
			})
			a.pluginLoadMoreBtn(c, prefix+":video", &l.auto, len(l.items), l.loading, l.hasMore, l.err, func() {
				a.pluginVideoLoad(p, ch, true)
			})
		})
	})
}

func (a *app) pluginVideoUserView(c *ui.Context, p *pluginApp, pg *pluginPage) {
	if pg == nil || pg.user == nil || pg.search == nil {
		return
	}
	up, l := pg.user, pg.search
	inset, cols, cardW, rowGap := a.pluginVideoGridLayout(c)
	prefix := "pl-" + p.id + "-video-user:" + up.who.ID
	a.registerBackToTopScroll(&l.scroll)

	ui.Scroll(c.Key(prefix+"-scroll")).Grow(1).Padding(8, inset+barGutter, 28, inset).
		TrackScroll(&l.scroll).Children(func() {
		ui.Column(c.Key(prefix + "-body")).Gap(rowGap).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c.Key(prefix+"-head-card")).Padding(16, 20).Gap(12).Radius(14).
				Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
				ui.Row(c).Gap(18).AlignItems(ui.Center).Children(func() {
					avatarURL, name := "", up.who.Name
					if up.prof != nil {
						avatarURL = up.prof.Avatar
						name = pluginFirstNonEmpty(up.prof.Name, name)
					}
					a.pluginAvatar(c, p, avatarURL, name, 72)
					ui.Column(c).Gap(5).Grow(1).Shrink(1).MinWidth(0).Children(func() {
						rawText(c, name).FontSize(20).FontWeight(boldWeight(700)).TextColor(pal.strong).SingleLine()
						if up.prof != nil {
							meta := []string{fmt.Sprintf("%s 粉丝", biliCount(up.prof.Fans))}
							if up.prof.Posts > 0 {
								meta = append(meta, fmt.Sprintf("%s 投稿", biliCount(up.prof.Posts)))
							}
							if loc := strings.TrimSpace(up.prof.Location); loc != "" {
								meta = append(meta, loc)
							}
							rawText(c, strings.Join(meta, " · ")).FontSize(12.5).TextColor(pal.faint).SingleLine()
							if desc := strings.TrimSpace(up.prof.Desc); desc != "" {
								rawText(c, desc).FontSize(12.5).LineHeight(1.45).TextColor(pal.muted).MaxLines(2)
							}
						} else if up.loading {
							ui.Text(c, tl("载入中…")).FontSize(12.5).TextColor(pal.muted)
						}
					})
				})
				a.pluginErrorBanner(c, prefix+":profile", up.err, func() { a.pluginLoadUserProfile(p, up) })
			})
			if up.prof != nil {
				for i := range l.items {
					if len(l.items[i].Actors) == 0 && up.prof.Name != "" {
						l.items[i].Actors = []string{up.prof.Name}
					}
					if l.items[i].AvatarURL == "" {
						l.items[i].AvatarURL = up.prof.Avatar
					}
					if l.items[i].AuthorID == "" {
						l.items[i].AuthorID = up.prof.ID
					}
				}
			}
			ui.Text(c, tl("投稿视频")).FontSize(16).FontWeight(boldWeight(700)).TextColor(pal.strong)
			a.pluginErrorBanner(c, prefix+":list", l.err, func() { a.pluginLoadSearchPage(p, pg, false) })
			if len(l.items) == 0 && l.loading {
				ui.Text(c, tl("正在加载视频…")).FontSize(13.5).TextColor(pal.muted).Padding(20, 0)
				return
			}
			if l.loaded && len(l.items) == 0 && l.err == "" {
				ui.Text(c, tl("还没有投稿视频")).FontSize(13.5).TextColor(pal.muted).Padding(20, 0)
				return
			}
			ui.Column(c.Key(prefix + "-grid")).Gap(rowGap).AlignItems(ui.Stretch).Children(func() {
				a.pluginCardGridWithAspect(c, p, prefix+"-cards", l.items, cols, cardW, l.cardAspect)
			})
			a.pluginLoadMoreBtn(c, prefix+":more", &l.auto, len(l.items), l.loading, l.hasMore, l.err, func() {
				a.pluginLoadSearchPage(p, pg, true)
			})
		})
	})
}

func pluginVideoCardUploader(card plugin.CatalogCard) string {
	for _, name := range card.Actors {
		if s := strings.TrimSpace(name); s != "" {
			return s
		}
	}
	return ""
}

func (a *app) pluginVideoCard(
	c *ui.Context,
	p *pluginApp,
	key string,
	card plugin.CatalogCard,
	cardW float32,
	badgeOverride string,
	onPick func(plugin.CatalogCard),
	openInTab func(background bool),
	scopeAspects ...string,
) {
	card = p.bindPoster(card)
	title := pluginFirstNonEmpty(card.Title, card.ID)
	posterH := pluginPosterHeight(p, card, cardW, scopeAspects...)
	isLive := plugin.IsLiveURLKind(card.ContentKind)
	uploader := pluginVideoCardUploader(card)

	cardBox := ui.Column(c.Key(key)).Width(cardW).Gap(6).AlignItems(ui.Stretch)
	var tabOpener func(bool)
	if p != nil && strings.TrimSpace(card.ID) != "" {
		if openInTab != nil {
			tabOpener = openInTab
		} else {
			tabOpener = func(bg bool) { a.browserOpenPluginCardTab(p.id, card, bg) }
		}
	}
	handled := a.browserHandleVideoClick
	if card.ContentKind == plugin.ContentKindList { // a list is no video
		handled = a.browserHandleCardClick
	}
	if p != nil {
		a.browserCardWithCoverMenu(cardBox, p.img, card.PosterURL, p.id, title, card.ID, tabOpener)
	} else if tabOpener != nil {
		a.browserCardGesture(cardBox, tabOpener)
	}

	cardBox.Children(func() {
		cover := ui.Box(c.Key(key + ":cover")).Width(cardW).Height(posterH).Radius(10).Clip().Background(pal.well)
		cover.Children(func() {
			coverBtn := ui.ButtonBase(c.Key("open")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
				FocusRing(false).Label(rawStr(title))
			a.browserCardInput(coverBtn, tabOpener)
			coverBtn.Children(func() {
				if p != nil && p.img != nil && card.PosterURL != "" {
					if bmp := p.img.getSized(card.PosterURL, coverEdge); bmp != nil {
						ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
					}
				}
				if isLive {
					ui.Row(c).Absolute().Top(8).Left(8).Height(21).PaddingX(7).Radius(5).AlignItems(ui.Center).
						Background(ui.Hex("#FD4C5D").Alpha(0.92)).Children(func() {
						ui.Text(c, tl("直播中")).FontSize(10.5).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
					})
				}
				bottomRight := badgeOverride
				if bottomRight == "" {
					if isLive {
						bottomRight = strings.TrimSpace(card.Remarks)
					} else if card.DurationSec > 0 {
						bottomRight = biliClock(pluginSecDuration(card.DurationSec))
					} else {
						bottomRight = strings.TrimSpace(card.TimeText)
					}
				}
				viewText := ""
				if !isLive && card.HeatValue > 0 {
					viewText = biliCount(int64(card.HeatValue))
				}
				if viewText != "" {
					ui.Row(c).Absolute().Left(8).Bottom(7).Height(20).PaddingX(5).Radius(4).Gap(3).
						AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.62)).Children(func() {
						ui.Icon(c, iconPlay).Size(9, 9).TextColor(white)
						rawText(c, viewText).FontSize(10.5).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
					})
				}
				if bottomRight != "" {
					ui.Row(c).Absolute().Right(6).Bottom(7).Height(20).PaddingX(6).Radius(4).
						AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.72)).Children(func() {
						rawText(c, bottomRight).FontSize(11).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
					})
				}
				watched := float32(0)
				switch {
				case card.ProgressPercent > 0:
					watched = float32(card.ProgressPercent / 100)
				case card.PositionSec > 0 && card.DurationSec > 0:
					watched = float32(card.PositionSec / card.DurationSec)
				case p.playsVideo() && !p.dramaPosters():
					watched = a.watchedOn(p.hubSource(), card.ID, 0)
				}
				a.watchBar(c, watched, pal.accent)
			})
			ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Radius(10).
				Border(1, onOff(cardBox.Hovered(), pal.accent.Alpha(0.4), pal.cardBorder)).PassThrough()
			if coverBtn.Clicked() && !handled(coverBtn, tabOpener) && onPick != nil {
				onPick(card)
			}
		})

		titleBtn := ui.ButtonBase(c.Key(key + ":title")).FillWidth().AlignItems(ui.Start).Justify(ui.Start).
			FocusRing(false)
		a.browserCardInput(titleBtn, tabOpener)
		titleBtn.Children(func() {
			ui.Box(c).MinHeight(38).Children(func() {
				rawText(c, title).FontSize(13.5).FontWeight(boldWeight(600)).LineHeight(1.4).
					TextColor(onOff(cardBox.Hovered() || titleBtn.Hovered(), pal.accent, pal.strong)).MaxLines(2)
			})
		})
		if titleBtn.Clicked() && !handled(titleBtn, tabOpener) && onPick != nil {
			onPick(card)
		}

		switch {
		case uploader != "" && card.AuthorID != "":
			upBtn := ui.ButtonBase(c.Key(key + ":up")).Row().Height(22).Justify(ui.Start).AlignItems(ui.Center).
				FocusRing(false).Shrink(1).MinWidth(0).Label(rawStr(uploader))
			upBtn.Children(func() {
				ui.Row(c).FillWidth().Gap(6).Justify(ui.Start).AlignItems(ui.Center).Children(func() {
					a.pluginAvatar(c, p, card.AvatarURL, uploader, 22)
					rawText(c, uploader).FontSize(12).TextColor(onOff(upBtn.Hovered(), pal.accent, pal.muted)).SingleLine().Shrink(1).MinWidth(0)
				})
			})
			if upBtn.Clicked() {
				a.pluginOpenUser(p, plugin.NoteUser{ID: card.AuthorID, Name: uploader})
			}
		case uploader != "":
			ui.Row(c).Height(22).Gap(6).AlignItems(ui.Center).Children(func() {
				a.pluginAvatar(c, p, card.AvatarURL, uploader, 22)
				rawText(c, uploader).FontSize(12).TextColor(pal.muted).SingleLine().Shrink(1).MinWidth(0)
			})
		default:
			if s := strings.TrimSpace(card.KindLabel); s != "" && s != "视频" {
				rawText(c, s).FontSize(12).TextColor(pal.muted).SingleLine().Shrink(1).MinWidth(0)
			}
		}
	})
}
