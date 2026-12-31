package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

// pluginTranscriptState backs the left-hand transcript reader of a podcast
// episode page. cues reuses subCue so activeCue, matchCues and copySubs apply.
type pluginTranscriptState struct {
	key     string
	cues    []subCue
	vendor  string
	loading bool
	loaded  bool
	err     string
	gen     int
	cancel  context.CancelFunc

	list        ui.ListState
	notesScroll ui.ScrollState
	query       string
	box         ui.Handle
	unfollow    bool
	shown       int
}

func (ts *pluginTranscriptState) stop() {
	if ts.cancel != nil {
		ts.cancel()
		ts.cancel = nil
	}
	if ts.loading {
		ts.gen++
		ts.loading = false
	}
}

func (ts *pluginTranscriptState) reset(key string) {
	ts.stop()
	ts.key = key
	ts.cues = nil
	ts.vendor = ""
	ts.loaded = false
	ts.err = ""
	ts.query = ""
	ts.unfollow = false
	ts.shown = -1
}

func (p *pluginApp) transcriptCapable() (plugin.Transcriber, bool) {
	if p == nil || p.inst == nil || !p.hasCap(plugin.CapTranscript) {
		return nil, false
	}
	tr, ok := p.inst.(plugin.Transcriber)
	return tr, ok
}

