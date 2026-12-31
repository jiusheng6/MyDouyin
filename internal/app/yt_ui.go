package app

import (
	"cmp"
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hub"
	"douyin/internal/yt"
)

// ytView renders MyYouTube with the app's floating glass left Dock, clean top
// bar, responsive 16:9 video feeds, channel pages, and native 16:9 watch page.
func (a *app) ytView(c *ui.Context) {
	y := a.ensureYT()
	a.ytEnsureActiveLoaded()

	_, winH := a.roomSize(c)
	ui.Box(c.Key("yt-root")).Fill().Children(func() {
		a.mainVideo.background(c, pal.bg)
		if a.theater && a.ytPlaying() {
			ui.Row(c.Key("yt-theater-row")).Fill().AlignItems(ui.Stretch).Children(func() {
				a.ytPlayerView(c, y, y.top())
			})
			a.ytDock(c, y, winH) // at the left edge (#890)
			return
		}
		a.ytDock(c, y, winH)
		a.topRight(c)
		ui.Column(c.Key("yt-shell")).Fill().Children(func() {
			a.ytTopBar(c, y)
			ui.Column(c.Key("yt-main-body")).Grow(1).MinHeight(0).PaddingStart(a.pageLeft()).Children(func() {
				if top := y.top(); top != nil {
					switch top.kind {
					case ytPageSearch:
						a.ytSearchView(c, y, top)
					case ytPagePlayer:
						a.ytPlayerView(c, y, top)
					case ytPageChannel:
						a.ytChannelView(c, y, top)
					}
					return
				}
				switch y.root {
				case ytRootExplore:
					a.ytExploreView(c, y)
				case ytRootSubs:
					a.ytSubsView(c, y)
				case ytRootLive:
					a.ytLiveView(c, y)
				case ytRootMine:
					a.ytMineView(c, y)
				default:
					a.ytHomeView(c, y)
				}
			})
		})
		a.renderDockBackToTop(c)
	})
}

func (a *app) ytDock(c *ui.Context, y *ytApp, winH float32) {
	a.modeDock(c, "yt-dock", modeYouTube, modeDockCatalogs[modeYouTube], winH, pal.accent, a.ytDockState(y))
}

func (a *app) ytDockState(y *ytApp) func(dockSpec) dockState {
	return func(sp dockSpec) dockState {
		if sp.id == dyDockDownloads {
			return dockState{on: y.downloadsOpen, click: func() { y.downloadsOpen = true }}
		}
		root := ytRootKind(sp.root)
		on := len(y.stack) == 0 && y.root == root
		return dockState{on: on, click: func() {
			if on {
				if _, busy, refresh := a.ytPageRefresh(); !busy && refresh != nil {
					refresh()
				}
			} else {
				a.ytSelectRoot(root)
			}
		}}
	}
}

func (a *app) ytTopBar(c *ui.Context, y *ytApp) {
	ui.Row(c.Key("yt-topbar")).Height(topBarHeight).Padding(0, 8, 0, brandBarLeft()).Gap(4).AlignItems(ui.Center).DragWindow().Children(func() {
		a.topLeft(c, "yt-top-left", func() {
			if top := y.top(); top != nil {
				if iconButton(c.Key("yt-back"), iconBack, 18, pal.muted, "返回").Clicked() {
					a.ytPop()
				}
				if top.kind == ytPagePlayer && iconButton(c.Key("yt-exit"), iconClose, 16, pal.muted, "退出播放").Clicked() {
					a.ytExitPlayer()
				}
				if top.kind != ytPagePlayer {
					ui.Text(c, tl(top.title)).FontSize(15).FontWeight(boldWeight(600)).TextColor(pal.text).SingleLine().Shrink(1).MinWidth(0).MaxWidth(240)
					a.pageRefreshButton(c)
				}
			} else {
				a.brandSwitcher(c)
			}
		})

		left, fieldW := a.searchField(c)
		focused := c.Focused(y.searchBox)
		field := ui.Row(c.Key("yt-search-field")).Absolute().Top(10).Left(left).Width(fieldW).Height(36).
			Radius(10).Padding(0, 4, 0, 14).Gap(6).AlignItems(ui.Center).
			Background(onOff(focused, pal.searchFocus, pal.searchTint)).
			Border(1, onOff(focused, pal.focusBorder, pal.searchBorder)).
			Shadow(0, 6, 18, -8, pal.searchShadow)
		y.searchFieldEl = field
		field.Children(func() {
			in := ui.TextInputBase(c.Key("yt-search"), &a.query).Bind(&y.searchBox).Grow(1).MinWidth(0).
				Placeholder(tl("搜索 YouTube 视频、频道或粘贴链接/ID")).FontSize(13.5).Label(tl("搜索 YouTube"))
			if searchEntered(c, in, a.query) {
				a.ytSearch(a.query)
			} else if in.Changed() {
				a.ytSuggest()
			}
			if a.query != "" {
				if iconButton(c.Key("yt-search-clear"), iconClose, 12, pal.muted, "清空搜索").Clicked() {
					a.query = ""
					a.cancelSuggestions()
					y.sugs, y.sugFor = nil, ""
				}
			}
			ui.Box(c).Width(1).Height(16).Background(pal.hairline)
			goBtn := ui.ButtonBase(c.Key("yt-go")).Height(30).PaddingX(12).Gap(5).Radius(7).
				AlignItems(ui.Center).FocusRing(false).Label(tl("搜索按钮"))
			if goBtn.Hovered() {
				goBtn.Background(pal.hover)
			}
			goBtn.Children(func() {
				ui.Icon(c, iconSearch).Size(14, 14).TextColor(onOff(goBtn.Hovered(), pal.accent, pal.text))
				if fieldW >= searchIconW {
					ui.Text(c, tl("搜索")).FontSize(13).FontWeight(boldWeight(600)).TextColor(onOff(goBtn.Hovered(), pal.accent, pal.text)).SingleLine()
				}
			})
			if goBtn.Clicked() {
				a.ytSearch(a.query)
			}
		})
	})
}

