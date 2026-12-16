package app

import (
	livepkg "douyin/internal/live"

	"github.com/egoist/mygo/ui"
)

// Site follows share the gallery and pager with discovery. Local subscriptions
// always come from the existing follow store, including when signed out.
func (l *liveApp) pandaFollowsOpen() bool {
	return l.platformFilter == livepkg.PlatformPandaLive && (l.pandaFollowing || !l.discoverOpen)
}

func (l *liveApp) cancelPandaFollowing() {
	if l.pandaFollowingCancel != nil {
		l.pandaFollowingCancel()
		l.pandaFollowingCancel = nil
	}
}

func (a *app) liveOpenPandaFollows(l *liveApp) {
	if !a.livePlatformLoggedIn(l, livepkg.PlatformPandaLive) {
		l.leaveDiscover()
		return
	}
	l.pandaFollowing = true
	a.liveLoadDiscover("", 1)
}

// Called after login, account restoration, sign-out or session expiry. Always
// discard the previous page even when two accounts have the same nickname.
func (a *app) livePandaAccountChanged(l *liveApp) bool {
	if !l.pandaFollowsOpen() {
		return false
	}
	a.liveOpenPandaFollows(l)
	return true
}

func (l *liveApp) pandaLocalRooms() []livepkg.SearchRoom {
	channels := l.filteredChannels()
	rooms := make([]livepkg.SearchRoom, 0, len(channels))
	for _, ch := range channels {
		if ch.Platform != livepkg.PlatformPandaLive {
			continue
		}
		st, _ := l.roomStatus(ch)
		rooms = append(rooms, livepkg.SearchRoom{
			Platform: ch.Platform,
			RoomID:   ch.RoomID,
			Anchor:   firstNonEmptyStr(ch.Name, st.Anchor, ch.RoomID),
			Title:    st.Title,
			Category: st.Category,
			State:    st.State,
			Avatar:   st.Avatar,
			Cover:    st.Cover,
			IsAdult:  st.IsAdult,
		})
	}
	return rooms
}

func (a *app) livePandaFollowingBar(c *ui.Context, l *liveApp) {
	ui.Row(c.Key("live-panda-following-bar")).Height(26).Gap(4).AlignItems(ui.Center).Children(func() {
		liveFilterChip(c, "live-panda-site", "", "官网关注", l.pandaFollowing, pal.accent, func() {
			if a.livePlatformLoggedIn(l, livepkg.PlatformPandaLive) {
				a.liveOpenPandaFollows(l)
			} else if !l.pandaChecking() {
				a.liveOpenAuthDialog(livepkg.PlatformPandaLive)
			}
		})
		liveFilterChip(c, "live-panda-local", "", "本地订阅", !l.pandaFollowing, pal.accent, l.leaveDiscover)
		ui.Spacer(c)
		if l.pandaFollowing {
			a.livePandaPager(c, l)
			return
		}
		if iconButton(c.Key("live-panda-local-refresh"), iconRefresh, 12, pal.text, "刷新开播状态").Size(22, 22).
			Tooltip(tl("刷新开播状态")).Disabled(l.checking).Clicked() {
			a.liveRefreshStatuses()
		}
		if iconButton(c.Key("live-panda-popout"), iconExternalWindow, 12, pal.text, "弹出副窗").Size(22, 22).
			Tooltip(tl("弹出副窗")).Clicked() {
			a.openSplitWindow(modeLive)
		}
	})
	if !l.pandaSignedIn {
		msg := onOff(l.pandaChecking(), "正在恢复 PandaLive 登录…", "登录 PandaLive 后可查看官网关注")
		ui.Text(c, tl(msg)).FontSize(11.5).TextColor(pal.muted).MaxLines(2)
	}
}

func (a *app) livePandaFollowingEmpty(c *ui.Context, l *liveApp) {
	ui.Column(c.Key("live-panda-following-empty")).Grow(1).Center().Padding(16).Gap(8).Children(func() {
		if l.discoverBusy {
			ui.Spinner(c).Size(22, 22).TextColor(pal.accent).Label(tl("正在加载官网关注…"))
			ui.Text(c, tl("正在加载官网关注…")).FontSize(12).TextColor(pal.muted)
			return
		}
		if l.discoverErr != "" {
			rawText(c, l.discoverErr).FontSize(12).TextColor(pal.muted).TextAlign(ui.Center).MaxLines(3)
			if ui.Button(c.Key("live-panda-following-retry"), tl("重试")).Clicked() {
				a.liveLoadDiscover("", l.discoverPandaPage)
			}
			return
		}
		ui.Text(c, tl("本页暂无官网关注")).FontSize(13).FontWeight(600).TextColor(pal.muted)
	})
}
