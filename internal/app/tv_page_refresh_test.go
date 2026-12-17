package app

import (
	"testing"
	"time"

	"douyin/internal/tvbox"
)

func TestTVPageRefreshKeepsFiltersAndLiveGroup(t *testing.T) {
	svc := newFakeTVService()
	v := newTVApp(tvbox.Config{}, svc, nil)
	v.root, v.loaded, v.activeSiteKey = tvRootVod, svc.cfg, "alist"
	v.catID, v.filterSel["area"] = "1", "US"
	a := &app{mode: modeTVBox, tv: v, posted: make(chan func(), 16)}
	refresh := func() {
		t.Helper()
		_, busy, run := a.tvPageRefresh()
		if busy || run == nil {
			t.Fatal("no refresh for visible page")
		}
		run()
		drainPostedUntil(t, a, time.Second, func() bool { _, busy, _ := a.tvPageRefresh(); return !busy })
	}
	refresh()
	if len(svc.catCalls) != 1 || svc.catCalls[0] != "1|1|area=US" {
		t.Fatal(svc.catCalls)
	}
	v.root, v.liveFilter = tvRootLive, "浙"
	v.liveGroups = []tvbox.LiveGroup{{Name: "卫视"}}
	refresh()
	if v.liveGroupIdx != 1 || v.liveFilter != "浙" {
		t.Fatal("lost active channel group or filter")
	}
	p := &tvPage{kind: tvPageSearch, search: &tvSearchState{query: "original", site: "alist", total: 2}}
	v.stack = []*tvPage{p}
	a.query = "draft"
	refresh()
	if a.query != "draft" || p.search.mergedMode || p.search.site != "alist" || p.search.query != "original" {
		t.Fatal("lost query or site")
	}
	v.stack = []*tvPage{{kind: tvPageLive}}
	if _, _, run := a.tvPageRefresh(); run != nil {
		t.Fatal("live player should not reload")
	}
}
