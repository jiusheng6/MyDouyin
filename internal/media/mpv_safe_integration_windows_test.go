package media

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Run from internal/media with libmpv staged beside the test executable.
// Only open the repository's 2-second silent H.264 clip, without a proxy.
func TestEmbeddedMPVSoftwareLifecycle(t *testing.T) {
	if os.Getenv("MYDOUYIN_MPV_SAFE_TEST") != "1" {
		t.Skip("set MYDOUYIN_MPV_SAFE_TEST=1 to exercise the local software decoder")
	}
	defer SetMPVSoftwareOnly(MPVSoftwareOnly())
	SetMPVSoftwareOnly(true)
	opts := mpvSource{vod: true, softwareOnly: MPVSoftwareOnly()}.options(false)
	if !MPVSoftwareOnly() || opts["hwdec"] != "no" {
		t.Fatal("refusing to open a video without forced software decoding")
	}
	if !MPVAvailable() {
		t.Fatal("libmpv sidecar unavailable")
	}
	clip, err := filepath.Abs("../../testdata/silent.mp4")
	if err != nil {
		t.Fatal(err)
	}
	checkSessions := func(t *testing.T, want int) {
		t.Helper()
		if active, closing := MPVSessionCounts(); active != want || closing != 0 {
			t.Fatalf("sessions: active=%d closing=%d, want %d and 0", active, closing, want)
		}
	}
	// Another integration test can have returned from Close while its
	// worker is still tearing down libmpv. Only wait for already-closing
	// sessions. Unclosed players and slow teardown must still fail.
	for until := time.Now().Add(3 * time.Second); time.Now().Before(until); {
		active, closing := MPVSessionCounts()
		if active == 0 || active != closing {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	checkSessions(t, 0)
	for _, name := range []string{"open", "reopen"} {
		if !t.Run(name, func(t *testing.T) {
			p, err := openMPVPlayer(t.Context(), clip, false, true)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				p.Close()
				p.Close()
				select {
				case <-p.done:
					checkSessions(t, 0)
				case <-time.After(3 * time.Second):
					t.Error("libmpv worker did not terminate")
				}
			}()
			checkSessions(t, 1)
			if !p.SoftwareOnly() || !p.Ready() || p.Playing() || !p.Muted() {
				t.Fatal("expected a muted, paused first frame in software-only mode")
			}
			var stats PlaybackStats
			awaitMPV(t, p, func() bool {
				p.fillStats(&stats)
				return stats.Codec != "" && stats.Decoder != ""
			})
			if p.Decoder() != "no" || stats.Decoder != "no" || stats.Codec != "h264" || stats.Width != 160 || stats.Height != 90 {
				t.Fatalf("unexpected software playback stats: %+v", stats)
			}
			for _, target := range []time.Duration{time.Second, 250 * time.Millisecond} {
				before := p.PictureCount()
				p.Seek(target)
				awaitMPV(t, p, func() bool {
					delta := p.Position() - target
					return p.PictureCount() > before && delta.Abs() < 100*time.Millisecond
				})
			}
			before := p.PictureCount()
			p.Play()
			awaitMPV(t, p, func() bool {
				return p.PictureCount() >= before+2 && p.Position() > 400*time.Millisecond
			})
			if p.Decoder() != "no" {
				t.Fatalf("unexpected decoder after seeking: %q", p.Decoder())
			}
			t.Logf("hwdec-current=%s codec=%s %dx%d frames=%d position=%v", p.Decoder(), stats.Codec, stats.Width, stats.Height, p.PictureCount(), p.Position())
		}) {
			return
		}
	}
}
