package media

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"
)

func TestLiveHLSSubtitleSourceTiming(t *testing.T) {
	ts, err := os.ReadFile("../../testdata/ts/avc_aac.ts")
	if err != nil {
		t.Fatal(err)
	}
	mp4, timing, err := subtitleTSAudio(ts)
	// The first audio PES is at 1.457 s, 23 ms ahead of the video.
	if err != nil || !timing.known || !timing.ts || timing.startPTS != 1480*time.Millisecond || timing.audioOffset != -23*time.Millisecond {
		t.Fatalf("TS timing %+v, error %v", timing, err)
	}
	// The audio-only remux starts at zero, a valid origin.
	at := subtitleBox(mp4, 0, "moof").offset
	_, timing, err = subtitleFragmentAudio(mp4[:at], mp4[at:])
	if err != nil || !timing.known || timing.ts || timing.startPTS != 0 || timing.audioOffset != 0 {
		t.Fatalf("fragment timing %+v, error %v", timing, err)
	}
}

func TestLiveHLSSubtitleAlignsToPlayerPTS(t *testing.T) {
	const origin = 2400 * time.Second
	const playhead = 10500 * time.Millisecond
	h := &subtitleHLS{live: true, timeline: map[int64]time.Duration{},
		demuxStart: func() (time.Duration, bool) { return origin, true }}
	list := func(seq int64) []subtitleSegment {
		segs := make([]subtitleSegment, 5)
		for i := range segs {
			segs[i] = subtitleSegment{seq: seq + int64(i), start: time.Duration(i) * time.Second, dur: time.Second}
		}
		return segs
	}
	segs := list(100)
	h.alignLive(segs, playhead)
	h.last = segs[2]
	h.decoded = newSubtitlePCM(playhead, time.Second)
	h.decoded.pad(SubtitleSampleRate)
	h.decoded.Samples[SubtitleSampleRate/2] = 1234
	if !h.anchorLive(segs, subtitleTiming{known: true, ts: true, startPTS: origin + 10*time.Second}) {
		t.Fatal("missing PTS correction")
	}
	// A mid-segment enable must trim already played speech.
	pcm, err := h.read(t.Context(), playhead, 100*time.Millisecond)
	if err != nil || len(pcm.Samples) == 0 || pcm.Samples[0] != 1234 || pcm.Start != playhead || h.decoded.End != 11*time.Second {
		t.Fatalf("wrong sample after correction, start=%v decoded end=%v err=%v", pcm.Start, h.decoded.End, err)
	}
	segs = list(102)
	h.alignLive(segs, 13*time.Second)
	if !h.anchored || segs[0].start != 10*time.Second || segs[4].start != 14*time.Second {
		t.Fatal("sliding playlist lost the player clock", h.timeline)
	}
	h.alignLive(list(200), 35*time.Second)
	if h.anchored {
		t.Fatal("non-overlapping playlist retained the old anchor")
	}
}

func TestLiveHLSSubtitleClockFallbackAndWrap(t *testing.T) {
	wrap := scaleSubtitleTime(ts33BitMod, hevcTimescale)
	for _, tc := range []struct {
		name              string
		origin, pts, want time.Duration
		available, ts     bool
	}{
		{"player behind estimate", 0, 4 * time.Second, 4 * time.Second, true, false},
		{"player ahead of estimate", 0, 0, 0, true, true},
		{"wrap", wrap - time.Second, 0, time.Second, true, true},
		{"unrelated source", 0, time.Hour, 2 * time.Second, true, true},
		{"unavailable", 0, time.Second, 2 * time.Second, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := &subtitleHLS{live: true, timeline: map[int64]time.Duration{},
				demuxStart: func() (time.Duration, bool) { return tc.origin, tc.available }}
			segs := []subtitleSegment{{seq: 1, dur: 2 * time.Second}, {seq: 2, start: 2 * time.Second, dur: 2 * time.Second},
				{seq: 3, start: 4 * time.Second, dur: 2 * time.Second}, {seq: 4, start: 6 * time.Second, dur: 2 * time.Second}}
			h.alignLive(segs, 2*time.Second)
			h.last = segs[1]
			h.anchorLive(segs, subtitleTiming{known: true, ts: tc.ts, startPTS: tc.pts})
			if h.last.start != tc.want || segs[0].gap || segs[0].start != tc.want-2*time.Second || h.timeline[2] != tc.want {
				t.Fatal("wrong segment mapping", h.timeline)
			}
			a := &SubtitleAudio{hls: h}
			a.ResetLiveTimeline()
			if h.anchored || !a.LiveHLS() {
				t.Fatal("reset must clear the anchor and retain live mode")
			}
		})
	}
}

func TestLiveHLSReadsDecodedTailBeforeRefreshing(t *testing.T) {
	const start = 10 * time.Second
	const step = 250 * time.Millisecond
	const frames = SubtitleSampleRate / 4
	samples := make([]int16, 3*frames)
	for i := range samples {
		samples[i] = int16(i + 1)
	}
	// No usable playlist. The last quarter of this one-second segment is
	// silence, as when a decoder returns fewer samples than EXTINF promises.
	h := &subtitleHLS{
		live: true, media: "%",
		last:    subtitleSegment{start: start, dur: time.Second},
		decoded: SubtitlePCM{Start: start, End: start + 3*step, Samples: samples},
	}
	want := append(slices.Clone(samples), make([]int16, frames)...)
	for i := range 4 {
		at := start + time.Duration(i)*step
		got, err := h.read(t.Context(), at, step)
		if err != nil || got.Start != at || got.End != at+step || !slices.Equal(got.Samples, want[i*frames:(i+1)*frames]) {
			t.Fatalf("read %d: %v..%v (%d samples), error %v", i, got.Start, got.End, len(got.Samples), err)
		}
	}

	// A read spanning the live edge must retain the decoded tail and report
	// the playlist failure rather than manufacture the next segment.
	got, err := h.read(t.Context(), start+2*step, 3*step)
	if err == nil || got.End != start+time.Second || !slices.Equal(got.Samples, want[2*frames:]) {
		t.Fatalf("crossing segment: %v..%v (%d samples), error %v", got.Start, got.End, len(got.Samples), err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := h.read(ctx, start, step); !errors.Is(err, context.Canceled) || len(got.Samples) != 0 {
		t.Fatalf("canceled cached read: %d samples, error %v", len(got.Samples), err)
	}
}

func TestLiveHLSTimelineResetsAfterLatePlayerClock(t *testing.T) {
	h := &subtitleHLS{live: true, timeline: map[int64]time.Duration{}, last: subtitleSegment{seq: 5, dur: time.Second}, decoded: SubtitlePCM{Samples: []int16{3}}}
	list := []subtitleSegment{{seq: 5}, {seq: 6, start: time.Second}}
	h.alignLive(list, 0)
	a := &SubtitleAudio{hls: h}
	a.ResetLiveTimeline()
	if len(h.timeline) != 0 || len(h.decoded.Samples) != 0 || h.last.dur != 0 {
		t.Fatal("old media still cached")
	}
	h.alignLive(list, 28*time.Second)
	if list[0].start != 28*time.Second {
		t.Fatal("new PTS ignored", list[0].start)
	}
}