func (a *app) pluginLoadTranscript(p *pluginApp, pl *pluginPlayer, target string) {
	tr, ok := p.transcriptCapable()
	if !ok || pl == nil || target == "" {
		return
	}
	ts := &pl.transcript
	if ts.loading {
		return
	}
	if ts.cancel != nil {
		ts.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
	ts.cancel = cancel
	ts.loading = true
	ts.err = ""
	ts.gen++
	gen := ts.gen
	go func() {
		defer cancel()
		out, err := tr.Transcript(ctx, target)
		cues := make([]subCue, 0, len(out.Segments))
		if err == nil {
			for _, seg := range out.Segments {
				text := strings.TrimSpace(seg.Text)
				if text == "" {
					continue
				}
				start := time.Duration(seg.StartMs) * time.Millisecond
				if start < 0 {
					start = 0
				}
				end := time.Duration(seg.EndMs) * time.Millisecond
				cues = append(cues, subCue{Start: start, End: end, Text: text})
			}
		}
		a.postTab(p, func() {
			if !a.pluginAlive(p) || p.player != pl || ts.gen != gen {
				return
			}
			ts.cancel = nil
			ts.loading = false
			if err != nil {
				ts.err = strings.TrimPrefix(err.Error(), "Error: ")
				return
			}
			ts.cues = cues
			ts.vendor = out.VendorDeclaration
			ts.loaded = true
			if len(cues) == 0 && !pl.audioMainTouched {
				pl.audioMainTab = 1
			}
		})
	}()
}

// podcastTranscriptTarget identifies the playing episode for transcript and
// comment loads, preferring the episode token over the container's card ID.
func podcastTranscriptTarget(pl *pluginPlayer) string {
	if tok := strings.TrimSpace(pl.currentEpisodeToken()); tok != "" {
		return tok
	}
	return strings.TrimSpace(pl.card.ID)
}

func podcastTabPill(c *ui.Context, key, label, badge string, active bool) bool {
	b := ui.ButtonBase(c.Key(key)).Height(30).PaddingX(11).Radius(8).Gap(6).AlignItems(ui.Center).
		FocusRing(false).Cursor(ui.CursorPointer).Label(tl(label))
	if active {
		b.Background(pal.accent.Alpha(0.13))
	} else if b.Hovered() || b.FocusVisible() {
		b.Background(pal.hover)
	}
	b.Children(func() {
		ui.Text(c, tl(label)).FontSize(13).FontWeight(boldWeight(onOff(active, 700, 500))).
			TextColor(onOff(active, pal.accent, pal.muted)).SingleLine()
		if badge != "" {
			ui.Text(c, rawStr(badge)).FontSize(11).TextColor(onOff(active, pal.accent, pal.faint)).SingleLine()
		}
	})
	return b.Clicked()
}

// podcastTranscriptReading reports whether a podcast reading page is on
// screen, so syncWindowSize does not auto-switch small windows into the
// video-only theater chrome over a transcript.
func (a *app) podcastTranscriptReading() bool {
	if a == nil || a.theater {
		return false
	}
	p := a.activePlugin()
	if p == nil || p.player == nil {
		return false
	}
	pl := p.player
	if !pl.isAudioStage() || pl.isLive() {
		return false
	}
	_, ok := p.transcriptCapable()
	return ok
}

// pluginPodcastPlayerView renders non-live audio episodes that declare the
// transcript capability as a reading-first page: transcript or shownotes on
// the left over a fixed playback dock, and a tabbed 评论/推荐 (and 选集 when
// there are multiple episodes) rail on the right. It reports false to leave
// other players on their existing layout.
func (a *app) pluginPodcastPlayerView(c *ui.Context, p *pluginApp, pl *pluginPlayer, winW float32) bool {
	if p == nil || pl == nil || !pl.isAudioStage() || pl.isLive() {
		return false
	}
	if _, ok := p.transcriptCapable(); !ok {
		return false
	}
	prefix := "pl-" + p.id
	ts := &pl.transcript
	target := podcastTranscriptTarget(pl)
	if ts.key != target {
		ts.reset(target)
		if !pl.audioMainTouched { // the episode before had no transcript
			pl.audioMainTab = 0
		}
	}
	if !ts.loaded && !ts.loading && ts.err == "" {
		a.pluginLoadTranscript(p, pl, target)
	}

	var cm *pluginComments
	if _, ok := p.commentsCapable(); ok {
		if pl.comments == nil || pl.comments.workID != target {
			pl.comments = newPluginComments(target)
		}
		cm = pl.comments
	}
	if len(pl.episodes) <= 1 && pl.audioSideTab == 2 {
		pl.audioSideTab = 0
	}

	inset := pluginPageInset(winW)
	avail := winW - a.pageLeft() - 2*inset
	narrow := avail < 980
	drawerW := min(sideW(winW), max(float32(320), avail*0.34))

	root := ui.Box(c.Key(prefix + "-podcast-page")).Grow(1).MinHeight(0)
	root.Children(func() {
		ui.Row(c.Key(prefix+"-podcast-cols")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
			Padding(4, inset, 14, inset).Gap(14).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c.Key(prefix + "-podcast-main")).Grow(1).MinWidth(0).MinHeight(0).Gap(10).Children(func() {
				a.pluginPodcastHeader(c, p, pl)
				ui.Column(c.Key(prefix+"-podcast-card")).Grow(1).MinHeight(0).Radius(12).
					Background(pal.raised).Border(1, pal.cardBorder).Clip().Children(func() {
					ui.Row(c.Key(prefix+"-podcast-main-tabs")).Height(46).Padding(0, 8, 0, 12).Gap(6).AlignItems(ui.Center).Children(func() {
						if podcastTabPill(c, prefix+"-main-tab-transcript", "逐字稿", "", pl.audioMainTab == 0) {
							pl.audioMainTab = 0
							pl.audioMainTouched = true
						}
						if podcastTabPill(c, prefix+"-main-tab-notes", tl("简介"), "", pl.audioMainTab == 1) {
							pl.audioMainTab = 1
							pl.audioMainTouched = true
						}
						if ts.vendor != "" && pl.audioMainTab == 0 {
							ui.Spacer(c)
							rawText(c, ts.vendor).FontSize(11.5).TextColor(pal.faint).SingleLine().Shrink(1).MinWidth(0)
						}
					})
					ui.Box(c).Height(1).Background(pal.hairline)
					if pl.audioMainTab == 0 {
						a.pluginTranscriptReader(c, p, pl, prefix+"-ts")
					} else {
						a.pluginPodcastNotes(c, pl, prefix+"-notes")
					}
				})

				dock := ui.Box(c.Key(prefix + "-podcast-dock")).Height(68).Shrink(0).Radius(10).Clip().
					Background(ui.Hex("#0F172A"))
				dockW := dock.Bounds().W
				if dockW <= 0 {
					dockW = max(320, avail-drawerW-14)
				}
				dock.Children(func() {
					a.pluginControls(c, p, pl, pl.currentPos(), pl.duration(), dockW, 1, true, true)
				})
			})
			if !narrow && pl.drawerOpen {
				a.pluginPodcastSideRail(c, p, pl, cm, drawerW, prefix+"-rail")
			}
		})

		if narrow && pl.drawerOpen {
			backdrop := ui.Box(c.Key(prefix + "-podcast-rail-backdrop")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
				Background(ui.RGBA(0, 0, 0, 0.25)).ZIndex(40)
			backdrop.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputPointerDown {
					pl.drawerOpen = false
					return true
				}
				return false
			})
			overlayW := min(float32(380), max(float32(300), avail-24))
			ui.Column(c.Key(prefix + "-podcast-rail-overlay")).Absolute().Top(6).Right(inset).Bottom(14).
				Width(overlayW).ZIndex(41).Children(func() {
				a.pluginPodcastSideRail(c, p, pl, cm, overlayW, prefix+"-rail-float")
			})
		}
	})
	return true
}

