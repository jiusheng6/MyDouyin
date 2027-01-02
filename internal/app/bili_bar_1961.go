package app

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/hub"
)

// The B 站 player's bar as 设置 → MyBili → 播放页底栏 has it: in what order its
// items come and which it leaves out (#1961). 播放 / 暂停 always comes first.
const (
	biliBarIDNav          = "nav"
	biliBarIDClock        = "clock"
	biliBarIDDanmaku      = "danmaku"
	biliBarIDDanmakuSet   = "danmaku-set"
	biliBarIDDanmakuInput = "danmaku-input"
	biliBarIDChapters     = "chapters"
	biliBarIDGap          = "gap"
	biliBarIDEpisodes     = "episodes"
	biliBarIDAutoNext     = "auto-next"
	biliBarIDClear        = "clear"
	biliBarIDSponsor      = "sponsor"
	biliBarIDSubtitle     = "subtitle"
	biliBarIDAccel        = "accel"
	biliBarIDListen       = "listen"
	biliBarIDQuality      = "quality"
	biliBarIDAudio        = "audio"
	biliBarIDSpeed        = "speed"
	biliBarIDVolume       = "volume"
	biliBarIDFit          = "fit"
	biliBarIDPip          = "pip"
	biliBarIDDownload     = "download"
	biliBarIDStealth      = "stealth"
	biliBarIDExt          = "ext"
	biliBarIDSplit        = "split"
	biliBarIDTheater      = "theater"
	biliBarIDRotate       = "rotate"
	biliBarIDFull         = "full"
	biliBarIDDrawer       = "drawer"
)

// biliBarCatalog is the items in their default order. root is an item's place
// in biliBarFit, -1 for one a narrow bar keeps. 左右分界, the room between the
// items at the left and those at the right, is the one page: a layout always
// shows one, so it can be moved but not hidden.
var biliBarCatalog = newDockCatalog([]dockSpec{
	{id: biliBarIDNav, label: "上一集 / 下一集", note: "有上一集或下一集可切时显示", root: biliBarNav},
	{id: biliBarIDClock, label: "播放时间", root: -1},
	{id: biliBarIDDanmaku, label: "弹幕开关", root: biliBarDanmaku},
	{id: biliBarIDDanmakuSet, label: "弹幕设置", root: biliBarDanmakuSet},
	{id: biliBarIDDanmakuInput, label: "弹幕输入框", note: "画面下方没有发弹幕的一栏时显示", root: biliBarDanmakuInput},
	{id: biliBarIDChapters, label: "章节要点", note: "视频带章节时显示", root: biliBarChapters},
	{id: biliBarIDGap, label: "左右分界", note: "排在它上面的靠左，下面的靠右", isPage: true, root: -1},
	{id: biliBarIDEpisodes, label: "选集", note: "合集、分 P 视频和番剧播放时显示", root: biliBarEpisodes},
	{id: biliBarIDAutoNext, label: "连播", note: "有上一集或下一集可切时显示", root: biliBarAutoNext},
	{id: biliBarIDClear, label: "清屏", root: biliBarClear},
	{id: biliBarIDSponsor, label: "空降助手", note: "设置了空降助手服务器时显示", root: biliBarSponsor},
	{id: biliBarIDSubtitle, label: "字幕", root: biliBarSubtitle},
	{id: biliBarIDAccel, label: "加速", root: biliBarAccel},
	{id: biliBarIDListen, label: "听视频", root: -1},
	{id: biliBarIDQuality, label: "清晰度", root: biliBarQuality},
	{id: biliBarIDAudio, label: "音质", note: "视频有多档音质时显示", root: biliBarAudio},
	{id: biliBarIDSpeed, label: "倍速", root: biliBarSpeed},
	{id: biliBarIDVolume, label: "音量", root: -1},
	{id: biliBarIDFit, label: "去黑边", note: "窗口能贴合视频比例时显示", root: -1},
	{id: biliBarIDPip, label: "小窗", root: biliBarPip},
	{id: biliBarIDDownload, label: "下载", root: biliBarDownload},
	{id: biliBarIDStealth, label: "隐身模式", root: biliBarStealth},
	{id: biliBarIDExt, label: "外部播放器", root: biliBarExt},
	{id: biliBarIDSplit, label: "分屏", root: biliBarSplit},
	{id: biliBarIDTheater, label: "网页全屏", root: -1},
	{id: biliBarIDRotate, label: "旋转画面", root: biliBarRotate},
	{id: biliBarIDFull, label: "全屏", root: -1},
	{id: biliBarIDDrawer, label: "侧栏开关", note: "沉浸布局、网页全屏和全屏时显示", root: biliBarDrawer},
})

