package app

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

// dyMaxSkipRun is how many videos in a row 推荐's filters may leave out
// before it stops fetching more on its own (#908).
const dyMaxSkipRun = 30

// Why shouldFilterDouyinVideo leaves a video out.
const (
	dySkipLive     = "live"
	dySkipAd       = "ad"
	dySkipAuthor   = "author"
	dySkipKeyword  = "keyword"
	dySkipLikes    = "likes"
	dySkipDuration = "duration"
)

// dyFilter is how far 跳过广告带货 goes (#909) and 推荐流过滤与屏蔽's rules
// (#908), kept in settings.json as douyinFilter. The zero value filters
// nothing more than before.
type dyFilter struct {
	Commerce       bool              `json:"skipCommerce,omitempty"` // 增强过滤: also 挂车带货 and 商单, not only is_ads
	AdsInPicks     bool              `json:"adsInPicks,omitempty"`   // 跳过广告带货 in 精选 as well as 推荐
	MinLikes       int               `json:"minLikes,omitempty"`
	MinSeconds     int               `json:"minSeconds,omitempty"`
	MaxSeconds     int               `json:"maxSeconds,omitempty"`
	Keywords       []string          `json:"keywords,omitempty"` // matched in the caption, its #话题 included, ignoring case
	BlockedAuthors []dyBlockedAuthor `json:"blockedAuthors,omitempty"`
}

type dyBlockedAuthor struct {
	SecUID string `json:"secUid,omitempty"`
	UID    string `json:"uid,omitempty"`
	Name   string `json:"name,omitempty"`
}

// dyFilterState is the app's dyFilter and its settings controls. Every
// change makes new slices, so a saved copy never sees a later one.
type dyFilterState struct {
	rules dyFilter
	draft string // the keyword being written
	box   ui.Handle
	open  bool // 推荐流过滤与屏蔽 unfolded
}

func (f dyFilter) equal(o dyFilter) bool {
	return f.Commerce == o.Commerce && f.AdsInPicks == o.AdsInPicks && f.MinLikes == o.MinLikes &&
		f.MinSeconds == o.MinSeconds && f.MaxSeconds == o.MaxSeconds &&
		slices.Equal(f.Keywords, o.Keywords) && slices.Equal(f.BlockedAuthors, o.BlockedAuthors)
}

// ruleCount is how many of 推荐流过滤与屏蔽's rules are on.
func (f dyFilter) ruleCount() int {
	n := len(f.Keywords) + len(f.BlockedAuthors)
	for _, on := range []bool{f.MinLikes > 0, f.MinSeconds > 0, f.MaxSeconds > 0} {
		if on {
			n++
		}
	}
	return n
}

func (b dyBlockedAuthor) matches(v dy.Video) bool {
	return b.SecUID != "" && b.SecUID == v.AuthorID || b.UID != "" && b.UID == v.AuthorUID
}

// reject is the rule v breaks, or "". A live room has no likes or length to
// judge, nor a 图文 post a length; Douyin gives 0 likes where it left the
// count out, which keeps the video.
func (f dyFilter) reject(v dy.Video) string {
	if slices.ContainsFunc(f.BlockedAuthors, func(b dyBlockedAuthor) bool { return b.matches(v) }) {
		return dySkipAuthor
	}
	desc := strings.ToLower(v.Desc)
	if slices.ContainsFunc(f.Keywords, func(k string) bool { return strings.Contains(desc, strings.ToLower(k)) }) {
		return dySkipKeyword
	}
	if v.Live != nil {
		return ""
	}
	if f.MinLikes > 0 && v.Likes > 0 && v.Likes < f.MinLikes {
		return dySkipLikes
	}
	if v.Duration > 0 && !v.IsAlbum() &&
		(f.MinSeconds > 0 && v.Duration < time.Duration(f.MinSeconds)*time.Second ||
			f.MaxSeconds > 0 && v.Duration > time.Duration(f.MaxSeconds)*time.Second) {
		return dySkipDuration
	}
	return ""
}

// inFeed reports whether p is 推荐 or plays over it.
func (a *app) inFeed(p *page) bool {
	return p != nil && a.feed != nil && (p == a.feed || p.from == a.feed)
}

// inPicks reports whether p is 精选, one of its tabs or 引力场's, or plays over one.
func (a *app) inPicks(p *page) bool {
	if p != nil && p.from != nil {
		p = p.from
	}
	return p != nil && (p == a.picks || p == a.orbitPicks || slices.Contains(slices.Collect(maps.Values(a.tabPages)), p))
}