func (a *app) pluginPodcastHeader(c *ui.Context, p *pluginApp, pl *pluginPlayer) {
	prefix := "pl-" + p.id
	card := pl.detail.Card
	if card.Title == "" {
		card = pl.card
	}
	title := pluginFirstNonEmpty(card.Title, pl.card.Title, pl.card.ID)
	posterURL := pluginFirstNonEmpty(card.PosterURL, pl.card.PosterURL)
	podName := ""
	if len(card.Actors) > 0 {
		podName = strings.TrimSpace(card.Actors[0])
	}
	if s := pl.detail.Social; s != nil && podName == "" {
		podName = strings.TrimSpace(s.AuthorName)
	}
	var meta []string
	if podName != "" {
		meta = append(meta, podName)
	}
	if d := strings.TrimSpace(pl.detail.EpisodeProgressText); d != "" && d != podName {
		meta = append(meta, d)
	}
	if tm := strings.TrimSpace(pluginFirstNonEmpty(card.TimeText, pl.card.TimeText)); tm != "" {
		meta = append(meta, tm)
	}

	_, canInteract := p.inst.(plugin.Interactor)
	showInteract := p.hasCap(plugin.CapInteract) && canInteract
	ui.Row(c.Key(prefix+"-podcast-head")).Padding(0, 4, 6, 4).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Box(c.Key(prefix+"-podcast-cover")).Size(56, 56).Shrink(0).Radius(10).Clip().Center().
			Background(pal.well).Border(1, pal.cardBorder).Children(func() {
			var bmp *ui.Bitmap
			if p.img != nil && posterURL != "" {
				bmp = p.img.get(posterURL)
			}
			if bmp != nil {
				ui.Image(c, bmp).Fill().Fit(ui.Cover).PassThrough()
			} else {
				renderRadioProceduralCover(c, prefix+"-podcast-art", card, 56, true)
			}
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
			rawText(c, title).FontSize(17.5).FontWeight(boldWeight(700)).LineHeight(1.3).TextColor(pal.strong).MaxLines(2)
			if len(meta) > 0 {
				rawText(c, strings.Join(meta, " · ")).FontSize(12).TextColor(pal.muted).SingleLine().Shrink(1).MinWidth(0)
			}
		})
		a.localBookmarkPill(c, prefix+"-head-local-fav", pluginPlayerBookmarkItem(p, pl), 28, false)
		if showInteract {
			collected := (pl.detail.Social != nil && pl.detail.Social.Collected) || (pl.card.Social != nil && pl.card.Social.Collected)
			colLbl := onOff(collected, "已收藏", "收藏")
			colBtn := ui.ButtonBase(c.Key(prefix + "-head-collect")).Height(26).PaddingX(9).Radius(6).
				AlignItems(ui.Center).FocusRing(false).Shrink(0).Disabled(pl.interactBusy[plugin.InteractCollect]).Label(tl(colLbl))
			if collected {
				colBtn.Background(pal.accent.Alpha(0.16)).Border(1, pal.accent.Alpha(0.45))
			} else {
				colBtn.Background(onOff(colBtn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder)
			}
			colBtn.Children(func() {
				ui.Text(c, tl(colLbl)).FontSize(11.5).FontWeight(boldWeight(600)).TextColor(onOff(collected, pal.accent, pal.text)).SingleLine()
			})
			if colBtn.Clicked() {
				a.pluginPlayerInteract(p, pl, plugin.InteractCollect)
			}

			watched := pl.detail.Card.Watched || pl.card.Watched || (pl.detail.Social != nil && pl.detail.Social.Liked)
			watchLbl := onOff(watched, "已看", "标记已看")
			watchBtn := ui.ButtonBase(c.Key(prefix + "-head-watched")).Height(26).PaddingX(9).Radius(6).
				AlignItems(ui.Center).FocusRing(false).Shrink(0).Disabled(pl.interactBusy[plugin.InteractWatched]).Label(tl(watchLbl))
			if watched {
				cOk := ui.Hex("#10B981")
				watchBtn.Background(cOk.Alpha(0.16)).Border(1, cOk.Alpha(0.45))
			} else {
				watchBtn.Background(onOff(watchBtn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder)
			}
			watchBtn.Children(func() {
				ui.Text(c, tl(watchLbl)).FontSize(11.5).FontWeight(boldWeight(600)).TextColor(onOff(watched, ui.Hex("#10B981"), pal.text)).SingleLine()
			})
			if watchBtn.Clicked() {
				a.pluginPlayerInteract(p, pl, plugin.InteractWatched)
			}
		}
	})
}