func (a *app) biliBarLayout() *dockLayout {
	a.biliBar.catalog = biliBarCatalog
	return &a.biliBar
}

func (a *app) biliBarSettings(s *settingsUI) {
	l := a.biliBarLayout()
	order, hidden := l.names()
	custom := order != nil || hidden != nil
	s.disclosure("bili-bar", "播放页底栏", "选择播放页底栏显示哪些按钮并调整顺序；隐藏后快捷键仍可用，「播放 / 暂停」始终在最左", onOff(custom, "已自定义", ""), custom, &a.settingsBiliBarOpen, func() {
		l.rows(s.c, s, "bili-bar", "重置底栏", "恢复播放页底栏的默认顺序并显示所有按钮", nil, func(string) {})
	})
}

// biliEpisodeTab is one list of the bar's 选集.
type biliEpisodeTab struct {
	name, title string
	n, playing  int
	covers      bool
	row         func(i int) biliEpisodeItem
	play        func(i int)
}

type biliEpisodeItem struct {
	bvid, title, cover string
	dur                time.Duration
}

// biliEpisodeTabs is what 选集 lists for bp: a 番剧's episodes, or the 分 P of
// the video, then the 合集 it is in.
func (a *app) biliEpisodeTabs(bp *biliPlayer) []biliEpisodeTab {
	if bp.pgc != nil {
		eps := bp.pgc.Episodes
		if len(eps) == 0 {
			return nil
		}
		return []biliEpisodeTab{{
			name: "选集", title: fmt.Sprintf("正片选集（%d/%d）", bp.pgcEpIdx+1, len(eps)), n: len(eps), playing: bp.pgcEpIdx, covers: true,
			row: func(i int) biliEpisodeItem {
				return biliEpisodeItem{title: pgcEpisodeLabel(eps[i]), cover: eps[i].Cover, dur: eps[i].Duration}
			},
			play: func(i int) { a.biliPlayPGCEpisodeFor(bp, i, 0) },
		}}
	}
	var tabs []biliEpisodeTab
	if pages := bp.detail.Pages; len(pages) > 1 {
		tabs = append(tabs, biliEpisodeTab{
			name: "分 P", title: fmt.Sprintf("视频选集（%d/%d）", bp.partIdx+1, len(pages)), n: len(pages), playing: bp.partIdx,
			row: func(i int) biliEpisodeItem {
				pg := pages[i]
				return biliEpisodeItem{title: fmt.Sprintf("P%d  %s", pg.Index, biliFirstNonEmpty(pg.Part, fmt.Sprintf("第%d部分", pg.Index))), dur: pg.Duration}
			},
			play: func(i int) { a.biliPlayPartFor(bp, i) },
		})
	}
	if sn := bp.detail.Season; sn != nil && len(sn.Episodes) > 1 {
		eps := sn.Episodes
		tabs = append(tabs, biliEpisodeTab{
			name: "合集", title: "合集 · " + biliFirstNonEmpty(sn.Title, "视频合集"), n: len(eps), playing: bp.seasonEpIndex(), covers: true,
			row: func(i int) biliEpisodeItem {
				ep := eps[i]
				return biliEpisodeItem{bvid: ep.BVID, title: biliFirstNonEmpty(ep.Title, ep.BVID), cover: ep.Cover, dur: ep.Duration}
			},
			play: func(i int) { a.biliPlaySeasonEpisodeFor(bp, eps[i]) },
		})
	}
	return tabs
}