func (a *app) ytSearchList(c *ui.Context) {
	y := a.yt
	if y == nil {
		return
	}
	q := strings.TrimSpace(a.query)
	history := a.searchHistory(hub.YouTube)
	hasRecent := len(history.Searches(1)) > 0
	if q == "" && !hasRecent {
		return
	}
	var words []string
	if q != "" && q == y.sugFor {
		words = y.sugs[:min(10, len(y.sugs))]
	}
	if q != "" && len(words) == 0 && a.hub == nil {
		return
	}
	left, width, top := a.searchDropdownPosition(c, y.searchFieldEl)
	ui.Column(c.Key("yt-sug-list")).Absolute().Top(top).Left(left).Width(width).Padding(8, 6).Radius(10).
		Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 30, -6, pal.cardShadow).ZIndex(60).Children(func() {
		if q == "" {
			a.hubRecentRows(c, history, func(w string) {
				a.query = w
				a.ytSearch(w)
			})
		}
		for _, w := range words {
			row := ui.Row(c.Key("ytsug:" + w)).Height(34).PaddingX(10).Gap(10).Radius(6).AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(tl(w))
			row.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
					a.query = w
					a.ytSearch(w)
					return true
				}
				return false
			})
			if row.Hovered() {
				row.Background(pal.hover)
			}
			row.Children(func() {
				ui.Icon(c, iconSearch).Size(13, 13).TextColor(pal.faint)
				ui.Text(c, tl(w)).FontSize(13.5).TextColor(pal.text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
			})
		}
		a.hubEverywhereRow(c, q)
	})
}

func (a *app) ytErrorBanner(c *ui.Context, key, msg string, onRetry func()) {
	if msg == "" {
		return
	}
	ui.Row(c.Key("yt-err:"+key)).Padding(14, 16).Gap(12).Radius(10).AlignItems(ui.Center).
		Background(pal.raised).Border(1, pal.accent.Alpha(0.32)).Children(func() {
		ui.Text(c, tl(msg)).FontSize(13).TextColor(pal.text).MaxLines(3).Grow(1).Shrink(1).MinWidth(0)
		if ui.Button(c.Key("yt-proxy-cfg:"+key), tl("代理设置")).Clicked() {
			a.openSettings(settingsNetwork)
		}
		if ui.Button(c.Key("yt-retry:"+key), tl("重试")).Clicked() && onRetry != nil {
			onRetry()
		}
	})
}

func (a *app) ytNeedLoginCard(c *ui.Context, y *ytApp, title, desc string) {
	ui.Column(c.Key("yt-need-login")).Grow(1).Center().Padding(32).Children(func() {
		ui.Column(c).Width(420).Padding(24, 28).Gap(12).Radius(16).AlignItems(ui.Center).
			Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
			if youtubeLogo != nil {
				ui.Image(c, youtubeLogo).Size(36, 36).Radius(8)
			}
			ui.Text(c, tl(title)).FontSize(16).FontWeight(boldWeight(700)).TextColor(pal.strong)
			ui.Text(c, tl(desc)).FontSize(13).TextColor(pal.muted).TextAlign(ui.Center)
			ui.Row(c).Gap(10).Margin(6, 0, 0, 0).Children(func() {
				btn := ui.ButtonBase(c.Key("yt-need-login-btn")).Height(34).PaddingX(18).Radius(17).Center().FocusRing(false).Label(tl("登录 YouTube"))
				btn.Background(onOff(btn.Hovered(), pal.accent.Alpha(0.88), pal.accent)).Children(func() {
					ui.Text(c, tl("登录 YouTube")).FontSize(13).FontWeight(boldWeight(600)).TextColor(white)
				})
				if btn.Clicked() {
					a.ytOpenSyncLogin()
				}
			})
		})
	})
}

func (a *app) ytHomeView(c *ui.Context, y *ytApp) {
	winW, _ := a.roomSize(c)
	inset := pageMargin(winW - a.pageLeft())
	ui.Row(c.Key("yt-home-bar")).Height(48).Padding(4, inset+barGutter, 4, inset).Gap(12).AlignItems(ui.Center).Children(func() {
		title := onOff(y.signedIn, "为你推荐", "精选发现")
		sub := onOff(y.signedIn, "基于你的 YouTube 账号推荐", "登录 YouTube 账号可同步个性化首页与订阅")
		ui.Text(c, tl(title)).FontSize(17).FontWeight(boldWeight(700)).TextColor(pal.strong)
		ui.Text(c, tl(sub)).FontSize(12.5).TextColor(pal.faint).Grow(1).SingleLine()
		if !y.signedIn {
			if a.ytActionPill(c, "yt-home-login", "登录同步推荐", false) {
				a.ytOpenSyncLogin()
			}
		}
	})

	l := y.home
	inner := max(float32(480), winW-a.pageLeft()-inset*2-barGutter)
	cols := max(3, min(5, int((inner+20)/(260+20))))
	cardW := ytStripCardWidth(inner, cols)
	extraLive := []yt.Video(nil)
	if y.homeLive != nil {
		extraLive = y.homeLive.items
	}
	normal, shorts, live := ytHomeSectionData(l.items, extraLive)
	live = ytLiveShelfItems(live, max(12, cols*3))
	shorts = ytLimitShelfItems(shorts, max(18, cols*4))

	// Keep the Shorts and 直播 shelves rich on the first screen: mixed home
	// pages are mostly videos, so pull a few extra pages when Shorts are scarce
	// (bounded, stops at once there are enough items or the feed runs out).
	if l.loaded && !l.loading && l.hasMore && l.err == "" && y.homeFillPages < 8 && (len(shorts) < cols && !y.prefs.HideShorts || len(normal) < cols*2) {
		y.homeFillPages++
		a.ytLoadHome(false)
	}
	if !y.prefs.HideLive && y.homeLive != nil && y.homeLive.loaded && !y.homeLive.loading && y.homeLive.hasMore && y.homeLive.err == "" &&
		y.homeLiveFillPages < 3 && len(live) < 10 {
		y.homeLiveFillPages++
		a.ytLoadHomeLive(false)
	}

	type rowKind int
	const (
		rowHead rowKind = iota
		rowGrid
		rowStrip
		rowFoot
	)
	type homeRow struct {
		kind  rowKind
		sec   string
		items []yt.Video
	}
	var rows []homeRow
	var keys []string
	add := func(r homeRow, key string) {
		rows = append(rows, r)
		keys = append(keys, key)
	}

	topN := min(cols, len(normal))
	if topN > 0 {
		add(homeRow{kind: rowHead, sec: "normal"}, "head-normal")
		add(homeRow{kind: rowGrid, sec: "normal", items: normal[:topN]}, "grid-top")
	}
	if len(shorts) > 0 && !y.prefs.HideShorts {
		add(homeRow{kind: rowHead, sec: "shorts"}, "head-shorts")
		add(homeRow{kind: rowStrip, sec: "shorts"}, "strip-shorts")
	}
	if len(live) > 0 && !y.prefs.HideLive {
		add(homeRow{kind: rowHead, sec: "live"}, "head-live")
		add(homeRow{kind: rowStrip, sec: "live"}, "strip-live")
	}
	moreNormal := []yt.Video(nil)
	if len(normal) > topN {
		moreNormal = normal[topN:]
		add(homeRow{kind: rowHead, sec: "more"}, "head-more")
		for i := 0; i < len(moreNormal); i += cols {
			end := min(i+cols, len(moreNormal))
			add(homeRow{kind: rowGrid, sec: "more", items: moreNormal[i:end]}, fmt.Sprintf("grid-more:%d:%s", i, moreNormal[i].CardKey()))
		}
	}
	add(homeRow{kind: rowFoot}, "foot")

	l.list.KeepOffset = true
	l.list.Key = func(row int) any {
		if row >= 0 && row < len(keys) {
			return keys[row]
		}
		return row
	}
	a.registerBackToTopList(&l.list)

	ui.List(c.Key("yt-home-sections"), &l.list, len(rows), func(row int) {
		if row >= len(rows)-4 && l.loaded && l.hasMore && !l.loading && l.err == "" {
			a.ytLoadHome(false)
		}
		if row < 0 || row >= len(rows) {
			return
		}
		r := rows[row]
		switch r.kind {
		case rowHead:
			a.ytHomeShelfHeader(c, r.sec, inset)
		case rowGrid:
			ui.Row(c).FillWidth().Padding(0, inset+barGutter, 22, inset).Gap(20).AlignItems(ui.Start).Children(func() {
				for j := range cols {
					if j < len(r.items) {
						a.ytVideoCard(c.Key(fmt.Sprintf("%d:%s", j, r.items[j].CardKey())), y, r.items[j]).Width(cardW).Shrink(0)
					} else {
						ui.Box(c).Width(cardW).Shrink(0)
					}
				}
			})
		case rowStrip:
			switch r.sec {
			case "shorts":
				a.ytShelfStrip(c, y, "yt-home-strip-shorts", shorts, inset, cols, cardW, true)
			case "live":
				a.ytShelfStrip(c, y, "yt-home-strip-live", live, inset, cols, cardW, false)
			}
		case rowFoot:
			ui.Column(c.Key("yt-home-foot")).FillWidth().Padding(8, inset, 32, inset).AlignItems(ui.Center).Children(func() {
				if l.err != "" {
					a.ytErrorBanner(c, "home", l.err, func() { a.ytLoadHome(true) })
					return
				}
				text := ""
				switch {
				case l.loading || !l.loaded:
					text = "载入中…"
				case len(l.items) == 0:
					text = "暂无推荐视频，请检查海外网络代理"
				case !l.hasMore && len(moreNormal) > 0:
					text = "没有更多了"
				}
				if text != "" {
					ui.Text(c, tl(text)).FontSize(12.5).TextColor(pal.faint)
				}
			})
		}
	}).Grow(1).Padding(6, 0, 0, 0)
}

