package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

// batchStatus answers GetSeriesBatch from status, and keeps what was asked.
type batchStatus struct {
	mu     sync.Mutex
	status map[string]hg.ReleaseStatus
	asked  []string
	err    error
}

func (b *batchStatus) batch(_ context.Context, ids []string) ([]hg.Series, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.asked = append(b.asked, ids...)
	if b.err != nil {
		return nil, b.err
	}
	var out []hg.Series
	for _, id := range ids {
		if st, ok := b.status[id]; ok {
			out = append(out, hg.Series{ID: id, ReleaseStatus: st, Finished: st == hg.ReleaseFinished})
		}
	}
	return out, nil
}

func (b *batchStatus) set(id string, st hg.ReleaseStatus) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.status[id] = st
}

func (b *batchStatus) take() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.asked
	b.asked = nil
	slices.Sort(out)
	return out
}

func newReleaseTestApp(t *testing.T, b *batchStatus) (*app, *ui.Tester) {
	svc := &playerStubHGService{}
	svc.batchFn = b.batch
	a, tt, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	a.switchMode(modeHongguo)
	tt.Frame()
	return a, tt
}

func watchHG(t *testing.T, a *app, s hg.Series, i int) {
	t.Helper()
	ep := hg.Episode{ID: fmt.Sprintf("%s-e%d", s.ID, i), Index: i, Duration: time.Minute}
	if err := a.hg.hist.RecordProgress(s, ep, time.Minute); err != nil {
		t.Fatal(err)
	}
	a.hg.trackRev++
}

// #1595: every pill of 我的追剧 and 最近观看 says of a drama, followed or only
// watched, whether it is still coming out, in the list and in 瀑布流; one
// Hongguo says nothing of has no tag.
func TestHGTrackSaysOngoingOrFinished1595(t *testing.T) {
	t.Parallel()
	for _, waterfall := range []bool{false, true} {
		t.Run(fmt.Sprintf("waterfall=%v", waterfall), func(t *testing.T) {
			t.Parallel()
			b := &batchStatus{status: map[string]hg.ReleaseStatus{"1001": hg.ReleaseOngoing, "1002": hg.ReleaseFinished, "1003": hg.ReleaseOngoing}}
			a, tt := newReleaseTestApp(t, b)
			ongoing := hg.Series{ID: "1001", Title: "还在更新", EpisodeCount: 5}
			finished := hg.Series{ID: "1002", Title: "看完的剧", EpisodeCount: 5}
			a.hgSetFavorite(ongoing, true)
			a.hgSetFavorite(finished, true)
			watchHG(t, a, finished, 5)
			watchHG(t, a, hg.Series{ID: "1003", Title: "只看没追", EpisodeCount: 9}, 2)
			watchHG(t, a, hg.Series{ID: "1004", Title: "已经下架", EpisodeCount: 9}, 9)
			a.setHGTrackWaterfall(waterfall)
			a.hgSelectRoot(hgRootTrack)
			tt.Frame()
			waitUntil(t, a, tt, "the statuses", func() bool { return len(a.hg.releases.byID) == 4 && !a.hg.releases.busy })
			tt.Frame()

			count := func(where string, ongoing, finished int) {
				t.Helper()
				n := map[string]int{}
				for _, s := range tt.Texts() {
					n[s]++
				}
				label := 2 // the tag and its text
				if n["连载中"] != ongoing*label || n["已完结"] != finished*label {
					t.Fatalf("%s: %d 连载中, %d 已完结; want %d and %d of %d texts each: %q", where, n["连载中"], n["已完结"], ongoing, finished, label, tt.Texts())
				}
			}
			count("我的追剧", 1, 1)
			hgClick(t, tt, "未看完 (1)")
			count("我的追剧 → 未看完", 1, 0)
			hgClick(t, tt, "已看完 (1)")
			count("我的追剧 → 已看完", 0, 1)
			hgClick(t, tt, "最近观看 (3)")
			hgClick(t, tt, "全部 (3)")
			count("最近观看", 1, 1)
			hgClick(t, tt, "未看完 (1)")
			count("最近观看 → 未看完", 1, 0)
			hgClick(t, tt, "已看完 (2)")
			count("最近观看 → 已看完", 0, 1)
		})
	}
}