func (a *app) pluginPodcastSideRail(c *ui.Context, p *pluginApp, pl *pluginPlayer, cm *pluginComments, railW float32, key string) {
	ui.Column(c.Key(key)).Width(railW).FillHeight().MinHeight(0).Radius(12).
		Background(pal.raised).Border(1, pal.cardBorder).Shadow(0, 12, 32, -12, pal.cardShadow).Clip().Children(func() {
		ui.Row(c.Key(key+"-tabs")).Height(46).Padding(0, 6, 0, 10).Gap(4).AlignItems(ui.Center).Children(func() {
			var total int64
			if s := pl.detail.Social; s != nil {
				total = s.Comments
			}
			if cm != nil && int64(len(cm.items)) > total {
				total = int64(len(cm.items))
			}
			cmBadge := ""
			if total > 0 {
				cmBadge = count(int(min(total, 999)))
			}
			if podcastTabPill(c, key+"-tab-comments", tl("评论"), cmBadge, pl.audioSideTab == 0) {
				pl.audioSideTab = 0
			}
			relBadge := ""
			if len(pl.detail.Related) > 0 {
				relBadge = count(len(pl.detail.Related))
			}
			if podcastTabPill(c, key+"-tab-related", tl("推荐"), relBadge, pl.audioSideTab == 1) {
				pl.audioSideTab = 1
			}
			if len(pl.episodes) > 1 {
				if podcastTabPill(c, key+"-tab-episodes", tl("选集"), count(len(pl.episodes)), pl.audioSideTab == 2) {
					pl.audioSideTab = 2
				}
			}
			ui.Spacer(c)
			if iconButton(c.Key(key+"-close"), iconClose, 14, pal.muted, "收起侧栏").Clicked() {
				pl.drawerOpen = false
			}
		})
		ui.Box(c).Height(1).Background(pal.hairline)

		switch pl.audioSideTab {
		case 1:
			a.pluginPodcastRelatedTab(c, p, pl, railW, key+"-related")
		case 2:
			a.pluginPodcastEpisodesTab(c, p, pl, key+"-episodes")
		default:
			ui.Scroll(c.Key(key+"-comments-scroll")).Grow(1).MinHeight(0).Padding(12, 14, 16, 14).Children(func() {
				if cm != nil {
					a.pluginCommentsSection(c, p, cm, "")
				} else {
					ui.Text(c, tl("还没有评论，来抢沙发")).FontSize(12.5).TextColor(pal.muted)
				}
			})
		}
	})
}

