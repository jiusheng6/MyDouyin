package app

import (
	"runtime"
	"testing"
	"time"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

func TestBiliGestureRefreshUsesVisibleList(t *testing.T) {
	b := &biliApp{svc: &stubBiliService{}, root: biliRootPopular, popular: newBiliVideoList()}
	a := &app{mode: modeBili, bili: b}
	if a.refreshFunc() == nil {
		t.Fatal("the gesture should refresh the popular list")
	}
	b.popular.loading = true
	if a.refreshFunc() != nil {
		t.Fatal("the gesture should not start a second load")
	}
	b.popular.loading = false
	for _, kind := range []biliPageKind{biliPagePlayer, biliPageLive} {
		b.stack = []*biliPage{{kind: kind}}
		if a.refreshFunc() != nil {
			t.Fatalf("the gesture should not reload playback on page %v", kind)
		}
	}
}

func TestPageRefreshTopBar(t *testing.T) {
	a, tt, p := newHanimeDockTest(t)
	for _, width := range []int{1200, 900, 760} {
		tt = newTesterSized(a, width, 720)
		tt.SetTitleBar(ui.TitleBar{Height: 56, Right: 138, Bottom: 56})
		tt.Frame()
		tt.Frame()
		tt.Frame()
		for _, hover := range []bool{false, true} {
			brand, ok := tt.Find("切换模式")
			if !ok {
				t.Fatal("missing switcher")
			}
			if hover {
				tt.Move(brand.X+10, brand.Y+8)
				tt.Frame()
				tt.Advance(230 * time.Millisecond)
				tt.Frame()
				brand, _ = tt.Find("切换模式")
			}
			btn, ok := tt.Find("刷新")
			search, found := tt.Find("搜索 " + p.displayLabel())
			for _, label := range []string{"切换到 MyRenren", "切换到 MyTV", "切换到 MyDongpian", "更多 · 影视剧集"} {
				if sib, visible := tt.Find(label); visible && sib.Y < btn.Y+btn.H && (sib.X < btn.X+btn.W || sib.X+sib.W > search.X) { // the hover panel is below the bar
					t.Errorf("%d: %s overlaps refresh/search (%+v, %+v, %+v)", width, label, btn, sib, search)
				}
			}
			if !ok || !found || btn.Y > 30 || btn.X < brand.X+brand.W-1 || btn.X > brand.X+brand.W+9 || btn.X+btn.W > search.X || btn.W < 28 {
				t.Errorf("width %d, hover %v: switcher=%+v refresh=%+v search=%+v", width, hover, brand, btn, search)
			}
		}
	}
}

func TestPageRefreshFollowControls(t *testing.T) {
	a, _ := allModesApp(t)
	a.switchMode(modeDouyin)
	a.follow = stub("关注", 1)
	a.follow.grid = true
	a.follow.restart = func() dy.Pager[dy.Video] { return nil }
	a.pages = []*page{a.follow}
	bar := ui.TitleBar{Height: 56, Right: 138, Bottom: 56}
	if runtime.GOOS == "darwin" {
		bar = ui.TitleBar{Height: 56, Left: 80, Bottom: 34}
	}
	for _, width := range []int{760, 900, 1100, 1280} {
		tt := newTesterSized(a, width, 720)
		tt.SetTitleBar(bar)
		for range 4 {
			tt.Frame()
		}
		refresh, ok := tt.Find("刷新")
		order, gotOrder := tt.Find("关注排序")
		filter, gotFilter := tt.Find("关注筛选")
		left, _ := tt.Find("切换模式")
		if !ok || !gotOrder || !gotFilter || refresh.X < left.X+left.W || refresh.X+refresh.W > a.topLeftEnd+1 ||
			order.Y != filter.Y || order.X+order.W > filter.X || order.Y < 56 && (filter.X+filter.W > a.topLeftEnd+1 || order.X < refresh.X+refresh.W) {
			t.Errorf("width %d: refresh=%+v order=%+v filter=%+v groupEnd=%v", width, refresh, order, filter, a.topLeftEnd)
		}
	}
}

func TestPageRefreshKeysAndClick(t *testing.T) {
	a, tt, p := newHanimeDockTest(t)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("分类")
	click("MMD")
	waitPluginCond(t, a, tt, "catalog", func() bool { return p.catalog.loaded })
	for _, activate := range []func(){
		func() { click("刷新") },
		func() { tt.Key(0, ui.KeyF5) },
		func() { tt.Key(ui.Cmd, ui.KeyR) },
	} {
		gen := p.catalog.gen
		activate()
		waitPluginCond(t, a, tt, "refresh", func() bool { return p.catalog.loaded && p.catalog.gen > gen })
		if p.catalog.gen != gen+1 || p.catFilters["genre"] != "MMD" || p.root != pluginRootCatalog {
			t.Fatal("refresh did not keep current filters or ran twice")
		}
	}
	click("榜单")
	waitPluginCond(t, a, tt, "daily", func() bool { return p.ranking.loaded })
	click("周榜")
	waitPluginCond(t, a, tt, "weekly", func() bool { return p.ranking.loaded })
	gen := p.ranking.gen
	tt.Key(ui.Cmd, ui.KeyR)
	waitPluginCond(t, a, tt, "weekly refresh", func() bool { return p.ranking.loaded && p.ranking.gen > gen })
	if p.rankFilters["sort"] != "本週排行" || p.catFilters["genre"] != "MMD" {
		t.Fatal("refresh lost page selection")
	}
	blocked := func(reason string) {
		t.Helper()
		before := p.ranking.gen
		tt.Frame()
		tt.Key(0, ui.KeyF5)
		tt.Key(ui.Cmd, ui.KeyR)
		tt.Frame()
		if p.ranking.gen != before {
			t.Fatal("unexpected refresh while " + reason)
		}
	}
	p.ranking.loading = true
	blocked("busy")
	p.ranking.loading = false
	a.brandMenuOpen = true
	blocked("choosing a platform")
	a.brandMenuOpen = false
	tt.Frame()
	click("搜索 " + p.displayLabel())
	blocked("editing a search query")
}