// #1595: what is known is kept for the next launch and not asked for again;
// a series still coming out is, later, and one a failed request left is soon.
func TestHGReleaseStatusKeptAndRefreshed1595(t *testing.T) {
	t.Parallel()
	b := &batchStatus{status: map[string]hg.ReleaseStatus{"1001": hg.ReleaseOngoing, "1002": hg.ReleaseFinished}, err: errors.New("offline")}
	a, tt := newReleaseTestApp(t, b)
	watchHG(t, a, hg.Series{ID: "1001", Title: "甲", EpisodeCount: 5}, 1)
	watchHG(t, a, hg.Series{ID: "1002", Title: "乙", EpisodeCount: 5}, 1)
	a.hgSelectRoot(hgRootTrack)
	tt.Frame()
	idle := func() bool { return !a.hg.releases.busy }
	waitUntil(t, a, tt, "the failed request", idle)
	if got := b.take(); !slices.Equal(got, []string{"1001", "1002"}) || tt.HasText("连载中") || tt.HasText("已完结") {
		t.Fatalf("offline: asked %q, shown %q", got, tt.Texts())
	}
	b.mu.Lock()
	b.err = nil
	b.mu.Unlock()
	tt.Advance(hgReleaseRetry + time.Second)
	tt.Frame()
	waitUntil(t, a, tt, "the retry", func() bool { return tt.HasText("连载中") && tt.HasText("已完结") && idle() })
	b.take()

	// The next launch shows them before it asks anything.
	next, view := newHGTestApp(t, &stubHGService{batchFn: b.batch})
	next.settingsFile = a.settingsFile
	if err := a.hg.hist.Flush(); err != nil {
		t.Fatal(err)
	}
	next.switchMode(modeHongguo)
	next.hgSelectRoot(hgRootTrack)
	view.Frame()
	if !view.HasText("连载中") || !view.HasText("已完结") || next.hg.releases.busy {
		t.Fatalf("next launch: busy %v, shown %q", next.hg.releases.busy, view.Texts())
	}

	b.set("1001", hg.ReleaseFinished)
	tt.Advance(hgReleaseRecheck)
	tt.Frame()
	waitUntil(t, a, tt, "the last episode out", func() bool { return idle() && !tt.HasText("连载中") })
	if got := b.take(); !slices.Equal(got, []string{"1001"}) {
		t.Fatalf("asked again about %q, want only the one still coming out", got)
	}
}