func (a *app) pluginPodcastRelatedTab(c *ui.Context, p *pluginApp, pl *pluginPlayer, railW float32, key string) {
	ui.Scroll(c.Key(key+"-scroll")).Grow(1).MinHeight(0).Padding(12, 14, 16, 14).Gap(14).Children(func() {
		rel := pl.detail.Related
		switch {
		case len(rel) == 0 && pl.detailLoading:
			ui.Text(c, tl("正在加载相关推荐…")).FontSize(12.5).TextColor(pal.muted)
		case len(rel) == 0:
			ui.Text(c, tl("暂无相关推荐")).FontSize(12.5).TextColor(pal.muted)
		default:
			cols := 2
			cardW := max(80, (railW-30-barGutter-pluginPosterGap)/float32(cols))
			a.pluginCardGrid(c, p, key+"-grid", rel, cols, cardW)
		}
	})
}

func (a *app) pluginPodcastEpisodesTab(c *ui.Context, p *pluginApp, pl *pluginPlayer, key string) {
	ui.Scroll(c.Key(key+"-scroll")).Grow(1).MinHeight(0).Padding(8, 12, 12, 12).Gap(4).Children(func() {
		for i, ep := range pl.episodes {
			idx := i
			item := ep
			active := idx == pl.epIdx
			b := ui.ButtonBase(c.Key(fmt.Sprintf("%s-ep:%d", key, idx))).Row().Padding(9, 10).Gap(8).Radius(8).
				AlignItems(ui.Start).FocusRing(false).Cursor(ui.CursorPointer).Label(rawStr(item.Title)).Disabled(item.Locked)
			if active {
				b.Background(pal.accent.Alpha(0.12))
			} else if b.Hovered() {
				b.Background(pal.hover)
			}
			b.Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, rawStr(item.Title)).FontSize(12.5).MaxLines(2).LineHeight(1.4).
						FontWeight(boldWeight(onOff(active, 600, 400))).TextColor(onOff(active, pal.strong, onOff(item.Locked, pal.faint, pal.text)))
					meta := item.Note
					if item.DurationSec > 0 {
						meta = clock(time.Duration(item.DurationSec) * time.Second)
					}
					if active && meta != "" {
						meta += " · "
					}
					if active {
						meta += tl("正在播放")
					}
					if meta != "" {
						rawText(c, meta).FontSize(11).TextColor(onOff(active, pal.accent, pal.faint)).SingleLine()
					}
				})
			})
			if b.Clicked() {
				a.pluginPlayEpisodeFor(p, idx)
			}
		}
	})
}

func (a *app) pluginPodcastNotes(c *ui.Context, pl *pluginPlayer, key string) {
	desc := strings.TrimSpace(pluginFirstNonEmpty(pl.detail.Description, pl.detail.Card.Description, pl.card.Description))
	ui.Scroll(c.Key(key+"-scroll")).Grow(1).MinHeight(0).Padding(16, 20, 24, 20).TrackScroll(&pl.transcript.notesScroll).Children(func() {
		if desc == "" {
			ui.Text(c, tl("暂无简介")).FontSize(13).TextColor(pal.muted)
			return
		}
		rawText(c, desc).FontSize(14.5).LineHeight(1.7).TextColor(pal.text).Selectable()
	})
}

