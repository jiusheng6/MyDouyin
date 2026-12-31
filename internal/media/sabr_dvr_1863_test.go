package media

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A broadcast with DVR, its numbers as YouTube gave them on 2026-12-30: the
// playlist lists its whole past, and a segment of it is asked for by time.
func TestSABRLiveDVRPlaysThePast(t *testing.T) {
	t.Parallel()
	vInit, aInit := makeSynthVideoInit(16000, 0), makeSynthAudioInit(48000, 0)
	_, _, vSegs, aSegs := makeSynthSABRMedia()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		ms := int64(9525000) // the head, but for a request in the past
		req, _ := parsePBFields(body)
		state, _ := parsePBFields(req[0].bytes)
		for _, f := range state {
			if f.field == 28 {
				ms = min(ms, int64(f.varint))
			}
		}
		n := int(ms / 5000)
		var meta pbWriter
		for field, v := range map[int]uint64{3: 1907, 4: 9535000, 13: 1000000, 14: 9525000000, 15: 1000000} {
			meta.varint(field, v)
		}
		parts := []umpPart{{typ: umpPartLiveMetadata, data: meta.buf}}
		parts = append(parts, buildSABRMediaParts(10, "vid-live", 136, false, n, int64(n)*5000, 0, append(bytes.Clone(vInit), vSegs[0]...))...)
		parts = append(parts, buildSABRMediaParts(20, "vid-live", 140, false, n, int64(n)*5000, 0, append(bytes.Clone(aInit), aSegs[0]...))...)
		_, _ = w.Write(writeUMPParts(parts))
	}))
	defer srv.Close()

	u, release, err := localProxy.registerOptions(t.Context(), "", StreamOptions{Client: srv.Client(), SABR: &SABRSource{
		VideoID: "vid-live", StreamingURL: srv.URL, UstreamerConfig: []byte("cfg"), Live: true, DVR: 5 * time.Second, ForceMPEGTS: true,
		Video: SABRTrack{Itag: 136, Codecs: "avc1.4D401F"}, Audio: &SABRTrack{Itag: 140, Codecs: "mp4a.40.2"},
	}}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	get := func(u string) (int, string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	_, list := get(u)
	if !strings.Contains(list, "#EXT-X-MEDIA-SEQUENCE:1\n") || strings.Count(list, "#EXTINF:5.000,") != 1905 || !strings.HasSuffix(list, "seg_1905.ts\n") {
		t.Fatalf("playlist of 1907 segments, the last 2 not playable yet:\n%.200s … %s", list, list[max(0, len(list)-60):])
	}
	if start, end := localProxy.routeOf(u).sabr.dvrWindow(); start != 0 || end != 1902*5*time.Second {
		t.Fatalf("window %v to %v, want 0 to three segments before the end", start, end)
	}
	if code, ts := get(strings.Replace(u, "stream.m3u8", "seg_3.ts", 1)); code != http.StatusOK || len(ts) == 0 {
		t.Fatalf("a segment 2.6 h back: HTTP %d, %d bytes", code, len(ts))
	}
}
