package app

import (
	"context"
	"testing"
	"time"

	"douyin/internal/hg"
)

// An empty 弹幕 box being written in keeps 红果's bar while the episode plays
// (#1905): the input method's window takes the pointer off the picture, and
// the bar went with it, taking the box and its focus away.
func TestHGDanmakuInputKeepsBarWhileComposing1905(t *testing.T) {
	t.Parallel()
	const duration = 2 * time.Minute
	svc := &playerStubHGService{
		resolveFn: func(_ context.Context, epID string) (hg.Playback, error) {
			return hg.Playback{
				EpisodeID: epID, Duration: duration,
				Streams: []hg.Stream{{Definition: "720p", Codec: "h264", URL: "https://cdn.example/" + epID + ".mp4"}},
			}, nil
		},
	}
	a, tt, _, _ := newHGPlayerTestEnv(t, svc, duration)
	a.switchMode(modeHongguo)
	a.hgOpenPlayer(hg.Series{ID: "ime-series", Title: "弹幕短剧", EpisodeCount: 1}, []hg.Episode{{ID: "ime-1", Index: 1, Duration: duration}}, 0)
	tt.SetSize(1920, 1080) // room for the 弹幕 bar
	hp := a.hg.player
	waitUntil(t, a, tt, "episode playing", func() bool { return hp.pl.vp != nil && !hp.loading })

	const box = "弹幕内容"
	gone := func() bool { _, ok := tt.Find(box); return !ok }
	idle := func() {
		tt.Advance(controlsHideAfter + time.Second)
		tt.Frame()
	}
	idle()
	if hp.paused || !gone() {
		t.Fatalf("the bar did not hide while playing: paused %v", hp.paused)
	}
	tt.Move(700, 500)
	tt.Move(702, 500)
	tt.Frame()
	if err := tt.Click(box); err != nil {
		t.Fatalf("focus the 弹幕 box: %v", err)
	}
	tt.Compose("ni", 2)
	tt.Move(-10, -10) // the input method's window is under the pointer now
	idle()
	if gone() || !tt.Focused(box) {
		t.Fatalf("composing lost the 弹幕 box: gone %v, focused %v", gone(), tt.Focused(box))
	}
	tt.Compose("", 0)
	tt.Type("你好")
	idle()
	if hp.dmDraft != "你好" || !tt.Focused(box) {
		t.Fatalf("draft %q, focused %v", hp.dmDraft, tt.Focused(box))
	}

	for range 2 { // a press on the picture leaves the box: pause, then play on
		tt.ClickAt(700, 500)
		idle()
	}
	if hp.paused {
		t.Fatal("the second press did not play on")
	}
	tt.Move(-10, -10)
	idle()
	if !gone() {
		t.Fatal("the bar stays with the box left")
	}
}
