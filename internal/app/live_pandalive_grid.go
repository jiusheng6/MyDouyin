package app

import (
	"strconv"
	"strings"

	livepkg "douyin/internal/live"
	"github.com/egoist/mygo/ui"
)

func pandaLogo(c *ui.Context, size float32) ui.Element {
	return ui.Image(c, platPandaLiveLogo).Size(size, size).Radius(size * 0.22).Fit(ui.Contain).Shrink(0)
}

func (l *liveApp) pandaAvatar(c *ui.Context, raw, cover string, size float32) ui.Element {
	// The image cache is keyed by URL. Don't cache an avatar-sized copy
	// of a cover that will also be used by the gallery and player.
	var avatar *ui.Bitmap
	if raw == "" || raw == cover || l.img.failedAt(raw) {
		avatar = l.img.getSized(cover, coverEdge)
	} else {
		avatar = l.img.getSized(raw, 96)
	}
	if avatar != nil {
		return ui.Image(c, avatar).Size(size, size).Radius(size / 2).Fit(ui.Cover).Shrink(0)
	}
	return pandaLogo(c, size)
}

func pandaAgeBadge(c *ui.Context) ui.Element {
	return ui.Box(c).Height(17).PaddingX(5).Radius(5).Shrink(0).Center().Background(ui.Hex("#d5254a")).Children(func() {
		ui.Text(c, "19+").FontSize(10.5).FontWeight(boldWeight(750)).TextColor(white).SingleLine()
	})
}

func (a *app) livePandaPager(c *ui.Context, l *liveApp) {
	page := l.discoverPandaPage
	if page < 1 {
		return
	}
	pager := func(key string, icon *ui.SVG, label string, target int, enabled bool) {
		enabled = enabled && !l.discoverBusy
		if iconButton(c.Key(key), icon, 12, onOff(enabled, pal.text, pal.faint), label).Size(22, 22).Tooltip(tl(label)).Disabled(!enabled).Clicked() {
			a.liveLoadDiscover(l.discoverKeyword, target)
		}
	}
	pager("live-panda-prev", iconBack, "上一页", page-1, page > 1)
	ui.Text(c, strconv.Itoa(page)).FontSize(12).TextColor(pal.text)
	pager("live-panda-next", iconNext, "下一页", page+1, l.discoverHasMore)
}

