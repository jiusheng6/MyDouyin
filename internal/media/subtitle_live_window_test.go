//go:build (darwin && !ios) || windows || (linux && !android)

package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const liveSubtitleIndex = "#EXTM3U\n#EXT-X-TARGETDURATION:2\n#EXT-X-MEDIA-SEQUENCE:"

// Serve only the expected playlist and media requests, in order. A new
// playlist can slide past a still-readable segment on every refresh.
func scriptedLiveSubtitles(t *testing.T, requests ...string) *subtitleHLS {
	t.Helper()
	requireSubtitleDecoder(t)
	ts := readSubtitleFixture(t, "../../testdata/ts/avc_aac.ts")
	old := subtitleProxyClient
	t.Cleanup(func() {
		subtitleProxyClient = old
		if len(requests) != 0 {
			t.Errorf("%d expected requests not made", len(requests))
		}
	})
	subtitleProxyClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if len(requests) == 0 {
			t.Fatal("unexpected extra request")
		}
		want := requests[0]
		requests = requests[1:]
		status, body := http.StatusOK, ts
		if strings.HasPrefix(want, "#EXTM3U") {
			body, want = []byte(want), "live.m3u8"
		} else if want == "expired.ts" {
			status, body = http.StatusForbidden, nil
		}
		if req.URL.Path != "/"+want || req.Header.Get(subtitleAudioHeader) != "1" {
			t.Fatalf("expected subtitle request for %s", want)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(body))}, nil
	})}
	return &subtitleHLS{live: true, root: "http://fixture.invalid/live.m3u8", timeline: make(map[int64]time.Duration)}
}

func readLiveSubtitleStep(t *testing.T, h *subtitleHLS, at, step time.Duration, audible bool) {
	t.Helper()
	got, err := h.read(t.Context(), at, step)
	if err != nil || got.Start != at || got.End != at+step || len(got.Samples) != int(step/pcmTick) {
		t.Fatalf("read at %v returned %v..%v, %d samples, %v", at, got.Start, got.End, len(got.Samples), err)
	}
	var sound bool
	for _, v := range got.Samples {
		if v != 0 {
			sound = true
			break
		}
	}
	if sound != audible {
		t.Fatalf("read at %v: audible=%t, want %t", at, sound, audible)
	}
}

func TestLiveHLSKeepsKnownSegmentsAcrossReads(t *testing.T) {
	const first = liveSubtitleIndex + "100\n#EXTINF:2,\n100.ts\n#EXTINF:2,\n101.ts\n#EXTINF:2,\n102.ts\n"
	const next = liveSubtitleIndex + "102\n#EXTINF:2,\n102.ts\n#EXTINF:2,\n103.ts\n#EXTINF:2,\n104.ts\n"
	for _, step := range []time.Duration{2 * time.Second, 200 * time.Millisecond} {
		t.Run(step.String(), func(t *testing.T) {
			h := scriptedLiveSubtitles(t, first, "100.ts", "101.ts", "102.ts", next, "103.ts")
			for at := time.Duration(0); at < 8*time.Second; at += step {
				readLiveSubtitleStep(t, h, at, step, true)
			}
		})
	}
}

func TestLiveHLSRefreshesExpiredSegmentOnce(t *testing.T) {
	const first = liveSubtitleIndex + "100\n#EXTINF:2,\n100.ts\n#EXTINF:2,\nexpired.ts\n"
	for _, name := range []string{"fresh.ts", "expired.ts"} {
		t.Run(name, func(t *testing.T) {
			next := fmt.Sprintf(liveSubtitleIndex+"101\n#EXTINF:2,\n%s\n", name)
			h := scriptedLiveSubtitles(t, first, "100.ts", "expired.ts", next, name)
			readLiveSubtitleStep(t, h, 0, time.Second, true)
			// A failed cached fetch must not duplicate or discard the decoded tail.
			pcm, err := h.read(t.Context(), time.Second, 3*time.Second)
			if name == "expired.ts" {
				if err == nil || pcm.End != 2*time.Second {
					t.Fatalf("persistent failure: end=%v, error=%v", pcm.End, err)
				}
			} else if err != nil || pcm.Start != time.Second || pcm.End != 4*time.Second || h.last.seq != 101 {
				t.Fatalf("refresh: %v..%v, seq=%d, error=%v", pcm.Start, pcm.End, h.last.seq, err)
			}
		})
	}
}

