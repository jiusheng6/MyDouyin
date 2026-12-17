package app

import (
	"context"
	"testing"
	"time"

	"douyin/internal/yt"
	"github.com/egoist/mygo/ui"
)

func TestYTPageRefreshKeepsQueryAndStack(t *testing.T) {
	a, tt := allModesApp(t)
	y := a.ensureYT()
	var calls int
	y.svc = &stubYTService{searchFn: func(_ context.Context, q, cont string) (yt.FeedPage, error) {
		if q != "original" || cont != "" {
			t.Errorf("refresh sent query %q continuation %q", q, cont)
		}
		calls++
		return yt.FeedPage{}, nil
	}}
	p := &ytPage{kind: ytPageSearch, title: "搜索：original", query: "original", results: newYTVideoList()}
	p.results.loaded, p.results.hasMore, p.results.cont = true, false, "page2"
	y.stack = []*ytPage{p}
	a.switchMode(modeYouTube)
	a.query = "draft"
	tt.Frame()
	tt.Frame()
	if btn, ok := tt.Find("刷新"); !ok || btn.Y >= topBarHeight {
		t.Fatal("missing search refresh button in top bar")
	}
	tt.Key(ui.Cmd, ui.KeyR)
	tt.Frame()
	if _, busy, run := a.ytPageRefresh(); run == nil || !busy {
		t.Fatal("refresh did not start")
	}
	drainPostedUntil(t, a, time.Second, func() bool { return !p.results.loading })
	if calls != 1 || a.query != "draft" || y.top() != p || len(y.stack) != 1 {
		t.Fatalf("calls=%d draft=%q stack=%d", calls, a.query, len(y.stack))
	}
	y.stack = []*ytPage{{kind: ytPagePlayer}}
	if _, _, run := a.ytPageRefresh(); run != nil {
		t.Fatal("player should not reload")
	}
}
