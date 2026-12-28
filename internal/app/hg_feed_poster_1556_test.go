package app

import (
	"context"
	"image/color"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/hg"
	"douyin/internal/media"
)

// gateHGVideo shows its first picture once ready is set.
type gateHGVideo struct {
	*fakeHGVideoPlayer
	ready *atomic.Bool
}

func (v gateHGVideo) PictureReady() bool { return v.ready.Load() }

// #1556: 刷剧 on another drama shows its poster, already loaded, from the slide
// on until the first episode's first picture, the episode list coming back
// with a cover not loaded yet or not; then the picture shows at once. The
// episodes after it never show the poster again.
func TestHGFeedHoldsPosterUntilFirstPicture1556(t *testing.T) {
	t.Parallel()
	for _, pip := range []bool{false, true} {
		t.Run(onOff(pip, "小窗", "主窗口"), func(t *testing.T) {
			t.Parallel()
			list, stream := make(chan struct{}), make(chan struct{})
			svc := &playerStubHGService{resolveFn: func(_ context.Context, epID string) (hg.Playback, error) {
				if epID == "b-1" {
					<-stream
				}
				return hg.Playback{EpisodeID: epID, Duration: time.Minute, ExpiresAt: time.Now().Add(time.Hour),
					Streams: []hg.Stream{{Definition: "720p", Codec: "h264", URL: "https://cdn.example/" + epID + ".mp4", Height: 720}}}, nil
			}}
			svc.episodesFn = func(_ context.Context, id string) ([]hg.Episode, error) {
				if id == "b" {
					<-list
				}
				return []hg.Episode{{ID: id + "-1", Index: 1, CoverURL: id + "-1-cover"}, {ID: id + "-2", Index: 2, CoverURL: id + "-2-cover"}}, nil
			}
			a, tt, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
			var ready atomic.Bool
			ready.Store(true)
			a.openHGStream = func(_ context.Context, rawURL string, opts media.StreamOptions, _ bool) (players, error) {
				return players{vp: gateHGVideo{&fakeHGVideoPlayer{url: rawURL, opts: opts, dur: time.Minute}, &ready}}, nil
			}
			a.switchMode(modeHongguo)
			tt.Frame()
			img := a.hg.img
			img.fetch = func(string) ([]byte, error) { select {} } // no other cover ever loads
			img.m["poster-a"], img.m["poster-b"] = solidCover(red), solidCover(blue)
			a.hg.feed = []hg.Series{{ID: "a", Title: "上一部", CoverURL: "poster-a"}, {ID: "b", Title: "下一部", CoverURL: "poster-b"}}
			a.hg.feedIdx = 0
			a.hgSelectRoot(hgRootFeed)
			tt.Frame()
			waitUntil(t, a, tt, "the first drama playing", func() bool { return a.hg.player != nil && a.hg.player.pl.vp != nil })

			view := tt
			at := func(y int) color.RGBA { return tt.Image().RGBAAt(450, y) }
			if pip {
				a.pipOn = true
				view = newPipTester(a, 270, 480)
				at = func(y int) color.RGBA { return view.Image().RGBAAt(135, y*480/600) }
			}
			poster := func(when string) {
				t.Helper()
				view.Frame()
				if c := at(250); !isBlue(c) {
					t.Fatalf("%s: the stage shows %v, want the drama's poster", when, c)
				}
			}

			ready.Store(false)
			a.hgFeedStep(1)
			hp := a.hg.player
			tt.Frame()
			if !pip {
				tt.Advance(slideTime / 3)
				close(list)
				waitUntil(t, a, tt, "the list in mid slide", func() bool { return len(hp.episodes) == 2 })
				if a.slide == nil || !isBlue(at(500)) {
					t.Fatalf("the list came back in mid slide: slide %v, bottom %v; want the poster coming in", a.slide, at(500))
				}
				tt.Advance(slideTime)
			} else {
				poster("before the list")
				close(list)
				waitUntil(t, a, tt, "the list", func() bool { return len(hp.episodes) == 2 })
			}
			poster("the list back, the stream resolving")
			close(stream)
			waitUntil(t, a, tt, "the stream open", func() bool { return hp.pl.vp != nil })
			poster("the stream open, no picture yet")

			ready.Store(true)
			view.Frame()
			if c := at(250); isBlue(c) {
				t.Fatalf("the first picture is ready and the poster still covers it: %v", c)
			}

			// The drama's next episode, however it is gone to.
			ready.Store(false)
			a.hgPlayEpisodeSeamless(1)
			for _, when := range []string{"loading", "open"} {
				waitUntil(t, a, tt, "episode 2 "+when, func() bool { return hp.epIdx == 1 && (when == "loading" || hp.pl.vp != nil) })
				view.Frame()
				if c := at(250); isBlue(c) {
					t.Fatalf("episode 2 %s: the drama's poster flashed: %v", when, c)
				}
			}
		})
	}
}

// Going on to another episode before the first one ever showed leaves the
// poster behind: that episode has a cover of its own.
func TestHGFeedPosterEndsWithTheFirstEpisode1556(t *testing.T) {
	t.Parallel()
	svc := &playerStubHGService{resolveFn: func(ctx context.Context, _ string) (hg.Playback, error) {
		<-ctx.Done()
		return hg.Playback{}, ctx.Err()
	}}
	svc.episodesFn = func(context.Context, string) ([]hg.Episode, error) {
		return []hg.Episode{{ID: "e1", Index: 1, CoverURL: "one"}, {ID: "e2", Index: 2, CoverURL: "red"}}, nil
	}
	a, tt, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	a.switchMode(modeHongguo)
	tt.Frame()
	a.hg.img.fetch = func(string) ([]byte, error) { select {} }
	a.hg.img.m["poster"], a.hg.img.m["red"] = solidCover(blue), solidCover(red)
	a.hg.feed = []hg.Series{{ID: "a", Title: "剧", CoverURL: "poster"}}
	a.hg.feedIdx = 0
	a.hgSelectRoot(hgRootFeed)
	tt.Frame()
	waitUntil(t, a, tt, "the list", func() bool { return len(a.hg.player.episodes) == 2 })
	a.hgStepEpisode(1)
	tt.Frame()
	tt.Advance(slideTime / 3)
	if top, bottom := tt.Image().RGBAAt(450, 150), tt.Image().RGBAAt(450, 500); !isBlue(top) || !isRed(bottom) {
		t.Fatalf("mid slide: top %v, bottom %v; want the poster leaving above episode 2's cover", top, bottom)
	}
	tt.Advance(slideTime)
	tt.Frame()
	if c := tt.Image().RGBAAt(450, 250); !isRed(c) {
		t.Fatalf("episode 2 loading shows %v, want its cover", c)
	}
	a.hgStopPlayer()
}
