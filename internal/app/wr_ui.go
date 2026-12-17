package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/weread"
)

// wr_ui.go renders MyWXRead: shelf grid, search results, book detail with its
// table of contents, and the shared generic reader for chapters.

func (a *app) wrView(c *ui.Context) {
	x := a.ensureWR()
	if x == nil || x.client == nil {
		ui.Box(c.Key("wr-root")).Fill().Background(pal.bg).Children(func() {
			if x != nil && x.err != "" {
				ui.Box(c).Fill().Center().Children(func() {
					rawText(c, tl("微信读书初始化失败：")+x.err).FontSize(13).TextColor(pal.muted)
				})
			}
		})
		return
	}
	a.wrEnsureActiveLoaded()

	ui.Box(c.Key("wr-root")).Fill().Background(pal.bg).Children(func() {
		if top := x.top(); top != nil && top.kind == wrPageReader && top.reader != nil {
			// The reader owns the window, as fq's does.
			a.trView(c, top.reader, x.chapterSource(), "wr", func() { a.wrPop() }, func() {
				x.authOpen = true
				x.authErr = ""
			})
			return
		}
		a.topRight(c)
		ui.Column(c.Key("wr-shell")).Fill().Children(func() {
			a.wrTopBar(c, x)
			ui.Column(c.Key("wr-main-body")).Grow(1).MinHeight(0).PaddingStart(a.pageLeft()).Children(func() {
				if top := x.top(); top != nil && top.kind == wrPageDetail {
					a.wrDetailView(c, x, top)
					return
				}
				if x.root == wrRootSearch && strings.TrimSpace(x.search.query) != "" {
					a.wrSearchView(c, x)
					return
				}
				a.wrShelfView(c, x)
			})
		})
		a.wrLoginDialog(c)
	})
}

func (a *app) wrPageRefresh() (string, bool, func()) {
	x := a.wr
	if x == nil || x.client == nil {
		return "", false, nil
	}
	if top := x.top(); top != nil {
		if top.kind == wrPageDetail && top.detail != nil {
			return "刷新", top.detail.loading, func() { a.wrLoadDetail(x, top, true) }
		}
		return "", false, nil
	}
	if x.root == wrRootSearch && strings.TrimSpace(x.search.query) != "" {
		return "刷新", x.search.loading, func() { a.wrLoadSearch(x, false) }
	}
	return "刷新书架", x.shelf.loading, func() { a.wrLoadShelf(x, true) }
}

func (a *app) wrTopBar(c *ui.Context, x *wrApp) {
	ui.Row(c.Key("wr-topbar")).Height(topBarHeight).Padding(0, 8, 0, brandBarLeft()).Gap(4).
		AlignItems(ui.Center).DragWindow().Children(func() {
		a.topLeft(c, "wr-top-left", func() {
			if top := x.top(); top != nil {
				if iconButton(c.Key("wr-back"), iconBack, 18, pal.muted, "返回").Clicked() {
					a.wrEscape()
				}
				if top.title != "" {
					rawText(c, top.title).FontSize(15).FontWeight(600).TextColor(pal.text).SingleLine().Shrink(1).MinWidth(0).MaxWidth(240)
				}
				a.pageRefreshButton(c)
			} else {
				a.brandSwitcher(c)
			}
		})

		left, fieldW := a.searchField(c)
		focused := c.Focused(x.searchBox)
		field := ui.Row(c.Key("wr-search-field")).Absolute().Top(10).Left(left).Width(fieldW).Height(36).
			Radius(10).Padding(0, 4, 0, 14).Gap(6).AlignItems(ui.Center).
			Background(onOff(focused, pal.searchFocus, pal.searchTint)).
			Border(1, onOff(focused, pal.focusBorder, pal.searchBorder)).
			Shadow(0, 6, 18, -8, pal.searchShadow)
		field.Children(func() {
			in := ui.TextInputBase(c.Key("wr-search"), &x.searchQuery).Bind(&x.searchBox).Grow(1).MinWidth(0).
				Placeholder(tl("搜索微信读书的书名或作者…")).FontSize(13.5).Label(tl("搜索微信读书"))
			if in.Submitted() {
				a.wrSearch(x, x.searchQuery)
			}
			if x.searchQuery != "" {
				if iconButton(c.Key("wr-search-clear"), iconClose, 12, pal.muted, "清空搜索").Clicked() {
					x.searchQuery = ""
					x.root = wrRootShelf
				}
			}
			ui.Box(c).Width(1).Height(16).Background(pal.hairline)
			goBtn := ui.ButtonBase(c.Key("wr-go")).Height(28).PaddingX(10).Gap(4).Radius(7).
				AlignItems(ui.Center).FocusRing(false).Label(tl("搜索按钮"))
			if goBtn.Hovered() {
				goBtn.Background(pal.hover)
			}
			goBtn.Children(func() {
				ui.Icon(c, iconSearch).Size(13.5, 13.5).TextColor(onOff(goBtn.Hovered(), pal.accent, pal.text))
				if fieldW >= searchIconW+40 {
					ui.Text(c, tl("搜索")).FontSize(12.5).FontWeight(600).TextColor(onOff(goBtn.Hovered(), pal.accent, pal.text)).SingleLine()
				}
			})
			if goBtn.Clicked() {
				a.wrSearch(x, x.searchQuery)
			}
		})
	})
}

