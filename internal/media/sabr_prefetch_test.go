package media

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestYouTubeTransferMeter(t *testing.T) {
	start := time.Unix(10, 0)
	m := &transferMeter{start: start}
	m.add(start, 500)
	m.add(start.Add(500*time.Millisecond), 1500)
	if _, known := m.rate(start.Add(50 * time.Millisecond)); known {
		t.Fatal("reported a rate before the first bucket")
	}
	for _, tc := range []struct {
		elapsed time.Duration
		want    float64
	}{
		{time.Second, 2000}, {4 * time.Second, 400}, {5 * time.Second, 0},
	} {
		if got, known := m.rate(start.Add(tc.elapsed)); !known || got != tc.want {
			t.Fatalf("%v: got %v (%v), want %v", tc.elapsed, got, known, tc.want)
		}
	}
	m.add(start.Add(8*time.Second), 3750)
	if got, _ := m.rate(start.Add(8 * time.Second)); got != 1000 {
		t.Fatalf("old data in reused slot: %v", got)
	}
}

func TestSABRReadAhead(t *testing.T) {
	for _, tc := range []struct {
		name               string
		resume             time.Duration
		seek, claim, close bool
		want               []int
	}{
		{"next", 0, false, false, false, []int{1, 2}},
		{"resume", 2150 * time.Millisecond, false, false, false, []int{1, 3}},
		{"scrub", 0, true, false, false, []int{1, 2}},
		{"scrub during shared transfer", 0, true, true, false, []int{1, 2}},
		{"closed", 0, false, false, true, []int{1, 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				life, cancel := context.WithCancel(t.Context())
				defer cancel()
				var requested []int
				var cancelled bool
				vi, ai, vs, as := makeSynthSABRMedia()
				client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
					b, _ := io.ReadAll(req.Body)
					req.Body.Close()
					at := extractPlayerTimeMs(b)
					i := int(at / 1000)
					requested = append(requested, i+1)
					var parts []umpPart
					if i == 0 {
						parts = append(parts, buildSABRMediaParts(1, "clip", 136, true, 0, 0, 0, vi)...)
						parts = append(parts, buildSABRMediaParts(2, "clip", 140, true, 0, 0, 0, ai)...)
					} else {
						select {
						case <-req.Context().Done():
							cancelled = true
							return nil, req.Context().Err()
						case <-time.After(200 * time.Millisecond):
						}
					}
					parts = append(parts, buildSABRMediaParts(3, "clip", 136, false, i+1, at, 1000, vs[i])...)
					parts = append(parts, buildSABRMediaParts(4, "clip", 140, false, i+1, at, 1000, as[i])...)
					return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(writeUMPParts(parts)))}, nil
				})}
				src := &SABRSource{VideoID: "clip", StreamingURL: "https://media.invalid/clip", Duration: 3 * time.Second, UstreamerConfig: []byte("cfg"), ForceMuxedFMP4: true, Video: SABRTrack{Itag: 136, Codecs: "avc1"}, Audio: &SABRTrack{Itag: 140, Codecs: "mp4a.40.2"}}
				p, err := newSABRPlan(t.Context(), life, client, src, nil)
				if err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				p.enableReadAhead(tc.resume)
				w := httptest.NewRecorder()
				r := httptest.NewRequest(http.MethodGet, "/seg_0.m4s", nil)
				p.serve(t.Context(), w, r, "seg_0.m4s")
				synctest.Wait()
				if w.Code != 200 || !slices.Equal(requested, tc.want) {
					t.Fatalf("response %d requested %v", w.Code, requested)
				}
				if tc.claim {
					p.beginSegment(2)
				}
				if tc.seek {
					p.prepareSeek(2100 * time.Millisecond)
				}
				if tc.close {
					cancel()
				}
				time.Sleep(220 * time.Millisecond)
				synctest.Wait()
				if cancelled != (tc.close || tc.seek && !tc.claim) {
					t.Fatalf("cancelled=%v", cancelled)
				}
				if _, ok := p.video.getSeg(tc.want[1]); ok == cancelled || !slices.Equal(requested, tc.want) {
					t.Fatalf("cache=%v, requested %v", ok, requested)
				}
				if !p.fetchMu.TryLock() {
					t.Fatal("read-ahead retained the fetch lock")
				}
				p.unlockFetch()
			})
		})
	}
}
