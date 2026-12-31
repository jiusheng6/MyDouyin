package app

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/hg"
)

// Only an episode's moving picture adds to the watch time (#1903).
func TestHGWatchTimeCountsPlaybackOnly1903(t *testing.T) {
	t.Parallel()
	const dur = 10 * time.Minute
	svc := &playerStubHGService{
		resolveFn: func(_ context.Context, epID string) (hg.Playback, error) {
			return hg.Playback{EpisodeID: epID, Duration: dur, Streams: []hg.Stream{{Definition: "720p", Codec: "h264", URL: "https://cdn.example/" + epID + ".mp4"}}}, nil
		},
	}
	a, tt, _, _ := newHGPlayerTestEnv(t, svc, dur)
	a.switchMode(modeHongguo)
	a.hgOpenPlayer(hg.Series{ID: "wt", Title: "计时剧", EpisodeCount: 2}, []hg.Episode{{ID: "wt-1", Index: 1, Duration: dur}, {ID: "wt-2", Index: 2, Duration: dur}}, 0)
	h, hp := a.hg, a.hg.player
	waitUntil(t, a, tt, "episode playing", func() bool { return hp.pl.vp != nil && !hp.loading })

	hp.countedAt = time.Time{} // from here on the test's own clock
	now, at := time.Now(), time.Duration(0)
	before, _ := h.hist.WatchTime()
	run := func(wall time.Duration, speed float64) {
		const step = 40 * time.Millisecond
		for range wall / step {
			now = now.Add(step)
			at += time.Duration(float64(step) * speed)
			a.hgTickAt(hp, at, dur, now)
		}
	}
	check := func(what string, want time.Duration) {
		t.Helper()
		a.hgCountWatch(hp, at, now, true) // the last second too
		today, total := h.hist.WatchTime()
		if got := today - before; (got-want).Abs() > 500*time.Millisecond || total != today {
			t.Fatalf("%s: counted %v (total %v), want %v", what, got, total, want)
		}
	}
	run(10*time.Second, 1)
	check("10s played", 10*time.Second)

	hp.paused = true
	run(30*time.Second, 0)
	check("paused", 10*time.Second)

	hp.paused = false
	run(5*time.Second, 1)
	run(30*time.Second, 0)   // stalled
	now = now.Add(time.Hour) // asleep
	run(5*time.Second, 1)
	check("around a stall and a sleep", 20*time.Second)

	a.setSpeed(modeHongguo, 2)
	run(10*time.Second, 2)
	check("10s at 2x", 30*time.Second)

	a.hgStopPlayer()
	if err := h.hist.Flush(); err != nil {
		t.Fatal(err)
	}
	saved, err := hg.NewHistoryStore(filepath.Join(a.hgDir(), "hongguo-history.json"))
	if err != nil {
		t.Fatal(err)
	}
	_, want := h.hist.WatchTime()
	if _, got := saved.WatchTime(); got != want || got == 0 {
		t.Fatalf("saved %v, want %v", got, want)
	}
}

// Both 我的追剧 and 最近观看 show it beside 已看完, or under it where the
// window is too narrow, with the buttons still inside. MYDOUYIN_SHOTS keeps
// the pictures.
func TestHGWatchTimeShown1903(t *testing.T) {
	defer uiEnglish.Store(uiEnglish.Load())
	for _, en := range []bool{false, true} {
		for _, w := range []int{1920, 1280, 900, 680} {
			uiEnglish.Store(en)
			a, tt, _, _ := newHGPlayerTestEnv(t, &playerStubHGService{}, time.Minute)
			tt.SetSize(w, 700)
			a.switchMode(modeHongguo)
			for i := range 6 {
				s := hg.Series{ID: fmt.Sprint("wt-", i), Title: fmt.Sprintf("测试短剧 %d", i+1), EpisodeCount: 1500}
				if _, err := a.hg.hist.ToggleFavorite(s); err != nil {
					t.Fatal(err)
				}
				if err := a.hg.hist.RecordProgress(s, hg.Episode{ID: "e", Index: 1500, Duration: time.Minute}, time.Minute); err != nil {
					t.Fatal(err)
				}
			}
			a.hg.hist.AddWatchTime(12*time.Minute + 35*time.Second)
			a.hg.trackRev++
			a.hgSelectRoot(hgRootTrack)
			tt.Frame()
			for tab, label := range []string{"我的追剧 (6)", "最近观看 (6)"} {
				a.hg.trackTab, a.hg.trackPicked = tab, true
				tt.Frame()
				tt.Frame()
				if dir := os.Getenv("MYDOUYIN_SHOTS"); dir != "" {
					f, err := os.Create(filepath.Join(dir, fmt.Sprintf("1903-%s-%d-%s.png", onOff(tab == 0, "follow", "recent"), w, onOff(en, "en", "zh"))))
					if err != nil {
						t.Fatal(err)
					}
					if err := png.Encode(f, tt.Image()); err != nil {
						t.Fatal(err)
					}
					f.Close()
				}
				text, okText := tt.Find(tl("今日观看 00:12:35 · 累计 00:12:35"))
				count, okCount := tt.Find(tl("已看完：6 部，共 9000 集"))
				toggle, okToggle := tt.Find(tl("瀑布流视图"))
				if !okText || !okCount || !okToggle {
					t.Fatalf("%s at %d: time %v, count %v, toggle %v: %q", label, w, okText, okCount, okToggle, tt.Texts())
				}
				// At 680 the pills and buttons alone are wider than the row.
				if text.X+text.W > float32(w) || w >= 900 && (toggle.W == 0 || toggle.X+toggle.W > float32(w)) {
					t.Errorf("%s at %d: out of the window: time %+v, toggle %+v", label, w, text, toggle)
				}
				if below := text.Y >= count.Y+count.H-2; !below && text.X < count.X+count.W {
					t.Errorf("%s at %d: over the count: time %+v, count %+v", label, w, text, count)
				}
				if w == 1920 && text.Y > toggle.Y+toggle.H {
					t.Errorf("%s: under the bar in a wide window", label)
				}
			}
		}
	}
}