// wrTopRight is the session chip on the window's top right.
func (a *app) wrTopRight(c *ui.Context, nameW float32) {
	x := a.wr
	if x == nil {
		return
	}
	signedIn := wrSignedIn(x.client)
	on := x.authOpen
	btn := ui.ButtonBase(c.Key("wr-auth-btn")).Height(32).PaddingX(12).Gap(6).Radius(16).
		AlignItems(ui.Center).FocusRing(false).Label(tl("微信读书会话"))
	btn.Background(onOff(on || btn.Hovered(), pal.pillHoverBg, pal.pillBg)).
		Border(1, onOff(on || signedIn, pal.accent.Alpha(0.5), pal.pillBorder)).Children(func() {
		ui.Icon(c, iconUser).Size(14, 14).TextColor(onOff(signedIn, pal.accent, pal.text))
		if signedIn && x.user != nil && strings.TrimSpace(x.user.Name) != "" && nameW > 0 {
			rawText(c, x.user.Name).FontSize(12.5).FontWeight(600).TextColor(pal.text).SingleLine().MaxWidth(nameW)
		} else if signedIn {
			ui.Text(c, tl("已登录")).FontSize(12.5).FontWeight(500).TextColor(pal.text).SingleLine()
		} else {
			ui.Text(c, tl("登录")).FontSize(12.5).FontWeight(500).TextColor(pal.text).SingleLine()
		}
	})
	if btn.Clicked() {
		x.authOpen = !x.authOpen
		x.authErr = ""
		if x.authOpen && signedIn {
			a.wrRefreshUser(x)
		}
	}
}

// --- shelf ---

func (a *app) wrShelfView(c *ui.Context, x *wrApp) {
	st := &x.shelf
	winW, _ := a.roomSize(c)
	inset := pluginPageInset(winW)
	ui.Scroll(c.Key("wr-shelf-scroll")).Grow(1).Padding(8, inset, 24, inset).Gap(14).TrackScroll(&st.scroll).Children(func() {
		ui.Row(c.Key("wr-shelf-head")).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("书架")).FontSize(20).FontWeight(700).TextColor(pal.strong).Grow(1)
		})
		if !wrSignedIn(x.client) && !st.loading && len(st.items) == 0 {
			a.wrLoginGuide(c, x, "wr-shelf-guide")
			return
		}
		if st.err != "" {
			a.wrErrorBanner(c, "wr-shelf-err", st.err, func() { a.wrLoadShelf(x, true) })
			return
		}
		if st.loading && len(st.items) == 0 {
			ui.Text(c, tl("正在加载书架…")).FontSize(13).TextColor(pal.muted)
			return
		}
		if len(st.items) == 0 {
			ui.Text(c, tl("书架还是空的，去搜索框找一本书")).FontSize(13).TextColor(pal.muted)
			return
		}
		cols := max(3, min(7, int((winW-a.pageLeft()-2*inset)/150)))
		for i := 0; i < len(st.items); i += cols {
			end := min(len(st.items), i+cols)
			ui.Row(c.Key(fmt.Sprintf("wr-shelf-row:%d", i))).Gap(14).AlignItems(ui.Start).Children(func() {
				for j := i; j < end; j++ {
					b := st.items[j]
					a.wrBookCard(c, x, "shelf", b.BookID, b.Title, b.Author, wrCoverURL(b.Cover), wrShelfSubtitle(b))
				}
			})
		}
	})
}

