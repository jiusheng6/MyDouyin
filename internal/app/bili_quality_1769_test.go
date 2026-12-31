package app

import (
	"context"
	"testing"
	"time"

	"douyin/internal/bili"
)

// #1769: 默认画质, chosen in 设置, is what a video asks for after a restart
// too, until another is picked in the player.
func TestBiliDefaultQuality(t *testing.T) {
	asked := make(chan int, 8)
	svc := &stubBiliService{playURLFn: func(_ context.Context, bvid string, cid int64, qn int) (bili.Playback, error) {
		asked <- qn
		return bili.Playback{BVID: bvid, CID: cid, URL: "https://cdn.example/v.mp4", Quality: qn, Duration: time.Minute}, nil
	}}
	a, tt, _ := newBiliTestApp(t, svc)
	a.switchMode(modeBili)
	a.openModeSettings(modeBili)
	tt.SetSize(1280, 1000)
	tt.Frame()
	for _, label := range []string{"B 站默认画质选择", "720P"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	shot(t, tt, "1769.png")
	if a.biliQuality != 64 {
		t.Fatalf("chose %d", a.biliQuality)
	}
	if err := a.flushSettings(); err != nil {
		t.Fatal(err)
	}

	b, tt, _ := newBiliTestApp(t, svc)
	b.loadSettings(a.settingsFile)
	b.switchMode(modeBili)
	open := func(id string, want int) {
		t.Helper()
		b.biliOpenVideo(bili.Video{BVID: id, CID: 1, Title: id})
		waitUntil(t, b, tt, "playing", func() bool { return !b.bili.player.loading })
		if qn := <-asked; qn != want {
			t.Fatalf("%s asked for %d, want %d", id, qn, want)
		}
	}
	open("BV1", 64)
	b.biliSetQuality(32, "480P")
	waitUntil(t, b, tt, "480P", func() bool { return !b.bili.player.loading })
	<-asked
	open("BV2", 32)
	b.setBiliQuality(0)
	open("BV3", 0)
}