func TestHGSerialStatus1595(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		s    hg.Series
		want hg.ReleaseStatus
	}{
		{"ongoing", hg.Series{ReleaseStatus: hg.ReleaseOngoing, StatusText: "更新至12集"}, hg.ReleaseOngoing},
		{"finished", hg.Series{ReleaseStatus: hg.ReleaseFinished, Finished: true, StatusText: "全80集"}, hg.ReleaseFinished},
		{"no status, but whole", hg.Series{ReleaseStatus: hg.ReleaseOngoing, StatusText: "全80集"}, hg.ReleaseUnknown},
		{"released, no more said", hg.Series{ReleaseStatus: hg.ReleaseReleased}, hg.ReleaseUnknown},
		{"to come", hg.Series{ReleaseStatus: hg.ReleaseUpcoming}, hg.ReleaseUnknown},
		{"a single video", hg.Series{ReleaseStatus: hg.ReleaseOngoing, ContentType: hg.ContentTypePUGC}, hg.ReleaseUnknown},
		{"nothing said", hg.Series{}, hg.ReleaseUnknown},
	} {
		if got := hgSerialStatus(tc.s); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// #1595: a card of several seasons is 连载中 while one is, and 已完结 only once
// the whole drama is.
func TestHGGroupRelease1595(t *testing.T) {
	t.Parallel()
	const on, fin, none = hg.ReleaseOngoing, hg.ReleaseFinished, hg.ReleaseUnknown
	for _, tc := range []struct {
		name     string
		seasons  []hg.ReleaseStatus
		inAll    int // seasons Hongguo lists, 0 for not known
		reserved bool
		want     hg.ReleaseStatus
	}{
		{"one finished", []hg.ReleaseStatus{fin}, 0, false, fin},
		{"one finished of a drama of three", []hg.ReleaseStatus{fin}, 3, false, fin},
		{"one not known", []hg.ReleaseStatus{none}, 0, false, none},
		{"all finished", []hg.ReleaseStatus{fin, fin}, 2, false, fin},
		{"the last ongoing", []hg.ReleaseStatus{fin, on}, 2, false, on},
		{"one not known of two", []hg.ReleaseStatus{fin, none}, 2, false, none},
		{"another season not here", []hg.ReleaseStatus{fin, fin}, 3, false, none},
		{"another season reserved", []hg.ReleaseStatus{fin, fin}, 2, true, none},
	} {
		h := &hgApp{}
		var entries []hgTrackEntry
		for i, st := range tc.seasons {
			id := fmt.Sprint(i + 1)
			h.noteReleases(nil, []hg.Series{{ID: id, ReleaseStatus: st}}, time.Now())
			entries = append(entries, hgTrackEntry{WatchEntry: hg.WatchEntry{SeriesID: id, Title: fmt.Sprintf("长剧第%d季", i+1)}, drama: hgDramaSize{Seasons: tc.inAll}})
		}
		if tc.reserved {
			h.trackCache.upcoming = hgUpcomingSeasons([]hgReservation{{Series: hg.Series{ID: "9", Title: "长剧第3季"}}})
		}
		if got := h.groupRelease(hgGroupTrackEntries(entries)[0]); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// What an older version kept, only that a series was finished, is shown.
func TestHGReleaseStatusFromOlderSnapshots1595(t *testing.T) {
	t.Parallel()
	h := &hgApp{updates: hgTrackUpdates{byID: map[string]hgTrackSnapshot{"1": {Finished: true}, "2": {CheckedAt: time.Now()}}}}
	if a, b := h.releaseOf("1"), h.releaseOf("2"); a != hg.ReleaseFinished || b != hg.ReleaseUnknown {
		t.Fatalf("finished %v, not said finished %v; want 已完结 and nothing", a, b)
	}
}

// A long title gives way to the tag beside it, which stays whole.
func TestHGReleaseTagWholeBesideLongTitle1595(t *testing.T) {
	t.Parallel()
	width := func(title string, seasons int) float32 {
		b := &batchStatus{status: map[string]hg.ReleaseStatus{}}
		a, tt := newReleaseTestApp(t, b)
		for n := 1; n <= seasons; n++ {
			s := hg.Series{ID: fmt.Sprintf("100%d", n), Title: fmt.Sprintf("%s第%d季", title, n), EpisodeCount: 5}
			b.set(s.ID, hg.ReleaseOngoing)
			a.hgSetFavorite(s, true)
		}
		a.hgSelectRoot(hgRootTrack)
		tt.Frame()
		waitUntil(t, a, tt, "the status", func() bool { return tt.HasText("连载中") })
		r, _ := tt.Find("连载中")
		return r.W
	}
	for _, seasons := range []int{1, 2} {
		short, long := width("短", seasons), width(strings.Repeat("一部名字特别长的漫剧", 9), seasons)
		if short <= 0 || long < short {
			t.Errorf("%d seasons: 连载中 is %.0f wide beside a long title, %.0f beside a short one", seasons, long, short)
		}
	}
}

// onlineHGService says when each series came out, and counts how often it is asked.
type onlineHGService struct {
	*stubHGService
	asked *atomic.Int32
}

func (s onlineHGService) OnlineTime(_ context.Context, id string) (time.Time, error) {
	s.asked.Add(1)
	day := int(id[len(id)-1] - '0')
	return time.Date(2026, 2, day, 9, 58, 0, 0, time.Local), nil
}

// #1833, #1853, #1855: each drama of 我的追剧 and 最近观看 and its seasons name
// their 出品方 and end in when they came out, asked for once and kept through what
// else is noted of the series.
func TestHGTrackSaysWhenItCameOut1833(t *testing.T) {
	t.Parallel()
	svc := onlineHGService{&stubHGService{}, &atomic.Int32{}}
	svc.batchFn = func(_ context.Context, ids []string) ([]hg.Series, error) {
		var out []hg.Series
		for _, id := range ids {
			out = append(out, hg.Series{ID: id, ReleaseStatus: hg.ReleaseFinished, Finished: true, Producer: map[string]string{"1001": "光宇", "1002": "笔尖动漫剧场", "1003": "梦绘星界"}[id]})
		}
		return out, nil
	}
	a, tt := newHGTestApp(t, svc)
	a.switchMode(modeHongguo)
	// A finished drama kept before its 出品方 was is asked about once more.
	a.hg.releases.byID["1003"] = hgRelease{Status: hg.ReleaseFinished, At: time.Now()}
	for i, title := range []string{"逆江湖之苍生为局", "逆江湖之苍生为局第二季", "独立短剧"} {
		s := hg.Series{ID: fmt.Sprint(1001 + i), Title: title, EpisodeCount: 5}
		a.hgSetFavorite(s, true)
		watchHG(t, a, s, 5)
	}
	a.hgSelectRoot(hgRootTrack)
	tt.Frame()
	for _, tab := range []string{"我的追剧 (3)", "最近观看 (3)"} {
		hgClick(t, tt, tab)
		hgClick(t, tt, "展开 2 季")
		waitUntil(t, a, tt, "when each came out", func() bool {
			return tt.HasText("上线 2026-02-01 09:58") && tt.HasText("上线 2026-02-02 09:58") && tt.HasText("上线 2026-02-03 09:58") && !a.hg.releases.busy
		})
		for _, waterfall := range []bool{true, false} {
			a.setHGTrackWaterfall(waterfall)
			tt.Frame()
			// 光宇 made the first season, which shows only unfolded.
			if !tt.HasText("出品方 光宇") || !tt.HasText("出品方 笔尖动漫剧场") || !tt.HasText("出品方 梦绘星界") {
				t.Fatalf("%s, waterfall %v: no 出品方 in %q", tab, waterfall, tt.Texts())
			}
		}
		if dir := os.Getenv("DY_HUB_SHOT"); dir != "" && tab == "我的追剧 (3)" {
			shoot(t, tt, filepath.Join(dir, "1833-list.png"))
			a.setHGTrackWaterfall(true)
			tt.Frame()
			shoot(t, tt, filepath.Join(dir, "1833-waterfall.png"))
			a.setHGTrackWaterfall(false)
		}
	}
	if kept := loadHGReleases(a.hgDir()).byID; svc.asked.Load() != 3 || len(kept) != 3 || kept["1002"].Online.IsZero() || kept["1002"].Status != hg.ReleaseFinished {
		t.Fatalf("asked %d times, kept %+v", svc.asked.Load(), kept)
	}
}