// ytStripCardWidth is the shared card width for home and subscriptions shelves,
// sized from the same inner width and column count as the recommendation grid.
func ytStripCardWidth(inner float32, cols int) float32 {
	cols = max(1, cols)
	return (inner - float32(cols-1)*20) / float32(cols)
}

// ytLiveShelfItems keeps one live entry per channel (and drops identical
// titles) and caps the shelf length so it never turns into an endless train
// of repeated fireplace streams.
func ytLiveShelfItems(live []yt.Video, limit int) []yt.Video {
	seenCh, seenTitle := map[string]bool{}, map[string]bool{}
	var out []yt.Video
	for _, v := range live {
		if v.ChannelID != "" {
			if seenCh[v.ChannelID] {
				continue
			}
			seenCh[v.ChannelID] = true
		}
		t := strings.ToLower(strings.TrimSpace(v.Title))
		if t != "" {
			if seenTitle[t] {
				continue
			}
			seenTitle[t] = true
		}
		out = append(out, v)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

func ytLimitShelfItems(items []yt.Video, limit int) []yt.Video {
	if limit > 0 && len(items) > limit {
		return items[:limit]
	}
	return items
}

// ytShelfStrip renders a horizontal shelf whose visible box is exactly as
// wide as `cols` recommendation cards, so its left and right edges line up
// with the recommendation grid and never stick out past it. The scrollbar is
// a slim thumb on no track, and the plain mouse wheel slides it sideways
// (handing back to the page once either end is reached).
func (a *app) ytShelfStrip(c *ui.Context, y *ytApp, key string, items []yt.Video, inset float32, cols int, cardW float32, shortsCover bool) {
	coverH := cardW * 9 / 16
	stripH := coverH + 60 + 2 + barGutter + 4
	stripW := float32(cols)*cardW + float32(max(0, cols-1))*20
	st, onWheel := y.stripWheel(key)
	ui.Row(c.Key("yt-strip-wrap:"+key)).FillWidth().Padding(0, inset+barGutter, 0, inset).Children(func() {
		ui.ScrollHorizontal(c.Key(key)).Width(stripW).Height(stripH).
			TrackScroll(st).HandleInput(onWheel).
			ScrollbarStyle(ytShelfScrollbarStyle()).Scrollbars(true).KeepScrollbars(true).
			Padding(2, 0, barGutter, 0).Gap(20).AlignItems(ui.Start).Children(func() {
			for i, v := range items {
				isShortCover := shortsCover && v.IsShort && !v.IsLive
				a.ytShelfCard(c.Key("card:"+v.CardKey()), y, v, cardW, isShortCover, ytShelfNear(st, i, cardW, stripW))
			}
		})
	})
}

// ytShelfNear tells whether card i of a shelf shows, or is the next to: a
// shelf builds all its cards, and a channel's can be a hundred.
func ytShelfNear(st *ui.ScrollState, i int, cardW, stripW float32) bool {
	x := float32(i)*(cardW+20) - st.X
	return x > -2*(cardW+20) && x < stripW+cardW+20
}

type ytStripWheelState struct {
	scroll ui.ScrollState
	to     float32
}

func ytShelfScrollbarStyle() ui.ScrollbarStyle {
	return ui.ScrollbarStyle{
		TrackWidth: 10,
		ThumbWidth: 5,
		Thumb:      pal.muted.Alpha(0.35),
		Hover:      pal.muted.Alpha(0.65),
		Active:     pal.accent.Alpha(0.85),
	}
}

func (y *ytApp) stripWheel(key string) (*ui.ScrollState, func(ui.InputEvent) bool) {
	if y.stripWheels == nil {
		y.stripWheels = map[string]*ytStripWheelState{}
	}
	ws := y.stripWheels[key]
	if ws == nil {
		ws = &ytStripWheelState{}
		y.stripWheels[key] = ws
	}
	return &ws.scroll, func(ev ui.InputEvent) bool {
		return ytShelfWheel(ev, ws)
	}
}

// ytShelfWheel turns a plain vertical mouse wheel over a horizontal shelf into
// sideways scrolling (mygo natively only maps touchpad DX or Shift+wheel to X).
// At either end it returns false so the surrounding vertical list keeps moving.
func ytShelfWheel(ev ui.InputEvent, ws *ytStripWheelState) bool {
	if ws == nil || ev.Kind != ui.InputScroll || ev.Mods != 0 || ev.DY == 0 ||
		math.Abs(float64(ev.DX)) >= math.Abs(float64(ev.DY)) {
		return false
	}
	st := &ws.scroll
	if st.MaxX <= 0 {
		return false
	}
	atStart := st.X <= 0.5 && (!st.Scrolling() || ws.to <= 0.5)
	atEnd := st.X >= st.MaxX-0.5 && (!st.Scrolling() || ws.to >= st.MaxX-0.5)
	if ev.DY < 0 && atStart || ev.DY > 0 && atEnd {
		return false
	}
	if ev.Precise {
		st.X = max(0, min(st.MaxX, st.X+ev.DY))
		ws.to = st.X
		return true
	}
	from := st.X
	if st.Scrolling() {
		from = ws.to
	}
	ws.to = max(0, min(st.MaxX, from+ev.DY))
	st.ScrollTo(ws.to, 0, ui.Smooth)
	return true
}

// ytHomeSectionData splits the flat home feed into normal videos, Shorts and
// live streams, and folds extra live-channel wall items into live (deduped by
// video ID). A live vertical stream (IsShort && IsLive) belongs to 直播 only.
func ytHomeSectionData(items, extraLive []yt.Video) (normal, shorts, live []yt.Video) {
	seenLive := map[string]bool{}
	for _, v := range items {
		switch {
		case v.IsLive:
			live = append(live, v)
			if v.ID != "" {
				seenLive[v.ID] = true
			}
		case v.IsShort:
			shorts = append(shorts, v)
		default:
			normal = append(normal, v)
		}
	}
	for _, v := range extraLive {
		if !v.IsLive || v.ID != "" && seenLive[v.ID] {
			continue
		}
		if v.ID != "" {
			seenLive[v.ID] = true
		}
		live = append(live, v)
	}
	return
}

func (a *app) ytHomeShelfHeader(c *ui.Context, sec string, inset float32) {
	title, hint := "", ""
	switch sec {
	case "normal":
		title = "普通视频"
	case "shorts":
		title = "Shorts"
		hint = "左右滑动查看更多"
	case "live":
		title = "直播"
		hint = "左右滑动查看更多"
	case "more":
		title = "更多推荐"
	}
	ui.Row(c.Key("yt-home-sec-head:"+sec)).Height(36).Padding(4, inset+barGutter, 8, inset).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl(title)).FontSize(15.5).FontWeight(boldWeight(700)).TextColor(pal.strong)
		if hint != "" {
			ui.Text(c, tl(hint)).FontSize(12).TextColor(pal.faint)
		}
		ui.Box(c).Grow(1)
	})
}

