//go:build darwin && !ios

package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"douyin/internal/media"
)

// A native video whose server stops sending keeps its last picture on the
// layer. It must count as waiting all the same, or nothing ever opens it
// again: on 2026-12-26 a YouTube video stood at 14.677 s until its viewer
// left it.
func TestNativeVideoStandingStillWaits(t *testing.T) {
	if testing.Short() {
		t.Skip("plays a real stream for 8 s")
	}
	t.Parallel()
	hang := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			fmt.Fprint(w, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:5\n#EXT-X-PLAYLIST-TYPE:VOD\n"+
				"#EXTINF:4.0,\n0.ts\n#EXT-X-DISCONTINUITY\n#EXTINF:4.0,\n1.ts\n#EXT-X-ENDLIST\n")
		case "/0.ts":
			http.ServeFile(w, r, "../../testdata/ts/avc_mp3.ts")
		default:
			select {
			case <-hang:
			case <-r.Context().Done():
			}
		}
	}))
	defer srv.Close()
	defer close(hang)
	live, err := media.OpenNative(t.Context(), srv.URL+"/v.m3u8", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	p := &streamPlayer{live: live, native: true}
	defer p.Close()
	live.SetVolume(0)
	live.Play()

	var most time.Duration
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end) && most < 3*time.Second; time.Sleep(50 * time.Millisecond) {
		p.update()
		if err := p.Err(); err != nil {
			t.Fatal(err)
		}
		most = max(most, pictureWait(p))
	}
	if at := live.Position(); most < 3*time.Second || at < time.Second {
		t.Fatalf("stood at %v and waited %v, want at least 3s", at, most)
	}
	p.Pause()
	live.Pause()
	p.update()
	if wait := pictureWait(p); wait != 0 {
		t.Fatalf("paused video waits %v", wait)
	}
}
