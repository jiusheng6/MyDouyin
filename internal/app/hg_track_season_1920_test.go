package app

import (
	"context"
	"fmt"
	"testing"
	"time"

	"douyin/internal/hg"
)

// hgSeasonList1920 is a season list as Hongguo gives it: seasons 1 to n out,
// then tail.
func hgSeasonList1920(title string, n int, tail ...hg.Season) []hg.Season {
	var out []hg.Season
	for i := 1; i <= n; i++ {
		out = append(out, hg.Season{SeriesID: fmt.Sprintf("%s-%d", title, i), Title: fmt.Sprintf("%s第%d季", title, i), Label: fmt.Sprintf("第%d季", i), EpisodeCount: 200, ReleaseStatus: hg.ReleaseFinished})
	}
	return append(out, tail...)
}

// #1920: the three cards of the report. 文盲修仙, season 7 followed and 9 under
// way, is at season 9. 满院亲戚 with season 10 out is not 已完结 beside 有新季.
// 聚宝仙盆 has season 19 out ahead of a side story in the list, watched before,
// and goes on saying so once its page was opened.
func TestHGTrackCardSaysSeasonReachedAndNewest1920(t *testing.T) {
	t.Parallel()
	for _, waterfall := range []bool{false, true} {
		t.Run(fmt.Sprintf("waterfall=%v", waterfall), func(t *testing.T) {
			t.Parallel()
			side := hg.Season{SeriesID: "side", Title: "聚宝仙盆逆命归来", Label: "第20季", EpisodeCount: 99, ReleaseStatus: hg.ReleaseFinished}
			upcoming := func(title string, n int) hg.Season {
				return hg.Season{SeriesID: fmt.Sprintf("%s-%d", title, n), Title: fmt.Sprintf("%s第%d季", title, n), ReleaseStatus: hg.ReleaseUpcoming}
			}
			lists := map[string][]hg.Season{
				"文盲修仙-7":  hgSeasonList1920("文盲修仙", 9, upcoming("文盲修仙", 10)),
				"满院亲戚-9":  hgSeasonList1920("满院亲戚", 10, upcoming("满院亲戚", 11)),
				"聚宝仙盆-18": hgSeasonList1920("聚宝仙盆", 18, side),
			}
			svc := &playerStubHGService{}
			svc.seasonsFn = func(_ context.Context, id string) ([]hg.Season, error) { return lists[id], nil }
			svc.batchFn = func(_ context.Context, ids []string) ([]hg.Series, error) {
				var out []hg.Series
				for _, id := range ids {
					out = append(out, hg.Series{ID: id, EpisodeCount: 200, MultiSeason: true, Finished: true, ReleaseStatus: hg.ReleaseFinished})
				}
				return out, nil
			}
			a, tt, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
			a.switchMode(modeHongguo)
			h := a.hg
			series := func(title string, n int) hg.Series {
				return hg.Series{ID: fmt.Sprintf("%s-%d", title, n), Title: fmt.Sprintf("%s第%d季", title, n), EpisodeCount: 200}
			}
			watchHG(t, a, hg.Series{ID: side.SeriesID, Title: side.Title, EpisodeCount: 99}, 99)
			for _, s := range []hg.Series{series("聚宝仙盆", 18), series("满院亲戚", 9), series("文盲修仙", 7)} {
				a.hgSetFavorite(s, true)
				watchHG(t, a, s, 200)
			}
			watchHG(t, a, series("文盲修仙", 9), 146)
			a.setHGTrackWaterfall(waterfall)
			openTrack(a, tt)
			idle := func() {
				t.Helper()
				waitUntil(t, a, tt, "the check", func() bool { return !h.updates.busy && !h.releases.busy })
				tt.Frame()
			}
			idle() // after the check the first frame starts
			lists["聚宝仙盆-18"] = append(hgSeasonList1920("聚宝仙盆", 19), side)
			hgClick(t, tt, "检查更新")
			idle()
			shot(t, tt, fmt.Sprintf("hg-1920-waterfall-%v.png", waterfall))

			hgShows(t, tt, []string{"全部 (3)", "有更新 (2)", "第9季 · 看到第 146 集 · 01:00", "有新季", "更新至第10季", "更新至第19季"},
				[]string{"文盲修仙第7季", "已完结", "更新至第9季", "更新至第20季"})
			hgClick(t, tt, "展开 2 季")
			hgShows(t, tt, []string{"第7季 取消追剧", "第9季 追剧"}, nil)
			hgClick(t, tt, "收起")

			for _, s := range []hg.Series{series("聚宝仙盆", 18), series("满院亲戚", 9)} {
				a.hgOpenDetail(s)
				h.discardStack()
			}
			openTrack(a, tt)
			hgShows(t, tt, []string{"有更新 (0)", "更新至第10季", "更新至第19季"}, []string{"有新季", "已完结"})

			// Watched through, the season reached is still the one shown.
			watchHG(t, a, series("文盲修仙", 9), 200)
			tt.Frame()
			hgShows(t, tt, []string{"第9季 · 已看完", "全部 (3)", "已看完 (3)"}, []string{"继续观看", "文盲修仙第7季", "更新至第9季"})
		})
	}
}