// biliEpisodesMenu is the bar's 选集 (#1961): what the side panel's 选集 lists,
// for who watches with the panel shut.
func (a *app) biliEpisodesMenu(c *ui.Context, bp *biliPlayer, barW float32) {
	tabs := a.biliEpisodeTabs(bp)
	if len(tabs) == 0 {
		bp.epsOpen = false
		return
	}
	btn := chip(c.Key("bili-episodes"), "选集", true).Label(tl("选集列表"))
	_, winH := c.Size()
	a.pickerMenu(c, "bili-episodes-menu", btn, &bp.epsOpen, min(360, max(220, barW-24)), func() {
		at := max(0, slices.IndexFunc(tabs, func(t biliEpisodeTab) bool { return t.name == bp.epsTab }))
		tab := tabs[at]
		ui.Row(c.Key("bili-episodes-head")).Padding(5, 6, 6, 8).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl(tab.title)).FontSize(12.5).FontWeight(boldWeight(700)).TextColor(white).SingleLine().Grow(1).Shrink(1).MinWidth(0)
			if tab.name == "合集" {
				a.biliSeasonOrderPill(c, bp, vid)
			}
			if len(tabs) < 2 {
				return
			}
			for i, t := range tabs {
				b := ui.ButtonBase(c.Key("bili-episodes-tab:" + t.name)).Height(24).PaddingX(9).Radius(7).Center().Shrink(0).FocusRing(false).
					Role(ui.RoleTab).AccessSelected(i == at).Label(tl("选集：" + t.name))
				if i == at || b.Hovered() {
					b.Background(vid.press)
				}
				b.Children(func() {
					ui.Text(c, tl(t.name)).FontSize(12).FontWeight(boldWeight(600)).TextColor(onOff(i == at, vid.accent, vid.text)).SingleLine()
				})
				if b.Clicked() && i != at {
					bp.epsTab, bp.epsLocated, tab = t.name, false, t
				}
			}
		})
		rowH := onOff(tab.covers, float32(58), 34)
		if !bp.epsLocated {
			bp.epsLocated = true
			bp.epsList = ui.ListState{}
			bp.epsList.ScrollTo(max(0, tab.playing), ui.Center)
		}
		ui.List(c.Key(fmt.Sprintf("bili-episodes-list:%s:%s", tab.name, bp.video.BVID)), &bp.epsList, tab.n, func(i int) {
			if a.biliEpisodeMenuRow(c, bp, tab, i, rowH) {
				bp.epsOpen = false
				if i != tab.playing {
					tab.play(i)
				}
			}
		}).Height(min(float32(tab.n)*rowH, 348, max(rowH*2, winH-240))).Shrink(0)
	}).Clip() // it grows from one list's height to the other's
	if !bp.epsOpen {
		bp.epsLocated = false
	}
}

func (a *app) biliEpisodeMenuRow(c *ui.Context, bp *biliPlayer, tab biliEpisodeTab, i int, h float32) bool {
	it, active := tab.row(i), i == tab.playing
	row := ui.ButtonBase(c.Key(fmt.Sprintf("bili-episode:%d", i))).Row().FillWidth().Height(h).PaddingX(8).Gap(10).Radius(7).
		AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Role(ui.RoleMenuItemRadio).Checked(active).Label(tl(it.title))
	switch {
	case active:
		row.Background(vid.accent.Alpha(onOff(row.Hovered(), float32(0.22), 0.14)))
	case row.Hovered() || row.FocusVisible():
		row.Background(vid.press)
	}
	row.Children(func() {
		if tab.covers {
			ui.Box(c).Size(80, 45).Shrink(0).Radius(5).Clip().Background(vid.press).Children(func() {
				if b := a.bili; b != nil && b.img != nil && it.cover != "" {
					if bmp := b.img.getSized(bili.ResizeImageURL(it.cover, 384, 216), thumbEdge); bmp != nil {
						ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
					}
				}
				if !active {
					a.watchBar(c, a.watchedOn(hub.Bili, it.bvid, 0), vid.accent)
				}
			})
		}
		ui.Text(c, tl(strings.Join(strings.Fields(it.title), " "))).FontSize(12.5).LineHeight(1.35).FontWeight(boldWeight(onOff(active, 600, 500))).
			TextColor(onOff(active, vid.accent, vid.text)).MaxLines(onOff(tab.covers, 2, 1)).Grow(1).Shrink(1).MinWidth(0)
		if it.dur > 0 {
			ui.Text(c, tl(biliClock(it.dur))).FontSize(11.5).FontFeatures(digitFeatures(c)).TextColor(onOff(active, vid.accent, vid.muted)).SingleLine().Shrink(0)
		}
	})
	return row.Clicked()
}