func wrShelfSubtitle(b weread.ShelfBook) string {
	sub := "未开始"
	if b.ReadProgress > 0 {
		sub = fmt.Sprintf("读到 %d%%", b.ReadProgress)
	}
	if b.Finish == 1 {
		sub += " · 已完结"
	}
	return sub
}

// wrLoginGuide is the import-cookie guidance card shown where login content
// would be.
func (a *app) wrLoginGuide(c *ui.Context, x *wrApp, key string) {
	ui.Column(c.Key(key)).Gap(10).Padding(18, 20).Radius(12).Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
		ui.Text(c, tl("登录后同步你的微信读书书架与阅读进度")).FontSize(14).FontWeight(600).TextColor(pal.strong)
		ui.Text(c, tl("在浏览器打开 weread.qq.com 并微信扫码登录，然后复制请求 Cookie（需含 wr_vid 与 wr_skey）导入；未登录也可以直接搜索并阅读免费章节。")).
			FontSize(12).LineHeight(1.55).TextColor(pal.muted)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Button(c.Key(key+"-import"), tl("导入 Cookie 登录")).Clicked() {
				x.authOpen = true
				x.authErr = ""
			}
		})
	})
}

func (a *app) wrErrorBanner(c *ui.Context, key, msg string, onRetry func()) {
	ui.Row(c.Key(key)).Padding(10, 12).Gap(10).Radius(10).Background(pal.raised).Border(1, pal.cardBorder).AlignItems(ui.Center).Children(func() {
		rawText(c, msg).FontSize(12.5).TextColor(pal.muted).Grow(1).Shrink(1).MinWidth(0)
		if onRetry != nil {
			if ui.Button(c.Key(key+"-retry"), tl("重试")).Clicked() {
				onRetry()
			}
		}
	})
}

// wrBookCard is one cover+title cell; clicking opens the book detail.
func (a *app) wrBookCard(c *ui.Context, x *wrApp, keyPrefix, bookID, title, author, cover, subtitle string) {
	if bookID == "" {
		return
	}
	key := fmt.Sprintf("wr-%s-card:%s", keyPrefix, bookID)
	card := ui.ButtonBase(c.Key(key)).Column().Width(132).Gap(6).FocusRing(false).Label(rawStr(title))
	card.Children(func() {
		ui.Box(c.Key(key+"-cover")).Size(132, 176).Radius(8).Clip().Background(pal.well).Center().Children(func() {
			if cover != "" && x.img != nil {
				if bmp := x.img.get(cover); bmp != nil {
					ui.Image(c, bmp).Size(132, 176).Fit(ui.Cover).PassThrough()
				} else {
					ui.Icon(c, iconImage).Size(22, 22).TextColor(pal.faint)
				}
			} else {
				ui.Icon(c, iconImage).Size(22, 22).TextColor(pal.faint)
			}
		})
		ui.Column(c).Gap(2).Width(132).Children(func() {
			rawText(c, title).FontSize(12.5).FontWeight(onOff(card.Hovered(), 700, 500)).
				TextColor(onOff(card.Hovered(), pal.strong, pal.text)).SingleLine()
			if author != "" {
				rawText(c, author).FontSize(11).TextColor(pal.muted).SingleLine()
			}
			if subtitle != "" {
				ui.Text(c, tl(subtitle)).FontSize(10.5).TextColor(pal.faint).SingleLine()
			}
		})
	})
	if card.Clicked() {
		a.wrOpenBook(x, bookID, title)
	}
}

