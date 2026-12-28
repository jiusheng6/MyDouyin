package app

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

// followWatched follows seasons 1 to n of title and watches them through.
func followWatched(t *testing.T, a *app, title string, n int) {
	t.Helper()
	for i := 1; i <= n; i++ {
		s := hg.Series{ID: fmt.Sprintf("%s-%d", title, i), Title: fmt.Sprintf("%s第%d季", title, i), EpisodeCount: 5}
		a.hgSetFavorite(s, true)
		watchHG(t, a, s, 5)
	}
}

func reserveOnline(t *testing.T, a *app, e hg.ReservationEntry) {
	t.Helper()
	now := time.Now()
	if err := a.hg.res.Reserve(e, now); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.hg.res.MarkOnline(e.SeriesID, 6, now); err != nil {
		t.Fatal(err)
	}
	a.hg.resRev++
}

func openTrack(a *app, tt *ui.Tester) {
	a.hgSelectRoot(hgRootTrack)
	tt.Frame()
	tt.Frame()
}

// #1589: a season reserved comes out. 我的追剧 → 有更新 lists its drama, once,
// and the drama's card under 全部 and 已看完 says 有新季, whose seasons and counts
// stay those followed. 继续观看 plays the new season, and then it is read.
func TestHGReservedSeasonOutIsAnUpdate1589(t *testing.T) {
	t.Parallel()
	for _, account := range []bool{false, true} {
		for _, waterfall := range []bool{false, true} {
			t.Run(fmt.Sprintf("account=%v/waterfall=%v", account, waterfall), func(t *testing.T) {
				t.Parallel()
				a, tt := newReleaseTestApp(t, &batchStatus{})
				h := a.hg
				followWatched(t, a, "逆江湖", 3)
				followWatched(t, a, "墨染江湖", 2)
				if account {
					h.auth.signedIn = true
					h.auth.resvOnline = []hg.CloudReservation{{Series: hg.Series{ID: "n4", Title: "逆江湖第四季", EpisodeCount: 6}, Online: true, Playable: true}}
					h.auth.resRev++
				} else {
					// The title without the season, which the reservation has apart.
					reserveOnline(t, a, hg.ReservationEntry{SeriesID: "n4", Title: "逆江湖", SeasonLabel: "第4季"})
				}
				a.setHGTrackWaterfall(waterfall)
				openTrack(a, tt)

				hgShows(t, tt, []string{"我的追剧 (5)", "全部 (5)", "未看完 (0)", "已看完 (5)", "有更新 (1)", "展开 3 季", "有新季"}, []string{"展开 4 季"})
				if g := h.trackCache.favGroups[0]; len(g) != 2 || g[0].BaseTitle != "逆江湖" || g[0].Primary.Item.update != hgNewSeason || g[1].Primary.Item.update != "" {
					t.Fatalf("全部: %+v; want 逆江湖 first and it alone with 有新季", g)
				}
				if h.updates.unread != 1 {
					t.Fatalf("%d updates counted, want 1", h.updates.unread)
				}
				hgClick(t, tt, "已看完 (5)")
				hgShows(t, tt, []string{"有新季"}, nil)

				hgClick(t, tt, "有更新 (1)")
				hgShows(t, tt, []string{"逆江湖", "有新季", "第4季 · 未开始观看", "共6集", "继续观看", "展开 4 季"}, []string{"墨染江湖"})
				hgClick(t, tt, "展开 4 季")
				hgShows(t, tt, []string{"第4季 追剧", "第3季 取消追剧", "已上线"}, []string{"第4季 取消追剧"})
				hgClick(t, tt, "继续观看")
				if hp := h.player; hp == nil || hp.series.ID != "n4" {
					t.Fatalf("继续观看 opened %+v, want season 4", hp)
				}
				a.hgStopPlayer()
				openTrack(a, tt)
				hgShows(t, tt, []string{"有更新 (0)"}, []string{"有新季", "已上线"})
				if h.updates.unread != 0 {
					t.Fatalf("still %d updates after it was played", h.updates.unread)
				}

				// Read it stays on the next launch.
				res, err := hg.NewReservationStore(a.hgDir() + "/" + hgReservationsFile)
				if err != nil {
					t.Fatal(err)
				}
				h.res = res
				h.resRev++
				tt.Frame()
				hgShows(t, tt, []string{"有更新 (0)"}, []string{"有新季"})
			})
		}
	}
}