func (a *app) pluginTranscriptReader(c *ui.Context, p *pluginApp, pl *pluginPlayer, key string) {
	ts := &pl.transcript
	switch {
	case ts.loading && !ts.loaded:
		ui.Column(c).Grow(1).Center().Children(func() {
			ui.Text(c, tl("正在加载逐字稿…")).FontSize(13.5).TextColor(pal.muted)
		})
		return
	case ts.err != "" && len(ts.cues) == 0:
		ui.Column(c).Grow(1).Center().Padding(20, 28).Gap(12).Children(func() {
			rawText(c, ts.err).FontSize(13).LineHeight(1.5).TextColor(pal.muted).TextAlign(ui.Center)
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c.Key(key+"-retry"), tl("重试")).Clicked() {
					a.pluginLoadTranscript(p, pl, ts.key)
				}
				if ui.Button(c.Key(key+"-to-notes"), tl("查看简介")).Clicked() {
					pl.audioMainTab = 1
					pl.audioMainTouched = true
				}
			})
		})
		return
	case ts.loaded && len(ts.cues) == 0:
		ui.Column(c).Grow(1).Center().Gap(12).Children(func() {
			ui.Text(c, tl("本集暂无逐字稿")).FontSize(13.5).TextColor(pal.muted)
			if ui.Button(c.Key(key+"-empty-notes"), tl("查看简介")).Clicked() {
				pl.audioMainTab = 1
				pl.audioMainTouched = true
			}
		})
		return
	}

	ui.Row(c.Key(key+"-toolbar")).Height(44).Padding(0, 14).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Row(c.Key(key+"-find")).Grow(1).MinWidth(0).Height(30).PaddingX(10).Radius(8).AlignItems(ui.Center).
			Background(pal.searchTint).Border(1, onOff(c.Focused(ts.box), pal.focusBorder, pal.searchBorder)).Children(func() {
			ui.TextInputBase(c.Key(key+"-q"), &ts.query).Bind(&ts.box).Grow(1).Placeholder(tl("搜索逐字稿")).FontSize(12.5).Label(tl("搜索逐字稿"))
		})
		if strings.TrimSpace(ts.query) == "" {
			ui.Text(c, tl(fmt.Sprintf("共 %d 段", len(ts.cues)))).FontSize(11.5).TextColor(pal.faint).SingleLine().Shrink(0)
		}
		ui.Text(c, tl("自动跟随")).FontSize(12).TextColor(pal.muted).SingleLine()
		follow := !ts.unfollow
		if ui.Switch(c.Key(key+"-follow"), &follow).Label(tl("自动跟随")).Changed() {
			ts.unfollow, ts.shown = !follow, -1 // back to the passage playing at once
		}
		copyBtn := ui.ButtonBase(c.Key(key + "-copy")).Height(26).PaddingX(8).Radius(6).FocusRing(false).
			Label(tl("复制全文"))
		if copyBtn.Hovered() {
			copyBtn.Background(pal.hover)
		}
		copyBtn.Children(func() {
			ui.Text(c, tl("复制全文")).FontSize(11.5).TextColor(pal.muted).SingleLine()
		})
		if copyBtn.Clicked() {
			a.copySubs(ts.cues, false)
		}
	})
	ui.Box(c).Height(1).Background(pal.hairline)

	rows := matchCues(ts.cues, ts.query)
	if len(rows) == 0 {
		ui.Column(c).Grow(1).Center().Children(func() {
			ui.Text(c, tl("没有匹配的逐字稿")).FontSize(12.5).TextColor(pal.faint)
		})
		return
	}
	cur := activeCue(ts.cues, pl.currentPos())
	if strings.TrimSpace(ts.query) == "" && !ts.unfollow && cur >= 0 && cur != ts.shown {
		ts.list.ScrollTo(cur, ui.Center)
	}
	ts.shown = cur
	a.scrollables.addList(&ts.list)

	ui.List(c.Key(key+"-list"), &ts.list, len(rows), func(row int) {
		i := rows[row]
		cue, on := ts.cues[i], i == cur
		b := ui.ButtonBase(c.Key(fmt.Sprintf("%s-seg:%d", key, i))).Row().Gap(12).Padding(9, 10).Radius(10).
			FocusRing(false).Cursor(ui.CursorPointer).Label(rawStr(cue.Text))
		if on {
			b.Background(pal.accent.Alpha(0.12))
		} else if b.Hovered() || b.FocusVisible() {
			b.Background(pal.hover)
		}
		b.Children(func() {
			ui.Text(c, rawStr(clock(cue.Start))).FontSize(12).FontWeight(boldWeight(600)).
				TextColor(onOff(on, pal.accent, pal.faint)).Width(48).Shrink(0)
			ui.Text(c, rawStr(cue.Text)).FontSize(14).LineHeight(1.6).
				FontWeight(boldWeight(onOff(on, 600, 400))).TextColor(onOff(on, pal.strong, pal.text)).
				Grow(1).Shrink(1).MinWidth(0)
		})
		if b.Clicked() {
			a.pluginSeek(p, pl, cue.Start)
		}
	}).Grow(1).MinHeight(0).Padding(4, 10, 10, 10)
}