// Share the sidebar's result set, but keep the gallery's scroll position when
// a room opens. Closing the player brings the same cards back into view.
func (a *app) livePandaGallery(c *ui.Context, l *liveApp) {
	w, _ := a.roomSize(c)
	w -= onOff(l.sidebarCollapsed, float32(0), 289) + onOff(l.chatOpen, float32(314), 0)
	const gap = 14
	cols := max(1, min(6, int((w-42+gap)/(226+gap))))
	local := !l.discoverOpen
	ui.Column(c.Key("panda-gallery")).Fill().Radius(10).Clip().Background(pal.raised).Border(1, pal.hairline).Children(func() {
		ui.Row(c).Height(54).PaddingX(16).Gap(8).AlignItems(ui.Center).Children(func() {
			pandaLogo(c, 28)
			ui.Text(c, "PandaLive").FontWeight(boldWeight(750)).FontSize(17).TextColor(pal.strong).SingleLine()
			title := tl(onOff(l.pandaAdultOnly, "19+ 直播", "推荐直播"))
			switch {
			case local:
				title = tl("本地订阅")
			case l.pandaFollowing:
				title = tl("官网关注")
			case l.discoverKeyword != "":
				if l.pandaAdultOnly {
					pandaAgeBadge(c)
				}
				title = tl("搜索结果") + "  ·  " + l.discoverKeyword
			}
			rawText(c, title).FontWeight(550).FontSize(14).TextColor(pal.muted).SingleLine().Grow(1).Shrink(1).MinWidth(0)
			if l.sidebarCollapsed {
				a.livePandaPager(c, l)
			}
		})
		items := l.discoverResults
		if local {
			items = l.pandaLocalRooms()
		}
		if l.discoverBusy || len(items) == 0 {
			ui.Column(c).Grow(1).Center().Gap(12).Padding(20).Children(func() {
				if l.pandaChecking() || l.discoverBusy {
					label := onOff(l.pandaFollowing, "正在加载官网关注…", "正在加载直播…")
					if l.pandaChecking() {
						label = "正在恢复 PandaLive 登录…"
					}
					ui.Spinner(c).Size(26, 26).TextColor(pal.accent).Label(tl(label))
					ui.Text(c, tl(label)).FontSize(13).TextColor(pal.muted)
					return
				}
				if local {
					pandaLogo(c, 48)
					if strings.TrimSpace(l.searchQuery) != "" || strings.TrimSpace(l.rawInput) != "" && !livepkg.IsDirectLinkOrCommand(l.rawInput) {
						ui.Text(c, tl("本地订阅中没有这位主播")).FontSize(16).FontWeight(boldWeight(600)).TextColor(pal.text)
						if ui.Button(c.Key("panda-local-clear"), tl("清空搜索")).Clicked() {
							l.leaveDiscover()
						}
						return
					}
					ui.Text(c, tl("还没有 PandaLive 本地订阅")).FontSize(16).FontWeight(boldWeight(600)).TextColor(pal.text)
					ui.Text(c, tl("点击推荐列表中的「+」即可添加本地订阅")).FontSize(13).TextColor(pal.muted).TextAlign(ui.Center)
					if !l.pandaSignedIn {
						ui.Text(c, tl("登录 PandaLive 后可查看官网关注")).FontSize(13).TextColor(pal.muted)
						if ui.Button(c.Key("panda-follow-login"), tl(onOff(l.pandaRemote.enabled, "PandaLive 服务器账号", "打开 PandaLive 官网"))).Clicked() {
							a.liveOpenAuthDialog(livepkg.PlatformPandaLive)
						}
					} else if ui.Button(c.Key("panda-local-browse"), tl("推荐直播")).Clicked() {
						a.livePandaBrowse(false)
					}
					return
				}
				msg := tl(onOff(l.discoverPandaPage > 0, "本页暂无直播，可翻页或刷新列表", "未找到相关直播间"))
				if l.pandaFollowing {
					msg = tl("本页暂无官网关注")
				}
				rawText(c, firstNonEmptyStr(l.discoverErr, msg)).FontSize(14).TextColor(pal.muted).TextAlign(ui.Center).MaxLines(4)
				if ((l.pandaFollowing || l.pandaAdultOnly) && !l.pandaSignedIn) || l.pandaRemote.failed {
					if ui.Button(c.Key("panda-verify-login"), tl(onOff(l.pandaRemote.enabled, "PandaLive 服务器账号", "打开 PandaLive 官网"))).Clicked() {
						a.liveOpenAuthDialog(livepkg.PlatformPandaLive)
					}
				} else if !l.pandaFollowing && l.pandaAdultOnly && !l.pandaVerified() {
					if ui.Button(c.Key("panda-public"), tl("推荐直播")).Clicked() {
						a.livePandaBrowse(false)
					}
				} else if l.discoverHasMore {
					if ui.Button(c.Key("panda-empty-next"), tl("下一页")).Clicked() {
						a.liveLoadDiscover(l.discoverKeyword, l.discoverPandaPage+1)
					}
				} else if l.discoverErr != "" && ui.Button(c.Key("panda-retry"), tl("重试")).Clicked() {
					a.liveLoadDiscover(l.discoverKeyword, l.discoverPandaPage)
				}
			})
			return
		}
		rows := (len(items) + cols - 1) / cols
		l.pandaGrid.KeepOffset = true
		ui.List(c.Key("panda-grid"), &l.pandaGrid, rows, func(row int) {
			ui.Row(c).Padding(0, 16, 18, 16).Gap(gap).AlignItems(ui.Start).Children(func() {
				for i := range cols {
					n := row*cols + i
					if n >= len(items) {
						ui.Box(c).Grow(1).Basis(0).MinWidth(0)
						continue
					}
					ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(5).Children(func() {
						a.livePandaCard(c, l, items[n])
					})
				}
			})
		}).Grow(1).MinHeight(0)
	})
}

