package app

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/yt"
)

type ytShelfLayoutFake struct {
	yt.Service
	home      yt.FeedPage
	liveWall  yt.FeedPage
	subs      yt.FeedPage
	subsCalls int
}

func (f *ytShelfLayoutFake) Home(context.Context, string) (yt.FeedPage, error) {
	return f.home, nil
}
func (f *ytShelfLayoutFake) HomeLiveShelf(context.Context, string) (yt.FeedPage, error) {
	return f.liveWall, nil
}
func (f *ytShelfLayoutFake) Subscriptions(context.Context, string) (yt.FeedPage, error) {
	f.subsCalls++
	return f.subs, nil
}
func (f *ytShelfLayoutFake) TopicFeed(context.Context, string, string) (yt.FeedPage, error) {
	return yt.FeedPage{}, nil
}
func (f *ytShelfLayoutFake) HasSession() bool           { return true }
func (f *ytShelfLayoutFake) CurrentAccount() yt.Account { return yt.Account{Name: "Tester"} }
func (f *ytShelfLayoutFake) Account(context.Context) (yt.Account, error) {
	return yt.Account{Name: "Tester"}, nil
}
func (f *ytShelfLayoutFake) FillOwners(context.Context, []yt.Video) {}
func (f *ytShelfLayoutFake) SetSigning(string, int)                 {}
func (f *ytShelfLayoutFake) SetProxy(string) error                  { return nil }
func (f *ytShelfLayoutFake) FastWatchReady() bool                   { return false }

func newShelfLayoutApp(t *testing.T, fake *ytShelfLayoutFake, w, h int) (*app, *ui.Tester) {
	t.Helper()
	dir := t.TempDir()
	a := withRoots(&app{
		pages:        []*page{stub("推荐", 1)},
		posted:       make(chan func(), 64),
		settingsFile: filepath.Join(dir, "settings.json"),
		newYTService: func(yt.Config) yt.Service { return fake },
	})
	t.Cleanup(func() { a.ytClose() })
	tt := newTesterSized(a, w, h)
	a.switchMode(modeYouTube)
	tt.Frame()
	return a, tt
}

func TestYTHomeShelvesShareCardWidthAndAlignWithGrid(t *testing.T) {
	var items []yt.Video
	for i := 0; i < 20; i++ {
		items = append(items, yt.Video{
			ID: fmt.Sprintf("norm%06d", i), Title: fmt.Sprintf("NormalOnlyTitle-%d", i),
			ChannelID: fmt.Sprintf("NC%d", i%8), Author: fmt.Sprintf("NormAuthor-%d", i%8), DurationSec: 600,
		})
	}
	for i := 0; i < 12; i++ {
		items = append(items, yt.Video{
			ID: fmt.Sprintf("short%05d", i), Title: fmt.Sprintf("ShortOnlyTitle-%d", i),
			ChannelID: fmt.Sprintf("SC%d", i%6), Author: fmt.Sprintf("ShortAuthor-%d", i%6), IsShort: true, DurationSec: 30,
		})
	}
	for i := 0; i < 8; i++ {
		items = append(items, yt.Video{
			ID: fmt.Sprintf("live%06d", i), Title: fmt.Sprintf("LiveOnlyTitle-%d", i),
			ChannelID: fmt.Sprintf("LC%d", i%4), Author: fmt.Sprintf("LiveAuthor-%d", i%4), IsLive: true,
		})
	}
	fake := &ytShelfLayoutFake{home: yt.FeedPage{Items: items}} // HasMore false: no paging
	a, tt := newShelfLayoutApp(t, fake, 1720, 1000)
	waitYTPost(t, a, tt, func() bool {
		return a.yt != nil && a.yt.home.loaded && !a.yt.home.loading
	})
	tt.Frame()

	// First row of normal videos: top-left and last-column cards.
	firstNorm, ok1 := tt.Find("NormalOnlyTitle-0")
	if !ok1 {
		t.Fatalf("normal card missing, texts=%q", tt.Texts())
	}
	cols := 5 // 1720 wide window fits 5 columns of the inner content width
	lastNorm, okLast := tt.Find(fmt.Sprintf("NormalOnlyTitle-%d", cols-1))
	if !okLast {
		t.Fatalf("normal column %d card not rendered in row 0", cols-1)
	}
	cardW := lastNorm.W

	// Shorts strip: first `cols` cards must line up column-for-column with rowGrid.
	for j := 0; j < cols; j++ {
		r, ok := tt.Find(fmt.Sprintf("ShortOnlyTitle-%d", j))
		if !ok {
			t.Fatalf("short card %d not visible on first shelf page", j)
		}
		nr, _ := tt.Find(fmt.Sprintf("NormalOnlyTitle-%d", j))
		if absf(r.X-nr.X) > 0.5 || absf(r.W-cardW) > 0.5 {
			t.Fatalf("short card %d rect X=%.2f W=%.2f, want X=%.2f W=%.2f aligned with normal grid", j, r.X, r.W, nr.X, cardW)
		}
	}
	// Live shelf reuses the exact same card width and left edge.
	live0, okL := tt.Find("LiveOnlyTitle-0")
	if !okL {
		t.Fatalf("live shelf card missing")
	}
	if absf(live0.X-firstNorm.X) > 0.5 || absf(live0.W-cardW) > 0.5 {
		t.Fatalf("live card X=%.2f W=%.2f, want X=%.2f W=%.2f", live0.X, live0.W, firstNorm.X, cardW)
	}

	// Plain mouse wheel over the Shorts strip slides it sideways.
	ws := a.yt.stripWheels["yt-home-strip-shorts"]
	if ws == nil || ws.scroll.MaxX <= 0 {
		t.Fatalf("shorts strip has no scrollable overflow: %+v", ws)
	}
	firstShortBefore, _ := tt.Find("ShortOnlyTitle-0")
	tt.Wheel(firstShortBefore.X+80, firstShortBefore.Y+40, 0, 120)
	tt.Advance(time.Second)
	tt.Frame()
	if ws.scroll.X < 100 {
		t.Fatalf("mouse wheel over Shorts shelf did not scroll sideways: X=%.1f", ws.scroll.X)
	}
	// Scrolling back up at the shelf start hands the wheel back to the page.
	ws.scroll.X = 0
	ws.to = 0
	if !ytShelfWheel(ui.InputEvent{Kind: ui.InputScroll, DY: 120}, ws) {
		t.Fatal("expected shelf wheel handler still active mid-list")
	}
}

