package app

import (
	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
)

// biliPersonalLink is one of the signed-in user's own pages, which the top bar
// opens beside the account (#2010).
type biliPersonalLink struct {
	key, label, name string // name says whose page it is, where label is short
	icon             *ui.SVG
	on               bool
	open             func()
}

func (a *app) biliPersonalLinks(b *biliApp) []biliPersonalLink {
	root := len(b.stack) == 0
	tab := func(t int) bool { return root && b.root == biliRootMine && b.mine != nil && b.mine.tab == t }
	links := []biliPersonalLink{
		{"dynamic", "动态", "关注动态", iconFollow, root && b.root == biliRootDynamic, func() { a.biliSelectRoot(biliRootDynamic) }},
		{"fav", "收藏", "我的收藏夹", iconStar, tab(biliMineTabFavorites), func() { a.biliOpenMineTab(biliMineTabFavorites) }},
		{"history", "历史", "历史记录", iconHistory, tab(biliMineTabHistory), func() { a.biliOpenMineTab(biliMineTabHistory) }},
	}
	if b.account.MID > 0 {
		links = append(links, biliPersonalLink{"space", "空间", "个人空间", iconUser, b.onOwnSpace(), func() { a.biliOpenOwnSpace(b) }})
	}
	return links
}

// ownSpace tells whether sp is the signed-in user's.
func (b *biliApp) ownSpace(sp *biliSpaceState) bool {
	return b.signedIn && sp != nil && sp.mid > 0 && sp.mid == b.account.MID
}

func (b *biliApp) onOwnSpace() bool {
	top := b.top()
	return top != nil && top.kind == biliPageSpace && b.ownSpace(top.space)
}

// biliOpenOwnSpace opens the user's space, or loads it anew when it shows, as
// a click on the other pages' active entries does.
func (a *app) biliOpenOwnSpace(b *biliApp) {
	if b.onOwnSpace() {
		a.biliRefreshKey()
		return
	}
	a.biliSpaceOpener(bili.Author{MID: b.account.MID, Name: b.account.Name, Avatar: b.account.Avatar})()
}

// biliPersonalFits tells whether the top bar has room for links side by side
// with the search field still centred and 220 wide, its least there
// (fitSearchField). availW is what the bar's right group may use of the
// window's w, and nameW the most of the account's name it shows.
func (a *app) biliPersonalFits(c *ui.Context, b *biliApp, links []biliPersonalLink, w, availW, nameW float32) bool {
	const rest = 248 // the group's other buttons, the account less its name, and the gaps
	textW := func(s string, size float32) float32 {
		tw, _ := c.MeasureText(0, ui.Span{Text: tl(s), Size: size, Weight: boldWeight(600)})
		return tw
	}
	need := float32(rest+8) + min(nameW, textW(biliFirstNonEmpty(b.account.Name, "已登录"), 12.5))
	for _, l := range links {
		need += textW(l.label, 12.5) + 18 + 2
	}
	return availW-need-topGap-(w+a.pageLeft())/2 >= 110
}

// biliPersonalNav is 动态, 收藏, 历史, and 空间 left of the account in the top
// bar, folded into one menu where the window is too narrow for them.
func (a *app) biliPersonalNav(c *ui.Context, b *biliApp, w, availW, nameW float32) {
	links := a.biliPersonalLinks(b)
	if a.biliPersonalFits(c, b, links, w, availW, nameW) {
		ui.Row(c.Key("bili-personal")).Height(32).Padding(3, 4).Gap(2).Radius(16).AlignItems(ui.Center).Shrink(0).
			Background(pal.pillBg).Border(1, pal.pillBorder).Children(func() {
			for _, l := range links {
				btn := ui.ButtonBase(c.Key("bili-personal:" + l.key)).Height(26).PaddingX(9).Radius(13).
					Center().FocusRing(false).Label(tl(l.name)).Tooltip(tl(l.name))
				switch {
				case l.on:
					btn.Background(pal.accent.Alpha(0.18)).Border(1, pal.accent.Alpha(0.42))
				case btn.Hovered() || btn.FocusVisible():
					btn.Background(pal.pillHoverBg)
				}
				btn.Children(func() {
					ui.Text(c, tl(l.label)).FontSize(12.5).FontWeight(boldWeight(onOff(l.on, 600, 500))).
						TextColor(onOff(l.on, pal.accent, pal.text)).SingleLine()
				})
				if btn.Clicked() {
					l.open()
				}
			}
		})
		return
	}

	on := false
	for _, l := range links {
		on = on || l.on
	}
	btn := ui.ButtonBase(c.Key("bili-personal-menu")).Row().Height(32).PaddingX(10).Gap(4).Radius(16).AlignItems(ui.Center).
		Shrink(0).FocusRing(false).Label(tl("动态、收藏、历史和个人空间"))
	open := ui.Local(btn, "open", func() bool { return false })
	btn.Background(onOff(*open || btn.Hovered() || btn.FocusVisible(), pal.pillHoverBg, pal.pillBg)).
		Border(1, onOff(on, pal.accent.Alpha(0.42), pal.pillBorder)).Children(func() {
		ui.Text(c, tl("个人")).FontSize(12.5).FontWeight(500).TextColor(onOff(on, pal.accent, pal.text)).SingleLine()
		ui.Icon(c, iconChevronDown).Size(10, 10).TextColor(pal.muted)
	})
	if btn.Clicked() {
		*open = !*open
	}
	ui.PopoverBase(c.Key("bili-personal-pop"), btn, open, func(panel ui.Element) {
		panel.AttachTo(btn, ui.AnchorTopRight, ui.AnchorBottomRight).Top(6).Width(148).Padding(5).Gap(2).Radius(12).
			Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 12, 28, -6, pal.cardShadow).Role(ui.RoleMenu)
		for _, l := range links {
			row := ui.ButtonBase(c.Key(l.key)).Row().Role(ui.RoleMenuItem).Height(34).PaddingX(10).Gap(9).Radius(8).
				AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(tl(l.name))
			if row.Hovered() || row.FocusVisible() {
				row.Background(pal.popoverHover)
			}
			row.Children(func() {
				ui.Icon(c, l.icon).Size(15, 15).TextColor(onOff(l.on, pal.accent, pal.muted))
				ui.Text(c, tl(l.name)).FontSize(13).TextColor(onOff(l.on, pal.accent, pal.text)).SingleLine()
			})
			if row.Clicked() {
				*open = false
				l.open()
			}
		}
	})
}
