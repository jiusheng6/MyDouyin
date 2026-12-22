package media

import (
	"bytes"
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"
)

func TestMissingScriptOption(t *testing.T) {
	for _, name := range []string{"osc", "load-scripts", "ytdl"} {
		if !missingScriptOption(name, "no", -5) || missingScriptOption(name, "yes", -5) || missingScriptOption(name, "no", -7) {
			t.Fatalf("unexpected handling of optional switch %q", name)
		}
	}
	if missingScriptOption("config", "no", -5) || missingScriptOption("hwdec", "no", -5) {
		t.Fatal("must not ignore required options")
	}
}

func TestMPVCacheProfiles(t *testing.T) {
	for _, tc := range []struct {
		name                                string
		audio, vod, youtube                 bool
		forward, back, seconds, readTimeout string
		openTimeout                         time.Duration
	}{
		{"SABR", false, true, true, "128MiB", "32MiB", "30", "60", 30 * time.Second},
		{"VOD", false, true, false, "32MiB", "8MiB", "", "10", 12 * time.Second},
		{"audio", true, true, false, "32MiB", "8MiB", "", "10", 12 * time.Second},
		{"live", false, false, false, "32MiB", "8MiB", "2", "10", 7 * time.Second},
		{"YouTube live", false, false, true, "32MiB", "8MiB", "2", "10", 7 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := mpvSource{vod: tc.vod, youtube: tc.youtube}.options(tc.audio)
			if opts["demuxer-max-bytes"] != tc.forward || opts["demuxer-max-back-bytes"] != tc.back ||
				opts["cache-secs"] != tc.seconds || opts["network-timeout"] != tc.readTimeout ||
				opts["cache-pause-initial"] != "no" || opts["demuxer-cache-wait"] != "no" ||
				(opts["cache"] == "yes") != (tc.youtube && tc.vod) {
				t.Fatalf("unexpected cache options: %v", opts)
			}
			if got := mpvOpenTimeout(tc.vod, tc.youtube); got != tc.openTimeout {
				t.Fatalf("open timeout %v, want %v", got, tc.openTimeout)
			}
		})
	}
}

func TestMPVRelayLive(t *testing.T) {
	opts := mpvSource{relayLive: true}.options(false)
	if opts["cache-secs"] != "6" || opts["demuxer-readahead-secs"] != "6" || opts["cache-pause-initial"] != "no" || opts["demuxer-cache-wait"] != "no" {
		t.Fatalf("relay must read ahead without delaying startup: %v", opts)
	}
}