// #1589: a drama reserved with nothing of it followed is a card of its own
// under 有更新 alone, there even with nothing followed at all; opening its page
// reads it. One to come, or watched on another device, is no update.
func TestHGReservedDramaOutIsAnUpdate1589(t *testing.T) {
	t.Parallel()
	for _, waterfall := range []bool{false, true} {
		t.Run(fmt.Sprintf("waterfall=%v", waterfall), func(t *testing.T) {
			t.Parallel()
			a, tt := newReleaseTestApp(t, &batchStatus{})
			h := a.hg
			reserveOnline(t, a, hg.ReservationEntry{SeriesID: "new", Title: "全新漫剧"})
			reserveOnline(t, a, hg.ReservationEntry{SeriesID: "seen", Title: "手机看过"})
			if err := h.res.Reserve(hg.ReservationEntry{SeriesID: "later", Title: "还没上线"}, time.Now()); err != nil {
				t.Fatal(err)
			}
			h.auth.signedIn = true
			h.auth.setCloudHistory([]hg.CloudProgress{{Series: hg.Series{ID: "seen", Title: "手机看过"}, EpisodeIndex: 3, UpdatedAt: time.Now()}})
			a.setHGTrackWaterfall(waterfall)
			h.trackPicked = true
			openTrack(a, tt)
			hgShows(t, tt, []string{"全部 (0)", "有更新 (1)"}, []string{"全新漫剧"})
			hgClick(t, tt, "有更新 (1)")
			hgShows(t, tt, []string{"全新漫剧", "已上线", "未开始观看", "共6集", "追剧"}, []string{"手机看过", "还没上线", "取消追剧", "有新季"})
			hgClick(t, tt, "查看剧集")
			if top := h.top(); top == nil || top.seriesID != "new" {
				t.Fatalf("查看剧集 opened %+v", top)
			}
			h.discardStack()
			tt.Frame()
			if len(h.trackCache.favs[hgTrackUpdated]) != 0 || h.updates.unread != 0 {
				t.Fatalf("opened, and still an update: %+v", h.trackCache.favs[hgTrackUpdated])
			}
		})
	}
}

// #1589: the update check and a reservation finding the same season make one
// update, as do several seasons followed whose drama has one; following the
// reserved season does not add another, and an update of its own kind counts.
func TestHGUpdatedTrackCountsOnce1589(t *testing.T) {
	t.Parallel()
	entry := func(title string, season int, update string) hgTrackEntry {
		return hgTrackEntry{WatchEntry: hg.WatchEntry{SeriesID: fmt.Sprintf("%s%d", title, season), Title: fmt.Sprintf("%s第%d季", title, season), EpisodeCount: 5}, InLocal: true, update: update}
	}
	online := hgTrackEntry{WatchEntry: hg.WatchEntry{SeriesID: "长剧3", Title: "长剧第3季", EpisodeCount: 6}, update: hgNewlyOnline}
	followed := online
	followed.InLocal = true
	for _, tc := range []struct {
		name     string
		entries  []hgTrackEntry
		released []hgTrackEntry
		want     []string // the updates under 有更新
		speaks   string   // the season its card speaks for
	}{
		{"found by the check, by every season", []hgTrackEntry{entry("长剧", 2, hgNewSeason), entry("长剧", 1, hgNewSeason)}, nil, []string{"长剧1"}, "长剧2"},
		{"and by the reservation", []hgTrackEntry{entry("长剧", 2, hgNewSeason), entry("长剧", 1, hgNewSeason)}, []hgTrackEntry{online}, []string{"长剧3"}, "长剧3"},
		{"the season followed since", []hgTrackEntry{entry("长剧", 2, hgNewSeason), followed}, nil, []string{"长剧3"}, "长剧3"},
		{"episodes out too", []hgTrackEntry{entry("长剧", 2, "更新至5集")}, []hgTrackEntry{online}, []string{"长剧2", "长剧3"}, "长剧3"},
	} {
		split, groups := hgSplitTrack(tc.entries, tc.released...)
		var got []string
		for _, e := range split[hgTrackUpdated] {
			got = append(got, e.SeriesID)
		}
		if !slices.Equal(got, tc.want) || len(groups[hgTrackUpdated]) != 1 || groups[hgTrackUpdated][0].Primary.Item.SeriesID != tc.speaks {
			t.Errorf("%s: updates %q in %d cards, want %q in one speaking for %s", tc.name, got, len(groups[hgTrackUpdated]), tc.want, tc.speaks)
		}
		if len(split[0]) != len(tc.entries) || len(groups[0]) != 1 || groups[0][0].Primary.Item.update != hgNewSeason {
			t.Errorf("%s: 全部 lists %d of %d followed, %+v", tc.name, len(split[0]), len(tc.entries), groups[0])
		}
	}
}

