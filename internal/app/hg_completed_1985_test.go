package app

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

// completedApp is 我的追剧 with a drama of two seasons and one of a single
// series watched through, and one not.
func completedApp(t *testing.T, waterfall bool) (*app, *ui.Tester) {
	t.Helper()
	a, tt, _, _ := newHGPlayerTestEnv(t, &playerStubHGService{}, time.Minute)
	a.now = func() time.Time { return time.Date(2027, 1, 1, 0, 0, 5, 0, time.Local) }
	a.switchMode(modeHongguo)
	for i, s := range []hg.Series{
		{ID: "x1", Title: "文盲修仙第1季", EpisodeCount: 144}, {ID: "x2", Title: "文盲修仙第2季", EpisodeCount: 127},
		{ID: "y", Title: "一书解尽天下忧", EpisodeCount: 308}, {ID: "z", Title: "公路求生", EpisodeCount: 132},
	} {
		if _, err := a.hg.hist.ToggleFavorite(s); err != nil {
			t.Fatal(err)
		}
		n := onOff(s.ID == "z", 5, s.EpisodeCount)
		if err := a.hg.hist.RecordProgress(s, hg.Episode{ID: fmt.Sprint("e", i), Index: n, Duration: time.Minute}, time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	a.setHGTrackWaterfall(waterfall)
	a.hgSelectRoot(hgRootTrack)
	a.hg.trackRev++
	tt.Frame()
	return a, tt
}

func hgShowTab(a *app, tt *ui.Tester, tab int) {
	a.hg.trackTab, a.hg.trackPicked = tab, true
	tt.Frame()
	tt.Frame()
}

// #1985: pressing 已看完 keeps when, for that season alone, and says so in
// 我的追剧, 最近观看 and on the series' page; pressed again it opens the page.
func TestHGCompletedTime1985(t *testing.T) {
	t.Parallel()
	const stamp = "2027-01-01 00:00 已看完"
	for _, waterfall := range []bool{false, true} {
		t.Run(fmt.Sprintf("waterfall=%v", waterfall), func(t *testing.T) {
			t.Parallel()
			a, tt := completedApp(t, waterfall)
			tt.SetSize(1400, 1100)
			completed := func(id string) bool { e, _ := a.hg.hist.Get(id); return !e.Completed().IsZero() }
			for _, g := range a.hg.trackCache.favGroups[0] {
				if g.MultiSeason() {
					a.hg.toggleTrackGroupExpanded(0, g.Key)
				}
			}
			tt.Frame()
			tt.Frame()
			hgShows(t, tt, nil, []string{stamp})
			hgClick(t, tt, "第1季 已看完")
			if top := a.hg.top(); top != nil {
				t.Fatalf("recording left the list for %+v", top)
			}
			if !completed("x1") || completed("x2") || completed("y") {
				t.Fatal("the time is not 第1季's alone")
			}
			hgShows(t, tt, []string{"第1季 " + stamp, "第2季 已看完"}, nil)
			hgShowTab(a, tt, 1)
			b, ok := tt.Access("已看完") // the first card's button, its tag says 已看完 too
			if !ok {
				t.Fatalf("no 已看完 in 最近观看: %q", tt.Texts())
			}
			tt.ClickAt(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
			tt.Frame()
			if completed("x2") == completed("y") {
				t.Fatal("最近观看's 已看完 kept no time")
			}
			hgShows(t, tt, []string{stamp}, nil)
			hgClick(t, tt, stamp)
			if top := a.hg.top(); top == nil || top.kind != hgPageDetail {
				t.Fatal("已看完 with its time does not open the page")
			}
		})
	}
}

func TestHGCompletedTimeOnDetail1985(t *testing.T) {
	t.Parallel()
	a, tt := completedApp(t, false)
	s := hg.Series{ID: "y", Title: "一书解尽天下忧", EpisodeCount: 308}
	a.hgOpenDetail(s)
	tt.Frame()
	hgClick(t, tt, "已看完")
	const stamp = "2027-01-01 00:00 已看完"
	hgShows(t, tt, []string{stamp, "已追剧"}, nil)
	r, _ := tt.Find(stamp)
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if !slices.Contains(tt.Menu(), "清除看完时间") {
		t.Fatalf("menu %q", tt.Menu())
	}
	if err := tt.ChooseMenuItem("清除看完时间"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	hgShows(t, tt, []string{"已看完", "已追剧"}, []string{stamp})
	a.hgOpenDetail(hg.Series{ID: "z", Title: "公路求生", EpisodeCount: 132})
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Access("已看完"); ok {
		t.Error("已看完 on a series not watched through")
	}
}

// The time stays inside its card, in either language, at the widths the window
// takes and in the dense waterfall.
func TestHGCompletedTimeFits1985(t *testing.T) {
	defer uiEnglish.Store(uiEnglish.Load())
	for _, en := range []bool{false, true} {
		for _, view := range []string{"list", "waterfall", "dense"} {
			uiEnglish.Store(en)
			a, tt := completedApp(t, view != "list")
			a.hgDenseGrid = view == "dense"
			for _, id := range []string{"x1", "x2", "y"} {
				e, _ := a.hg.hist.Get(id)
				a.hg.hist.SetCompleted(e, a.now())
			}
			a.hg.trackRev++
			tt.Frame()
			for _, g := range a.hg.trackCache.favGroups[0] {
				if g.MultiSeason() {
					a.hg.toggleTrackGroupExpanded(0, g.Key)
					a.hg.toggleTrackGroupExpanded(1, g.Key)
				}
			}
			stamp := tl("2027-01-01 00:00 已看完")
			for _, w := range []int{1440, 960} {
				tt.SetSize(w, 900)
				for tab, name := range []string{"follow", "recent"} {
					hgShowTab(a, tt, tab)
					keepShot(t, tt, fmt.Sprintf("1985-%s-%s-%d-%s", name, view, w, onOff(en, "en", "zh")))
					season, _ := tt.Access("文盲修仙第1季") // its row, in the card
					for _, label := range []string{stamp, tl("第1季") + " " + stamp} {
						b, ok := tt.Access(label)
						r := b.Bounds
						right := float32(w) - 24
						if view != "list" && label != stamp {
							right = season.Bounds.X + season.Bounds.W
						}
						if !ok || r.X+r.W > right+0.5 {
							t.Errorf("%s %s at %d, en %v: %q at %+v past %v, found %v", name, view, w, en, label, r, right, ok)
						}
					}
				}
			}
		}
		a, tt := completedApp(t, false)
		e, _ := a.hg.hist.Get("y")
		a.hg.hist.SetCompleted(e, a.now())
		for _, w := range []int{1440, 960} {
			tt.SetSize(w, 900)
			a.hgOpenDetail(hg.Series{ID: "y", Title: "一书解尽天下忧", EpisodeCount: 308, Abstract: "人族与各族达成秘境互通的新约定后，众人踏上新的历练旅途。"})
			tt.Frame()
			tt.Frame()
			keepShot(t, tt, fmt.Sprintf("1985-detail-%d-%s", w, onOff(en, "en", "zh")))
		}
	}
}