func TestMPVLiveSubtitleClock(t *testing.T) {
	if !MPVAvailable() {
		t.Skip("requires the bundled libmpv")
	}
	dir := t.TempDir()
	ts := readSubtitleFixture(t, "../../testdata/ts/avc_aac.ts")
	if err := os.WriteFile(filepath.Join(dir, "clip.ts"), ts, 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "test.m3u8")
	playlist := "#EXTM3U\n#EXT-X-TARGETDURATION:8\n#EXT-X-MEDIA-SEQUENCE:100\n#EXTINF:8,\nclip.ts\n"
	if err := os.WriteFile(path, []byte(playlist), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := openMPVWithPolicy(t.Context(), path, false, mpvSource{relayLive: true}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	l := &Live{vp: p}
	awaitMPV(t, p, func() bool {
		_, ok := l.subtitleDemuxStart()
		return ok && p.Position() > 0
	})
	origin, _ := l.subtitleDemuxStart()
	_, timing, err := subtitleTSAudio(ts)
	if err != nil || (origin+p.Position()-timing.startPTS).Abs() > time.Millisecond {
		t.Fatalf("demux start %v + time-pos %v != first video PTS %v, error %v", origin, p.Position(), timing.startPTS, err)
	}
}

func TestMPVPlaybackStatEvents(t *testing.T) {
	s := &mpvSession{state: mpvStatus{width: 1920, height: 1080}}
	event := func(tag uint64, format int32, data unsafe.Pointer) {
		t.Helper()
		prop := mpvProperty{format: format, data: data}
		if err := s.handle(&mpvEvent{id: 22, tag: tag, data: unsafe.Pointer(&prop)}); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := func() PlaybackStats {
		out := PlaybackStats{BytesPerSec: 500, SpeedKnown: true}
		(&MPVPlayer{status: s.state}).fillStats(&out)
		return out
	}
	if v := snapshot(); v.BufferKnown || v.DropsKnown {
		t.Fatalf("unreported metrics treated as zero: %+v", v)
	}
	codec := []byte("av1\x00")
	name := &codec[0]
	event(mpvCodec, mpvString, unsafe.Pointer(&name))
	codec[0] = 'x' // the event data is borrowed
	buffered := 0.0
	drops := int64(0)
	event(mpvBuffered, mpvDouble, unsafe.Pointer(&buffered))
	event(mpvVODrops, mpvInt, unsafe.Pointer(&drops))
	if v := snapshot(); v.Engine != "libmpv" || v.Codec != "av1" || v.Width != 1920 || v.Height != 1080 ||
		!v.BufferKnown || !v.DropsKnown || v.Buffered != 0 || v.Dropped != 0 || v.BytesPerSec != 500 || !v.SpeedKnown {
		t.Fatalf("first stats: %+v", v)
	}
	buffered = 5.125
	event(mpvBuffered, mpvDouble, unsafe.Pointer(&buffered))
	drops = 4
	event(mpvVODrops, mpvInt, unsafe.Pointer(&drops))
	drops = 2
	event(mpvDecoderDrops, mpvInt, unsafe.Pointer(&drops))
	if v := snapshot(); v.Buffered != 5125*time.Millisecond || v.Dropped != 6 {
		t.Fatalf("updated stats: %+v", v)
	}
	event(mpvDecoderDrops, 0, nil)
	if v := snapshot(); !v.DropsKnown || v.Dropped != 4 {
		t.Fatalf("stale decoder drops: %+v", v)
	}
	event(mpvVODrops, 0, nil)
	event(mpvBuffered, 0, nil)
	event(mpvCodec, 0, nil)
	if v := snapshot(); v.BufferKnown || v.DropsKnown || v.Buffered != 0 || v.Dropped != 0 || v.Codec != "" {
		t.Fatalf("unavailable metrics still visible: %+v", v)
	}
	for _, invalid := range []float64{-1, math.NaN(), math.Inf(1), 1e20} {
		event(mpvBuffered, mpvDouble, unsafe.Pointer(&invalid))
		if snapshot().BufferKnown {
			t.Fatalf("invalid buffer %v accepted", invalid)
		}
	}
	for _, v := range []float64{0, -0.5, 1234.567} {
		event(mpvDemuxStart, mpvDouble, unsafe.Pointer(&v))
		if !s.state.demuxStartKnown || s.state.demuxStart != time.Duration(math.Round(v*float64(time.Second))) {
			t.Fatalf("missing demux start for %v", v)
		}
	}
	event(mpvDemuxStart, 0, nil)
	if s.state.demuxStartKnown {
		t.Fatal("unavailable demux start retained")
	}
}

func TestEmbeddedMPVYouTubeStats(t *testing.T) {
	dir := mpvFixtureDir(t)
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	// SABR is served to libmpv as HLS by the loopback proxy.
	p, err := openMPV(ctx, srv.URL+"/test.m3u8", false, mpvSource{vod: true, youtube: true})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Play()
	var stats PlaybackStats
	awaitMPV(t, p, func() bool {
		p.fillStats(&stats)
		return stats.Codec != "" && stats.Width > 0 && stats.Height > 0 && stats.DropsKnown
	})
	t.Logf("YouTube HLS metrics: %+v", stats)
}

func TestEmbeddedMPVYouTubeCancelOpen(t *testing.T) {
	if !MPVAvailable() {
		t.Skip("requires the bundled libmpv")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cancel()
		<-r.Context().Done()
	}))
	defer srv.Close()
	defer srv.CloseClientConnections()
	opened := make(chan error, 1)
	go func() {
		p, err := openMPV(ctx, srv.URL+"/stream.m3u8", false, mpvSource{vod: true, youtube: true})
		if p != nil {
			p.Close()
		}
		opened <- err
	}()
	select {
	case err := <-opened:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled SABR open returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("canceled SABR open still waiting for the network")
	}
}

func mpvFixtureDir(t *testing.T) string {
	t.Helper()
	root := os.Getenv("MYDOUYIN_MPV_FIXTURES")
	if root == "" {
		t.Skip("set MYDOUYIN_MPV_FIXTURES and stage libmpv next to the test executable")
	}
	if !MPVAvailable() {
		t.Fatal("libmpv sidecar unavailable")
	}
	return root
}

func awaitMPV(t *testing.T, p *MPVPlayer, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !check() {
		if p.Err() != nil || time.Now().After(deadline) {
			t.Fatalf("playback did not advance: %+v, %v", p.state(), p.Err())
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func TestEmbeddedMPVControls(t *testing.T) {
	dir := mpvFixtureDir(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	p, err := openMPVPlayer(ctx, filepath.Join(dir, "test.mp4"), false, true)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	t.Logf("libmpv ready: %+v", p.state())
	if !p.Ready() || p.Playing() || !p.Muted() {
		t.Fatal("expected a muted paused frame")
	}
	p.Play()
	awaitMPV(t, p, func() bool {
		return p.PictureCount() >= 4 && p.Position() > 100*time.Millisecond && p.Duration() > 9*time.Second
	})
	p.Pause()
	p.Seek(4 * time.Second)
	awaitMPV(t, p, func() bool { return p.Position() >= 3950*time.Millisecond && p.Position() < 4200*time.Millisecond })
	t.Logf("paused seek: %+v", p.state())
	p.SetRate(2)
	p.Play()
	awaitMPV(t, p, func() bool { return p.Position() > 5*time.Second })
	p.Seek(9700 * time.Millisecond)
	awaitMPV(t, p, p.Ended)
	p.Seek(time.Second)
	p.Play()
	awaitMPV(t, p, func() bool {
		return p.Playing() && p.Position() > 1200*time.Millisecond && p.Position() < 3*time.Second
	})
	p.SetLoop(true)
	p.Seek(9500 * time.Millisecond)
	awaitMPV(t, p, func() bool { return p.Position() >= 9*time.Second })
	awaitMPV(t, p, func() bool { return p.Playing() && p.Position() < time.Second })
	p.Close()
	p.Close()
	select {
	case <-p.done:
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not terminate")
	}
}

func TestEmbeddedMPVStreamProxy(t *testing.T) {
	dir := mpvFixtureDir(t)
	files := http.FileServer(http.Dir(dir))
	flv, err := os.ReadFile(filepath.Join(dir, "test.flv"))
	if err != nil {
		t.Fatal(err)
	}
	playlist, err := os.ReadFile(filepath.Join(dir, "test.m3u8"))
	if err != nil {
		t.Fatal(err)
	}
	playlist = bytes.ReplaceAll(playlist, []byte("#EXT-X-PLAYLIST-TYPE:VOD"), nil)
	playlist = bytes.ReplaceAll(playlist, []byte("#EXT-X-ENDLIST"), nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "https://example.test/" {
			http.Error(w, "missing referer", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/live.m3u8" {
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write(playlist)
			return
		}
		if r.URL.Path == "/live" {
			w.Header().Set("Content-Type", "video/x-flv")
			w.(http.Flusher).Flush()
			_, _ = w.Write(flv)
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
			case <-time.After(12 * time.Second):
			}
			return
		}
		files.ServeHTTP(w, r)
	}))
	defer srv.Close()
	opts := StreamOptions{Client: srv.Client(), Headers: map[string]string{"Referer": "https://example.test/"}, SplitAudio: true, SplitMP4Audio: true}
	for _, tc := range []struct {
		name, file   string
		vod, preload bool
	}{
		{"VOD", "test.mp4", true, false},
		{"Warm", "test.mp4", true, true},
		{"HLS", "test.m3u8", false, false},
		{"LiveHLS", "live.m3u8", false, false},
		{"FLV", "test.flv", false, false},
		{"LiveFLV", "live", false, false},
		{"DASH", "track-v.mp4", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 18*time.Second)
			defer cancel()
			u := srv.URL + "/" + tc.file
			var l *Live
			var err error
			switch {
			case tc.name == "DASH":
				// The two fixtures use ffmpeg -map 0:v (or 0:a) -c copy
				// -movflags +dash+global_sidx -frag_duration 2000000.
				mux := opts
				mux.DASH = &DASHSource{
					Video:    DASHTrack{URLs: []string{u}, Width: 1280, Height: 720},
					Audio:    &DASHTrack{URLs: []string{srv.URL + "/track-a.mp4"}},
					Duration: 10 * time.Second,
				}
				l, err = OpenVideoWithOptions(ctx, "", mux)
			case tc.preload:
				warm := PreloadStream(ctx, u, opts)
				if warm == nil {
					t.Fatal("preload unavailable")
				}
				defer warm.Close()
				l, err = warm.OpenContext(ctx, false)
			case tc.vod:
				l, err = OpenVideoWithOptions(ctx, u, opts)
			default:
				l, err = OpenLiveWithOptions(ctx, u, opts)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			p := l.MPVPlayer()
			if p == nil || l.route == nil || l.split != nil || !p.Muted() {
				t.Fatalf("unexpected engine %T, route=%t split=%t", l.vp, l.route != nil, l.split != nil)
			}
			url := l.subtitleInput.url
			l.Play()
			awaitMPV(t, p, func() bool { l.Sync(); return p.PictureCount() >= 4 && p.Position() > 0 })
			t.Logf("proxy playback: %+v", p.state())
			l.Pause()
			l.Close()
			select {
			case <-p.done:
			case <-time.After(4 * time.Second):
				t.Fatal("worker did not stop")
			}
			if localProxy.routeOf(url) != nil {
				t.Fatal("leaked route")
			}
		})
	}
}

func TestEmbeddedMPVEngineSwitch(t *testing.T) {
	dir := mpvFixtureDir(t)
	path := filepath.Join(dir, "test.mp4")
	defer SetMPVEnabled(true)
	for _, enable := range []bool{false, true} {
		SetMPVEnabled(enable)
		l, err := OpenVideoWithOptions(t.Context(), path, StreamOptions{})
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		if (l.MPVPlayer() != nil) != enable || (l.Player() != nil) == enable {
			t.Fatalf("expected libmpv=%v, got %T", enable, l.vp)
		}
	}
}