// --- search ---

func (a *app) wrSearchView(c *ui.Context, x *wrApp) {
	st := &x.search
	winW, _ := a.roomSize(c)
	inset := pluginPageInset(winW)
	ui.Scroll(c.Key("wr-search-scroll")).Grow(1).Padding(8, inset, 24, inset).Gap(14).TrackScroll(&st.scroll).Children(func() {
		ui.Row(c.Key("wr-search-head")).AlignItems(ui.Center).Children(func() {
			rawText(c, "“"+st.query+"” 的搜索结果").FontSize(18).FontWeight(700).TextColor(pal.strong).Grow(1).Shrink(1).MinWidth(0)
		})
		if st.err != "" {
			a.wrErrorBanner(c, "wr-search-err", st.err, func() { a.wrLoadSearch(x, false) })
			return
		}
		if st.loading && len(st.items) == 0 {
			ui.Text(c, tl("正在搜索…")).FontSize(13).TextColor(pal.muted)
			return
		}
		if st.loaded && len(st.items) == 0 {
			ui.Text(c, tl("没有找到相关书籍")).FontSize(13).TextColor(pal.muted)
			return
		}
		cols := max(3, min(7, int((winW-a.pageLeft()-2*inset)/150)))
		for i := 0; i < len(st.items); i += cols {
			end := min(len(st.items), i+cols)
			ui.Row(c.Key(fmt.Sprintf("wr-search-row:%d", i))).Gap(14).AlignItems(ui.Start).Children(func() {
				for j := i; j < end; j++ {
					b := st.items[j]
					a.wrBookCard(c, x, "search", b.BookID, b.Title, b.Author, wrCoverURL(b.Cover), b.Category)
				}
			})
		}
		if st.loading {
			ui.Text(c, tl("正在加载更多…")).FontSize(12).TextColor(pal.muted)
		} else if st.hasMore {
			if ui.Button(c.Key("wr-search-more"), tl("加载更多")).Clicked() {
				a.wrLoadSearch(x, true)
			}
		}
	})
}

// --- detail ---