func (a *app) livePandaCard(c *ui.Context, l *liveApp, rm livepkg.SearchRoom) {
	name := firstNonEmptyStr(rm.Anchor, rm.RoomID)
	title := firstNonEmptyStr(rm.Title, rm.Category, "#"+rm.RoomID)
	if l.discoverKeyword != "" && rm.Title != "" && !rm.Locked {
		title = "#" + rm.RoomID + " · " + title
	}
	offline := rm.State == livepkg.StateOffline
	ch, _ := l.isChannelSubscribed(rm.Platform, rm.RoomID)
	room := liveChanDrag{Platform: rm.Platform, RoomID: rm.RoomID, Name: name, Title: rm.Title, Cover: rm.Cover, ChanID: ch.ID}
	openInTab := a.liveRoomTabOpener(l, room, rm.PandaRoomType, rm.PasswordRequired, rm.Locked)
	btn := ui.ButtonBase(c.Key("panda-card:" + rm.RoomID)).Column().MinWidth(0).
		AlignItems(ui.Stretch).Justify(ui.Start).Gap(9).Label(rawStr(name + " · " + title)).ContextMenu(a.liveRoomMenu(room, openInTab))
	a.browserCardInput(btn, openInTab)
	hover := btn.Hovered()
	btn.Children(func() {
		ui.Box(c).AspectRatio(16.0 / 9.0).Radius(9).Clip().Background(pal.well).Center().Children(func() {
			if offline && (rm.Cover == "" || rm.Cover == rm.Avatar) {
				l.pandaAvatar(c, rm.Avatar, "", 64)
			} else if bmp := l.img.getSized(rm.Cover, coverEdge); bmp != nil {
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFade)
			} else {
				pandaLogo(c, 46).Opacity(0.55)
			}
			ui.Row(c).Absolute().Top(8).Left(8).Gap(5).AlignItems(ui.Center).Children(func() {
				if rm.IsAdult {
					pandaAgeBadge(c)
				}
				if rm.Locked {
					ui.Text(c, tl("需要年龄验证")).Padding(3, 6).Radius(5).Background(ui.RGBA(8, 12, 24, 0.68)).FontSize(11).TextColor(white).SingleLine()
				} else if offline {
					ui.Box(c).Height(19).PaddingX(7).Radius(5).Center().Background(ui.RGBA(8, 12, 24, 0.68)).Children(func() {
						ui.Text(c, tl("未开播")).FontSize(11).TextColor(white).SingleLine()
					})
				} else if count := formatLiveViewerCount(rm.Online, rm.OnlineText); count != "" {
					ui.Row(c).Height(18).PaddingX(6).Gap(4).AlignItems(ui.Center).Radius(5).Background(ui.RGBA(8, 12, 24, 0.72)).Children(func() {
						ui.Icon(c, iconEye).Size(12, 12).TextColor(white)
						rawText(c, count).FontWeight(boldWeight(600)).FontSize(11).TextColor(white).SingleLine()
					})
				}
			})
			if !offline && !rm.Locked {
				ui.Row(c).Absolute().Bottom(8).Right(8).Gap(4).Children(func() {
					pandaReplayBadge(c, rm.Title, rm.PandaReplay)
					pandaRoomBadge(c, rm.PandaRoomType, rm.PasswordRequired, true)
				})
			}
			if hover && !offline && !rm.Locked {
				ui.Box(c).Size(38, 38).Radius(19).Background(ui.RGBA(8, 12, 24, 0.64)).Center().Children(func() {
					ui.Icon(c, onOff(rm.PandaRoomType != "" || rm.PasswordRequired, pandaLockIcon, iconPlay)).Size(17, 17).TextColor(white)
				})
			}
			ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Radius(9).Border(1, onOff(hover, pal.accent, pal.hairline)).PassThrough()
		})
	})
	open := btn.Clicked() && !a.browserHandleCardClick(btn, openInTab)
	ui.Row(c).Gap(9).AlignItems(ui.Center).Children(func() {
		info := ui.ButtonBase(c.Key("panda-info:" + rm.RoomID)).Row().AlignItems(ui.Center).Justify(ui.Start).
			Grow(1).MinWidth(0).Gap(9).FocusRing(false).Label(rawStr(name)).ContextMenu(a.liveRoomMenu(room, openInTab))
		info.Children(func() {
			l.pandaAvatar(c, rm.Avatar, rm.Cover, 34)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				rawText(c, name).FontSize(13.5).FontWeight(boldWeight(650)).TextColor(onOff(hover || info.Hovered(), pal.accent, pal.strong)).SingleLine()
				rawText(c, title).FontSize(12).TextColor(pal.muted).SingleLine()
			})
		})
		if info.Clicked() {
			if rm.Locked {
				open = true
			} else {
				a.openPandaProfile(l, rm.RoomID)
			}
		}
		a.pandaSaveButton(c, l, "card", rm, ch.ID)
	})
	if open {
		if a.livePandaGate(l, rm.PandaRoomType, rm.PasswordRequired) {
			return
		}
		if rm.Locked {
			a.liveOpenAuthDialog(rm.Platform)
			return
		}
		a.liveSelectRoom(l.targetPlaySlot(), rm.Platform, rm.RoomID, rm.Title, rm.Anchor, rm.Cover, ch.ID)
	}
}