// ytShelfCard is one fixed-width card in a horizontal shelf with a 16:9 cover,
// two-line title and one meta line. Portrait (Shorts) sources render whole on
// a soft blurred backdrop of the same frame, so there are no black bars and
// nothing is cropped off the top or bottom. The cover is asked for only near
// where the shelf shows.
func (a *app) ytShelfCard(c *ui.Context, y *ytApp, v yt.Video, w float32, portrait, near bool) {
	h := w * 9 / 16
	wrap := ui.Column(c).Width(w).Shrink(0).AlignItems(ui.Stretch).Gap(4)
	wrap.Children(func() {
		mainBtn := ui.ButtonBase(c.Key("open")).Column().Width(w).Shrink(0).AlignItems(ui.Stretch).Gap(4).FocusRing(false).Label(tl(v.Title))
		var openInTab func(bool)
		if a.browser.on && v.ID != "" {
			openInTab = func(bg bool) { a.browserOpenYTVideoTab(v, bg) }
		}
		a.browserYTCardMenu(mainBtn, y, v, openInTab)
		mainBtn.Children(func() {
			ui.Box(c).Width(w).Height(h).Radius(8).Clip().Background(pal.well).Children(func() {
				if near && y.img != nil && v.Cover != "" {
					if bmp := y.img.getSized(v.Cover, coverEdge); bmp != nil {
						if portrait {
							ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Clip().Children(func() {
								ui.Image(c, bmp).Absolute().Top(-24).Left(-24).Right(-24).Bottom(-24).Fit(ui.Cover).Blur(16)
							})
							ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(ui.RGBA(10, 12, 18, 0.42))
							ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Contain).Transition(coverFadeFor(bmp))
						} else {
							ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
						}
					}
				}
				if mainBtn.Hovered() {
					ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(ui.RGBA(255, 255, 255, 0.06))
				}
				switch {
				case v.IsLive:
					ui.Box(c).Absolute().Right(6).Bottom(6).Padding(2, 6).Radius(4).Background(youtubeAccent).Children(func() {
						ui.Text(c, tl("LIVE")).FontSize(10.5).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
					})
				case v.PlaylistID != "":
					ui.Box(c).Absolute().Right(6).Bottom(6).Padding(2, 6).Radius(4).Background(youtubeAccent).Children(func() {
						ui.Text(c, tl("合辑")).FontSize(10.5).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
					})
				case v.IsShort:
					ui.Box(c).Absolute().Right(6).Bottom(6).Padding(2, 6).Radius(4).Background(youtubeAccent).Children(func() {
						ui.Text(c, "Shorts").FontSize(10.5).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
					})
				case v.DurationText != "":
					ui.Box(c).Absolute().Right(6).Bottom(6).Padding(2, 6).Radius(4).Background(ui.RGBA(0, 0, 0, 0.78)).Children(func() {
						ui.Text(c, tl(v.DurationText)).FontSize(11).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
					})
				}
				a.watchBar(c, a.ytWatched(v), pal.accent)
			})
			titleColor := pal.text
			if mainBtn.Hovered() {
				titleColor = pal.accent
			}
			ui.Box(c).Height(34).Children(func() {
				ui.Text(c, tl(v.Title)).FontSize(13).FontWeight(500).TextColor(titleColor).MaxLines(2)
			})
			sub := v.Author
			if portrait {
				sub = ytFirstNonEmpty(v.ViewText, v.Author)
			}
			ui.Box(c).Height(18).Children(func() {
				if sub != "" {
					ui.Text(c, tl(sub)).FontSize(11.5).TextColor(pal.muted).SingleLine()
				}
			})
		})
		if mainBtn.Hovered() {
			a.ytNoteCardHover(c, v)
		}
		if mainBtn.Clicked() && !a.browserHandleVideoClick(mainBtn, openInTab) {
			a.ytOpenVideo(v)
		}
	})
}

