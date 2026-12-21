package app

import (
	"context"
	"testing"
	"time"

	"douyin/internal/hg"

	"github.com/egoist/mygo/ui"
)

// Hongguo's 弹幕 bar keeps the player's keys while it is written in (#1222):
// ↓ moves the caret rather than switching to the next episode.
func TestHGDanmakuBoxKeepsPlayerKeys1222(t *testing.T) {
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
	a.hgOpenPlayer(hg.Series{ID: "dm-series", Title: "弹幕短剧", EpisodeCount: 2}, []hg.Episode{
		{ID: "dm-1", Index: 1, Duration: duration},
		{ID: "dm-2", Index: 2, Duration: duration},
	}, 0)
	tt.SetSize(1920, 1080) // room for the 弹幕 bar
	hp := a.hg.player
	waitUntil(t, a, tt, "episode playing", func() bool { return hp.pl.vp != nil && !hp.loading })
	if err := tt.Click("弹幕内容"); err != nil {
		t.Fatalf("focus the 弹幕 bar: %v", err)
	}
	for _, k := range []ui.Key{ui.KeyDown, ui.KeyUp, ui.KeyPageDown, ui.KeyPageUp} {
		tt.Key(0, k)
		tt.Frame()
	}
	tt.TypeKey(0, ui.KeyS, "s")
	tt.TypeKey(0, ui.KeyJ, "j")
	tt.Frame()
	if hp.epIdx != 0 || a.clear || hp.dmDraft != "sj" {
		t.Fatalf("writing a 弹幕 ran the player's keys: episode %d, clear %v, draft %q", hp.epIdx, a.clear, hp.dmDraft)
	}
}