func TestYTLiveShelfItemsDedupesChannelAndTitle(t *testing.T) {
	in := []yt.Video{
		{ID: "1", ChannelID: "A", Title: "Fireplace"},
		{ID: "2", ChannelID: "A", Title: "Fireplace second stream"},
		{ID: "3", ChannelID: "B", Title: "Fireplace"},
		{ID: "4", ChannelID: "C", Title: "Different live"},
	}
	out := ytLiveShelfItems(in, 10)
	if len(out) != 2 || out[0].ID != "1" || out[1].ID != "4" {
		t.Fatalf("ytLiveShelfItems = %+v, want IDs [1 4]", out)
	}
}

func TestYTSubsPillsNotClippedAndCreatorAboveVideos(t *testing.T) {
	var items []yt.Video
	for i := 0; i < 60; i++ {
		items = append(items, yt.Video{
			ID: fmt.Sprintf("subv%06d", i), Title: fmt.Sprintf("SubVideoTitle-%d", i),
			ChannelID: fmt.Sprintf("UC%d", i%10), Author: fmt.Sprintf("ChannelCreator-%d", i%10),
			DurationSec: 300,
		})
	}
	fake := &ytShelfLayoutFake{subs: yt.FeedPage{Items: items}}
	for _, size := range [][2]int{{1720, 1000}, {1400, 800}} {
		a, tt := newShelfLayoutApp(t, fake, size[0], size[1])
		a.ytSelectRoot(ytRootSubs)
		tt.Frame()
		waitYTPost(t, a, tt, func() bool {
			return a.yt != nil && a.yt.subs.loaded && !a.yt.subs.loading
		})
		tt.Frame()

		titleR, okT := tt.Find("订阅更新")
		pillR, okP := tt.Find("全部")
		if !okT || !okP {
			t.Fatalf("size %v: title or filter pill missing", size)
		}
		if pillR.H < 29.5 || pillR.H > 30.5 {
			t.Fatalf("size %v: filter pill height compressed to %.2f, want ~30", size, pillR.H)
		}
		if titleR.Y+titleR.H >= pillR.Y-4 {
			t.Fatalf("size %v: title bottom %.1f overlaps or crowds pill top %.1f", size, titleR.Y+titleR.H, pillR.Y)
		}

		// Creator 0's identity sits above and left-aligned with their first video.
		headR, okH := tt.Find("ChannelCreator-0")
		vidR, okV := tt.Find("SubVideoTitle-0")
		if !okH || !okV {
			t.Fatalf("size %v: creator 0 head or first video missing (h=%v v=%v)", size, okH, okV)
		}
		if headR.Y+headR.H > vidR.Y {
			t.Fatalf("size %v: creator head (bottom=%.1f) is not above their video (top=%.1f)", size, headR.Y+headR.H, vidR.Y)
		}
		if absf(headR.X-vidR.X) > 2 {
			t.Fatalf("size %v: creator head X=%.1f not aligned with video X=%.1f", size, headR.X, vidR.X)
		}
	}
}

func TestYTShelfWheelBubblingAndGuards(t *testing.T) {
	ws := &ytStripWheelState{}
	ws.scroll.MaxX = 500
	if !ytShelfWheel(ui.InputEvent{Kind: ui.InputScroll, DY: 120}, ws) {
		t.Fatal("wheel down in the middle should be consumed")
	}
	if ws.to != 120 {
		t.Fatalf("wheel target = %.1f, want 120", ws.to)
	}
	// Touchpad sideways swipes and modified wheels pass through to native handling.
	if ytShelfWheel(ui.InputEvent{Kind: ui.InputScroll, DX: -30, DY: 5, Precise: true}, ws) {
		t.Fatal("touchpad horizontal swipe must not be intercepted")
	}
	if ytShelfWheel(ui.InputEvent{Kind: ui.InputScroll, DY: 120, Mods: ui.Shift}, ws) {
		t.Fatal("Shift+wheel must keep native behavior")
	}
	// At the right end, wheel down bubbles up to scroll the vertical page.
	ws.to, ws.scroll.X = 500, 500
	if ytShelfWheel(ui.InputEvent{Kind: ui.InputScroll, DY: 120}, ws) {
		t.Fatal("wheel down at right end must bubble to the page list")
	}
	ws.to, ws.scroll.X = 0, 0
	if ytShelfWheel(ui.InputEvent{Kind: ui.InputScroll, DY: -120}, ws) {
		t.Fatal("wheel up at left start must bubble to the page list")
	}
}

func absf(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
