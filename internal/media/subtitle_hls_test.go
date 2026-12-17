package media

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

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