func TestLiveHLSKnownGapAndReset(t *testing.T) {
	const first = liveSubtitleIndex + "100\n#EXTINF:2,\n100.ts\n#EXT-X-GAP\n#EXTINF:2,\n101.ts\n#EXTINF:2,\n102.ts\n"
	const next = liveSubtitleIndex + "300\n#EXTINF:2,\n300.ts\n"
	h := scriptedLiveSubtitles(t, first, "100.ts", next, "300.ts")
	readLiveSubtitleStep(t, h, 0, 2*time.Second, true)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if pcm, err := h.read(ctx, 2*time.Second, time.Second); !errors.Is(err, context.Canceled) || len(pcm.Samples) != 0 {
		t.Fatalf("canceled gap read: %d samples, %v", len(pcm.Samples), err)
	}
	for at := 2 * time.Second; at < 4*time.Second; at += 200 * time.Millisecond {
		readLiveSubtitleStep(t, h, at, 200*time.Millisecond, false)
	}
	(&SubtitleAudio{hls: h}).ResetLiveTimeline()
	readLiveSubtitleStep(t, h, 4*time.Second, 2*time.Second, true)
	if h.last.seq != 300 {
		t.Fatalf("stale segment after timeline reset: %d", h.last.seq)
	}
}

func TestLiveHLSKnownWindowFollowsLateClock(t *testing.T) {
	const list = liveSubtitleIndex + "100\n#EXTINF:2,\n100.ts\n#EXTINF:2,\n101.ts\n#EXTINF:2,\n102.ts\n"
	h := scriptedLiveSubtitles(t, list, "100.ts", "101.ts", "102.ts")
	ready := false
	h.demuxStart = func() (time.Duration, bool) { return 0, ready }
	readLiveSubtitleStep(t, h, 0, 2*time.Second, true)
	// The second segment gives us the fixture's 1.480 s video PTS. The
	// third descriptor must move with it, across the next read boundary.
	ready = true
	readLiveSubtitleStep(t, h, 2*time.Second, 200*time.Millisecond, true)
	const third = 3480 * time.Millisecond
	readLiveSubtitleStep(t, h, third, 200*time.Millisecond, true)
	if !h.anchored || h.timeline[102] != third || h.last.start != third || h.last.seq != 102 {
		t.Fatalf("late correction: anchored=%t seq=%d start=%v", h.anchored, h.last.seq, h.last.start)
	}
}

func TestLiveHLSWindowLimitAndVOD(t *testing.T) {
	const large = maxSubtitleLiveWindow + 1
	list := liveSubtitleIndex + "100\n" + strings.Repeat("#EXTINF:2,\nclip.ts\n", large)
	for _, live := range []bool{true, false} {
		t.Run(fmt.Sprintf("live=%t", live), func(t *testing.T) {
			body := list
			if !live {
				body += "#EXT-X-ENDLIST\n"
			}
			h := scriptedLiveSubtitles(t, body)
			h.live = live
			got, done, err := h.playlist(t.Context(), 0)
			if err != nil || done == live || len(got) != large || len(h.window) > maxSubtitleLiveWindow {
				t.Fatalf("playlist size=%d complete=%t retained=%d err=%v", len(got), done, len(h.window), err)
			}
			if !live {
				got, done, err = h.playlist(t.Context(), 2*time.Second)
				if err != nil || !done || len(got) != large || len(h.window) != 0 {
					t.Fatalf("VOD playlist size=%d complete=%t retained=%d err=%v", len(got), done, len(h.window), err)
				}
			}
		})
	}
}
