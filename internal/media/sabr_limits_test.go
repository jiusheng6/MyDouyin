package media

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net/http"
	"testing"
)

func TestSABRHighResolutionBudgets(t *testing.T) {
	const standard = 32 << 20
	const large = 128 << 20
	payload := make([]byte, 4<<20)
	checkCache := func(t *testing.T, track *sabrTrackState, budget int) {
		t.Helper()
		for i := 1; i <= 40; i++ {
			track.putSeg(i, payload)
		}
		if track.segBytes != budget || len(track.segCache) != budget/len(payload) {
			t.Fatalf("retained %d bytes in %d segments; want %d bytes", track.segBytes, len(track.segCache), budget)
		}
	}
	for _, tc := range []struct {
		name string
		w, h int
		live bool
		want int
	}{
		{"4K60", 3840, 2160, false, large},
		{"1440p", 2560, 1440, false, large},
		{"portrait", 1440, 2560, false, large},
		{"1080", 1920, 1080, false, standard},
		{"1080portrait", 1080, 1920, false, standard},
		{"720", 1280, 720, false, standard},
		{"ultrawide", 3840, 1080, false, standard},
		{"unknown", 0, 2160, false, standard},
		{"4Klive", 3840, 2160, true, standard},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := &SABRSource{Video: SABRTrack{Itag: 701, Width: tc.w, Height: tc.h}, Live: tc.live}
			p := &sabrPlan{video: newSABRVideoState(src)}
			if got := p.batchLimit(); got != int64(tc.want) {
				t.Fatalf("batch limit = %d, want %d", got, tc.want)
			}
			checkCache(t, p.video, tc.want)
		})
	}
	checkCache(t, newSABRTrackState(SABRTrack{Itag: 140, AudioChannels: 2}), standard)
	// A batch may grow but an individual UMP part must stay bounded.
	head := appendUMPVarint(appendUMPVarint(nil, umpPartMedia), standard+1)
	if _, err := readUMPPart(bufio.NewReader(bytes.NewReader(head))); !errors.Is(err, errShortUMP) {
		t.Fatalf("oversized UMP part: %v", err)
	}
}

// Stream repeated padding parts so the test need not allocate an entire 128 MiB batch.
func sabrPadding(n int) io.Reader {
	chunk := writeUMPParts([]umpPart{{typ: 200, data: make([]byte, 256<<10)}})
	var parts []io.Reader
	for n > 0 {
		parts = append(parts, bytes.NewReader(chunk))
		n -= len(chunk)
	}
	return io.MultiReader(parts...)
}

func TestSABRHighResolutionBatch(t *testing.T) {
	segment := writeUMPParts(buildSABRMediaParts(1, "vid", 701, false, 1, 0, 5000, []byte("complete")))
	for _, tc := range []struct {
		name      string
		body      func() io.Reader
		wantLimit bool
	}{
		{"crossesOldLimit", func() io.Reader {
			return io.MultiReader(sabrPadding(33<<20), bytes.NewReader(segment))
		}, false},
		{"limitAfterCompleteSegment", func() io.Reader { return io.MultiReader(bytes.NewReader(segment), sabrPadding(128<<20)) }, false},
		{"limitWithoutSegment", func() io.Reader { return sabrPadding((128 << 20) + 1) }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls int
			client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				if calls != 1 {
					t.Fatal("repeated the same oversized request")
				}
				return &http.Response{Request: req, StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(tc.body())}, nil
			})}
			src := SABRSource{VideoID: "vid", Video: SABRTrack{Itag: 701, Width: 3840, Height: 2160}}
			p := &sabrPlan{src: src, life: t.Context(), client: client, sabrURL: "https://example.invalid/play", video: newSABRVideoState(&src), progress: make(chan struct{})}
			p.video.numSegs = 1
			p.video.cumDurSec = []float64{0, 5}
			err := p.fetchSegmentLocked(t.Context(), p.video, 1)
			if tc.wantLimit {
				if !errors.Is(err, errSABRBatchLimit) {
					t.Fatalf("expected explicit batch limit error, got %v", err)
				}
			} else if data, ok := p.video.getSeg(1); err != nil || !ok || string(data) != "complete" {
				t.Fatalf("got %q, %v", data, err)
			}
			if calls != 1 {
				t.Fatalf("upstream calls: %d", calls)
			}
		})
	}
}

func TestSABRBatchLimitOnPartBoundary(t *testing.T) {
	part := writeUMPParts([]umpPart{{typ: 200, data: []byte("ignored")}})
	var plan sabrPlan
	for _, extra := range []bool{false, true} {
		raw := bytes.Clone(part)
		if extra {
			raw = append(raw, part...)
		}
		_, n, err := plan.readBatch(bytes.NewReader(raw), int64(len(part)))
		if n != int64(len(part)) || errors.Is(err, errSABRBatchLimit) != extra || (!extra && err != nil) {
			t.Fatalf("extra=%v bytes=%d err=%v", extra, n, err)
		}
	}
}
