package media

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// Each upstream answer contains exactly one aligned video/audio pair. An
// adjacent audio request would add a full round trip before the mux can reply.
func TestSABRMuxedAudioRoundTrips(t *testing.T) {
	for name, target := range map[string]int{"opening": 0, "seek": 2} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const rtt = 120 * time.Millisecond
				vInit, aInit, vs, as := makeSynthSABRMedia()
				var calls atomic.Int32
				client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
					calls.Add(1)
					time.Sleep(rtt)
					body, err := io.ReadAll(req.Body)
					req.Body.Close()
					if err != nil {
						return nil, err
					}
					i := min(2, int(extractPlayerTimeMs(body)/1000))
					var parts []umpPart
					if i == 0 {
						parts = append(parts, buildSABRMediaParts(1, "video", 136, true, 0, 0, 0, vInit)...)
						parts = append(parts, buildSABRMediaParts(2, "video", 140, true, 0, 0, 0, aInit)...)
					}
					parts = append(parts, buildSABRMediaParts(3, "video", 136, false, i+1, int64(i*1000), 1000, vs[i])...)
					parts = append(parts, buildSABRMediaParts(4, "video", 140, false, i+1, int64(i*1000), 1000, as[i])...)
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(writeUMPParts(parts)))}, nil
				})}
				src := &SABRSource{
					VideoID: "video", StreamingURL: "https://media.invalid/edge", UstreamerConfig: []byte("cfg"),
					Video: SABRTrack{Itag: 136, Codecs: "avc1.4D401F", Width: 1280, Height: 720},
					Audio: &SABRTrack{Itag: 140, Codecs: "mp4a.40.2"}, ForceMuxedFMP4: true,
				}
				start := time.Now()
				p, err := newSABRPlan(t.Context(), t.Context(), client, src, nil)
				if err != nil {
					t.Fatal(err)
				}
				if target != 0 {
					synctest.Wait()
					calls.Store(0)
					start = time.Now()
				}
				data, err := p.muxedSegment(t.Context(), target)
				if err != nil || bytes.Count(data, []byte("traf")) != 2 {
					t.Fatalf("muxed segment %d missing video or audio: %v", target, err)
				}
				if elapsed := time.Since(start); calls.Load() != 1 || elapsed != rtt {
					t.Fatalf("segment %d took %d requests and %v, want one %v round trip", target, calls.Load(), elapsed, rtt)
				}
			})
		})
	}
}

func TestSABRAudioWindowCoverage(t *testing.T) {
	// A missing fragment fails immediately. Only the listed fragments should
	// be needed, even if the estimated index slightly overlaps a neighbour.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tc := range []struct {
		name          string
		start, end    float64
		offset, delay int64
		cached        []int
		want          []int64
	}{
		{"aligned", 1, 2, 0, 0, []int{2}, []int64{1000, 1250, 1500, 1750}},
		{"delayed needs previous", 1, 2, 0, 250, []int{1, 2}, []int64{750, 1000, 1250, 1500}},
		{"trimmed needs next", 1, 2, 250, 0, []int{2, 3}, []int64{1250, 1500, 1750, 2000}},
		{"first includes preroll", 0, 1, 250, 0, []int{1, 2}, []int64{0, 250, 500, 750, 1000}},
		{"last includes tail", 2, 3, 0, 250, []int{2, 3}, []int64{1750, 2000, 2250, 2500, 2750}},
		{"straddles fragments", 0.75, 1.5, 0, 0, []int{1, 2}, []int64{750, 1000, 1250}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newSABRTrackState(SABRTrack{Itag: 140})
			a.numSegs, a.cumDurSec = 3, []float64{0, 1.005, 1.995, 3}
			a.meta = &InitTrackMeta{Timescale: 1000, MediaTimeOffset: tc.offset, EditDelayTicks: tc.delay}
			for _, sn := range tc.cached {
				for j := range 4 {
					s := fMP4Sample{PTS: int64((sn-1)*1000 + j*250), Dur: 250}
					a.sampleCache[sn] = append(a.sampleCache[sn], s)
				}
			}
			p := &sabrPlan{audio: a}
			samples, err := p.loadAudioSamplesForWindow(ctx, tc.start, tc.end, tc.start == 0, tc.end == 3)
			if err != nil {
				t.Fatalf("requested an unnecessary audio fragment: %v", err)
			}
			var pts []int64
			for _, s := range samples {
				pts = append(pts, s.PTS)
			}
			if !slices.Equal(pts, tc.want) {
				t.Fatalf("audio PTS %v, want %v", pts, tc.want)
			}
		})
	}
}