func (a *app) ytExploreView(c *ui.Context, y *ytApp) {
	winW, _ := a.roomSize(c)
	inset := pageMargin(winW - a.pageLeft())
	ui.Row(c.Key("yt-explore-bar")).Height(48).Padding(4, inset+barGutter, 4, inset).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.ScrollHorizontal(c.Key("yt-explore-pills")).Grow(1).Height(38).Gap(8).AlignItems(ui.Center).Children(func() {
			for i, ch := range yt.ExploreChannels {
				if a.biliPill(c, fmt.Sprintf("ytexp:%d", i), ch.Name, y.exploreIdx == i) {
					l := y.exploreFeed(i)
					if y.exploreIdx == i || !l.loaded && !l.loading { // pressed again, anew (#1010)
						a.ytLoadExplore(i, true)
					}
					y.exploreIdx = i
				}
			}
		})
	})

	l := y.exploreFeed(y.exploreIdx)
	a.ytVideoGrid(c, y, fmt.Sprintf("explore:%d", y.exploreIdx), l, "该分区暂无视频", func() {
		a.ytLoadExplore(y.exploreIdx, false)
	}, func() {
		a.ytLoadExplore(y.exploreIdx, len(l.items) == 0)
	})
}

func (a *app) ytSubsView(c *ui.Context, y *ytApp) {
	if !y.signedIn {
		a.ytNeedLoginCard(c, y, "登录查看订阅更新", "登录 YouTube，即可同步你订阅的全部频道动态")
		return
	}
	winW, _ := a.roomSize(c)
	inset := pageMargin(winW - a.pageLeft())
	ui.Row(c.Key("yt-subs-bar")).Height(48).Shrink(0).Padding(4, inset+barGutter, 4, inset).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl("订阅更新")).FontSize(17).FontWeight(boldWeight(700)).TextColor(pal.strong)
		ui.Text(c, tl("按频道分组，点击频道名进入频道主页")).FontSize(12.5).TextColor(pal.faint).Grow(1).SingleLine()
	})
	a.ytSubsFilterBar(c, y, inset)

	l := y.subs
	groups := ytGroupSubsByCreator(l.items, y.subsFilter.channels)
	// One screen should show several creators and each person's strip should
	// be worth sliding. Pull a few extra pages when only a handful of channels
	// (or one video each) came back, bounded by subsGroupFillPages.
	groupItems := 0
	for _, g := range groups {
		groupItems += len(g.videos)
	}
	if l.loaded && !l.loading && l.hasMore && l.err == "" && y.subsGroupFillPages < 4 &&
		(len(groups) < 8 || groupItems < len(groups)) {
		y.subsGroupFillPages++
		a.ytLoadSubs(false)
	}

	inner := max(float32(480), winW-a.pageLeft()-inset*2-barGutter)
	cols := max(3, min(5, int((inner+20)/(260+20))))
	cardW := ytStripCardWidth(inner, cols)

	const nRowsExtra = 1 // footer row
	totalRows := len(groups) + nRowsExtra
	l.list.KeepOffset = true
	l.list.Key = func(row int) any {
		if row >= 0 && row < len(groups) {
			return "creator:" + groups[row].key
		}
		return "subs-foot"
	}
	a.registerBackToTopList(&l.list)
	ui.List(c.Key("yt-subs-creators"), &l.list, totalRows, func(row int) {
		// Older uploads mostly go to channels already here: the end asks by
		// itself only while that brings channels, 加载更多 for the rest.
		if row >= totalRows-3 && l.hasMore && !l.loading && l.err == "" && l.loaded && len(groups) > y.subsGroupsAsked {
			y.subsGroupsAsked = len(groups)
			a.ytLoadSubs(false)
		}
		if row < 0 || row >= totalRows {
			return
		}
		if row < len(groups) {
			a.ytSubsCreatorRow(c, y, groups[row], inset, cols, cardW)
			return
		}
		ui.Column(c.Key("yt-subs-creators-foot")).FillWidth().Padding(8, inset, 28, inset).AlignItems(ui.Center).Children(func() {
			if l.err != "" {
				a.ytErrorBanner(c, "subs", l.err, func() { a.ytLoadSubs(true) })
				return
			}
			if l.loaded && !l.loading && l.hasMore {
				if biliTextButton(c, "yt-subs-more", "加载更多") {
					a.ytLoadSubs(false)
				}
				return
			}
			text := ""
			switch {
			case l.loading || !l.loaded:
				text = "载入中…"
			case len(groups) == 0:
				text = "暂无订阅动态"
			case !l.hasMore && len(groups) > 0:
				text = "没有更多了"
			}
			if text != "" {
				ui.Text(c, tl(text)).FontSize(12.5).TextColor(pal.faint)
			}
		})
	}).Grow(1)
}

// ytSubsFilterBar is 订阅's kind filters and 隐藏 Shorts. Channels themselves
// are the sections of the grouped view below rather than filter pills. The
// bar never shrinks below its 30px pills plus breathing room, so pills are
// never clipped.
func (a *app) ytSubsFilterBar(c *ui.Context, y *ytApp, inset float32) {
	f := &y.subsFilter
	st, onWheel := y.stripWheel("yt-subs-filters")
	ui.ScrollHorizontal(c.Key("yt-subs-filters")).Height(40+barGutter).Shrink(0).
		TrackScroll(st).HandleInput(onWheel).Scrollbars(false).
		Padding(4, inset+barGutter, barGutter, inset).Gap(8).AlignItems(ui.Center).Children(func() {
		shown := f.shownKind()
		for _, k := range f.shownKinds() {
			if a.biliPill(c, "ytsubs:kind:"+k.label, k.label, shown.label == k.label) && shown.label != k.label {
				f.kind = k.label
				a.ytLoadSubs(true)
			}
		}
		if shown.keep == nil { // 隐藏 Shorts narrows 全部; the other kinds say for themselves
			ui.Box(c).Width(1).Height(18).Shrink(0).Background(pal.hairline)
			if a.biliPill(c, "ytsubs:shorts", "隐藏 Shorts", y.prefs.HideShorts) {
				p := y.prefs
				p.HideShorts = !p.HideShorts
				a.ytSetPrefs(p)
				a.ytLoadSubs(true)
			}
		}
	})
}

type ytSubsCreatorGroup struct {
	key, id, name, avatar string
	videos                []yt.Video
}

