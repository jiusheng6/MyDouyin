package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

// While 合集 shows beside a video, the wheel, the keys and 连播 step along its
// episodes, and its list keeps to the one playing (#1821, #1822).

// mixShown reports whether 合集 shows beside sh's video, in the panel or in
// the left one of three columns.
func (a *app) mixShown(sh *sheet) bool {
	return a.tabShows(sheetTabMix, sh.v) && (sh.tab == sheetTabMix || a.threeColOn && a.threeColLeft == sheetTabMix)
}

// mixBeside reports whether 合集 shows beside p's video and p is not a page of
// the episodes: a step then goes along the 合集, not along p.
func (a *app) mixBeside(p *page) bool {
	return a.sheet != nil && p.plays() && !p.ofMix() && a.mixShown(a.sheet)
}

// stepMix steps d along the 合集 showing beside p's video, and reports whether
// it took the step. A page of the episodes themselves steps its own list.
func (a *app) stepMix(p *page, d int, now time.Time) bool {
	if d == 0 || !a.mixBeside(p) {
		return false
	}
	sh := a.sheet
	a.lastNav = now
	sh.feed(sheetTabMix).step = d
	a.stepEpisode(sh)
	return true
}

// stepEpisode plays the episode sh's 合集 was asked to step to, loading up to
// it first: moreFeed comes back here with each page.
func (a *app) stepEpisode(sh *sheet) {
	f := sh.feed(sheetTabMix)
	if f.step == 0 || a.sheet != sh {
		return
	}
	vs, busy, done, _ := f.videos()
	if busy {
		return
	}
	at := workIndex(vs, sh.v.ID)
	to := at + f.step
	switch {
	case at >= 0 && to >= 0 && to < len(vs):
		d := f.step
		f.step = 0
		a.playSheetVideo(sh, sheetTabMix, to)
		a.stageHUD.wake = a.revealOnSwitch
		a.slides++
		a.slide = &slide{n: a.slides, from: sh.v.Poster, to: a.cur().list[to], dir: d}
	case !done && (at >= 0 && to > 0 || at < 0 && episodeBelow(vs, sh.v)):
		a.moreFeed(sh, sheetTabMix)
	default:
		f.step = 0
	}
}

// playNextEpisode is 下一集 beside the 合集 chip of p's video s (#1822).
func (a *app) playNextEpisode(p *page, s *slot) {
	if a.sheet == nil || !a.mixShown(a.sheet) {
		a.toggleVideoSheet(s, sheetTabMix)
	}
	a.stepVideo(p, 1, time.Now())
}

// locateEpisode brings 合集's list to the episode playing, once for each,
// loading up to it first.
func (a *app) locateEpisode(sh *sheet, vs []dy.Video, busy, done bool, msg string) {
	f := sh.feed(sheetTabMix)
	if f.at == sh.v.ID || busy {
		return
	}
	if i := workIndex(vs, sh.v.ID); i >= 0 {
		f.list.ScrollTo(i, ui.Center)
	} else if !done && msg == "" && episodeBelow(vs, sh.v) {
		a.moreFeed(sh, sheetTabMix)
		return
	}
	f.at = sh.v.ID
}

// episodeBelow reports whether v comes after the episodes vs has.
func episodeBelow(vs []dy.Video, v dy.Video) bool {
	return len(vs) == 0 || vs[len(vs)-1].Mix.Episode < v.Mix.Episode
}

// earlierEpisodesPager pages upward through sh's 合集 from the episodes after
// the first start of them, which its list begins at.
func (a *app) earlierEpisodesPager(sh *sheet, start int64) func() ([]dy.Video, bool, error) {
	return func() ([]dy.Video, bool, error) {
		from := max(start-20, 0) // a page is 20
		vs, err := a.feedPager(sh, sheetTabMix, from)()
		if err != nil {
			return nil, false, err
		}
		start = from
		return vs, from > 0, nil
	}
}
