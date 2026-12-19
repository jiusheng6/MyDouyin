package app

import (
	"context"
	"strings"
	"time"

	livepkg "douyin/internal/live"
	"douyin/internal/live/pandalive"
	"github.com/egoist/mygo/ui"
)

// One account, shared by the search rail, gallery and all player headers.
// The regular account poll supplies the initial snapshot, including offline IDs.
type pandaBookmarks struct {
	ids        map[string]bool
	pending    string
	cancel     context.CancelFunc
	generation uint64
}

func (b *pandaBookmarks) reset() {
	if b.cancel != nil {
		b.cancel()
	}
	*b = pandaBookmarks{generation: b.generation + 1}
}

func (b *pandaBookmarks) set(id string, on bool) {
	if on {
		if b.ids == nil {
			b.ids = make(map[string]bool)
		}
		b.ids[strings.ToLower(id)] = true
	} else {
		delete(b.ids, strings.ToLower(id))
	}
}

var pandaFollowAdd = strokeIcon(`<circle cx="9" cy="8" r="4"/><path d="M2 20c0-3.5 3-6 7-6 1.3 0 2.5.3 3.5.8M18 13v8m-4-4h8"/>`)

func (a *app) livePandaBookmarkButton(c *ui.Context, l *liveApp, prefix, id string, floating bool) {
	a.livePandaBookmarkControl(c, l, prefix, id, floating, false)
}

func (a *app) livePandaBookmarkControl(c *ui.Context, l *liveApp, prefix, id string, floating, rail bool) {
	if !livepkg.ValidPandaLiveID(id) {
		return
	}
	b := &l.bookmarks
	key := "panda-bookmark:" + prefix + ":" + id
	on := b.ids[strings.ToLower(id)]
	label, hint := "关注", "关注到 PandaLive 官网"
	left := liveConfirmFor - a.clockNow().Sub(l.confirmAt)
	armed := on && l.confirmKey == key && left > 0
	if on {
		label, hint = "已关注", "取消 PandaLive 官网关注"
	}
	if armed {
		c.After(left)
		label, hint = "确认取关", "再次点击取消官网关注"
	}
	pending := strings.EqualFold(b.pending, id)
	if pending {
		label = "处理中…"
		hint = label
	}
	ink := onOff(armed, douyinAccent, onOff(on, pal.muted, liveRailInk()))
	if floating && !armed {
		ink = white
	}
	btn := ui.ButtonBase(c.Key(key)).Height(22).PaddingX(6).Radius(6).Center().Shrink(0).
		Background(onOff(armed, douyinAccent.Alpha(0.15), onOff(on, pal.muted.Alpha(0.13), pal.accent.Alpha(0.16)))).
		FocusRing(false).Label(tl(hint)).Tooltip(tl(hint)).Disabled(b.pending != "")
	if rail {
		icon, color, bg := pandaFollowAdd, pal.text, liveRailSurface()
		switch {
		case pending:
			icon, color = iconMore, pal.muted
		case armed:
			icon, color, bg = iconClose, white, douyinAccent
		case on:
			icon, color, bg = iconFollow, liveRailInk(), pal.accent.Alpha(0.16)
		case btn.Hovered():
			bg = pal.pillHoverBg
		}
		btn.Size(26, 26).PaddingX(0).Radius(13).Background(bg).Children(func() {
			ui.Icon(c, icon).Size(15, 15).TextColor(color)
		})
	} else {
		btn.Children(func() { ui.Text(c, tl(label)).FontSize(11).FontWeight(600).TextColor(ink).SingleLine() })
	}
	if !btn.Clicked() {
		return
	}
	if on && !armed {
		l.confirmKey, l.confirmAt = key, a.clockNow()
		return
	}
	l.confirmKey = ""
	a.liveSetPandaBookmark(l, id, !on)
}

func (a *app) liveSetPandaBookmark(l *liveApp, id string, want bool) {
	b, svc := &l.bookmarks, l.service()
	if svc == nil || b.pending != "" || !livepkg.ValidPandaLiveID(id) {
		return
	}
	account := l.pandaAccount()
	if account == "" {
		a.liveOpenAuthDialog(livepkg.PlatformPandaLive)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	b.pending, b.cancel = id, cancel
	b.generation++
	gen := b.generation
	action := onOff(want, pandalive.BookmarkAdd, pandalive.BookmarkRemove)
	go func() {
		defer cancel()
		state, err := svc.PandaLiveBookmark(ctx, id, action)
		a.post(func() {
			if a.ml != l || b.generation != gen {
				return
			}
			b.pending, b.cancel = "", nil
			if l.pandaAccount() != account {
				a.liveRefreshPandaRooms()
				a.toast = tl("PandaLive 账号已变化，请重新检查关注列表")
				return
			}
			if err != nil || state != want {
				a.toast = tl("未能确认 PandaLive 官网关注状态，请刷新官网关注列表")
				if l.pandaRemote.enabled {
					a.toast = tl("未能确认官网关注，请检查服务器版本和 PandaLive 授权")
					a.refreshPandaAccount(l)
				}
				return
			}
			b.set(id, state)
			a.toast = tl(onOff(state, "已加入 PandaLive 官网关注", "已取消 PandaLive 官网关注"))
			// Discard an older in-flight poll without reopening the playing room.
			l.checkGen++
			l.checking = false
			a.liveRefreshStatuses()
			if l.pandaFollowing {
				page := l.discoverPandaPage
				if !state && len(l.discoverResults) == 1 && page > 1 {
					page--
				}
				a.liveLoadDiscover("", max(1, page))
			}
		})
	}()
}