// shouldFilterDouyinVideo is the one rule of what p's list leaves out, and
// why: live rooms where 跳过直播 applies, ads where 跳过广告带货 does, and in
// 推荐 the rules of 推荐流过滤与屏蔽. A grid over 推荐 or 精选 asks the same;
// an author's works, a search, 喜欢, 收藏, history and shares keep theirs.
func (a *app) shouldFilterDouyinVideo(p *page, v dy.Video) (skip bool, reason string) {
	switch {
	case v.Live != nil && a.skipsLive(p):
		return true, dySkipLive
	case (v.Ad || v.Commerce && a.dyf.rules.Commerce) && a.skipsAds(p):
		return true, dySkipAd
	case !a.inFeed(p):
		return false, ""
	}
	reason = a.dyf.rules.reject(v)
	return reason != "", reason
}

// setDyFilter takes f as the rules and drops what they now leave out of the
// lists loaded, stepping past the video playing if it is one.
func (a *app) setDyFilter(f dyFilter) {
	a.dyf.rules = f
	a.pruneSkipped()
}

func (a *app) dyBlockAuthor(v dy.Video) {
	a.moreOpen = false
	if v.AuthorID == "" && v.AuthorUID == "" {
		return
	}
	f := a.dyf.rules
	b := dyBlockedAuthor{SecUID: v.AuthorID, UID: v.AuthorUID, Name: strings.TrimSpace(v.Author)}
	if !slices.ContainsFunc(f.BlockedAuthors, func(x dyBlockedAuthor) bool { return x.matches(v) }) {
		f.BlockedAuthors = append(slices.Clone(f.BlockedAuthors), b)
	}
	a.setDyFilter(f)
	a.toast = fmt.Sprintf("已屏蔽作者：%s", dyAuthorLabel(b))
}

func dyAuthorLabel(b dyBlockedAuthor) string {
	return firstNonEmptyStr(b.Name, b.UID, b.SecUID)
}

func (a *app) dyAddKeyword(k string) {
	k = strings.TrimSpace(k)
	f := a.dyf.rules
	if k == "" || slices.ContainsFunc(f.Keywords, func(o string) bool { return strings.EqualFold(o, k) }) {
		return
	}
	f.Keywords = append(slices.Clone(f.Keywords), k)
	a.setDyFilter(f)
}

// dyPreset is one choice of a segmented control over a number.
type dyPreset struct {
	label string
	n     int
}

var (
	dyLikesPresets  = []dyPreset{{"不限", 0}, {"100", 100}, {"1000", 1000}, {"1 万", 10000}, {"10 万", 100000}}
	dyMinLenPresets = []dyPreset{{"不限", 0}, {"5 秒", 5}, {"10 秒", 10}, {"30 秒", 30}}
	dyMaxLenPresets = []dyPreset{{"不限", 0}, {"1 分钟", 60}, {"3 分钟", 180}, {"10 分钟", 600}}
)

func dyPresetSeg(s *settingsUI, key, label string, presets []dyPreset, cur int, set func(int)) {
	labels, at := make([]string, len(presets)), ""
	for i, p := range presets {
		labels[i] = p.label
		if p.n == cur {
			at = p.label
		}
	}
	s.seg(key, label, at, labels, func(v string) { set(presets[slices.Index(labels, v)].n) })
}

