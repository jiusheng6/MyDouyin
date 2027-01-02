package app

import (
	"testing"
	"time"
)

// A room the viewer opens, from 关注's 直播中 strip, an account's 直播中 or a
// live card in 关注 or a search, is the one they came for: 连播 neither counts
// down over it nor skips it (#1235).
func TestPickedLiveRoomNoCountdown1235(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		pick func(a *app) *page
	}{
		{"关注's live strip", func(a *app) *page {
			a.openAccountLive(testLiveVideo("room-1", "主播"))
			return a.cur()
		}},
		{"a live card in a search", func(a *app) *page {
			q := stub("搜索：主播", 3)
			q.grid = true
			q.done = false
			q.list[1].v = testLiveVideo("room-1", "主播")
			a.open(q)
			a.play(q, 1)
			return q
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt, _ := newLiveFeed995(t, true, func(_ *app, p *page) { p.list[0].v.Live = nil })
			p := tc.pick(a)
			room := p.list[p.idx]
			run(a, tt, 2*liveSkipWait+time.Second)
			if a.cur() != p || p.list[p.idx] != room || hasLiveSkipBanner(tt) {
				t.Fatalf("picked room: on %q at %d, texts %q, want it kept without a countdown", a.cur().title, p.idx, tt.Texts())
			}
		})
	}
}

// With nothing after the room and nothing more to load, 连播 has nowhere to
// go: no countdown, rather than one that starts over every 10 seconds (#1235).
func TestLastLiveRoomNoCountdown1235(t *testing.T) {
	t.Parallel()
	a, tt, p := newLiveFeed995(t, true, func(_ *app, p *page) {
		p.list = p.list[:1]
	})
	if tt.HasText("10 秒后跳过直播间…") {
		t.Fatalf("a countdown over the last room: %q", tt.Texts())
	}
	run(a, tt, 2*liveSkipWait+time.Second)
	if p.idx != 0 || hasLiveSkipBanner(tt) {
		t.Fatalf("last room: at %d, texts %q, want it kept without a countdown", p.idx, tt.Texts())
	}
}
