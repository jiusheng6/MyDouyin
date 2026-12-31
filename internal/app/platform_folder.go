package app

import (
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	livepkg "douyin/internal/live"
)

// Only keep the group key. Uninstalling or hiding a plugin must take effect
// even while this view is open.
type platformFolder struct {
	key   string
	query string
}

// Keep the primary (current or last used) in a bounded strip. Use the last
// configured entry to expose a newly appended plugin on first discovery.
// The original order is unchanged for shortcuts, dragging and the full list.
func shortlistModes(modes []appMode, primary appMode, limit int) []appMode {
	if len(modes) <= limit {
		return modes
	}
	quick := slices.Clone(modes[:limit])
	if !slices.Contains(quick, primary) {
		quick[limit-1] = primary
	} else if limit > 1 && primary != quick[limit-1] {
		quick[limit-1] = modes[len(modes)-1]
	}
	return quick
}

func (a *app) platformMore(c *ui.Context, g modeGroup, height float32, hidden int) {
	title := tl("更多") + " · " + tl(a.modeGroupName(g))
	b := ui.ButtonBase(c.Key("more:" + g.key)).Row().Height(height).PaddingX(9).Gap(5).Center().Radius(9).
		Label(rawStr(title)).Tooltip(rawStr(title))
	b.Background(onOff(b.Hovered() || b.FocusVisible(), pal.press, pal.hover))
	b.Children(func() {
		ui.Text(c, tl("更多")).FontSize(12).FontWeight(boldWeight(600)).TextColor(pal.text).SingleLine()
		rawText(c, "+"+strconv.Itoa(hidden)).FontSize(11).TextColor(pal.muted).SingleLine()
	})
	if b.Clicked() {
		a.edge = modeDock{}
		a.brandHoverAt = time.Time{}
		a.brandMenuOpen = true
		a.brandFolder = &platformFolder{key: g.key}
	}
}

// Reuse the popover instead of extending it down the screen. Navigation and
// search stay outside the scroll region, including on short windows.
func (a *app) renderPlatformFolder(c *ui.Context, g modeGroup, f *platformFolder, w, h float32) {
	type item struct {
		m     appMode
		panda bool
	}
	panda := runtime.GOOS == "windows" && slices.Contains(g.modes, modeLive)
	count := len(g.modes)
	if panda {
		count++
	}
	ui.Row(c.Key("folder-top")).Height(32).PaddingX(5).Gap(8).AlignItems(ui.Center).Children(func() {
		if iconButton(c.Key("back"), iconBack, 16, pal.text, "返回").Size(30, 30).Clicked() {
			a.brandFolder = nil
		}
		ui.Text(c, tl(a.modeGroupName(g))).FontSize(14).FontWeight(boldWeight(700)).TextColor(pal.strong).Grow(1).SingleLine()
		rawText(c, strconv.Itoa(count)).FontSize(12).TextColor(pal.muted)
	})
	if count > 6 {
		ui.Row(c.Key("folder-filter")).Height(34).PaddingX(10).Gap(7).Radius(8).AlignItems(ui.Center).
			Background(pal.searchTint).Border(1, pal.searchBorder).Children(func() {
			ui.Icon(c, iconSearch).Size(15, 15).TextColor(pal.muted)
			ui.TextInputBase(c.Key("query"), &f.query).Placeholder(tl("搜索平台")).Label(tl("搜索平台")).Grow(1).MinWidth(0).FontSize(13)
			if f.query != "" && iconButton(c.Key("clear"), iconClose, 12, pal.muted, "清空输入").Clicked() {
				f.query = ""
			}
		})
	}
	ui.Box(c).Height(1).MarginX(5).Background(pal.hairline)
	q := strings.ToLower(strings.TrimSpace(f.query))
	matches := make([]item, 0, count)
	for _, m := range g.modes {
		if q == "" || strings.Contains(strings.ToLower(a.modeTitle(m)+" "+tl(a.modeAboutOf(m).short)+" "+m.String()), q) {
			matches = append(matches, item{m, false})
		}
	}
	if panda && strings.Contains("pandalive", q) {
		matches = append(matches, item{modeLive, true})
	}
	pandaSelected := panda && a.mode == modeLive && a.ml != nil && a.ml.discoverOpen && a.ml.platformFilter == livepkg.PlatformPandaLive
	cols := onOff(w < 335, 1, 2)
	ui.Scroll(c.Key("folder-grid:" + g.key + ":" + q)).FillWidth().MaxHeight(max(44, min(304, h-175))).Gap(5).Children(func() {
		if len(matches) == 0 {
			ui.Text(c, tl("没有匹配的平台")).FontSize(13).TextColor(pal.muted).Padding(14)
		}
		for i := 0; i < len(matches); i += cols {
			ui.Row(c.Key(i)).Gap(5).PaddingX(3).Children(func() {
				for j := i; j < i+cols; j++ {
					if j >= len(matches) {
						ui.Box(c).Width(0).Grow(1)
						break
					}
					it := matches[j]
					a.brandMenuTile(c, it.m, it.panda, a.mode == it.m && it.panda == pandaSelected, false)
				}
			})
		}
	})
}
