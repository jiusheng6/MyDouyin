package app

import (
	"context"
	"testing"
	"time"

	"douyin/internal/rr"
)

func TestRRPageRefreshKeepsFilters(t *testing.T) {
	r := newRRApp(rr.Config{})
	r.root, r.filterLoaded = rrRootFilter, true
	r.filterRows = []rr.FilterRow{{Type: "area"}}
	r.filterSel["area"] = "US"
	r.filterList.page = 8
	var query rr.FilterQuery
	r.svc = &stubRRService{filterSearchFn: func(_ context.Context, q rr.FilterQuery) (rr.Page[rr.Drama], error) {
		query = q
		return rr.Page[rr.Drama]{}, nil
	}}
	a := &app{mode: modeRenren, rr: r, posted: make(chan func(), 16)}
	_, busy, run := a.rrPageRefresh()
	if busy || run == nil {
		t.Fatal("category unavailable")
	}
	run()
	drainPostedUntil(t, a, time.Second, func() bool { return !r.filterList.loading })
	if query.Area != "US" || query.Page != 1 {
		t.Fatalf("wrong category query: %+v", query)
	}
	r.stack = []*rrPage{{kind: rrPagePlayer}}
	if _, _, run = a.rrPageRefresh(); run != nil {
		t.Fatal("player should not reload")
	}
}
