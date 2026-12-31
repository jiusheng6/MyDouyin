package app

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/yt"
)

type ytCoverFake struct {
	ytShelfLayoutFake
	mu     sync.Mutex
	loads  map[string]int
	named  chan struct{}
	pixels []byte
}

func (f *ytCoverFake) Image(_ context.Context, u string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loads[u]++
	return f.pixels, nil
}

func (f *ytCoverFake) FillOwners(_ context.Context, items []yt.Video) {
	<-f.named
	for i := range items {
		if items[i].Author == "" {
			items[i].Author, items[i].ChannelID, items[i].AuthorAvatar = "Channel 0", "UC0", "avatar-0"
		}
	}
}

// 订阅 going down and back up loads each cover once, and none far off to the
// side of a shelf; Shorts stand together until their channel is known.
func TestYTSubsKeepCoversAndPlaceShorts(t *testing.T) {
	var items []yt.Video
	for i := range 3 {
		items = append(items, yt.Video{ID: fmt.Sprintf("short%06d", i), Title: fmt.Sprintf("Short %d", i), IsShort: true, ViewText: "427次观看", Cover: fmt.Sprintf("s-%d", i)})
	}
	for ch := range 9 {
		for i := range 20 {
			items = append(items, yt.Video{ID: fmt.Sprintf("v%d-%08d", ch, i), Title: fmt.Sprintf("Video %d of channel %d", i, ch), DurationText: "7:38",
				Author: fmt.Sprintf("Channel %d", ch), ChannelID: fmt.Sprintf("UC%d", ch), AuthorAvatar: fmt.Sprintf("avatar-%d", ch), Cover: fmt.Sprintf("c-%d-%d", ch, i)})
		}
	}
	m := image.NewRGBA(image.Rect(0, 0, 640, 360))
	draw.Draw(m, m.Bounds(), image.NewUniform(color.RGBA{70, 110, 160, 255}), image.Point{}, draw.Src)
	var buf bytes.Buffer
	_ = png.Encode(&buf, m)
	f := &ytCoverFake{ytShelfLayoutFake: ytShelfLayoutFake{subs: yt.FeedPage{Items: items}}, loads: map[string]int{}, named: make(chan struct{}), pixels: buf.Bytes()}
	a, tt := newShelfLayoutApp(t, &f.ytShelfLayoutFake, 1440, 900)
	a.yt.svc = f
	a.yt.initImages(a)
	a.ytSelectRoot(ytRootSubs)
	settle := func() {
		t.Helper()
		loaded := func() bool {
			for _, p := range a.yt.img.m {
				if p.loading {
					return false
				}
			}
			return a.yt.subs.loaded
		}
		for range 4 { // twelve covers at a time
			tt.Frame()
			waitYTPost(t, a, tt, loaded)
		}
	}
	settle()
	if groups := ytGroupSubsByCreator(a.yt.subs.items, nil); len(groups) != 10 || groups[0].name != "Shorts" || !tt.HasText("3 个视频") {
		t.Fatalf("unnamed Shorts: %q", tt.Texts())
	}
	close(f.named)
	waitYTPost(t, a, tt, func() bool { return a.yt.subs.items[0].Author != "" })
	if groups := ytGroupSubsByCreator(a.yt.subs.items, nil); len(groups) != 9 || len(groups[0].videos) != 23 {
		t.Fatalf("%d groups, the first of %d videos; want the 3 Shorts with their channel's 20", len(groups), len(groups[0].videos))
	}
	settle()
	tt.Advance(time.Second) // the covers fade in
	tt.Frame()
	shotTo(t, tt, "yt-subs")
	for _, row := range []int{4, 0, 4, 0} {
		a.yt.subs.list.ScrollTo(row, ui.Start)
		tt.Advance(time.Second)
		settle()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for u, n := range f.loads {
		if n > 1 {
			t.Errorf("%s loaded %d times", u, n)
		}
	}
	if f.loads["c-0-0"] != 1 || f.loads["c-0-19"] != 0 {
		t.Errorf("first cover loaded %d times, the shelf's last %d", f.loads["c-0-0"], f.loads["c-0-19"])
	}
}
