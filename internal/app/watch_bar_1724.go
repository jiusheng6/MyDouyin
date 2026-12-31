package app

import (
	"slices"
	"strconv"
	"strings"

	"douyin/internal/dy"
	"douyin/internal/hg"
	"douyin/internal/hub"
	"douyin/internal/yt"
	"github.com/egoist/mygo/ui"
)

// watchBar is how far a video was watched, along the foot of its cover: frac
// of the width over a faint track. It is in the color chosen in the settings,
// else in accent. A cover not watched has none.
func (a *app) watchBar(c *ui.Context, frac float32, accent ui.Color) {
	if frac <= 0 {
		return
	}
	color, track := accent, ui.RGBA(255, 255, 255, 0.3)
	if a.watchBarHex != "" {
		color = ui.Hex(a.watchBarHex)
		if 299*int(color.R)+587*int(color.G)+114*int(color.B) > 170*1000 { // a light bar is lost on a light track
			track = ui.RGBA(0, 0, 0, 0.5)
		}
	}
	ui.Box(c.Key("watch-bar")).Absolute().Left(0).Right(0).Bottom(0).Height(3).Background(track).PassThrough().Children(func() {
		ui.Box(c).Absolute().Left(0).Top(0).Bottom(0).WidthPercent(100 * min(1, frac)).Background(color).PassThrough()
	})
}

// watchedFrac is how much of it a record of the timeline says was watched: of
// the whole work when total says how many episodes it has, else of the episode
// last played. One whose place or length is not known, as 抖音's, was watched
// all the same, and counts as through.
func watchedFrac(it hub.Item, total int) float32 {
	if it.Live {
		return 0
	}
	part := float32(1)
	if it.Unfinished() && it.Duration > 0 {
		part = float32(it.Progress) / float32(it.Duration)
	}
	if total > 1 && it.Episode > 0 {
		return (float32(min(it.Episode, total)-1) + part) / float32(total)
	}
	return part
}

// watchedOn is watchedFrac of what the timeline has for id, 0 for nothing.
// 无痕模式 hides the records of its sources here as in 观看记录.
func (a *app) watchedOn(src hub.Source, id string, total int) float32 {
	if a.incognitoFor(src) {
		return 0
	}
	it, ok := a.hub.Get(src, id)
	if !ok {
		return 0
	}
	return watchedFrac(it, total)
}

// dyWatched is watchedOn for a short video in p. 观看历史 has nothing but
// watched videos, so there only a known place is worth a bar.
func (a *app) dyWatched(p *page, v dy.Video) float32 {
	if v.Live != nil {
		return 0
	}
	if p.isWatchHistory() {
		if it, _ := a.hub.Get(a.shortVideoSource(), v.ID); it.Progress <= 0 {
			return 0
		}
	}
	return a.watchedOn(a.shortVideoSource(), v.ID, 0)
}

// ytWatched is how far v was watched here, else on the account.
func (a *app) ytWatched(v yt.Video) float32 {
	if v.IsLive || v.PlaylistID != "" || a.incognitoFor(hub.YouTube) {
		return 0
	}
	if frac := a.watchedOn(hub.YouTube, v.ID, 0); frac > 0 {
		return frac
	}
	return float32(v.WatchedPercent) / 100
}

// hgWatchedFrac is how much of a drama was watched, by its episodes: they are
// a minute or two each. total is how many the card says it has.
func hgWatchedFrac(e hg.WatchEntry, total int) float32 {
	switch {
	case e.EpisodeIndex <= 0:
		return 0
	case e.SeriesDone():
		return 1
	}
	return watchedFrac(hub.Item{Episode: e.EpisodeIndex, Progress: e.Position, Duration: e.Duration}, max(total, e.EpisodeCount))
}

var watchBarPresets = append(slices.Clone(browserGroupColorPresets),
	browserGroupColorPreset{label: "红色", hex: "#ef4444"},
	browserGroupColorPreset{label: "黄色", hex: "#facc15"},
)

// normalizeHexColor is raw as #rrggbb, "" when it is not six hex digits.
func normalizeHexColor(raw string) string {
	digits := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(raw), "#"))
	if _, err := strconv.ParseUint(digits, 16, 32); err != nil || len(digits) != 6 {
		return ""
	}
	return "#" + digits
}

// watchBarRow is 设置 → 外观与窗口's color of the watch bars. What is typed
// takes effect once it is a color; anything else is dropped on leaving.
func (a *app) watchBarRow(s *settingsUI) {
	c := s.c
	s.row("观看进度条颜色", "视频封面底边那条进度的颜色，默认跟随各模式的主题色。可选一种颜色，或输入 #RRGGBB", func() {
		ui.Column(c.Key("watchBarColor")).Gap(6).AlignItems(ui.End).Shrink(0).Children(func() {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				for _, p := range watchBarPresets {
					sw := ui.ButtonBase(c.Key("watch-bar-"+p.hex)).Size(24, 24).Radius(12).Center().FocusRing(false).
						AccessSelected(a.watchBarHex == p.hex).Label(tl("进度条颜色：" + p.label)).Tooltip(tl(p.label))
					if a.watchBarHex == p.hex {
						sw.Border(2, ui.Hex(p.hex))
					} else if sw.Hovered() || sw.FocusVisible() {
						sw.Background(pal.press)
					}
					sw.Children(func() { ui.Box(c).Size(14, 14).Radius(7).Background(ui.Hex(p.hex)) })
					if sw.Clicked() {
						a.watchBarHex = p.hex
					}
				}
			})
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				follow := ui.ButtonBase(c.Key("watch-bar-follow")).Height(28).PaddingX(10).Radius(6).Center().FocusRing(false).
					AccessSelected(a.watchBarHex == "").Label(tl("进度条颜色跟随主题")).Border(1, pal.hairline)
				if a.watchBarHex == "" || follow.Hovered() || follow.FocusVisible() {
					follow.Background(pal.press)
				}
				follow.Children(func() {
					ui.Text(c, tl("跟随主题")).FontSize(12).FontWeight(boldWeight(500)).
						TextColor(onOff(a.watchBarHex == "", pal.strong, pal.muted)).SingleLine()
				})
				if follow.Clicked() {
					a.watchBarHex = ""
				}
				if !c.Focused(a.watchBarBox) {
					a.watchBarDraft = a.watchBarHex
				}
				if a.watchBarHex != "" {
					ui.Box(c.Key("watch-bar-now")).Size(14, 14).Radius(7).Background(ui.Hex(a.watchBarHex))
				}
				in := ui.TextInput(c.Key("watch-bar-hex"), &a.watchBarDraft).Bind(&a.watchBarBox).Width(96).Height(28).
					Placeholder("#RRGGBB").Label(tl("自定义进度条颜色"))
				hex := normalizeHexColor(a.watchBarDraft)
				if in.Changed() && hex != "" {
					a.watchBarHex = hex
				}
				if a.watchBarDraft != "" && hex == "" {
					in.Invalid(true).TextColor(c.Theme().Danger)
				}
			})
		})
	})
}