// ytGroupSubsByCreator groups a subscription feed by channel, keeping the
// order channels first appear and each channel's videos in feed (newest)
// order. channels fills in names and avatars a card itself omitted.
func ytGroupSubsByCreator(items []yt.Video, channels []yt.SubChannel) []ytSubsCreatorGroup {
	byID := make(map[string]yt.SubChannel, len(channels))
	for _, ch := range channels {
		if ch.ID != "" {
			byID[ch.ID] = ch
		}
	}
	var out []ytSubsCreatorGroup
	idx := make(map[string]int)
	for i, v := range items {
		key := ""
		if v.ChannelID != "" {
			key = "id:" + v.ChannelID
		} else if v.Author != "" {
			key = "author:" + v.Author
		} else if v.IsShort { // together until FillOwners tells whose they are
			key = "shorts"
		} else {
			key = "card:" + v.CardKey() + fmt.Sprintf(":%d", i)
		}
		j, ok := idx[key]
		if !ok {
			g := ytSubsCreatorGroup{key: key, id: v.ChannelID, name: v.Author, avatar: v.AuthorAvatar}
			if ch, found := byID[v.ChannelID]; v.ChannelID != "" && found {
				g.name = ytFirstNonEmpty(g.name, ch.Name)
				g.avatar = ytFirstNonEmpty(g.avatar, ch.Avatar)
			}
			g.name = ytFirstNonEmpty(g.name, onOff(v.IsShort, "Shorts", "频道"))
			idx[key] = len(out)
			j = len(out)
			out = append(out, g)
		}
		out[j].videos = append(out[j].videos, v)
		if out[j].id == "" && v.ChannelID != "" {
			out[j].id = v.ChannelID
		}
		if out[j].avatar == "" && v.AuthorAvatar != "" {
			out[j].avatar = v.AuthorAvatar
		}
	}
	return out
}

// ytSubsCreatorRow is one creator in the grouped subscriptions page: the
// channel identity sits above, and their videos fill a horizontal strip below
// whose width and card size match the home recommendation shelves.
func (a *app) ytSubsCreatorRow(c *ui.Context, y *ytApp, g ytSubsCreatorGroup, inset float32, cols int, cardW float32) {
	coverH := cardW * 9 / 16
	stripH := coverH + 60 + 2 + barGutter + 4
	stripW := float32(cols)*cardW + float32(max(0, cols-1))*20

	ui.Column(c.Key("yt-sub-row:"+g.key)).FillWidth().Padding(4, inset+barGutter, 12, inset).Gap(8).AlignItems(ui.Start).Children(func() {
		headBtn := ui.ButtonBase(c.Key("yt-sub-head:" + g.key)).Row().Height(32).Shrink(0).Gap(10).AlignItems(ui.Center).FocusRing(false).Label(tl(g.name))
		nameColor := pal.strong
		if headBtn.Hovered() {
			nameColor = pal.accent
		}
		headBtn.Children(func() {
			a.ytAvatar(c, y, g.avatar, g.name, 30)
			ui.Text(c, tl(g.name)).FontSize(14).FontWeight(boldWeight(600)).TextColor(nameColor).SingleLine()
			ui.Text(c, tl(fmt.Sprintf("%d 个视频", len(g.videos)))).FontSize(12).TextColor(pal.faint).SingleLine()
			ui.Text(c, "›").FontSize(14).TextColor(pal.faint).SingleLine()
		})
		if headBtn.Clicked() && g.id != "" {
			a.ytOpenChannel(g.id, g.name, g.avatar)
		}

		st, onWheel := y.stripWheel("yt-sub-strip:" + g.key)
		ui.ScrollHorizontal(c.Key("yt-sub-strip:"+g.key)).Width(stripW).Height(stripH).
			TrackScroll(st).HandleInput(onWheel).
			ScrollbarStyle(ytShelfScrollbarStyle()).Scrollbars(true).KeepScrollbars(true).
			Padding(2, 0, barGutter, 0).Gap(20).AlignItems(ui.Start).Children(func() {
			for i, v := range g.videos {
				a.ytShelfCard(c.Key("subv:"+v.CardKey()), y, v, cardW, v.IsShort && !v.IsLive, ytShelfNear(st, i, cardW, stripW))
			}
		})
	})
}

func (a *app) ytLiveView(c *ui.Context, y *ytApp) {
	winW, _ := a.roomSize(c)
	inset := pageMargin(winW - a.pageLeft())
	ui.Row(c.Key("yt-live-bar")).Height(48).Padding(4, inset+barGutter, 4, inset).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl("YouTube 直播")).FontSize(17).FontWeight(boldWeight(700)).TextColor(pal.strong)
		ui.Text(c, tl("全球正在进行的实时直播（原生 HLS 播放）")).FontSize(12.5).TextColor(pal.faint).Grow(1).SingleLine()
	})
	a.ytVideoGrid(c, y, "live", y.live, "暂无正在直播的频道", func() {
		a.ytLoadLive(false)
	}, func() {
		a.ytLoadLive(len(y.live.items) == 0)
	})
}

func (a *app) ytMineView(c *ui.Context, y *ytApp) {
	if !y.signedIn {
		a.ytNeedLoginCard(c, y, "登录同步个人片库", "查看你在 YouTube 的观看历史、稍后观看列表以及赞过的视频")
		return
	}
	winW, _ := a.roomSize(c)
	inset := pageMargin(winW - a.pageLeft())
	ui.Column(c.Key("yt-mine-head-wrap")).FillWidth().Children(func() {
		ui.Row(c.Key("yt-mine-head")).Height(44).Padding(0, inset+barGutter, 0, inset).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.ScrollHorizontal(c.Key("yt-mine-tabs")).Grow(1).Height(44).Gap(22).AlignItems(ui.Center).Children(func() {
				for i, tab := range y.mineTabs() {
					if a.biliUnderlineTab(c, "ytmine:"+tab.browseID, tab.title, y.mineTab == i) {
						l := y.mineFeed(i)
						if y.mineTab == i || !l.loaded && !l.loading { // pressed again, anew (#1010)
							a.ytLoadMine(i, true)
						}
						y.mineTab = i
					}
				}
			})
			if y.showingHistory() && a.ytActionPill(c, "yt-mine-clear", "清空本地观看记录", false) {
				a.ytClearLocalHistory()
			}
		})
		ui.Box(c).FillWidth().Height(1).Background(pal.hairline)
	})

	l := y.mineFeed(y.mineTab)
	a.ytVideoGrid(c, y, "mine:"+y.mineTabAt(y.mineTab).browseID, l, "这里还没有视频", func() {
		a.ytLoadMine(y.mineTab, false)
	}, func() {
		a.ytLoadMine(y.mineTab, len(l.items) == 0)
	})
}

func (a *app) ytSearchView(c *ui.Context, y *ytApp, p *ytPage) {
	winW, _ := a.roomSize(c)
	inset := pageMargin(winW - a.pageLeft())
	ui.Row(c.Key("yt-search-head")).Height(44).Padding(0, inset+barGutter, 0, inset).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl(fmt.Sprintf("「%s」的搜索结果", p.query))).FontSize(15).FontWeight(boldWeight(600)).TextColor(pal.strong).Grow(1).SingleLine()
	})
	if _, ok := y.svc.(ytSearchFilterer); ok {
		a.ytSearchFilterBar(c, p, inset)
	}
	a.ytVideoGrid(c, y, "search:"+p.query, p.results, "没有找到相关 YouTube 视频", func() {
		a.ytLoadSearch(p, false)
	}, func() {
		a.ytLoadSearch(p, true)
	})
}

