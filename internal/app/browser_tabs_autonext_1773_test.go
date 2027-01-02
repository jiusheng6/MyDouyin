package app

import (
	"testing"
	"time"

	"douyin/internal/dy"
)

// #1773: a Douyin tab behind another goes on to the next video as one ends,
// unless 连播 is off or it is paused, and leaves the tab shown alone.
func TestBrowserTabsDouyinAdvancesInBackground(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		shown        appMode
		next, paused bool
		want         int
	}{
		{"behind bili", modeBili, true, false, 1},
		{"behind douyin", modeDouyin, true, false, 1},
		{"连播 off", modeBili, false, false, 0},
		{"paused", modeBili, true, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, _, _ := newTestBrowserApp()
			now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
			a.now = func() time.Time { return now }
			a.autoNext, a.volume = tc.next, 0.8
			a.setBrowserMode(true)
			a.browser.playBehind = true
			first, second := &fakeHGVideoPlayer{playing: !tc.paused}, &fakeHGVideoPlayer{}
			p := a.feed
			p.done = true
			p.list = []*slot{
				{v: dy.Video{ID: "1"}, players: players{vp: first}},
				{v: dy.Video{ID: "2"}, loading: true},
				{v: dy.Video{ID: "3"}, loading: true},
			}
			a.pages, a.paused = []*page{p}, tc.paused
			shown := a.openModeBrowserTab(tc.shown, false)
			shownPages, shownPaused := a.pages, a.paused
			tick := func(at time.Duration) {
				p.list[p.idx].resume = at // where a player without a clock of its own is
				now = now.Add(time.Second)
				a.browserTickBackgroundTabs(now)
				for len(a.posted) > 0 {
					(<-a.posted)()
				}
			}
			tick(12 * time.Second)
			tick(100 * time.Millisecond) // looped
			if p.idx != tc.want {
				t.Fatalf("at video %d, want %d", p.idx, tc.want)
			}
			if a.browser.activeID != shown.id || a.mode != tc.shown || a.paused != shownPaused || len(a.pages) != len(shownPages) || a.pages[0] != shownPages[0] {
				t.Fatal("the shown tab changed")
			}
			if tc.want == 0 {
				return
			}
			// The next one opened, as prepare's callback has it, plays in its tab.
			next := p.list[1]
			a.postTab(next, func() {
				next.loading, next.vp = false, second
				a.fill()
			})
			(<-a.posted)()
			if !second.playing || !first.closed {
				t.Fatalf("next playing %v, last closed %v", second.playing, first.closed)
			}
			tick(12 * time.Second)
			tick(100 * time.Millisecond)
			if p.idx != 2 {
				t.Fatalf("stopped at video %d", p.idx)
			}
		})
	}
}