// dyFilterSettings sits under 跳过广告带货 in 设置 → 抖音: how far it goes
// and where, then 推荐流过滤与屏蔽.
func (a *app) dyFilterSettings(s *settingsUI) {
	c, f := s.c, a.dyf.rules
	if a.skipAds {
		s.row("广告过滤强度", "仅硬广只跳过抖音标为广告的视频，增强过滤还跳过挂车带货与星图商单", func() {
			s.seg("skipAdsMode", "广告过滤强度选择", onOff(f.Commerce, "增强过滤", "仅硬广"), []string{"仅硬广", "增强过滤"}, func(v string) {
				f.Commerce = v == "增强过滤"
				a.setDyFilter(f)
			})
		})
		s.row("同时作用于精选页", "精选页也跳过广告带货", func() {
			on := f.AdsInPicks
			if ui.Switch(c.Key("skipAdsInPicks"), &on).Label(tl("广告过滤作用于精选开关")).Changed() {
				f.AdsInPicks = on
				a.setDyFilter(f)
			}
		})
	}
	pill := ""
	if n := f.ruleCount(); n > 0 {
		pill = fmt.Sprintf("已开启 %d 项", n)
	}
	s.disclosure("dyFilter", "推荐流过滤与屏蔽", "按点赞、时长、关键词与作者过滤推荐，仅保存在本机", pill, pill != "", &a.dyf.open, func() {
		s.row("点赞数下限", "跳过点赞少于此数的视频", func() {
			dyPresetSeg(s, "dyMinLikes", "点赞数下限选择", dyLikesPresets, f.MinLikes, func(n int) { f.MinLikes = n; a.setDyFilter(f) })
		})
		s.row("最短时长", "跳过短于此长度的视频，图文不受影响", func() {
			dyPresetSeg(s, "dyMinLen", "最短时长选择", dyMinLenPresets, f.MinSeconds, func(n int) { f.MinSeconds = n; a.setDyFilter(f) })
		})
		s.row("最长时长", "跳过长于此长度的视频", func() {
			dyPresetSeg(s, "dyMaxLen", "最长时长选择", dyMaxLenPresets, f.MaxSeconds, func(n int) { f.MaxSeconds = n; a.setDyFilter(f) })
		})
		s.row("屏蔽关键词", "标题或 #话题 含这些词的视频不出现，不区分大小写", func() {
			ui.Row(c.Key("dyKeyword-wrap")).Width(210).Height(32).PaddingX(10).Radius(8).AlignItems(ui.Center).
				Background(pal.searchTint).Border(1, onOff(c.Focused(a.dyf.box), pal.focusBorder, pal.searchBorder)).Children(func() {
				in := ui.TextInputBase(c.Key("dyKeyword"), &a.dyf.draft).Bind(&a.dyf.box).Grow(1).Placeholder(tl("输入词，回车添加")).FontSize(12.5).Label(tl("添加推荐屏蔽词"))
				if in.Submitted() {
					a.dyAddKeyword(a.dyf.draft)
					a.dyf.draft = ""
				}
			})
		})
		dyChips(c, "dyKeyword", f.Keywords, func(k string) string { return k }, func(i int) {
			f.Keywords = slices.Delete(slices.Clone(f.Keywords), i, i+1)
			a.setDyFilter(f)
		})
		s.row(fmt.Sprintf("已屏蔽作者 (%d)", len(f.BlockedAuthors)), "在视频的「更多」里屏蔽作者，点名字移除", func() {
			if ui.Button(c.Key("dyClearAuthors"), tl("清空")).Disabled(len(f.BlockedAuthors) == 0).Clicked() {
				f.BlockedAuthors = nil
				a.setDyFilter(f)
			}
		})
		dyChips(c, "dyAuthor", f.BlockedAuthors, dyAuthorLabel, func(i int) {
			f.BlockedAuthors = slices.Delete(slices.Clone(f.BlockedAuthors), i, i+1)
			a.setDyFilter(f)
		})
		s.row("清空推荐流过滤规则", "关闭以上全部规则并清空屏蔽词与作者", func() {
			if ui.Button(c.Key("dyClearFilter"), tl("全部清空")).Disabled(f.ruleCount() == 0).Clicked() {
				a.setDyFilter(dyFilter{Commerce: f.Commerce, AdsInPicks: f.AdsInPicks})
			}
		})
	})
}

// dyChips lists items as chips that remove one when clicked.
func dyChips[T any](c *ui.Context, key string, items []T, label func(T) string, remove func(int)) {
	if len(items) == 0 {
		return
	}
	ui.Row(c.Key(key+"-list")).Wrap().Gap(6).Padding(0, 16, 12, 16).Children(func() {
		for i, it := range items {
			name := label(it)
			b := ui.ButtonBase(c.Key(fmt.Sprintf("%s:%d:%s", key, i, name))).Row().Height(24).PaddingX(10).Gap(5).Radius(12).AlignItems(ui.Center).
				FocusRing(false).Label(tl("移除 "+name)).Border(1, pal.hairline)
			b.Background(onOff(b.Hovered() || b.FocusVisible(), pal.press, pal.pillBg))
			b.Children(func() {
				ui.Text(c, tl(name)).FontSize(12).TextColor(pal.text).SingleLine()
				ui.Icon(c, iconClose).Size(10, 10).TextColor(pal.muted)
			})
			if b.Clicked() {
				remove(i)
			}
		}
	})
}