// ytSearchFilterBar is YouTube's 筛选 over search page p: when it was
// uploaded, the order, and what kind. A pill picked loads the search anew.
func (a *app) ytSearchFilterBar(c *ui.Context, p *ytPage, inset float32) {
	groups := []struct {
		key  string
		opts []yt.SearchOption
		val  *string
	}{{"upload", yt.SearchUploads, &p.filter.Upload}, {"sort", yt.SearchSorts, &p.filter.Sort}, {"type", yt.SearchTypes, &p.filter.Type}}
	ui.ScrollHorizontal(c.Key("yt-search-filters")).Height(40).Padding(0, inset+barGutter, 6, inset).Gap(8).AlignItems(ui.Center).Children(func() {
		for gi, g := range groups {
			if gi > 0 {
				ui.Box(c).Width(1).Height(18).Background(pal.hairline).Shrink(0)
			}
			for _, o := range g.opts {
				if a.biliPill(c, "ytsf:"+g.key+":"+o.Value, o.Label, *g.val == o.Value) && *g.val != o.Value {
					*g.val = o.Value
					a.ytLoadSearch(p, true)
				}
			}
		}
	})
}

func (a *app) ytChannelView(c *ui.Context, y *ytApp, p *ytPage) {
	st := p.channel
	if st == nil {
		return
	}
	winW, _ := a.roomSize(c)
	inset := pageMargin(winW - a.pageLeft())

	ui.Column(c.Key("yt-ch-head")).Padding(8, inset+barGutter, 10, inset).Gap(12).Children(func() {
		if st.info.Banner != "" && y.img != nil {
			if bmp := y.img.getSized(st.info.Banner, 1200); bmp != nil {
				ui.Box(c).FillWidth().Height(110).Radius(12).Clip().Background(pal.well).Children(func() {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
				})
			}
		}
		ui.Row(c).Gap(14).AlignItems(ui.Center).Children(func() {
			a.ytAvatar(c, y, st.info.Avatar, st.info.Name, 58)
			ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, tl(ytFirstNonEmpty(st.info.Name, st.info.ID))).FontSize(18).FontWeight(boldWeight(700)).TextColor(pal.strong).SingleLine()
				meta := []string{}
				if st.info.Handle != "" {
					meta = append(meta, st.info.Handle)
				}
				if st.info.SubCountText != "" {
					meta = append(meta, st.info.SubCountText)
				}
				if len(meta) > 0 {
					ui.Text(c, tl(strings.Join(meta, " · "))).FontSize(12.5).TextColor(pal.muted).SingleLine()
				}
				if st.info.Description != "" {
					ui.Text(c, tl(st.info.Description)).FontSize(12).TextColor(pal.faint).MaxLines(2)
				}
			})
			subLbl := onOff(st.info.Subscribed, "已订阅", "订阅")
			subBtn := ui.ButtonBase(c.Key("yt-ch-sub")).Height(34).PaddingX(16).Radius(17).Center().FocusRing(false).Label(tl(subLbl))
			if st.info.Subscribed {
				subBtn.Background(pal.pillBg).Border(1, pal.pillBorder)
			} else {
				subBtn.Background(onOff(subBtn.Hovered(), pal.accent.Alpha(0.88), pal.accent))
			}
			subBtn.Children(func() {
				ui.Text(c, tl(subLbl)).FontSize(13).FontWeight(boldWeight(600)).TextColor(onOff(st.info.Subscribed, pal.text, white))
			})
			if subBtn.Clicked() {
				a.ytToggleChannelSubscribe(st)
			}
		})
	})
	if len(st.info.Tabs) > 1 {
		if _, ok := y.svc.(ytChannelTabber); ok {
			a.ytChannelTabs(c, st, inset)
		}
	}
	ui.Box(c).FillWidth().Height(1).Background(pal.hairline)

	a.ytVideoGrid(c, y, "ch:"+st.info.ID+":"+string(st.tab), st.videos, ytChannelEmpty[st.tab], func() {
		a.ytLoadChannel(st, false)
	}, func() {
		a.ytLoadChannel(st, len(st.videos.items) == 0)
	})
}

// ytChannelTabLabels name a channel page's tabs as YouTube's own do.
var ytChannelTabLabels = map[yt.ChannelTab]string{
	yt.ChannelHome: "首页", yt.ChannelVideos: "视频", yt.ChannelShorts: "Shorts",
	yt.ChannelLive: "直播", yt.ChannelPodcasts: "播客", yt.ChannelPlaylists: "播放列表",
}

// ytChannelEmpty is what a channel tab says with nothing in it.
var ytChannelEmpty = map[yt.ChannelTab]string{
	"": "该频道暂无公开视频", yt.ChannelVideos: "该频道暂无公开视频", yt.ChannelHome: "该频道暂无公开视频",
	yt.ChannelShorts: "该频道暂无 Shorts", yt.ChannelLive: "该频道暂无直播",
	yt.ChannelPodcasts: "该频道暂无播客", yt.ChannelPlaylists: "该频道暂无播放列表",
}

// ytChannelTabs are the tabs of channel page st that hold videos, as the
// channel has them. A tab pressed loads anew, the one shown included.
func (a *app) ytChannelTabs(c *ui.Context, st *ytChannelState, inset float32) {
	shown := cmp.Or(st.tab, yt.ChannelVideos)
	ui.ScrollHorizontal(c.Key("yt-ch-tabs")).Height(40).Padding(0, inset+barGutter, 0, inset).Gap(22).AlignItems(ui.Center).Children(func() {
		for _, tab := range st.info.Tabs {
			if a.biliUnderlineTab(c, "ytch:tab:"+string(tab), ytChannelTabLabels[tab], shown == tab) {
				st.tab = tab
				a.ytLoadChannel(st, true)
			}
		}
	})
}

