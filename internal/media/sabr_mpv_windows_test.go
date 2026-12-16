package media

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// Optional paced end-to-end check. Supply separate v.mp4 (4K AV1 30fps,
// 17 Mbit/s, GOP 60) and a.mp4 (silent 48 kHz AAC) tracks, 16 seconds each,
// fragmented with -movflags +dash+global_sidx -frag_duration 2000000.
func TestYouTubeMPVPaced(t *testing.T) {
	dir := os.Getenv("MYDOUYIN_SABR_FIXTURES")
	if dir == "" {
		t.Skip("set MYDOUYIN_SABR_FIXTURES to the local AV1 + AAC tracks")
	}
	load := func(file string) ([]byte, [][]byte) {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		idx, err := ParseSIDX(raw, 0)
		if err != nil || len(idx.Refs) < 8 {
			t.Fatalf("invalid %s: %v", file, err)
		}
		var segs [][]byte
		for _, ref := range idx.Refs {
			segs = append(segs, raw[ref.Offset:ref.Offset+ref.Size])
		}
		return raw[:idx.Refs[0].Offset], segs
	}
	vi, vs := load("v.mp4")
	ai, as := load("a.mp4")
	var requests atomic.Int32
	epoch := time.Now()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		b, _ := io.ReadAll(r.Body)
		pt := extractPlayerTimeMs(b)
		t.Logf("upstream at %v playerTime=%d", time.Since(epoch).Round(time.Millisecond), pt)
		n := min(7, int(pt/2000))
		var parts []umpPart
		if pt == 0 {
			parts = append(parts, buildSABRMediaParts(1, "fixture", 401, true, 0, 0, 0, vi)...)
			parts = append(parts, buildSABRMediaParts(2, "fixture", 140, true, 0, 0, 0, ai)...)
		}
		parts = append(parts, buildSABRMediaParts(3, "fixture", 401, false, n+1, int64(n*2000), 2000, vs[n])...)
		parts = append(parts, buildSABRMediaParts(4, "fixture", 140, false, n+1, int64(n*2000), 2000, as[n])...)
		buf := writeUMPParts(parts)
		w.Header().Set("Content-Type", "application/vnd.yt-ump")
		// 165 ms per response, then 32 Mbit/s.
		start := time.Now().Add(165 * time.Millisecond)
		for pos := 0; pos < len(buf); {
			end := min(pos+65536, len(buf))
			deadline := start.Add(time.Duration(end) * time.Second / 4000000)
			select {
			case <-r.Context().Done():
				t.Logf("canceled at %v playerTime=%d", time.Since(epoch).Round(time.Millisecond), pt)
				return
			case <-time.After(time.Until(deadline)):
			}
			if _, err := w.Write(buf[pos:end]); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			pos = end
		}
	}))
	defer srv.Close()
	src := &SABRSource{VideoID: "fixture", StreamingURL: srv.URL, Duration: 16 * time.Second, UstreamerConfig: []byte("test"),
		Video: SABRTrack{Itag: 401, Width: 3840, Height: 2160, FPS: 30, Bitrate: 17000000, Codecs: "av01.0.12M.08"}, Audio: &SABRTrack{Itag: 140, AudioChannels: 2, Codecs: "mp4a.40.2"}}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	start := time.Now()
	l, err := OpenVideoWithOptions(ctx, "", StreamOptions{SABR: src, Client: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	p := l.MPVPlayer()
	if p == nil || !p.Muted() {
		t.Fatal("expected muted libmpv")
	}
	if w, h := p.Size(); w != 3840 || h != 2160 {
		t.Fatalf("unexpected %dx%d", w, h)
	}
	t.Logf("first frame %v, requests started %d", time.Since(start).Round(time.Millisecond), requests.Load())
	l.Play()
	for p.Position() < 150*time.Millisecond {
		if ctx.Err() != nil || p.Err() != nil {
			t.Fatalf("play failed: %v %v", p.Err(), ctx.Err())
		}
		time.Sleep(10 * time.Millisecond)
	}
	before := p.PictureCount()
	stats := ReadPlaybackStats(l)
	if !stats.SpeedKnown || stats.BytesPerSec <= 0 || !stats.BufferKnown || stats.Buffered <= 0 || stats.Engine != "libmpv" || stats.Codec != "av1" {
		t.Fatalf("missing live stats: %+v", stats)
	}
	t.Logf("before seek: %+v", stats)
	start = time.Now()
	t.Logf("seek at %v", time.Since(epoch).Round(time.Millisecond))
	l.Seek(12100 * time.Millisecond)
	for p.Position() < 12*time.Second || p.PictureCount() < before+3 {
		l.Sync()
		if ctx.Err() != nil || p.Err() != nil {
			t.Fatalf("seek failed: %v %v", p.Err(), ctx.Err())
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Logf("seek to 12s %v, total requests started %d", time.Since(start).Round(time.Millisecond), requests.Load())
}