func (a *app) wrDetailView(c *ui.Context, x *wrApp, pg *wrPage) {
	d := pg.detail
	winW, _ := a.roomSize(c)
	inset := pluginPageInset(winW)
	ui.Scroll(c.Key("wr-detail-scroll")).Grow(1).Padding(8, inset, 24, inset).Gap(16).TrackScroll(&d.scroll).Children(func() {
		if d.err != "" && d.info == nil {
			a.wrErrorBanner(c, "wr-detail-err", d.err, func() { a.wrLoadDetail(x, pg, true) })
			return
		}
		if d.loading && d.info == nil {
			ui.Text(c, tl("正在加载书籍信息…")).FontSize(13).TextColor(pal.muted)
			return
		}
		info := d.info
		if info == nil {
			ui.Text(c, tl("暂无书籍信息")).FontSize(13).TextColor(pal.muted)
			return
		}
		// Hero: cover + metadata + start reading.
		ui.Row(c.Key("wr-detail-hero")).Gap(18).AlignItems(ui.Start).Children(func() {
			ui.Box(c.Key("wr-detail-cover")).Size(150, 200).Radius(10).Clip().Background(pal.well).Center().Children(func() {
				cover := wrCoverURL(info.Cover)
				if cover != "" && x.img != nil {
					if bmp := x.img.get(cover); bmp != nil {
						ui.Image(c, bmp).Size(150, 200).Fit(ui.Cover).PassThrough()
					} else {
						ui.Icon(c, iconImage).Size(24, 24).TextColor(pal.faint)
					}
				} else {
					ui.Icon(c, iconImage).Size(24, 24).TextColor(pal.faint)
				}
			})
			ui.Column(c).Gap(8).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				rawText(c, info.Title).FontSize(21).FontWeight(700).TextColor(pal.strong)
				if info.Author != "" {
					rawText(c, info.Author).FontSize(13.5).TextColor(pal.muted)
				}
				var meta []string
				if info.Category != "" {
					meta = append(meta, info.Category)
				}
				if info.Publisher != "" {
					meta = append(meta, info.Publisher)
				}
				if info.TotalWords >= 10000 {
					meta = append(meta, fmt.Sprintf("%.1f 万字", float64(info.TotalWords)/10000))
				} else if info.TotalWords > 0 {
					meta = append(meta, strconv.Itoa(info.TotalWords)+" 字")
				}
				if len(d.chapters) > 0 {
					meta = append(meta, fmt.Sprintf("共 %d 章", len(d.chapters)))
				}
				if len(meta) > 0 {
					ui.Text(c, tl(strings.Join(meta, " · "))).FontSize(12).TextColor(pal.faint).SingleLine()
				}
				if info.Intro != "" {
					rawText(c, info.Intro).FontSize(12.5).LineHeight(1.6).TextColor(pal.text)
				}
				ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(4, 0, 0, 0).Children(func() {
					startBtn := ui.ButtonBase(c.Key("wr-detail-start")).Row().Height(34).PaddingX(16).Gap(6).Radius(9).
						AlignItems(ui.Center).FocusRing(false).Label(tl("开始阅读"))
					startBtn.Background(pal.accent).Border(1, pal.accent)
					startBtn.Children(func() {
						ui.Text(c, tl("开始阅读")).FontSize(13).FontWeight(700).TextColor(white).SingleLine()
					})
					if startBtn.Clicked() {
						a.wrOpenReader(x, pg, "")
					}
					if len(d.chapters) > 0 {
						first := d.chapters[0]
						fb := ui.ButtonBase(c.Key("wr-detail-first")).Row().Height(34).PaddingX(14).Gap(6).Radius(9).
							AlignItems(ui.Center).FocusRing(false).Label(tl("从第一章开始"))
						fb.Background(onOff(fb.Hovered(), pal.hover, pal.pillBg)).Border(1, pal.pillBorder)
						fb.Children(func() {
							ui.Text(c, tl("从第一章开始")).FontSize(12.5).FontWeight(600).TextColor(pal.text).SingleLine()
						})
						if fb.Clicked() {
							a.wrOpenReader(x, pg, strconv.Itoa(first.ChapterUID))
						}
					}
				})
			})
		})

		// Table of contents.
		ui.Box(c).Height(1).Background(pal.hairline)
		ui.Row(c.Key("wr-toc-head")).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("目录")).FontSize(15).FontWeight(700).TextColor(pal.strong).Grow(1)
			if d.loading {
				ui.Text(c, tl("加载中…")).FontSize(11.5).TextColor(pal.muted)
			}
		})
		if len(d.chapters) == 0 {
			ui.Text(c, tl("目录为空")).FontSize(12.5).TextColor(pal.muted)
			return
		}
		for i, ch := range d.chapters {
			entry := ch
			idx := i
			title := strings.TrimSpace(entry.Title)
			if title == "" {
				title = fmt.Sprintf("第 %d 章", idx+1)
			}
			row := ui.ButtonBase(c.Key(fmt.Sprintf("wr-toc-row:%d", entry.ChapterUID))).Row().MinHeight(36).Padding(4, 8).Gap(8).
				AlignItems(ui.Center).FocusRing(false).Label(rawStr(title)).Radius(8)
			if row.Hovered() {
				row.Background(pal.hover)
			}
			row.Children(func() {
				rawText(c, title).FontSize(13).TextColor(onOff(row.Hovered(), pal.strong, pal.text)).Grow(1).Shrink(1).MinWidth(0).SingleLine()
				if entry.Paid == 1 {
					ui.Text(c, "🔒").FontSize(10).SingleLine().Shrink(0)
				}
			})
			if row.Clicked() {
				a.wrOpenReader(x, pg, strconv.Itoa(entry.ChapterUID))
			}
		}
	})
}