func (a *app) ytVideoGrid(c *ui.Context, y *ytApp, key string, l *ytVideoList, emptyText string, onMore, onRetry func()) {
	if l == nil {
		return
	}
	w, _ := a.roomSize(c)
	inset := pageMargin(w - a.pageLeft())
	inner := max(480, w-a.pageLeft()-inset*2-barGutter)
	cols := max(3, min(5, int((inner+20)/(260+20))))
	nCardRows := 0
	if len(l.items) > 0 {
		nCardRows = (len(l.items) + cols - 1) / cols
	}
	totalRows := nCardRows + 1
	l.list.KeepOffset = true
	l.list.Key = func(row int) any {
		if row == nCardRows {
			return "yt-foot"
		}
		return row
	}

	a.registerBackToTopList(&l.list)
	ui.List(c.Key("yt-grid:"+key), &l.list, totalRows, func(row int) {
		if row >= nCardRows-2 && l.hasMore && !l.loading && l.err == "" && onMore != nil {
			onMore()
		}
		if row == nCardRows {
			ui.Column(c.Key("yt-grid-foot")).Padding(16, inset, 32, inset).AlignItems(ui.Center).Children(func() {
				if l.err != "" {
					a.ytErrorBanner(c, key, l.err, onRetry)
					return
				}
				text := ""
				switch {
				case l.loading:
					text = "载入中…"
				case l.loaded && len(l.items) == 0:
					text = emptyText
				case l.loaded && !l.hasMore:
					text = "没有更多了"
				}
				if text != "" {
					ui.Text(c, tl(text)).FontSize(12.5).TextColor(pal.faint)
				}
			})
			return
		}
		start := row * cols
		ui.Row(c).Padding(0, inset+barGutter, 22, inset).Gap(20).AlignItems(ui.Start).Children(func() {
			for j := range cols {
				idx := start + j
				if idx < len(l.items) {
					a.ytVideoCard(c.Key(fmt.Sprintf("%d:%s", idx, l.items[idx].CardKey())), y, l.items[idx]).Grow(1).Basis(0).MinWidth(0)
				} else {
					ui.Box(c).Grow(1).Basis(0).MinWidth(0)
				}
			}
		})
	}).Grow(1).Padding(6, 0, 0, 0)
}

func (a *app) ytVideoCard(c *ui.Context, y *ytApp, v yt.Video) ui.Element {
	wrap := ui.Column(c).AlignItems(ui.Stretch).Gap(8)
	wrap.Children(func() {
		mainBtn := ui.ButtonBase(c.Key("open")).Column().AlignItems(ui.Stretch).Justify(ui.Start).Gap(8).FocusRing(false).Label(tl(v.Title))
		var openInTab func(bool)
		if a.browser.on && v.ID != "" {
			openInTab = func(bg bool) { a.browserOpenYTVideoTab(v, bg) }
		}
		a.browserYTCardMenu(mainBtn, y, v, openInTab)
		mainBtn.Children(func() {
			// A Short's cover is its 9:16 frame: shown whole on black, not cropped to a sliver.
			coverBg, coverFit := pal.well, ui.Cover
			if v.IsShort {
				coverBg, coverFit = ui.RGB(0, 0, 0), ui.Contain
			}
			cover := ui.Box(c).AspectRatio(16.0 / 9.0).Radius(8).Clip().Background(coverBg)
			cover.Children(func() {
				if y.img != nil && v.Cover != "" {
					if bmp := y.img.getSized(v.Cover, coverEdge); bmp != nil {
						ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(coverFit).Transition(coverFadeFor(bmp))
					}
				}
				if mainBtn.Hovered() {
					ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(ui.RGBA(255, 255, 255, 0.06))
				}
				if v.PlaylistID != "" || v.IsLive || v.IsShort {
					label := onOff(v.IsLive, "LIVE", "Shorts")
					if v.PlaylistID != "" {
						label = "合辑"
					}
					ui.Box(c).Absolute().Right(6).Bottom(6).Padding(2, 6).Radius(4).Background(youtubeAccent).Children(func() {
						ui.Text(c, tl(label)).FontSize(10.5).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
					})
				} else if v.DurationText != "" {
					ui.Box(c).Absolute().Right(6).Bottom(6).Padding(2, 6).Radius(4).Background(ui.RGBA(0, 0, 0, 0.78)).Children(func() {
						ui.Text(c, tl(v.DurationText)).FontSize(11).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
					})
				}
				a.watchBar(c, a.ytWatched(v), pal.accent)
			})

			titleColor := pal.text
			if mainBtn.Hovered() {
				titleColor = pal.accent
			}
			ui.Box(c).MinHeight(38).Children(func() {
				ui.Text(c, tl(v.Title)).FontSize(14).FontWeight(500).TextColor(titleColor).MaxLines(2)
			})
		})
		if mainBtn.Hovered() {
			a.ytNoteCardHover(c, v)
		}
		if mainBtn.Clicked() && !a.browserHandleVideoClick(mainBtn, openInTab) {
			a.ytOpenVideo(v)
		}

		// Channel + views/publish metadata row.
		chRow := ui.ButtonBase(c.Key("ch")).Row().Gap(8).AlignItems(ui.Start).Justify(ui.Start).FocusRing(false).Label(tl(ytFirstNonEmpty(v.Author, "频道")))
		var openChInTab func(bool)
		if a.browser.on && v.ChannelID != "" {
			openChInTab = func(bg bool) {
				a.browserOpenYTChannelTab(v.ChannelID, v.Author, v.AuthorAvatar, bg)
			}
			a.browserCardGesture(chRow, openChInTab)
		}
		chColor := pal.muted
		if chRow.Hovered() && v.ChannelID != "" {
			chColor = pal.accent
		}
		chRow.Children(func() {
			if v.AuthorAvatar != "" || v.Author != "" {
				a.ytAvatar(c, y, v.AuthorAvatar, v.Author, 26)
			}
			ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				if v.Author != "" {
					ui.Text(c, tl(v.Author)).FontSize(12).FontWeight(500).TextColor(chColor).SingleLine()
				}
				metaParts := []string{}
				if badge := v.PlaylistBadge; badge != "" && badge != "合辑" && !strings.EqualFold(badge, "Mix") {
					metaParts = append(metaParts, badge)
				}
				if v.ViewText != "" {
					metaParts = append(metaParts, v.ViewText)
				}
				if v.PublishText != "" {
					metaParts = append(metaParts, v.PublishText)
				}
				if len(metaParts) > 0 {
					ui.Text(c, tl(strings.Join(metaParts, " · "))).FontSize(11.5).TextColor(pal.faint).SingleLine()
				}
			})
		})
		if chRow.Clicked() && v.ChannelID != "" && !a.browserHandleCardClick(chRow, openChInTab) {
			a.ytOpenChannel(v.ChannelID, v.Author, v.AuthorAvatar)
		}
	})
	return wrap
}

func (a *app) ytAvatar(c *ui.Context, y *ytApp, url, name string, size float32) {
	ui.Box(c).Size(size, size).Radius(size / 2).Clip().Background(pal.well).Center().Shrink(0).Children(func() {
		if y != nil && y.img != nil && url != "" {
			if bmp := y.img.getSized(url, avatarEdge); bmp != nil {
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
				return
			}
		}
		ch := "Y"
		if r := []rune(strings.TrimLeft(strings.TrimSpace(name), "@")); len(r) > 0 { // a handle's first letter, not its @
			ch = strings.ToUpper(string(r[0]))
		}
		ui.Text(c, tl(ch)).FontSize(size * 0.42).FontWeight(boldWeight(600)).TextColor(pal.muted)
	})
}