// 有新季 is on a drama's card whichever of its seasons the check found it by,
// and opening any of them reads it for all.
func TestHGNewSeasonOnTheCardUntilOpened1589(t *testing.T) {
	t.Parallel()
	a, tt := newReleaseTestApp(t, &batchStatus{})
	h := a.hg
	followWatched(t, a, "烛九阴", 2)
	for _, id := range []string{"烛九阴-1", "烛九阴-2"} {
		s := h.updates.byID[id]
		s.NewSeasonID = "z3"
		if id == "烛九阴-2" { // the card's own season was read before
			s.SeenSeasonID = "z3"
		}
		h.updates.byID[id] = s
	}
	h.trackRev++
	openTrack(a, tt)
	hgShows(t, tt, []string{"有新季", "有更新 (1)"}, nil)
	s := h.updates.byID["烛九阴-2"]
	s.SeenSeasonID = ""
	h.updates.byID["烛九阴-2"] = s
	a.hgOpenDetail(hg.Series{ID: "烛九阴-2", Title: "烛九阴第2季"})
	h.discardStack()
	openTrack(a, tt)
	hgShows(t, tt, []string{"有更新 (0)"}, []string{"有新季"})
}

// #1589, #1595: with every badge a card can have, none covers another or runs
// off its card, in the list, 瀑布流 and its dense grid.
func TestHGTrackBadgesFit1589(t *testing.T) {
	t.Parallel()
	b := &batchStatus{status: map[string]hg.ReleaseStatus{"长剧-1": hg.ReleaseFinished, "长剧-2": hg.ReleaseOngoing}}
	a, tt := newReleaseTestApp(t, b)
	h := a.hg
	h.auth.signedIn = true // 仅本机 shows
	followWatched(t, a, "长剧", 2)
	reserveOnline(t, a, hg.ReservationEntry{SeriesID: "n3", Title: "长剧第3季"})
	openTrack(a, tt)
	waitUntil(t, a, tt, "the statuses", func() bool { return tt.HasText("连载中") })
	for _, layout := range []string{"list", "waterfall", "dense"} {
		a.setHGTrackWaterfall(layout != "list")
		a.hgDenseGrid = layout == "dense"
		tt.Frame()
		tt.Frame()
		shot(t, tt, "hg-badges-1589-"+layout+".png")
		card, ok := tt.Find("长剧") // its cover, or in the list all left of its buttons
		if !ok {
			t.Fatalf("%s: no card: %q", layout, tt.Texts())
		}
		var at []ui.Rect
		labels := []string{"有新季", "连载中", "第2季 · 已看完", onOff(layout == "dense", "共 2 季", "共 2 季 · 合计 10 集"), "仅本机"}
		for _, label := range labels {
			r, ok := tt.Find(label)
			if !ok || r.W <= 0 {
				t.Fatalf("%s: no %q: %q", layout, label, tt.Texts())
			}
			for j, o := range at {
				if r.X < o.X+o.W && o.X < r.X+r.W && r.Y < o.Y+o.H && o.Y < r.Y+r.H {
					t.Errorf("%s: %q at %+v covers %q at %+v", layout, label, r, labels[j], o)
				}
			}
			at = append(at, r)
			if r.X < card.X || r.X+r.W > card.X+card.W {
				t.Errorf("%s: %q at %+v runs off its card at %+v", layout, label, r, card)
			}
		}
	}
}
